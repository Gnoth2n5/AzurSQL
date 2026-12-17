<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import * as monaco from 'monaco-editor/editor/editor.api.js'
import editorWorker from 'monaco-editor/editor/editor.worker.js?worker'
import { ensurePlsqlLanguageAndThemes } from './plsqlLanguage'

const w = window as unknown as { MonacoEnvironment?: { getWorker: () => Worker } }
if (!w.MonacoEnvironment) {
  w.MonacoEnvironment = {
    getWorker: () => new editorWorker()
  }
}

const props = defineProps<{
  modelValue: string
  theme: 'classic' | 'night'
  readOnly?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'cursorChange', pos: { line: number; col: number }): void
  (e: 'execute'): void
  (e: 'break'): void
}>()

const hostRef = ref<HTMLElement | null>(null)
let editor: monaco.editor.IStandaloneCodeEditor | null = null
let syncingFromModel = false

function getSelectedText(): string {
  if (!editor) return ''
  const sel = editor.getSelection()
  if (!sel || sel.isEmpty()) return ''
  return editor.getModel()?.getValueInRange(sel) ?? ''
}

function insertAtCursor(text: string) {
  if (!editor) return
  const sel = editor.getSelection()
  if (!sel) return
  editor.executeEdits('azursql-drop', [{ range: sel, text, forceMoveMarkers: true }])
  editor.focus()
}

defineExpose({ getSelectedText, insertAtCursor, focus: () => editor?.focus() })

onMounted(() => {
  ensurePlsqlLanguageAndThemes()
  if (!hostRef.value) return

  editor = monaco.editor.create(hostRef.value, {
    value: props.modelValue,
    language: 'plsql',
    theme: props.theme === 'night' ? 'azursql-night' : 'azursql-classic',
    readOnly: Boolean(props.readOnly),
    automaticLayout: true,
    fontFamily: 'Consolas, "Cascadia Mono", "Courier New", monospace',
    fontSize: 12,
    lineHeight: 18,
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    renderLineHighlight: 'line',
    tabSize: 2,
    insertSpaces: true,
    wordWrap: 'off',
    lineNumbersMinChars: 4,
    folding: true
  })

  editor.onDidChangeModelContent(() => {
    if (syncingFromModel || !editor) return
    emit('update:modelValue', editor.getValue())
  })

  editor.onDidChangeCursorPosition((ev) => {
    emit('cursorChange', { line: ev.position.lineNumber, col: ev.position.column })
  })

  editor.addCommand(monaco.KeyCode.F8, () => {
    emit('execute')
  })
  editor.addCommand(monaco.KeyMod.Shift | monaco.KeyCode.Escape, () => {
    emit('break')
  })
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
    monaco.editor.setTheme(t === 'night' ? 'azursql-night' : 'azursql-classic')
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
