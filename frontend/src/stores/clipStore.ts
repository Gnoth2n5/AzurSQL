import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { parseClipboardValues } from '../components/editor/sqlInHelper'
import { sanitizeClipSlotName } from '../components/editor/clipboardParam'

export interface ClipSlot {
  id: string
  name: string
  values: string[]
  rawCount: number
  updatedAt: number
}

interface PersistedClips {
  slots: ClipSlot[]
  activeSlotId: string | null
}

const STORAGE_KEY = 'azursql:clipLists:v1'
const MAX_SLOTS = 30

function loadInitial(): PersistedClips {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return { slots: [], activeSlotId: null }
    const parsed = JSON.parse(raw) as Partial<PersistedClips>
    const slots = Array.isArray(parsed.slots)
      ? parsed.slots
          .filter((s): s is ClipSlot => Boolean(s && typeof s.id === 'string' && typeof s.name === 'string' && Array.isArray(s.values)))
          .slice(0, MAX_SLOTS)
      : []
    const activeId =
      typeof parsed.activeSlotId === 'string' && slots.some((s) => s.id === parsed.activeSlotId)
        ? parsed.activeSlotId
        : null
    return { slots, activeSlotId: activeId }
  } catch {
    return { slots: [], activeSlotId: null }
  }
}

