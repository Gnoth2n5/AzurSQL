<script setup lang="ts">
import { computed, ref } from 'vue'
import { useClipStore, type ClipSlot } from '../../stores/clipStore'
import { useConnectionStore } from '../../stores/connectionStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useDialogStore } from '../../stores/dialogStore'
import { useToastStore } from '../../stores/toastStore'
import { parseClipboardValues } from '../editor/sqlInHelper'
import { formatClipPreview, sanitizeClipSlotName } from '../editor/clipboardParam'

const clipStore = useClipStore()
const connStore = useConnectionStore()
const workspace = useWorkspaceStore()
const dialog = useDialogStore()
const toast = useToastStore()

const modalOpen = ref(false)
const editId = ref<string | null>(null)
const draftName = ref('')
const draftText = ref('')
const draftMakeActive = ref(true)
const draftError = ref('')

const previewCleanName = computed(() => sanitizeClipSlotName(draftName.value))
const draftParsed = computed(() => parseClipboardValues(draftText.value))
const draftDupCount = computed(() => Math.max(0, draftParsed.value.totalRaw - draftParsed.value.values.length))

async function onSaveFromClipboard() {
  const res = await clipStore.saveFromClipboard(undefined, true)
  if (!res.ok) {
    toast.error(res.error)
    return
  }
  const dupNote = res.dupCount > 0 ? ` (${res.dupCount} dup ignored)` : ''
  toast.success(`Saved :${res.slot.name} — ${res.slot.values.length} item(s)${dupNote} [Active :CLIP]`)
}

function openCreateModal() {
  editId.value = null
  draftName.value = clipStore.nextDefaultName()
  draftText.value = ''
  draftMakeActive.value = true
  draftError.value = ''
  modalOpen.value = true
}

function openEditModal(slot: ClipSlot) {
  editId.value = slot.id
  draftName.value = slot.name
  draftText.value = slot.values.join('\n')
  draftMakeActive.value = clipStore.activeSlotId === slot.id
  draftError.value = ''
  modalOpen.value = true
}

function closeModal() {
  modalOpen.value = false
  draftError.value = ''
}

function removeFirstLine() {
  const norm = draftText.value.replace(/\r\n?/g, '\n')
  const idx = norm.indexOf('\n')
  draftText.value = idx >= 0 ? norm.slice(idx + 1) : ''
}

async function reloadDraftFromClipboard() {
  try {
    const raw = await navigator.clipboard.readText()
    if (!raw.trim()) {
      draftError.value = 'Clipboard is empty.'
      return
    }
    draftText.value = raw
    draftError.value = ''
  } catch (e) {
    draftError.value = 'Cannot read clipboard: ' + (e instanceof Error ? e.message : String(e))
  }
}

function saveModal() {
  const res = clipStore.upsertSlot(editId.value, draftName.value, draftText.value, draftMakeActive.value)
  if (!res.ok) {
    draftError.value = res.error
    return
  }
  modalOpen.value = false
  const dupNote = res.dupCount > 0 ? ` (${res.dupCount} dup ignored)` : ''
  toast.success(`Saved :${res.slot.name} (${res.slot.values.length} item(s)${dupNote})`)
}

async function onReloadSlot(slot: ClipSlot) {
  const res = await clipStore.reloadSlotFromClipboard(slot.id)
  if (!res.ok) {
    toast.error(res.error)
    return
  }
  const dupNote = res.dupCount > 0 ? ` (${res.dupCount} dup ignored)` : ''
  toast.success(`Reloaded :${res.slot.name} — ${res.slot.values.length} item(s)${dupNote}`)
}

async function onDeleteSlot(slot: ClipSlot) {
  const ok = await dialog.confirm({
    title: 'Delete Clip List',
    message: `Remove saved list :${slot.name} (${slot.values.length} item(s))?`,
    confirmLabel: 'Delete',
    tone: 'danger'
  })
  if (!ok) return
  clipStore.deleteSlot(slot.id)
  toast.info(`Deleted :${slot.name}`)
}

function insertToken(token: string) {
  const tabId = connStore.activeTabId
  if (tabId && workspace.insertTextInTabEditor(tabId, token)) {
    toast.info(`Inserted ${token}`)
    return
  }
  void navigator.clipboard.writeText(token).then(() => {
    toast.info(`Copied ${token} to clipboard`)
  }).catch(() => {})
}

