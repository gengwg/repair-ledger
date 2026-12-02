import { formatRevision, isOverdue, prepareDraft, ticketKey, validateDraft } from './logic.mjs'

const byId = (id) => document.getElementById(id)
const form = byId('case-form')
const state = { current: null, original: null, mode: null, idempotencyKey: null, relatedKeys: {}, nextCursor: '', cases: [], asOf: null, warnings: [] }
let queueGeneration = 0
const caseFields = [
  'summary', 'description', 'site', 'contractingProvider', 'siteOperator', 'owner', 'nextAction',
  'nextActionOwner', 'nextActionDueAt', 'requestedAction', 'completedAction', 'maintenanceStart',
  'maintenanceEnd', 'phase', 'blockedOn', 'verificationStatus', 'verificationSummary', 'returnToServiceStatus',
]

class ApiError extends Error {
  constructor(status, code, message) {
    super(message)
    this.status = status
    this.code = code
  }
}

async function api(path, options = {}) {
  const headers = { Accept: 'application/json', ...(options.headers || {}) }
  if (options.body) headers['Content-Type'] = 'application/json'
  const response = await fetch(path, { ...options, headers })
  const text = await response.text()
  let data = null
  if (text) {
    try { data = JSON.parse(text) } catch { throw new ApiError(response.status, 'invalid_response', 'Server returned invalid JSON') }
  }
  if (!response.ok) {
    throw new ApiError(response.status, data?.error?.code || 'request_failed', data?.error?.message || `Request failed (${response.status})`)
  }
  return data
}

function node(tag, { className = '', text = '', id = '', type = '', name = '', value } = {}, children = []) {
  const element = document.createElement(tag)
  if (className) element.className = className
  if (text !== '') element.textContent = text
  if (id) element.id = id
  if (type) element.type = type
  if (name) element.name = name
  if (value !== undefined) element.value = value
  for (const child of children) element.append(child)
  return element
}

function button(label, className = 'button') {
  return node('button', { className, text: label, type: 'button' })
}

function announce(message, kind = '') {
  const status = byId('status')
  status.textContent = message
  status.className = `status ${kind}`.trim()
}

function showOnly(name) {
  for (const view of ['queue', 'detail', 'form']) byId(`${view}-view`).classList.toggle('hidden', view !== name)
}

function formatDate(value) {
  if (!value) return 'Not set'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? String(value) : new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(date)
}

function badge(text, className = '') {
  return node('span', { className: `badge ${className}`.trim(), text })
}

function phaseLabel(phase) {
  return String(phase || '').replaceAll('_', ' ')
}

async function loadQueue(append = false) {
  const generation = ++queueGeneration
  const params = append ? state.previousParams : filterParams()
  if (append && state.nextCursor) params.set('cursor', state.nextCursor)
  byId('refresh-queue').disabled = true
  try {
    const response = await api(`/v1/cases?${params.toString()}`)
    if (generation !== queueGeneration) return
    state.cases = append ? [...state.cases, ...response.cases] : response.cases
    state.nextCursor = response.nextCursor || ''
    state.previousParams = params
    state.asOf = response.asOf
    state.warnings = response.warnings || []
    renderQueue()
  } catch (error) {
    if (generation === queueGeneration) announce(error.message, 'error')
  } finally {
    if (generation === queueGeneration) byId('refresh-queue').disabled = false
  }
}

function filterParams() {
  const data = new FormData(byId('filters'))
  const params = new URLSearchParams()
  for (const [key, value] of data.entries()) {
    if (String(value).trim()) params.set(key, String(value).trim())
  }
  state.nextCursor = ''
  return params
}

