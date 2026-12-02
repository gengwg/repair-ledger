import test from 'node:test'
import assert from 'node:assert/strict'

import { formatRevision, isOverdue, prepareDraft, relatedDraft, ticketKey, validateDraft } from './logic.mjs'

function validDraft() {
  return {
    summary: 'Synthetic accelerator repair',
    description: '',
    site: 'example-site-a',
    contractingProvider: 'example-vendor',
    siteOperator: 'example-operator',
    assets: [{
      facility: 'example-facility',
      machineHint: 'example-node-001',
      providerAssetId: 'asset-1001',
      chassisSerial: 'CHASSIS-EXAMPLE-001',
      systemUuid: '00000000-0000-4000-8000-000000000001',
      components: [{ kind: 'accelerator', slot: '0', pciAddress: '', serial: 'GPU-EXAMPLE-001', uuid: '10000000-0000-4000-8000-000000000001', replacementSerial: 'GPU-EXAMPLE-901', replacementUuid: '10000000-0000-4000-8000-000000000901' }],
    }],
    externalRefs: [{ system: ' support-portal ', provider: 'example-vendor', ticketId: 'ticket-1001', url: 'https://tickets.example/cases/1001', role: 'support', rawStatus: 'waiting' }],
    owner: 'example-owner',
    nextAction: 'Arrange repair',
    nextActionOwner: 'example-owner',
    nextActionDueAt: '2030-01-01T00:00:00Z',
    requestedAction: 'Replace accelerator',
    completedAction: 'Replaced accelerator',
    maintenanceStart: '2030-01-01T10:00:00Z',
    maintenanceEnd: '2030-01-01T12:00:00Z',
    phase: 'closed',
    blockedOn: 'provider',
    verificationStatus: 'passed',
    verificationSummary: 'Synthetic checks passed',
    returnToServiceStatus: 'approved',
  }
}

test('a due time equal to asOf is not overdue', () => {
  assert.equal(isOverdue({ phase: 'triage', nextActionDueAt: '2030-01-01T00:00:00Z' }, '2030-01-01T00:00:00Z'), false)
})

test('an open case due before asOf is overdue and closed cases are excluded', () => {
  assert.equal(isOverdue({ phase: 'verification', nextActionDueAt: '2029-12-31T23:59:59.999Z' }, '2030-01-01T00:00:00Z'), true)
  assert.equal(isOverdue({ phase: 'closed', nextActionDueAt: '2029-12-31T23:59:59.999Z' }, '2030-01-01T00:00:00Z'), false)
  assert.equal(isOverdue({ phase: 'triage', nextActionDueAt: '' }, '2030-01-01T00:00:00Z'), false)
})

test('ticket keys trim each field without conflating ticket IDs', () => {
  assert.equal(ticketKey({ system: ' portal ', provider: ' vendor ', ticketId: ' 1001 ' }), ['portal', 'vendor', '1001'].join(String.fromCharCode(0)))
  assert.notEqual(ticketKey({ system: 'portal', provider: 'vendor', ticketId: '1001' }), ticketKey({ system: 'portal', provider: 'vendor', ticketId: '1002' }))
})

test('draft validation reports required identities and duplicate tickets', () => {
  const draft = validDraft()
  assert.deepEqual(validateDraft(draft), [])
  draft.assets[0].providerAssetId = ''
  draft.assets[0].chassisSerial = ''
  draft.assets[0].systemUuid = ''
  draft.assets[0].components[0].serial = ''
  draft.assets[0].components[0].uuid = ''
  draft.externalRefs.push({ ...draft.externalRefs[0] })
  const errors = validateDraft(draft)
  assert.equal(errors.length, 3)
  assert.match(errors.join('\n'), /durable identity/)
  assert.match(errors.join('\n'), /serial or UUID/)
  assert.match(errors.join('\n'), /duplicate external ticket/)
})

test('draft URL validation rejects a bare fragment delimiter but allows encoded path data', () => {
  const draft = validDraft()
  draft.externalRefs[0].url = 'https://tickets.example/cases/1001#'
  assert.match(validateDraft(draft).join('\n'), /query or fragment/)
  draft.externalRefs[0].url = 'https://tickets.example/cases/1001%23notes'
  assert.deepEqual(validateDraft(draft), [])
})

test('related draft resets work and replacement identities without mutating source', () => {
  const source = { id: 'case-1', revision: 7, createdAt: '2030-01-01T00:00:00Z', ...validDraft() }
  const original = structuredClone(source)
  const related = relatedDraft(source)
  assert.equal(related.phase, 'triage')
  assert.equal(related.blockedOn, 'none')
  assert.equal(related.summary, 'Related: Synthetic accelerator repair')
  assert.equal(related.nextAction, 'Triage the related recurrence')
  assert.equal(related.nextActionDueAt, '')
  assert.equal(related.maintenanceStart, '')
  assert.equal(related.completedAction, '')
  assert.equal(related.verificationStatus, 'pending')
  assert.equal(related.returnToServiceStatus, 'pending')
  assert.equal(related.assets[0].components[0].replacementSerial, '')
  assert.equal(related.assets[0].components[0].replacementUuid, '')
  assert.equal(related.id, undefined)
  assert.equal(related.revision, undefined)
  related.assets[0].components[0].serial = 'MUTATED-COPY'
  assert.deepEqual(source, original)
})

test('draft preparation omits empty optional timestamps without mutating the form draft', () => {
  const draft = validDraft()
  draft.nextActionDueAt = ''
  draft.maintenanceStart = ''
  draft.maintenanceEnd = ''
  const prepared = prepareDraft(draft)
  assert.equal('nextActionDueAt' in prepared, false)
  assert.equal('maintenanceStart' in prepared, false)
  assert.equal('maintenanceEnd' in prepared, false)
  assert.equal(draft.nextActionDueAt, '')
  assert.equal(prepared.summary, draft.summary)
})

test('revision labels are explicit and safe for missing values', () => {
  assert.equal(formatRevision(7), 'revision 7')
  assert.equal(formatRevision(undefined), 'revision unknown')
})