function slotTooltip(slot: ClipSlot): string {
  const head = slot.values.slice(0, 10).join('\n')
  const extra = slot.values.length > 10 ? `\n… (+${slot.values.length - 10} more)` : ''
  return `${slot.name} — ${slot.values.length} unique item(s)\n${head}${extra}`
}
</script>

<template>
  <div class="clip-panel">
    <div class="cp-actions">
      <button class="cp-btn-primary" title="Save current clipboard as a new list and bind to :CLIP" @click="onSaveFromClipboard">
        + From Clipboard
      </button>
      <button class="cp-btn" title="Create a named list manually" @click="openCreateModal">
        + New
      </button>
    </div>

    <div class="cp-hint">
      Use <code>:CLIP</code> / <code>:CLIP_NUM</code> or a list name (e.g. <code>:DN</code>) in SQL, then press F8.
    </div>

    <div class="cp-list">
      <!-- Live Clipboard option -->
      <div
        class="cp-card cp-live"
        :class="{ active: clipStore.activeSlotId === null }"
        @click="clipStore.setActiveSlot(null)"
      >
        <div class="cp-card-top">
          <span class="cp-dot" :class="{ on: clipStore.activeSlotId === null }" :title="clipStore.activeSlotId === null ? 'Active source for :CLIP' : 'Click to use Live Clipboard for :CLIP'"></span>
          <button class="cp-token mono" title="Click to insert :CLIP into SQL Editor" @click.stop="insertToken(':CLIP')">:CLIP</button>
          <span class="cp-live-lbl">Live Clipboard</span>
          <span v-if="clipStore.activeSlotId === null" class="cp-active-tag">ACTIVE</span>
        </div>
        <div class="cp-preview">Reads your current clipboard on F8 / F5.</div>
      </div>

      <div v-if="clipStore.slots.length === 0" class="cp-empty">
        No saved clip lists yet.<br />
        Copy a column from Excel and click <b>+ From Clipboard</b> to pin it across tabs.
      </div>

      <!-- Saved named slots -->
      <div
        v-for="slot in clipStore.slots"
        :key="slot.id"
        class="cp-card"
        :class="{ active: clipStore.activeSlotId === slot.id }"
        :title="slotTooltip(slot)"
      >
        <div class="cp-card-top">
          <button
            class="cp-dot-btn"
            :title="clipStore.activeSlotId === slot.id ? 'Active source for :CLIP' : 'Use this list for :CLIP / :CLIP_NUM'"
            @click="clipStore.setActiveSlot(slot.id)"
          >
            <span class="cp-dot" :class="{ on: clipStore.activeSlotId === slot.id }"></span>
          </button>
          <button
            class="cp-token mono"
            :title="`Click to insert :${slot.name} into SQL Editor`"
            @click="insertToken(':' + slot.name)"
          >:{{ slot.name }}</button>
          <span class="cp-count mono">{{ slot.values.length }}</span>
          <span v-if="clipStore.activeSlotId === slot.id" class="cp-active-tag">:CLIP</span>
        </div>

        <div class="cp-preview mono">{{ formatClipPreview(slot.values, 3) }}</div>

        <div class="cp-card-btns">
          <button
            v-if="clipStore.activeSlotId !== slot.id"
            class="cp-mini"
            title="Bind this list as :CLIP / :CLIP_NUM"
            @click="clipStore.setActiveSlot(slot.id)"
          >Use :CLIP</button>
          <button
            class="cp-mini"
            :title="`Insert :${slot.name}_NUM (numeric, no quotes)`"
            @click="insertToken(':' + slot.name + '_NUM')"
          >_NUM</button>
          <button class="cp-mini" title="Preview / Edit values" @click="openEditModal(slot)">Edit</button>
          <button class="cp-mini" title="Reload values from current clipboard" @click="onReloadSlot(slot)">↻</button>
          <button class="cp-mini danger" title="Delete list" @click="onDeleteSlot(slot)">×</button>
        </div>
      </div>
    </div>

    <!-- Edit / Create Clip List Modal -->
    <Teleport to="body">
      <div v-if="modalOpen" class="cp-modal-bg" @mousedown.self="closeModal">
        <div class="cp-modal" role="dialog" aria-modal="true" aria-label="Edit Clip List">
          <div class="cp-modal-hdr">
            <span>{{ editId ? `Edit Clip List :${previewCleanName || '...'}` : 'New Clip List' }}</span>
            <button class="cp-modal-x" aria-label="Close" @click="closeModal">×</button>
          </div>
          <div class="cp-modal-body">
            <label class="cp-field">
              <span class="cp-field-lbl">List Name</span>
              <div class="cp-name-row">
                <input
                  v-model="draftName"
                  class="cp-input mono"
                  type="text"
                  maxlength="24"
                  placeholder="e.g. DN, USN, MATNR"
                  @keydown.esc="closeModal"
                />
                <span v-if="previewCleanName" class="cp-name-hint mono">
                  :{{ previewCleanName }} / :{{ previewCleanName }}_NUM
                </span>
              </div>
            </label>

            <div class="cp-field">
              <div class="cp-val-hdr">
                <span class="cp-field-lbl">Values (one per line, tab, or comma-separated)</span>
                <span class="cp-val-stat mono">
                  {{ draftParsed.values.length }} unique<template v-if="draftDupCount > 0"> · {{ draftDupCount }} dup ignored</template>
                </span>
              </div>
              <textarea
                v-model="draftText"
                class="cp-textarea mono"
                spellcheck="false"
                placeholder="8705909714&#10;8705909715&#10;8705909716"
              ></textarea>
              <div class="cp-helper-row">
                <button type="button" class="cp-helper-btn" @click="removeFirstLine">Remove 1st line (Header)</button>
                <button type="button" class="cp-helper-btn" @click="reloadDraftFromClipboard">↻ Reload Clipboard</button>
              </div>
            </div>

            <div v-if="draftError" class="cp-err">{{ draftError }}</div>
          </div>
          <div class="cp-modal-ftr">
            <label class="cp-chk">
              <input v-model="draftMakeActive" type="checkbox" />
              <span>Set as active :CLIP</span>
            </label>
            <div class="cp-ftr-btns">
              <button class="cp-fbtn" @click="closeModal">Cancel</button>
              <button class="cp-fbtn primary" @click="saveModal">Save</button>
            </div>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.clip-panel {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--sb-bg);
  color: var(--sb-text);
  font-size: 11.5px;
}
.cp-actions {
  display: flex;
  gap: 5px;
  padding: 7px 7px 5px;
  border-bottom: 1px solid var(--sb-border);
}
.cp-btn-primary {
  flex: 1;
  height: 24px;
  padding: 0 7px;
  font-size: 11px;
  font-weight: 600;
  border: 1px solid var(--accent-btn);
  border-radius: 3px;
  background: var(--accent-btn);
  color: #fff;
  cursor: pointer;
  white-space: nowrap;
}
.cp-btn-primary:hover {
  background: var(--accent-btn-hover);
}
.cp-btn {
  height: 24px;
  padding: 0 8px;
  font-size: 11px;
  border: 1px solid var(--sb-border);
  border-radius: 3px;
  background: var(--sb-deep);
  color: var(--sb-text);
  cursor: pointer;
  white-space: nowrap;
}
.cp-btn:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.cp-hint {
  padding: 5px 8px;
  font-size: 10.5px;
  line-height: 1.35;
  color: var(--sb-muted);
  border-bottom: 1px solid var(--sb-border);
}
.cp-hint code {
  font-family: var(--font-mono, ui-monospace, monospace);
  color: var(--sb-text-strong);
}
.cp-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.cp-empty {
  padding: 14px 8px;
  font-size: 11px;
  line-height: 1.45;
  color: var(--sb-muted);
  text-align: center;
}
.cp-card {
  padding: 6px 7px;
  border: 1px solid var(--sb-border);
  border-radius: 3px;
  background: var(--sb-deep);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.cp-live {
  cursor: pointer;
}
.cp-card:hover {
  background: var(--sb-hover);
}
.cp-card.active {
  border-color: var(--accent-lime);
}
.cp-card-top {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.cp-dot-btn {
  padding: 0;
  border: none;
  background: transparent;
  display: inline-flex;
  align-items: center;
  cursor: pointer;
  flex-shrink: 0;
}
.cp-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  border: 1.5px solid var(--sb-muted);
  display: inline-block;
  flex-shrink: 0;
}
.cp-dot.on {
  background: var(--accent-lime);
  border-color: var(--accent-lime);
}
.cp-token {
  border: none;
  background: transparent;
  color: var(--sb-text-strong);
  font-size: 11px;
  font-weight: 700;
  padding: 0 2px;
  cursor: pointer;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cp-token:hover {
  text-decoration: underline;
  color: var(--accent-lime);
}
.cp-live-lbl {
  font-size: 10.5px;
  color: var(--sb-muted);
  flex: 1;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cp-count {
  font-size: 10px;
  padding: 0 4px;
  border-radius: 2px;
  background: rgba(255, 255, 255, 0.08);
  color: var(--sb-text);
  flex-shrink: 0;
}
.cp-active-tag {
  margin-left: auto;
  font-size: 9px;
  font-weight: 700;
  letter-spacing: 0.03em;
  padding: 1px 4px;
  border-radius: 2px;
  background: var(--accent-lime);
  color: #112224;
  flex-shrink: 0;
}
.cp-preview {
  font-size: 10.5px;
  color: var(--sb-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cp-card-btns {
  display: flex;
  gap: 3px;
  flex-wrap: wrap;
}
.cp-mini {
  height: 19px;
  padding: 0 5px;
  font-size: 10px;
  border: 1px solid var(--sb-border);
  border-radius: 2px;
  background: var(--sb-bg);
  color: var(--sb-text);
  cursor: pointer;
}
.cp-mini:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.cp-mini.danger {
  margin-left: auto;
  color: #f87171;
}
.cp-mini.danger:hover {
  background: rgba(248, 113, 113, 0.16);
}

/* Modal (uses global theme variables) */
.cp-modal-bg {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal, 1200);
  background: rgba(0, 0, 0, 0.45);
  display: flex;
  align-items: center;
  justify-content: center;
}
.cp-modal {
  width: 520px;
  max-width: calc(100vw - 32px);
  max-height: calc(100vh - 48px);
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 5px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.35);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.cp-modal-hdr {
  height: 36px;
  padding: 0 12px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
  font-size: 12.5px;
}
.cp-modal-x {
  width: 24px;
  height: 24px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--text-muted);
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
}
.cp-modal-x:hover {
  background: var(--bg-subtle);
  color: var(--text-primary);
}
.cp-modal-body {
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  overflow-y: auto;
}
.cp-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.cp-field-lbl {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
}
.cp-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.cp-input {
  width: 190px;
  height: 26px;
  padding: 0 8px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 12px;
}
.cp-input:focus,
.cp-textarea:focus {
  outline: none;
  border-color: var(--accent);
}
.cp-name-hint {
  font-size: 11px;
  color: var(--accent);
}
.cp-val-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.cp-val-stat {
  font-size: 10.5px;
  color: var(--text-muted);
}
.cp-textarea {
  width: 100%;
  min-height: 210px;
  max-height: 360px;
  padding: 8px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 12px;
  line-height: 1.4;
  resize: vertical;
  box-sizing: border-box;
}
.cp-helper-row {
  display: flex;
  gap: 6px;
}
.cp-helper-btn {
  height: 22px;
  padding: 0 8px;
  font-size: 11px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-subtle);
  color: var(--text-primary);
  cursor: pointer;
}
.cp-helper-btn:hover {
  border-color: var(--accent);
}
.cp-err {
  font-size: 11px;
  color: var(--danger);
}
.cp-modal-ftr {
  padding: 8px 12px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.cp-chk {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  cursor: pointer;
}
.cp-ftr-btns {
  display: flex;
  gap: 6px;
}
.cp-fbtn {
  height: 26px;
  padding: 0 12px;
  font-size: 11.5px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-surface);
  color: var(--text-primary);
  cursor: pointer;
}
.cp-fbtn.primary {
  background: var(--accent-btn);
  border-color: var(--accent-btn);
  color: #fff;
  font-weight: 600;
}
.cp-fbtn.primary:hover {
  background: var(--accent-btn-hover);
}
</style>