function renderQueue() {
  const rows = byId('case-rows')
  rows.replaceChildren()
  const duplicateKeys = new Set()
  for (const warning of state.warnings) duplicateKeys.add(ticketKey(warning))
  for (const item of state.cases) {
    const summaryButton = node('button', { className: 'case-summary', text: item.summary, type: 'button' })
    summaryButton.addEventListener('click', () => showCase(item.id))
    const summaryCell = node('td', {}, [summaryButton, node('small', { text: item.id })])
    const phaseCell = node('td', {}, [badge(phaseLabel(item.phase), item.phase === 'closed' ? 'badge-closed' : '')])
    const nextCell = node('td', {}, [document.createTextNode(item.nextAction || 'No next action recorded'), node('small', { text: `Due: ${formatDate(item.nextActionDueAt)}` })])
    const signals = node('td')
    if (isOverdue(item, state.asOf)) signals.append(badge('Overdue', 'badge-overdue'))
    if ((item.externalRefs || []).some((ref) => duplicateKeys.has(ticketKey(ref)))) signals.append(badge('Duplicate ticket', 'badge-duplicate'))
    if (item.relatedCaseIds?.length) signals.append(badge(`${item.relatedCaseIds.length} related`))
    rows.append(node('tr', {}, [summaryCell, phaseCell, nextCell, node('td', { text: item.owner }), node('td', { text: item.site }), signals]))
  }
  if (state.cases.length === 0) rows.append(node('tr', {}, [node('td', { className: 'empty-row', text: 'No repair cases match these filters.' })]))
  byId('queue-summary').textContent = `${state.cases.length} case${state.cases.length === 1 ? '' : 's'} · server time ${formatDate(state.asOf)}`
  byId('next-page').disabled = !state.nextCursor
  renderWarnings()
}

function renderWarnings() {
  const container = byId('duplicate-warnings')
  container.replaceChildren()
  for (const warning of state.warnings) {
    const box = node('div', { className: 'warning' })
    box.append(node('strong', { text: `Possible duplicate ${warning.system} ticket: ${warning.ticketId}` }))
    box.append(node('span', { text: `${warning.provider} appears in ${warning.caseIds.length} active cases. Review before creating another case.` }))
    const links = node('div', { className: 'button-row' })
    for (const id of warning.caseIds) {
      const link = button(`Review ${id.slice(0, 8)}`, 'button button-quiet')
      link.addEventListener('click', () => showCase(id))
      links.append(link)
    }
    box.append(links)
    container.append(box)
  }
}

async function showCase(id) {
  try {
    const item = await api(`/v1/cases/${encodeURIComponent(id)}`)
    state.current = item
    renderDetail(item)
    showOnly('detail')
  } catch (error) {
    announce(error.message, 'error')
  }
}

function definitionList(fields) {
  const list = node('dl', { className: 'detail-grid' })
  for (const [label, value] of fields) {
    list.append(node('div', {}, [node('dt', { text: label }), node('dd', { text: value || 'Not recorded' })]))
  }
  return list
}

function detailCard(title, children) {
  return node('section', { className: 'detail-card' }, [node('h3', { text: title }), ...children])
}

