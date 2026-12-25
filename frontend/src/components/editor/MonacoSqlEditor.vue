<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { initMonaco, type monaco as MonacoType } from './monacoSetup'
import { setCodeAssistantContext } from './codeAssistant'
import { formatOracleSql } from './sqlFormatter'
import { parseClipboardValues, formatValuesAsInSQL } from './sqlInHelper'
import { PLSQL_KEYWORDS } from './plsqlLanguage'
import { useConnectionStore } from '../../stores/connectionStore'
import { useToastStore } from '../../stores/toastStore'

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
  (e: 'ctrlClickIdentifier', target: { owner: string; name: string }): void
}>()

const KEYWORD_SET = new Set(PLSQL_KEYWORDS.map((k) => k.toUpperCase()))

const connStore = useConnectionStore()
const toast = useToastStore()
const hostRef = ref<HTMLElement | null>(null)
let monacoApi: typeof MonacoType | null = null
let editor: MonacoType.editor.IStandaloneCodeEditor | null = null
let syncingFromModel = false
let linkDecorations: string[] = []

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
  if (!editor) return
  syncAssistCtx()
  editor.focus()
  editor.trigger('azursql', 'hideSuggestWidget', {})
  requestAnimationFrame(() => {
    editor?.trigger('azursql', 'editor.action.triggerSuggest', {})
  })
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

async function pasteAsInList(quoteStrings = true) {
  if (!editor || !monacoApi || props.readOnly) return
  let raw = ''
  try {
    raw = await navigator.clipboard.readText()
  } catch (e) {
    toast.error('Cannot read clipboard: ' + (e instanceof Error ? e.message : String(e)))
    return
  }
  const { values, totalRaw } = parseClipboardValues(raw)
  if (values.length === 0) {
    toast.info('Clipboard does not contain any values to format as an IN list.')
    return
  }
  const model = editor.getModel()
  const sel = editor.getSelection()
  if (!model || !sel) return

  const fullText = model.getValue()
  const startOffset = model.getOffsetAt(sel.getStartPosition())
  const endOffset = model.getOffsetAt(sel.getEndPosition())
  const before = fullText.slice(Math.max(0, startOffset - 240), startOffset)
  const after = fullText.slice(endOffset, Math.min(fullText.length, endOffset + 32))
  const res = formatValuesAsInSQL(values, totalRaw, before, after, { quoteStrings })

  const fromPos = model.getPositionAt(Math.max(0, startOffset - res.replaceBackChars))
  const toPos = model.getPositionAt(Math.min(fullText.length, endOffset + res.replaceForwardChars))
  editor.executeEdits('azursql-paste-in', [
    {
      range: new monacoApi.Range(fromPos.lineNumber, fromPos.column, toPos.lineNumber, toPos.column),
      text: res.text,
      forceMoveMarkers: true
    }
  ])
  editor.focus()

  const dupCount = res.totalRaw - res.uniqueCount
  const dupNote = dupCount > 0 ? ` (${dupCount} duplicate${dupCount > 1 ? 's' : ''} removed)` : ''
  const chunkNote = res.chunkCount > 1 ? ` • split into ${res.chunkCount} chunks (<=1000)` : ''
  toast.success(`Pasted ${res.uniqueCount} value${res.uniqueCount > 1 ? 's' : ''} as IN list${dupNote}${chunkNote}`)
}