export const useClipStore = defineStore('clips', () => {
  const init = loadInitial()
  const slots = ref<ClipSlot[]>(init.slots)
  const activeSlotId = ref<string | null>(init.activeSlotId)

  function persist() {
    try {
      const payload: PersistedClips = {
        slots: slots.value,
        activeSlotId: activeSlotId.value
      }
      localStorage.setItem(STORAGE_KEY, JSON.stringify(payload))
    } catch {
      // Ignore quota errors (e.g. huge clip lists in WebView localStorage)
    }
  }

  const activeSlot = computed<ClipSlot | null>(() => {
    if (!activeSlotId.value) return null
    return slots.value.find((s) => s.id === activeSlotId.value) ?? null
  })

  const knownSlotNames = computed<string[]>(() => slots.value.map((s) => s.name.toUpperCase()))

  const namedValuesMap = computed<Record<string, string[]>>(() => {
    const out: Record<string, string[]> = {}
    for (const s of slots.value) {
      out[s.name.toUpperCase()] = s.values
    }
    return out
  })

  function nextDefaultName(): string {
    const used = new Set(knownSlotNames.value)
    for (let i = 1; i <= 999; i++) {
      const cand = `LIST_${i}`
      if (!used.has(cand)) return cand
    }
    return `LIST_${Date.now().toString(36).toUpperCase().slice(-4)}`
  }

  function makeUniqueName(base: string, excludeId?: string): string {
    const used = new Set(slots.value.filter((s) => s.id !== excludeId).map((s) => s.name.toUpperCase()))
    if (!used.has(base)) return base
    for (let i = 2; i <= 99; i++) {
      const suffix = `_${i}`
      const cand = base.slice(0, 24 - suffix.length) + suffix
      if (!used.has(cand)) return cand
    }
    return base.slice(0, 20) + '_' + Date.now().toString(36).toUpperCase().slice(-3)
  }

  async function saveFromClipboard(
    preferredName?: string,
    makeActive = true
  ): Promise<{ ok: true; slot: ClipSlot; dupCount: number } | { ok: false; error: string }> {
    let raw = ''
    try {
      raw = await navigator.clipboard.readText()
    } catch (e) {
      return { ok: false, error: 'Cannot read clipboard: ' + (e instanceof Error ? e.message : String(e)) }
    }
    const { values, totalRaw } = parseClipboardValues(raw)
    if (values.length === 0) {
      return { ok: false, error: 'Clipboard is empty or contains no usable values.' }
    }
    if (slots.value.length >= MAX_SLOTS) {
      return { ok: false, error: `Maximum of ${MAX_SLOTS} saved clip lists reached. Delete an unused list first.` }
    }
    const base = sanitizeClipSlotName(preferredName || '') || nextDefaultName()
    const name = makeUniqueName(base)
    const slot: ClipSlot = {
      id: `clip_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      name,
      values,
      rawCount: totalRaw,
      updatedAt: Date.now()
    }
    slots.value.unshift(slot)
    if (makeActive) activeSlotId.value = slot.id
    persist()
    return { ok: true, slot, dupCount: Math.max(0, totalRaw - values.length) }
  }

  function upsertSlot(
    id: string | null,
    rawName: string,
    rawText: string,
    makeActive?: boolean
  ): { ok: true; slot: ClipSlot; dupCount: number } | { ok: false; error: string } {
    const cleanName = sanitizeClipSlotName(rawName)
    if (!cleanName) {
      return { ok: false, error: 'Enter a valid list name (letters, digits, "_"; CLIP and CLIP_NUM are reserved).' }
    }
    const dupName = slots.value.find((s) => s.id !== id && s.name.toUpperCase() === cleanName)
    if (dupName) {
      return { ok: false, error: `A clip list named :${cleanName} already exists.` }
    }
    const { values, totalRaw } = parseClipboardValues(rawText)
    if (values.length === 0) {
      return { ok: false, error: 'Enter at least one value.' }
    }

    if (id) {
      const existing = slots.value.find((s) => s.id === id)
      if (!existing) return { ok: false, error: 'Clip list not found.' }
      existing.name = cleanName
      existing.values = values
      existing.rawCount = totalRaw
      existing.updatedAt = Date.now()
      if (makeActive === true) activeSlotId.value = existing.id
      else if (makeActive === false && activeSlotId.value === existing.id) activeSlotId.value = null
      persist()
      return { ok: true, slot: existing, dupCount: Math.max(0, totalRaw - values.length) }
    }

    if (slots.value.length >= MAX_SLOTS) {
      return { ok: false, error: `Maximum of ${MAX_SLOTS} saved clip lists reached. Delete an unused list first.` }
    }
    const slot: ClipSlot = {
      id: `clip_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      name: cleanName,
      values,
      rawCount: totalRaw,
      updatedAt: Date.now()
    }
    slots.value.unshift(slot)
    if (makeActive) activeSlotId.value = slot.id
    persist()
    return { ok: true, slot, dupCount: Math.max(0, totalRaw - values.length) }
  }

  async function reloadSlotFromClipboard(
    id: string
  ): Promise<{ ok: true; slot: ClipSlot; dupCount: number } | { ok: false; error: string }> {
    const slot = slots.value.find((s) => s.id === id)
    if (!slot) return { ok: false, error: 'Clip list not found.' }
    let raw = ''
    try {
      raw = await navigator.clipboard.readText()
    } catch (e) {
      return { ok: false, error: 'Cannot read clipboard: ' + (e instanceof Error ? e.message : String(e)) }
    }
    const { values, totalRaw } = parseClipboardValues(raw)
    if (values.length === 0) {
      return { ok: false, error: 'Clipboard is empty or contains no usable values.' }
    }
    slot.values = values
    slot.rawCount = totalRaw
    slot.updatedAt = Date.now()
    persist()
    return { ok: true, slot, dupCount: Math.max(0, totalRaw - values.length) }
  }

  function setActiveSlot(id: string | null) {
    if (id !== null && !slots.value.some((s) => s.id === id)) return
    activeSlotId.value = id
    persist()
  }

  function deleteSlot(id: string) {
    const idx = slots.value.findIndex((s) => s.id === id)
    if (idx < 0) return
    slots.value.splice(idx, 1)
    if (activeSlotId.value === id) {
      activeSlotId.value = null
    }
    persist()
  }

  return {
    slots,
    activeSlotId,
    activeSlot,
    knownSlotNames,
    namedValuesMap,
    nextDefaultName,
    saveFromClipboard,
    upsertSlot,
    reloadSlotFromClipboard,
    setActiveSlot,
    deleteSlot
  }
})