function renderDetail(item) {
  const detail = byId('case-detail')
  detail.replaceChildren()
  const hero = node('div', { className: 'detail-hero' }, [
    node('p', { className: 'eyebrow', text: `CASE ${item.id}` }),
    node('h2', { id: 'detail-title', text: item.summary }),
    node('div', { className: 'button-row' }, [badge(phaseLabel(item.phase), item.phase === 'closed' ? 'badge-closed' : ''), badge(formatRevision(item.revision))]),
    node('p', { text: item.description || 'No description recorded.' }),
  ])
  detail.append(hero)
  detail.append(detailCard('Ownership and next action', [definitionList([
    ['Case owner', item.owner], ['Next action', item.nextAction], ['Next action owner', item.nextActionOwner],
    ['Due', formatDate(item.nextActionDueAt)], ['Blocked on', item.blockedOn], ['Site', item.site],
    ['Contracting provider', item.contractingProvider], ['Site operator', item.siteOperator], ['Updated', formatDate(item.updatedAt)],
  ])]))

  const assets = []
  for (const [assetIndex, asset] of (item.assets || []).entries()) {
    const card = node('div', { className: 'asset-detail' }, [
      node('h4', { text: `Asset ${assetIndex + 1}: ${asset.facility}` }),
      definitionList([
        ['Machine hint', asset.machineHint], ['Provider asset ID', asset.providerAssetId], ['Chassis serial', asset.chassisSerial], ['System UUID', asset.systemUuid],
      ]),
    ])
    if (asset.components?.length) {
      const components = node('ul', { className: 'component-list' })
      for (const component of asset.components) {
        components.append(node('li', { text: `${component.kind} · slot ${component.slot || 'not set'} · PCI ${component.pciAddress || 'not set'} · serial ${component.serial || 'not set'} · UUID ${component.uuid || 'not set'} · replacement ${component.replacementSerial || 'not set'} / ${component.replacementUuid || 'not set'}` }))
      }
      card.append(components)
    }
    assets.push(card)
  }
  detail.append(detailCard('Physical identity', assets))

  const refs = []
  if (!(item.externalRefs || []).length) refs.push(node('p', { className: 'muted', text: 'No external ticket links recorded.' }))
  for (const ref of item.externalRefs || []) {
    const card = node('div', { className: 'asset-detail' })
    card.append(node('h4', { text: `${ref.system}: ${ref.ticketId}` }))
    card.append(definitionList([['Provider', ref.provider], ['Role', ref.role], ['Human-recorded status', ref.rawStatus]]))
    if (ref.url) {
      const link = node('a', { className: 'external-link', text: ref.url })
      link.href = ref.url
      link.target = '_blank'
      link.rel = 'noopener noreferrer'
      card.append(link)
    }
    refs.push(card)
  }
  detail.append(detailCard('External tickets (links, not synchronization)', refs))

  detail.append(detailCard('Work and verification', [definitionList([
    ['Requested action', item.requestedAction], ['Completed action', item.completedAction],
    ['Maintenance start', formatDate(item.maintenanceStart)], ['Maintenance end', formatDate(item.maintenanceEnd)],
    ['Verification status', item.verificationStatus], ['Verification summary', item.verificationSummary],
    ['Return to service', item.returnToServiceStatus], ['Created', formatDate(item.createdAt)],
  ])]))

  const related = node('div', { className: 'button-row' })
  if (!(item.relatedCaseIds || []).length) related.append(node('p', { className: 'muted', text: 'No related cases.' }))
  for (const id of item.relatedCaseIds || []) {
    const link = button(`Open related case ${id.slice(0, 8)}`)
    link.addEventListener('click', () => showCase(id))
    related.append(link)
  }
  detail.append(detailCard('Related recurrence history', [related]))

  const events = node('ol', { className: 'event-list' })
  for (const event of item.events || []) {
    const time = node('time', { text: `${formatDate(event.time)} · ${event.actor}` })
    time.dateTime = event.time
    events.append(node('li', {}, [time, node('span', { text: `${event.type}: ${event.summary}` })]))
  }
  detail.append(detailCard('Recent event history (latest 100)', [events]))
  byId('edit-case').disabled = item.phase === 'closed'
  byId('edit-case').title = item.phase === 'closed' ? 'Closed cases are read-only. Create a related case instead.' : ''
}

function blankComponent() {
  return { kind: 'accelerator', slot: '', pciAddress: '', serial: '', uuid: '', replacementSerial: '', replacementUuid: '' }
}

function blankAsset() {
  return { facility: '', machineHint: '', providerAssetId: '', chassisSerial: '', systemUuid: '', components: [blankComponent()] }
}

function blankDraft() {
  return {
    summary: '', description: '', site: '', contractingProvider: '', siteOperator: '', assets: [blankAsset()], externalRefs: [],
    owner: 'demo-operator', nextAction: '', nextActionOwner: '', nextActionDueAt: '', requestedAction: '', completedAction: '',
    maintenanceStart: '', maintenanceEnd: '', phase: 'triage', blockedOn: 'none', verificationStatus: 'pending',
    verificationSummary: '', returnToServiceStatus: 'pending',
  }
}

function editableFromCase(item) {
  const draft = {}
  for (const field of caseFields) draft[field] = item[field] ?? ''
  draft.assets = structuredClone(item.assets || [])
  draft.externalRefs = structuredClone(item.externalRefs || [])
  return draft
}

function toInputTime(value) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60000)
  return local.toISOString().slice(0, 16)
}

function toRFC3339(value) {
  if (!value) return ''
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : date.toISOString()
}

function inputField(label, field, value = '', type = 'text') {
  const input = node('input', { type, value: value ?? '' })
  input.dataset.field = field
  input.autocomplete = 'off'
  return node('label', { text: '' }, [document.createTextNode(label), input])
}

function openCreate() {
  state.current = null
  openForm('create', blankDraft(), null)
}

function openEdit(item) {
  openForm('edit', editableFromCase(item), item)
}

