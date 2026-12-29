<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { azurApi, isWailsRuntime } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useDialogStore } from '../../stores/dialogStore'
import { useToastStore } from '../../stores/toastStore'
import AppIcon from '../shell/AppIcon.vue'
import {
  DEFAULT_EXPORT_FILENAME_PATTERN,
  formatLocalDateParts,
  hasExportFilenameTokens,
  renderExportFilename,
  sanitizeFilenameSegment,
  type ExportFilenameContext
} from '../../utils/exportFilename'

type ExportFormat = 'xlsx' | 'csv' | 'sql'

const LAST_DIR_KEY = 'azursql:lastExportDir'
const OPEN_AFTER_KEY = 'azursql:exportOpenAfter'

const props = defineProps<{
  open: boolean
  initialFormat: ExportFormat
  defaultBaseName: string
  filenameContext?: ExportFilenameContext
  loadedRowCount: number
  hasMore: boolean
  exporting: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (
    e: 'confirm',
    payload: {
      filePath: string
      dir: string
      format: ExportFormat
      streamAll: boolean
      openAfter: boolean
    }
  ): void
}>()

const connStore = useConnectionStore()
const dialog = useDialogStore()
const toast = useToastStore()

const format = ref<ExportFormat>('xlsx')
const dir = ref('')
const fileName = ref('')
const streamAll = ref(false)
const openAfter = ref(false)
const busy = ref(false)
const openNow = ref<Date>(new Date())
const fileNameInputRef = ref<HTMLInputElement | null>(null)

const mergedCtx = computed<ExportFilenameContext>(() => ({
  table: props.filenameContext?.table || props.defaultBaseName || 'query_result',
  conn: props.filenameContext?.conn || '',
  env: props.filenameContext?.env || '',
  schema: props.filenameContext?.schema || '',
  user: props.filenameContext?.user || '',
  db: props.filenameContext?.db || '',
  tab: props.filenameContext?.tab || '',
  now: openNow.value
}))

const quickAttrChips = computed(() => {
  const parts = formatLocalDateParts(openNow.value)
  const ctx = mergedCtx.value
  const items: { label: string; value: string; title: string }[] = [
    { label: 'Timestamp', value: parts.timestamp, title: `Append _${parts.timestamp}` },
    { label: 'Date', value: parts.date, title: `Append _${parts.date}` }
  ]
  const extras: [string, string | undefined][] = [
    ['Conn', ctx.conn],
    ['Env', ctx.env],
    ['Schema', ctx.schema],
    ['DB', ctx.db]
  ]
  for (const [label, raw] of extras) {
    const seg = sanitizeFilenameSegment(raw || '')
    if (seg) {
      items.push({ label, value: seg, title: `Append _${seg}` })
    }
  }
  return items
})

function resolvedFileName(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ''
  return hasExportFilenameTokens(trimmed)
    ? renderExportFilename(trimmed, mergedCtx.value, format.value)
    : trimmed
}

function appendAttrValue(val: string) {
  const cur = fileName.value.trim()
  const extMatch = cur.match(/\.(xlsx|csv|sql)$/i)
  const ext = extMatch ? extMatch[0] : `.${format.value}`
  const base = extMatch ? cur.slice(0, -ext.length) : cur
  const nextBase = base ? `${base.replace(/[_.\-\s]+$/, '')}_${val}` : val
  fileName.value = `${nextBase}${ext}`
}

function resetFileNameFromPattern() {
  fileName.value = renderExportFilename(
    connStore.settings.exportFilenamePattern || DEFAULT_EXPORT_FILENAME_PATTERN,
    mergedCtx.value,
    format.value
  )
}

const previewPath = computed(() => {
  const d = dir.value.trim()
  const f = resolvedFileName(fileName.value)
  if (!d) return f
  if (!f) return d
  const sep = d.includes('\\') ? '\\' : '/'
  const trimmedDir = d.replace(/[\\/]+$/, '')
  return `${trimmedDir}${sep}${f}`
})

watch(
  () => props.open,
  async (isOpen) => {
    if (!isOpen) return
    openNow.value = new Date()
    format.value = props.initialFormat
    streamAll.value = false
    openAfter.value = localStorage.getItem(OPEN_AFTER_KEY) === '1'
    fileName.value = renderExportFilename(
      connStore.settings.exportFilenamePattern || DEFAULT_EXPORT_FILENAME_PATTERN,
      mergedCtx.value,
      props.initialFormat
    )

    let savedDir = (localStorage.getItem(LAST_DIR_KEY) || '').trim()
    if (!savedDir) {
      savedDir = (connStore.settings.defaultExportDir || '').trim()
    }
    if (!savedDir && isWailsRuntime()) {
      try {
        savedDir = await azurApi.getDefaultExportDir()
      } catch {
        savedDir = ''
      }
    }
    dir.value = savedDir

    await nextTick()
    const inp = fileNameInputRef.value
    if (inp) {
      inp.focus()
      const dot = inp.value.lastIndexOf('.')
      inp.setSelectionRange(0, dot > 0 ? dot : inp.value.length)
    }
  }
)

