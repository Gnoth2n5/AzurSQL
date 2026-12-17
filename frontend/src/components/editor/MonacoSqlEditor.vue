<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { initMonaco, type monaco as MonacoType } from './monacoSetup'
import { setCodeAssistantContext } from './codeAssistant'
import { useConnectionStore } from '../../stores/connectionStore'

export interface EditorMarker {
  line: number
  col: number
  endCol?: number
  message: string
  severity: 'error' | 'warning'
}

const props = defineProps<{
  modelValue: string
  theme: 'classic' | 'night'
  readOnly?: boolean
  markers?: EditorMarker[]
  tabId?: string
  profileKey?: string
  connected?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'cursorChange', pos: { line: number; col: number }): void
  (e: 'execute'): void
  (e: 'break'): void
  (e: 'save'): void
  (e: 'explain'): void
}>()

const connStore = useConnectionStore()
const hostRef = ref<HTMLElement | null>(null)
let monacoApi: typeof MonacoType | null = null
let editor: MonacoType.editor.IStandaloneCodeEditor | null = null
let syncingFromModel = false

function syncAssistCtx() {
  if (props.tabId) {
    setCodeAssistantContext(props.tabId, props.profileKey ?? '', Boolean(props.connected))
  }
}

function getSelectedText(): string {
  if (!editor) return ''
  const sel = editor.getSelection()
  if (!sel || sel.isEmpty()) return ''
  return editor.getModel()?.getValueInRange(sel) ?? ''
}

function getEditorSnapshot(): { text: string; selectedText: string; cursorLine: number; cursorCol: number } {
  if (!editor) {
    return { text: props.modelValue, selectedText: '', cursorLine: 1, cursorCol: 1 }
  }
  const pos = editor.getPosition()
  return {
    text: editor.getValue(),
    selectedText: getSelectedText(),
    cursorLine: pos?.lineNumber ?? 1,
    cursorCol: pos?.column ?? 1
  }
}

function insertAtCursor(text: string) {
  if (!editor) return
  const sel = editor.getSelection()
  if (!sel) return
  editor.executeEdits('azursql-drop', [{ range: sel, text, forceMoveMarkers: true }])
  editor.focus()
}

function revealLocation(line: number, col = 1) {
  if (!editor) return
  const safeLine = Math.max(1, line)
  const safeCol = Math.max(1, col)
  editor.revealLineInCenter(safeLine)
  editor.setPosition({ lineNumber: safeLine, column: safeCol })
  editor.focus()
}

function triggerSuggest() {
  editor?.trigger('azursql', 'editor.action.triggerSuggest', {})
}

defineExpose({ getSelectedText, getEditorSnapshot, insertAtCursor, revealLocation, triggerSuggest, focus: () => editor?.focus() })

function applyMarkers() {
  if (!editor || !monacoApi) return
  const model = editor.getModel()
  if (!model) return
  const list = props.markers ?? []
  const mapped: MonacoType.editor.IMarkerData[] = list.map((m) => ({
    startLineNumber: Math.max(1, m.line),
    startColumn: Math.max(1, m.col),
    endLineNumber: Math.max(1, m.line),
    endColumn: Math.max(Math.max(1, m.col) + 1, m.endCol ?? m.col + 8),
    message: m.message,
    severity:
      m.severity === 'warning'
        ? monacoApi!.MarkerSeverity.Warning
        : monacoApi!.MarkerSeverity.Error
  }))
  monacoApi.editor.setModelMarkers(model, 'oracle-compiler', mapped)
}

onMounted(() => {
  monacoApi = initMonaco()
  if (!hostRef.value) return

  editor = monacoApi.editor.create(hostRef.value, {
    value: props.modelValue,
    language: 'plsql',
    theme: props.theme === 'night' ? 'azursql-night' : 'azursql-classic',
    readOnly: Boolean(props.readOnly),
    automaticLayout: true,
    fontFamily: connStore.settings.editorFontFamily || 'Consolas, "Cascadia Mono", "Courier New", monospace',
    fontSize: connStore.settings.editorFontSize || 12,
    lineHeight: Math.max(16, (connStore.settings.editorFontSize || 12) + 6),
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    renderLineHighlight: 'line',
    tabSize: 2,
    insertSpaces: true,
    wordWrap: 'off',
    lineNumbersMinChars: 4,
    folding: true,
    quickSuggestions: { other: true, comments: false, strings: false },
    suggestOnTriggerCharacters: true
  })

  editor.onDidFocusEditorWidget(() => {
    syncAssistCtx()
  })

  editor.onDidChangeModelContent(() => {
    if (syncingFromModel || !editor) return
    emit('update:modelValue', editor.getValue())
  })

  editor.onDidChangeCursorPosition((ev) => {
    syncAssistCtx()
    emit('cursorChange', { line: ev.position.lineNumber, col: ev.position.column })
  })

  applyMarkers()
})

watch(
  () => props.modelValue,
  (val) => {
    if (!editor) return
    if (editor.getValue() !== val) {
      syncingFromModel = true
      editor.setValue(val)
      syncingFromModel = false
    }
  }
)

watch(
  () => props.theme,
  (t) => {
    monacoApi?.editor.setTheme(t === 'night' ? 'azursql-night' : 'azursql-classic')
  }
)

watch(
  () => [connStore.settings.editorFontFamily, connStore.settings.editorFontSize] as const,
  ([fontFamily, fontSize]) => {
    const fs = fontSize || 12
    editor?.updateOptions({
      fontFamily: fontFamily || 'Consolas, "Cascadia Mono", "Courier New", monospace',
      fontSize: fs,
      lineHeight: Math.max(16, fs + 6)
    })
  }
)

watch(
  () => props.markers,
  () => {
    applyMarkers()
  },
  { deep: true }
)

watch(
  () => [props.tabId, props.profileKey, props.connected],
  () => {
    if (editor?.hasWidgetFocus()) {
      syncAssistCtx()
    }
  }
)

function onDrop(e: DragEvent) {
  const txt = e.dataTransfer?.getData('text/plain')
  if (!txt || !editor) return
  e.preventDefault()
  const target = editor.getTargetAtClientPoint(e.clientX, e.clientY)
  if (target?.position) {
    editor.setPosition(target.position)
  }
  insertAtCursor(txt)
}

onUnmounted(() => {
  const model = editor?.getModel()
  if (model && monacoApi) {
    monacoApi.editor.setModelMarkers(model, 'oracle-compiler', [])
  }
  editor?.dispose()
  editor = null
})
</script>

<template>
  <div ref="hostRef" class="monaco-host" @dragover.prevent @drop="onDrop"></div>
</template>

<style scoped>
.monaco-host {
  width: 100%;
  height: 100%;
  min-height: 80px;
}
</style>