function openForm(mode, draft, original) {
  state.mode = mode
  state.original = original
  state.idempotencyKey = mode === 'create' ? crypto.randomUUID() : null
  byId('form-title').textContent = mode === 'create' ? 'New repair case' : `Edit ${original.summary}`
  byId('form-eyebrow').textContent = mode === 'create' ? 'NEW REPAIR' : `CASE ${original.id}`
  byId('form-revision').textContent = mode === 'edit' ? formatRevision(original.revision) : 'new case'
  byId('submit-case').textContent = mode === 'create' ? 'Create case' : 'Save changes'
  byId('idempotency-note').textContent = mode === 'create' ? 'One idempotency key is retained for a manual retry of this attempt.' : 'Updates use the loaded revision. A conflict never replaces this draft automatically.'
  byId('load-latest').classList.add('hidden')
  byId('form-errors').replaceChildren()
  for (const field of caseFields) {
    const input = form.elements.namedItem(field)
    if (!input) continue
    input.value = ['nextActionDueAt', 'maintenanceStart', 'maintenanceEnd'].includes(field) ? toInputTime(draft[field]) : (draft[field] ?? '')
    input.disabled = false
  }
  if (mode === 'create') {
    form.elements.namedItem('phase').disabled = true
    form.elements.namedItem('verificationStatus').disabled = true
    form.elements.namedItem('returnToServiceStatus').disabled = true
  }
  const assets = byId('assets-editor')
  assets.replaceChildren()
  for (const asset of draft.assets || []) addAsset(asset)
  const refs = byId('refs-editor')
  refs.replaceChildren()
  for (const ref of draft.externalRefs || []) addRef(ref)
  showOnly('form')
  byId('field-summary').focus()
}

function addAsset(asset = blankAsset()) {
  const container = byId('assets-editor')
  const index = container.children.length + 1
  const card = node('fieldset', { className: 'asset-card' })
  card.append(node('legend', { text: `Asset ${index}` }))
  const remove = button('Remove asset', 'button button-quiet')
  remove.addEventListener('click', () => card.remove())
  card.append(node('div', { className: 'editor-heading' }, [node('h4', { text: 'Asset identity' }), remove]))
  const grid = node('div', { className: 'form-grid' }, [
    inputField('Facility', 'facility', asset.facility), inputField('Machine hint', 'machineHint', asset.machineHint),
    inputField('Provider asset ID', 'providerAssetId', asset.providerAssetId), inputField('Chassis serial', 'chassisSerial', asset.chassisSerial),
    inputField('System UUID', 'systemUuid', asset.systemUuid),
  ])
  card.append(grid)
  const components = node('div', { className: 'components-editor' })
  card.append(components)
  for (const component of asset.components || []) addComponent(components, component)
  const add = button('Add component')
  add.addEventListener('click', () => addComponent(components))
  card.append(add)
  container.append(card)
}

function addComponent(container, component = blankComponent()) {
  const card = node('fieldset', { className: 'component-card' })
  card.append(node('legend', { text: `Component ${container.children.length + 1}` }))
  const remove = button('Remove component', 'button button-quiet')
  remove.addEventListener('click', () => card.remove())
  card.append(node('div', { className: 'editor-heading' }, [node('h4', { text: 'Component and replacement identity' }), remove]))
  card.append(node('div', { className: 'form-grid' }, [
    inputField('Kind', 'kind', component.kind), inputField('Slot', 'slot', component.slot),
    inputField('PCI address', 'pciAddress', component.pciAddress), inputField('Serial', 'serial', component.serial),
    inputField('UUID', 'uuid', component.uuid), inputField('Replacement serial', 'replacementSerial', component.replacementSerial),
    inputField('Replacement UUID', 'replacementUuid', component.replacementUuid),
  ]))
  container.append(card)
}

function addRef(ref = { system: '', provider: '', ticketId: '', url: '', role: 'support', rawStatus: '' }) {
  const container = byId('refs-editor')
  const card = node('fieldset', { className: 'ref-card' })
  card.append(node('legend', { text: `External ticket ${container.children.length + 1}` }))
  const remove = button('Remove external ticket', 'button button-quiet')
  remove.addEventListener('click', () => card.remove())
  card.append(node('div', { className: 'editor-heading' }, [node('h4', { text: 'Curated reference' }), remove]))
  card.append(node('div', { className: 'form-grid' }, [
    inputField('System', 'system', ref.system), inputField('Provider', 'provider', ref.provider),
    inputField('Ticket ID', 'ticketId', ref.ticketId), inputField('HTTPS URL', 'url', ref.url, 'url'),
    inputField('Role', 'role', ref.role), inputField('Human-recorded status', 'rawStatus', ref.rawStatus),
  ]))
  container.append(card)
}

