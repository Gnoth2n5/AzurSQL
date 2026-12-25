<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import type { CellValue } from '../../api/azursql'

const props = defineProps<{
  open: boolean
  columnName: string
  cell: CellValue | null
  editable: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', newText: string, isNull: boolean): void
}>()

const textVal = ref('')
const setNull = ref(false)
const formatErr = ref('')

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen || !props.cell) return
    formatErr.value = ''
    setNull.value = props.cell.isNull
    textVal.value = props.cell.text ?? ''
  }
)

function formatJson() {
  formatErr.value = ''
  try {
    textVal.value = JSON.stringify(JSON.parse(textVal.value), null, 2)
  } catch (e) {
    formatErr.value = 'Invalid JSON: ' + (e instanceof Error ? e.message : String(e))
  }
}

function formatXml() {
  formatErr.value = ''
  try {
    const raw = textVal.value.replace(/>\s*</g, '><').trim()
    let pad = 0
    const lines = raw.replace(/(>)(<)(\/*)/g, '$1\n$2$3').split('\n')
    const out: string[] = []
    for (const ln of lines) {
      if (ln.match(/^<\//)) pad = Math.max(0, pad - 1)
      out.push('  '.repeat(pad) + ln)
      if (ln.match(/^<[^!?/][^>]*[^/]>/) && !ln.includes('</')) pad++
    }
    textVal.value = out.join('\n')
  } catch (e) {
    formatErr.value = e instanceof Error ? e.message : String(e)
  }
}

function copyText() {
  navigator.clipboard?.writeText(textVal.value)
}

function onLobKeyDown(e: KeyboardEvent) {
  if (props.open && e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onLobKeyDown, true))
onUnmounted(() => window.removeEventListener('keydown', onLobKeyDown, true))

function downloadBlob() {
  if (!props.cell?.rawBase64) return
  const bin = atob(props.cell.rawBase64)
  const arr = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i)
  const blob = new Blob([arr], { type: 'application/octet-stream' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${props.columnName || 'blob'}.bin`
  a.click()
  URL.revokeObjectURL(url)
}
</script>

<template>
  <div v-if="open" class="lob-backdrop" @mousedown.self="emit('close')">
    <div v-draggable-modal.resizable class="lob-box" role="dialog" aria-modal="true" aria-label="LOB Viewer">
      <div class="lob-hdr">
        <span>LOB Viewer — {{ columnName }} <span v-if="cell?.byteLen">({{ cell.byteLen }} bytes)</span></span>
        <button @click="emit('close')">×</button>
      </div>

      <div class="lob-tools">
        <button v-if="!cell?.isBinary" @click="formatJson">Format JSON</button>
        <button v-if="!cell?.isBinary" @click="formatXml">Format XML</button>
        <button v-if="!cell?.isBinary" @click="copyText">Copy</button>
        <button v-if="cell?.isBinary && cell?.rawBase64" @click="downloadBlob">Download Binary</button>
        <label v-if="editable && !cell?.isBinary" class="null-chk">
          <input v-model="setNull" type="checkbox" /> Set NULL
        </label>
        <span v-if="formatErr" class="err-txt">{{ formatErr }}</span>
      </div>

      <textarea
        v-model="textVal"
        class="lob-text mono"
        :readonly="!editable || Boolean(cell?.isBinary) || setNull"
      ></textarea>

      <div class="lob-ftr">
        <div class="spacer"></div>
        <button
          v-if="editable && !cell?.isBinary"
          class="primary"
          @click="emit('save', textVal, setNull)"
        >
          Apply to Cell
        </button>
        <button @click="emit('close')">Close</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lob-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.35);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: var(--z-modal);
}
.lob-box {
  width: 620px;
  height: 440px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
}
.lob-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-weight: 600;
}
.lob-tools {
  padding: 4px 8px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 6px;
}
.null-chk {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 8px;
}
.err-txt {
  color: var(--danger);
  font-size: 11px;
}
.lob-text {
  flex: 1;
  width: 100%;
  border: none;
  padding: 8px;
  resize: none;
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 12px;
}
.lob-text:focus {
  outline: none;
}
.lob-ftr {
  display: flex;
  gap: 6px;
  padding: 6px 8px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
.spacer {
  flex: 1;
}
</style>
