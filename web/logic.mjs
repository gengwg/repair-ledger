export function isOverdue(item, asOf) {
  if (!item || item.phase === 'closed' || !item.nextActionDueAt) return false
  const due = Date.parse(item.nextActionDueAt)
  const comparison = Date.parse(asOf)
  return Number.isFinite(due) && Number.isFinite(comparison) && due < comparison
}

export function ticketKey(ref) {
  return [ref?.system, ref?.provider, ref?.ticketId].map((value) => String(value || '').trim()).join('\0')
}

export function validateDraft(draft) {
  const errors = []
  for (const [field, label] of [['summary', 'summary'], ['site', 'site'], ['contractingProvider', 'contracting provider'], ['owner', 'owner']]) {
    if (!String(draft[field] || '').trim()) errors.push(`${label} is required`)
  }
  if (!Array.isArray(draft.assets) || draft.assets.length === 0) {
    errors.push('at least one asset is required')
  }
  ;(draft.assets || []).forEach((asset, assetIndex) => {
    if (!String(asset.facility || '').trim()) errors.push(`asset ${assetIndex + 1} facility is required`)
    if (![asset.providerAssetId, asset.chassisSerial, asset.systemUuid].some((value) => String(value || '').trim())) {
      errors.push(`asset ${assetIndex + 1} needs a durable identity`)
    }
    ;(asset.components || []).forEach((component, componentIndex) => {
      if (!String(component.kind || '').trim()) errors.push(`component ${assetIndex + 1}.${componentIndex + 1} kind is required`)
      if (!String(component.serial || '').trim() && !String(component.uuid || '').trim()) {
        errors.push(`component ${assetIndex + 1}.${componentIndex + 1} needs a serial or UUID`)
      }
    })
  })
  const seen = new Set()
  ;(draft.externalRefs || []).forEach((ref, index) => {
    if (![ref.system, ref.provider, ref.ticketId].every((value) => String(value || '').trim())) {
      errors.push(`external ticket ${index + 1} needs system, provider and ticket ID`)
      return
    }
    const key = ticketKey(ref)
    if (seen.has(key)) errors.push(`external ticket ${index + 1} is a duplicate external ticket`)
    seen.add(key)
    if (ref.url) {
      try {
        const url = new URL(ref.url)
        if (url.protocol !== 'https:' || !url.hostname || url.username || url.password || url.search || ref.url.includes('#')) {
          errors.push(`external ticket ${index + 1} URL must be HTTPS without credentials, query or fragment`)
        }
      } catch {
        errors.push(`external ticket ${index + 1} URL is invalid`)
      }
    }
  })
  if (draft.maintenanceStart && draft.maintenanceEnd && Date.parse(draft.maintenanceEnd) <= Date.parse(draft.maintenanceStart)) {
    errors.push('maintenance end must be after start')
  }
  return errors
}

export function relatedDraft(source) {
  const next = structuredClone(source)
  for (const field of ['id', 'relatedCaseIds', 'revision', 'createdAt', 'updatedAt', 'events']) delete next[field]
  next.summary = `Related: ${source.summary}`
  next.phase = 'triage'
  next.blockedOn = 'none'
  next.nextAction = 'Triage the related recurrence'
  next.nextActionOwner = source.owner
  next.nextActionDueAt = ''
  next.requestedAction = ''
  next.completedAction = ''
  next.maintenanceStart = ''
  next.maintenanceEnd = ''
  next.verificationStatus = 'pending'
  next.verificationSummary = ''
  next.returnToServiceStatus = 'pending'
  for (const asset of next.assets || []) {
    for (const component of asset.components || []) {
      component.replacementSerial = ''
      component.replacementUuid = ''
    }
  }
  return next
}

export function prepareDraft(draft) {
  const prepared = structuredClone(draft)
  for (const field of ['nextActionDueAt', 'maintenanceStart', 'maintenanceEnd']) {
    if (!prepared[field]) delete prepared[field]
  }
  return prepared
}

export function formatRevision(value) {
  const revision = Number(value)
  return Number.isInteger(revision) && revision > 0 ? `revision ${revision}` : 'revision unknown'
}