function readFields(container) {
  const result = {}
  for (const input of container.querySelectorAll('[data-field]')) result[input.dataset.field] = input.value
  return result
}

function draftFromForm() {
  const draft = {}
  for (const field of caseFields) {
    const input = form.elements.namedItem(field)
    draft[field] = ['nextActionDueAt', 'maintenanceStart', 'maintenanceEnd'].includes(field) ? toRFC3339(input.value) : input.value
  }
  draft.assets = [...byId('assets-editor').children].map((asset) => {
    const value = readFields(asset.querySelector(':scope > .form-grid'))
    value.components = [...asset.querySelector('.components-editor').children].map((component) => readFields(component))
    return value
  })
  draft.externalRefs = [...byId('refs-editor').children].map((ref) => readFields(ref))
  return draft
}

function renderFormErrors(errors) {
  const container = byId('form-errors')
  container.replaceChildren()
  const list = node('ul')
  for (const error of errors) list.append(node('li', { text: error }))
  container.append(list)
}

form.addEventListener('submit', async (event) => {
  event.preventDefault()
  const draft = prepareDraft(draftFromForm())
  const errors = validateDraft(draft)
  if (errors.length) {
    renderFormErrors(errors)
    return
  }
  byId('submit-case').disabled = true
  byId('load-latest').classList.add('hidden')
  renderFormErrors([])
  try {
    let item
    if (state.mode === 'create') {
      item = await api('/v1/cases', {
        method: 'POST', body: JSON.stringify(draft),
        headers: { 'X-Demo-Actor': 'demo-operator', 'Idempotency-Key': state.idempotencyKey },
      })
    } else {
      item = await api(`/v1/cases/${encodeURIComponent(state.original.id)}`, {
        method: 'PUT', body: JSON.stringify(draft),
        headers: { 'X-Demo-Actor': 'demo-operator', 'If-Match': String(state.original.revision) },
      })
    }
    state.current = item
    renderDetail(item)
    showOnly('detail')
    announce(state.mode === 'create' ? 'Repair case created.' : 'Repair case updated.', 'success')
  } catch (error) {
    renderFormErrors([error.message])
    if (error instanceof ApiError && error.code === 'revision_conflict') {
      byId('load-latest').classList.remove('hidden')
    }
  } finally {
    byId('submit-case').disabled = false
  }
})

byId('add-asset').addEventListener('click', () => addAsset())
byId('add-ref').addEventListener('click', () => addRef())
byId('new-case').addEventListener('click', openCreate)
byId('show-queue').addEventListener('click', () => { showOnly('queue'); loadQueue() })
byId('back-to-queue').addEventListener('click', () => { showOnly('queue'); loadQueue() })
byId('refresh-queue').addEventListener('click', () => loadQueue())
byId('filters').addEventListener('submit', (event) => { event.preventDefault(); loadQueue() })
byId('next-page').addEventListener('click', () => loadQueue(true))
byId('edit-case').addEventListener('click', () => { if (state.current) openEdit(state.current) })
byId('cancel-form').addEventListener('click', () => {
  if (state.current) { renderDetail(state.current); showOnly('detail') } else { showOnly('queue') }
})
byId('load-latest').addEventListener('click', async () => {
  if (!state.original) return
  try {
    const latest = await api(`/v1/cases/${encodeURIComponent(state.original.id)}`)
    state.current = latest
    openEdit(latest)
    announce('Loaded the latest revision. The previous local draft was replaced only by this explicit action.', 'success')
  } catch (error) {
    renderFormErrors([error.message])
  }
})
byId('related-case').addEventListener('click', async () => {
  if (!state.current) return
  const source = state.current
  byId('related-case').disabled = true
  const idempotencyKey = state.relatedKeys[source.id] || crypto.randomUUID()
  state.relatedKeys[source.id] = idempotencyKey
  try {
    const item = await api(`/v1/cases/${encodeURIComponent(source.id)}/related`, {
      method: 'POST', headers: { 'X-Demo-Actor': 'demo-operator', 'Idempotency-Key': idempotencyKey },
    })
    delete state.relatedKeys[source.id]
    state.current = item
    renderDetail(item)
    announce('Related triage case created. Work and verification were reset; identity and ticket links were preserved.', 'success')
  } catch (error) {
    announce(error.message, 'error')
  } finally {
    byId('related-case').disabled = false
  }
})

loadQueue()
