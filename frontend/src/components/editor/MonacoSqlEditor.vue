<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { initMonaco, type monaco as MonacoType } from './monacoSetup'
import { setCodeAssistantContext } from './codeAssistant'
import { formatOracleSql } from './sqlFormatter'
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

function formatSql() {
  if (!editor || props.readOnly) return
  const model = editor.getModel()
  if (!model) return
  const sel = editor.getSelection()
  const opts = {
    keywordCase: connStore.settings.sqlFormatKeywordCase || 'upper',
    tabSize: connStore.settings.editorTabSize || 2,
    insertSpaces: connStore.settings.editorInsertSpaces ?? true
  }
  if (sel && !sel.isEmpty()) {
    const formatted = formatOracleSql(model.getValueInRange(sel), opts)
    editor.executeEdits('azursql-format', [{ range: sel, text: formatted, forceMoveMarkers: true }])
  } else {
    const fullRange = model.getFullModelRange()
    const formatted = formatOracleSql(model.getValue(), opts)
    editor.executeEdits('azursql-format', [{ range: fullRange, text: formatted, forceMoveMarkers: true }])
  }
  editor.focus()
}

function toggleLineComment() {
  if (!editor || props.readOnly) return
  editor.trigger('azursql', 'editor.action.commentLine', {})
  editor.focus()
}

defineExpose({
  getSelectedText,
  getEditorSnapshot,
  insertAtCursor,
  revealLocation,
  triggerSuggest,
  formatSql,
  toggleLineComment,
  focus: () => editor?.focus()
})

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

  function buildEditorOptions() {
    const s = connStore.settings
    const fs = s.editorFontSize || 12
    return {
      fontFamily: s.editorFontFamily || 'Consolas, "Cascadia Mono", "Courier New", monospace',
      fontSize: fs,
      lineHeight: Math.max(16, fs + 6),
      tabSize: s.editorTabSize || 2,
      insertSpaces: s.editorInsertSpaces ?? true,
      wordWrap: (s.editorWordWrap ? 'on' : 'off') as 'on' | 'off',
      renderLineHighlight: (s.editorHighlightActiveLine ? 'line' : 'none') as 'line' | 'none',
      renderWhitespace: (s.editorShowWhitespace ? 'all' : 'none') as 'all' | 'none',
      folding: s.editorFolding ?? true,
      quickSuggestions: s.codeAssistAutoPopup
        ? { other: true, comments: false, strings: false }
        : false,
      suggestOnTriggerCharacters: s.codeAssistAutoPopup ?? true,
      quickSuggestionsDelay: s.codeAssistDelayMs ?? 150
    }
  }

  editor = monacoApi.editor.create(hostRef.value, {
    value: props.modelValue,
    language: 'plsql',
    theme: props.theme === 'night' ? 'azursql-night' : 'azursql-classic',
    readOnly: Boolean(props.readOnly),
    automaticLayout: true,
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    lineNumbersMinChars: 4,
    ...buildEditorOptions()
  })

  // AutoReplace shorthand expansion on Space key
  editor.onKeyDown((ev) => {
    if (!editor || !monacoApi || props.readOnly) return
    if (!connStore.settings.autoReplaceEnabled) return
    if (ev.keyCode !== monacoApi.KeyCode.Space || ev.ctrlKey || ev.altKey || ev.metaKey || ev.shiftKey) return
    const sel = editor.getSelection()
    const model = editor.getModel()
    if (!sel || !sel.isEmpty() || !model) return
    const pos = sel.getPosition()
    const linePrefix = model.getLineContent(pos.lineNumber).slice(0, pos.column - 1)
    // Skip inside single-quoted string or line comment
    if (/--/.test(linePrefix)) return
    const quoteCount = (linePrefix.match(/'/g) || []).length
    if (quoteCount % 2 === 1) return

    const m = /([a-zA-Z0-9_$#]+)$/.exec(linePrefix)
    if (!m) return
    const typed = m[1]
    const rules = connStore.settings.autoReplaceRules || {}
    const exactOrLower = rules[typed] ?? rules[typed.toLowerCase()] ?? rules[typed.toUpperCase()]
    if (!exactOrLower) return

    ev.preventDefault()
    ev.stopPropagation()
    const startCol = pos.column - typed.length
    const replacement = /[\s.(]$/.test(exactOrLower) ? exactOrLower : exactOrLower + ' '
    editor.executeEdits('azursql-autoreplace', [
      {
        range: new monacoApi.Range(pos.lineNumber, startCol, pos.lineNumber, pos.column),
        text: replacement,
        forceMoveMarkers: true
      }
    ])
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
  () => [
    connStore.settings.editorFontFamily,
    connStore.settings.editorFontSize,
    connStore.settings.editorTabSize,
    connStore.settings.editorInsertSpaces,
    connStore.settings.editorWordWrap,
    connStore.settings.editorHighlightActiveLine,
    connStore.settings.editorShowWhitespace,
    connStore.settings.editorFolding,
    connStore.settings.codeAssistAutoPopup,
    connStore.settings.codeAssistDelayMs
  ] as const,
  ([fontFamily, fontSize, tabSize, insertSpaces, wordWrap, highlightLine, showWs, folding, autoPopup, delayMs]) => {
    const fs = fontSize || 12
    editor?.updateOptions({
      fontFamily: fontFamily || 'Consolas, "Cascadia Mono", "Courier New", monospace',
      fontSize: fs,
      lineHeight: Math.max(16, fs + 6),
      tabSize: tabSize || 2,
      insertSpaces: insertSpaces ?? true,
      wordWrap: wordWrap ? 'on' : 'off',
      renderLineHighlight: highlightLine ? 'line' : 'none',
      renderWhitespace: showWs ? 'all' : 'none',
      folding: folding ?? true,
      quickSuggestions: autoPopup ? { other: true, comments: false, strings: false } : false,
      suggestOnTriggerCharacters: autoPopup ?? true,
      quickSuggestionsDelay: delayMs ?? 150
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