watch(format, (nextExt) => {
  if (!props.open) return
  const cur = fileName.value.trim()
  if (!cur) {
    fileName.value = `${props.defaultBaseName || 'query_result'}.${nextExt}`
    return
  }
  if (/\.(xlsx|csv|sql)$/i.test(cur)) {
    fileName.value = cur.replace(/\.(xlsx|csv|sql)$/i, `.${nextExt}`)
  } else {
    fileName.value = `${cur}.${nextExt}`
  }
})

async function browseFolder() {
  if (!isWailsRuntime()) return
  try {
    const chosen = await azurApi.chooseDirectory('Select Export Folder')
    if (chosen) {
      dir.value = chosen
    }
  } catch (e) {
    toast.error('Folder selection failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function submit() {
  if (busy.value || props.exporting) return
  const trimmedDir = dir.value.trim()
  const trimmedName = fileName.value.trim()
  if (!trimmedDir) {
    toast.warn('Please enter an export folder.')
    return
  }
  if (!trimmedName) {
    toast.warn('Please enter a file name.')
    return
  }
  busy.value = true
  try {
    const finalName = resolvedFileName(trimmedName)
    const target = await azurApi.resolveExportTarget(trimmedDir, finalName, format.value)
    if (target.exists) {
      const ok = await dialog.confirm({
        title: 'Overwrite Existing File',
        message: `File already exists:\n${target.fullPath}\n\nOverwrite it?`,
        confirmLabel: 'Overwrite',
        cancelLabel: 'Cancel',
        tone: 'warn'
      })
      if (!ok) return
    }
    localStorage.setItem(LAST_DIR_KEY, target.dir)
    localStorage.setItem(OPEN_AFTER_KEY, openAfter.value ? '1' : '0')
    emit('confirm', {
      filePath: target.fullPath,
      dir: target.dir,
      format: format.value,
      streamAll: props.hasMore && streamAll.value,
      openAfter: openAfter.value
    })
  } catch (e) {
    toast.error('Invalid export path: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    busy.value = false
  }
}

function onKeyDown(e: KeyboardEvent) {
  if (!props.open || dialog.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown, true))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown, true))
</script>

<template>
  <div v-if="open" class="exp-backdrop" @mousedown.self="emit('close')" @keydown.stop>
    <div
      v-draggable-modal
      class="exp-modal"
      role="dialog"
      aria-modal="true"
      aria-label="Export Query Results"
    >
      <div class="exp-hdr">
        <span class="exp-title">Export Query Results</span>
        <button type="button" class="exp-close" title="Close (Esc)" @click="emit('close')">×</button>
      </div>

      <div class="exp-body">
        <div class="exp-field">
          <label class="exp-lbl">Format</label>
          <div class="exp-radios">
            <label class="exp-radio">
              <input v-model="format" type="radio" value="xlsx" />
              <span>Excel (.xlsx)</span>
            </label>
            <label class="exp-radio">
              <input v-model="format" type="radio" value="csv" />
              <span>CSV (.csv)</span>
            </label>
            <label class="exp-radio">
              <input v-model="format" type="radio" value="sql" />
              <span>SQL INSERT (.sql)</span>
            </label>
          </div>
        </div>

        <div class="exp-field">
          <label class="exp-lbl">Folder</label>
          <div class="exp-dir-row">
            <input
              v-model="dir"
              type="text"
              class="exp-input mono"
              placeholder="e.g. D:\Work\Backup"
              @keydown.enter.prevent="submit"
            />
            <button type="button" class="exp-browse-btn" title="Choose folder" @click="browseFolder">
              <AppIcon name="folder-open" :size="13" />
              <span>Browse...</span>
            </button>
          </div>
          <span class="exp-hint">Non-existent folders are created automatically.</span>
        </div>

        <div class="exp-field">
          <label class="exp-lbl">File Name</label>
          <input
            ref="fileNameInputRef"
            v-model="fileName"
            type="text"
            class="exp-input mono"
            placeholder="query_result_20261229_105340.xlsx"
            @keydown.enter.prevent="submit"
          />
          <div class="exp-chips">
            <button
              v-for="ch in quickAttrChips"
              :key="ch.label"
              type="button"
              class="exp-chip"
              :title="ch.title"
              @click="appendAttrValue(ch.value)"
            >
              +{{ ch.label }}
            </button>
            <button
              type="button"
              class="exp-chip exp-chip-reset"
              title="Regenerate file name from Settings pattern"
              @click="resetFileNameFromPattern"
            >
              Reset
            </button>
          </div>
        </div>

        <div class="exp-field">
          <label class="exp-lbl">Rows</label>
          <div v-if="hasMore" class="exp-radios">
            <label class="exp-radio">
              <input v-model="streamAll" type="radio" :value="false" />
              <span>Loaded only ({{ loadedRowCount }})</span>
            </label>
            <label class="exp-radio">
              <input v-model="streamAll" type="radio" :value="true" />
              <span>All rows from cursor</span>
            </label>
          </div>
          <span v-else class="exp-stat mono">Exporting {{ loadedRowCount }} loaded row(s)</span>
        </div>

        <label class="exp-check">
          <input v-model="openAfter" type="checkbox" />
          <span>Open file after export</span>
        </label>

        <div class="exp-preview mono" :title="previewPath">
          {{ previewPath }}
        </div>
      </div>

      <div class="exp-ftr">
        <button type="button" class="exp-btn" @click="emit('close')">Cancel</button>
        <button
          type="button"
          class="exp-btn primary"
          :disabled="busy || exporting"
          @click="submit"
        >
          {{ busy || exporting ? 'Exporting...' : 'Export' }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.exp-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: rgba(0, 0, 0, 0.38);
  display: flex;
  align-items: center;
  justify-content: center;
}
.exp-modal {
  width: 470px;
  max-width: calc(100vw - 24px);
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.34);
  display: flex;
  flex-direction: column;
  color: var(--text-primary);
  font-size: 12px;
}
.exp-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 7px 12px;
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  border-bottom: 1px solid var(--sb-border);
  border-radius: 5px 5px 0 0;
  font-weight: 600;
  font-size: 12px;
}
.exp-close {
  width: 22px;
  height: 22px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--sb-muted);
  font-size: 16px;
  line-height: 1;
  border-radius: 3px;
  cursor: pointer;
}
.exp-close:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.exp-body {
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.exp-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.exp-lbl {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
}
.exp-radios {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}
.exp-radio,
.exp-check {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  cursor: pointer;
  user-select: none;
}
.exp-dir-row {
  display: flex;
  gap: 6px;
  align-items: center;
}
.exp-input {
  flex: 1;
  width: 100%;
  height: 26px;
  padding: 0 7px;
  font-size: 11.5px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-surface);
  color: var(--text-primary);
  box-sizing: border-box;
}
.exp-input:focus {
  outline: none;
  border-color: var(--accent);
}
.exp-browse-btn {
  height: 26px;
  padding: 0 9px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  white-space: nowrap;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-chrome);
  color: var(--text-primary);
  cursor: pointer;
}
.exp-browse-btn:hover {
  background: var(--bg-subtle);
}
.exp-hint {
  font-size: 10.5px;
  color: var(--text-muted);
}
.exp-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin-top: 2px;
}
.exp-chip {
  height: 20px;
  padding: 0 6px;
  font-size: 10px;
  border-radius: 3px;
  border: 1px solid var(--border-color);
  background: var(--bg-chrome);
  color: var(--text-primary);
  cursor: pointer;
}
.exp-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
}
.exp-chip-reset {
  margin-left: auto;
  color: var(--text-muted);
}
.exp-stat {
  font-size: 11px;
  color: var(--text-primary);
}
.exp-preview {
  padding: 5px 8px;
  font-size: 10.5px;
  color: var(--text-muted);
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  border-radius: 4px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.exp-ftr {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  padding: 8px 12px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  border-radius: 0 0 5px 5px;
}
.exp-btn {
  height: 26px;
  padding: 0 12px;
  font-size: 11.5px;
  border-radius: 3px;
  border: 1px solid var(--border-color);
  background: var(--bg-surface);
  color: var(--text-primary);
  cursor: pointer;
}
.exp-btn:hover:not(:disabled) {
  background: var(--bg-subtle);
}
.exp-btn.primary {
  background: var(--accent-btn);
  border-color: var(--accent-btn);
  color: var(--accent-text);
  font-weight: 600;
}
.exp-btn.primary:hover:not(:disabled) {
  background: var(--accent-btn-hover);
  border-color: var(--accent-btn-hover);
  opacity: 1;
}
.exp-btn:disabled {
  opacity: 0.55;
  cursor: default;
}
</style>