defineExpose({
  getSelectedText,
  getEditorSnapshot,
  insertAtCursor,
  revealLocation,
  triggerSuggest,
  formatSql,
  toggleLineComment,
  pasteAsInList,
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

let focusRafId: number | null = null
function scheduleFocusIfActive() {
  if (props.readOnly || !props.tabId) return
  if (connStore.activeTabId !== props.tabId) return
  if (focusRafId !== null) cancelAnimationFrame(focusRafId)
  void nextTick(() => {
    focusRafId = requestAnimationFrame(() => {
      focusRafId = null
      if (!editor || props.readOnly || connStore.activeTabId !== props.tabId) return
      if (document.querySelector('[role="dialog"]')) return
      editor.layout()
      editor.focus()
    })
  })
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
    fixedOverflowWidgets: true,
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    lineNumbersMinChars: 4,
    ...buildEditorOptions()
  })

  if (!props.readOnly) {
    editor.addAction({
      id: 'azursql.pasteAsInStrings',
      label: 'Paste as IN (...) List',
      contextMenuGroupId: '9_cutcopypaste',
      contextMenuOrder: 3.5,
      run: () => {
        void pasteAsInList(true)
      }
    })
    editor.addAction({
      id: 'azursql.pasteAsInNumbers',
      label: 'Paste as IN (...) Numbers',
      contextMenuGroupId: '9_cutcopypaste',
      contextMenuOrder: 3.6,
      run: () => {
        void pasteAsInList(false)
      }
    })
  }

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

  function extractObjectAt(pos: MonacoType.IPosition): {
    owner: string
    name: string
    startCol: number
    endCol: number
  } | null {
    const model = editor?.getModel()
    if (!model) return null
    const line = model.getLineContent(pos.lineNumber)
    const idx0 = pos.column - 1
    if (idx0 < 0 || idx0 > line.length) return null
    // Skip comments and single-quoted literals
    const before = line.slice(0, idx0)
    if (/--/.test(before) || (before.match(/'/g) || []).length % 2 === 1) return null

    const isIdentCh = (ch: string) => /[a-zA-Z0-9_$#."]/.test(ch)
    let start = idx0
    while (start > 0 && isIdentCh(line[start - 1])) start--
    let end = idx0
    while (end < line.length && isIdentCh(line[end])) end++
    const raw = line.slice(start, end).replace(/^\.+|\.+$/g, '')
    if (!raw) return null
    const parts = raw.split('.').filter(Boolean)
    if (parts.length === 0) return null
    const nm = parts[parts.length - 1].replace(/"/g, '')
    const own = parts.length >= 2 ? parts[parts.length - 2].replace(/"/g, '') : ''
    if (!nm || /^\d+$/.test(nm) || KEYWORD_SET.has(nm.toUpperCase())) return null
    return { owner: own, name: nm, startCol: start + 1, endCol: end + 1 }
  }

  function clearLinkDecoration() {
    if (editor && linkDecorations.length > 0) {
      linkDecorations = editor.deltaDecorations(linkDecorations, [])
    }
  }

  function updateLinkDecoration(ctrlHeld: boolean, pos: MonacoType.IPosition | null) {
    if (!editor || !monacoApi || !ctrlHeld || !pos) {
      clearLinkDecoration()
      return
    }
    const found = extractObjectAt(pos)
    if (!found) {
      clearLinkDecoration()
      return
    }
    linkDecorations = editor.deltaDecorations(linkDecorations, [
      {
        range: new monacoApi.Range(pos.lineNumber, found.startCol, pos.lineNumber, found.endCol),
        options: { inlineClassName: 'ctrl-link-token' }
      }
    ])
  }

  editor.onMouseMove((ev) => {
    updateLinkDecoration(ev.event.ctrlKey || ev.event.metaKey, ev.target.position)
  })

  editor.onMouseLeave(() => {
    clearLinkDecoration()
  })

  editor.onMouseDown((ev) => {
    if (!ev.event.leftButton || !(ev.event.ctrlKey || ev.event.metaKey)) return
    const pos = ev.target.position
    if (!pos) return
    const found = extractObjectAt(pos)
    if (!found) return
    ev.event.preventDefault()
    ev.event.stopPropagation()
    clearLinkDecoration()
    emit('ctrlClickIdentifier', { owner: found.owner, name: found.name })
  })

  editor.onKeyUp((ev) => {
    if (!monacoApi) return
    if (ev.keyCode === monacoApi.KeyCode.Ctrl || ev.keyCode === monacoApi.KeyCode.Meta) {
      clearLinkDecoration()
    }
  })

  editor.onDidBlurEditorWidget(() => {
    clearLinkDecoration()
  })

  applyMarkers()
  scheduleFocusIfActive()
})

watch(
  () => connStore.activeTabId,
  (activeId) => {
    if (activeId && activeId === props.tabId) {
      scheduleFocusIfActive()
    }
  }
)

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
  if (focusRafId !== null) {
    cancelAnimationFrame(focusRafId)
    focusRafId = null
  }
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
.monaco-host :deep(.ctrl-link-token) {
  color: var(--accent) !important;
  text-decoration: underline;
  cursor: pointer !important;
}
</style>
