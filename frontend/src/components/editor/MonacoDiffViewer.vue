<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { initMonaco, type monaco as MonacoType } from './monacoSetup'

const props = defineProps<{
  originalText: string
  modifiedText: string
  originalEditable?: boolean
  modifiedEditable?: boolean
  theme: 'classic' | 'night'
  ignoreWhitespace: boolean
  ignoreCase: boolean
  sideBySide: boolean
}>()

const emit = defineEmits<{
  (e: 'update:originalText', value: string): void
  (e: 'update:modifiedText', value: string): void
}>()

const hostRef = ref<HTMLElement | null>(null)
let monacoApi: typeof MonacoType | null = null
let diffEditor: MonacoType.editor.IStandaloneDiffEditor | null = null
let origModel: MonacoType.editor.ITextModel | null = null
let modModel: MonacoType.editor.ITextModel | null = null
let origChangeSub: MonacoType.IDisposable | null = null
let modChangeSub: MonacoType.IDisposable | null = null
let syncingFromProps = false
let diffIdx = -1

function effectiveText(raw: string): string {
  return props.ignoreCase ? raw.toUpperCase() : raw
}

function applyEditableOptions() {
  const canEditOrig = Boolean(props.originalEditable) && !props.ignoreCase
  const canEditMod = Boolean(props.modifiedEditable) && !props.ignoreCase
  diffEditor?.updateOptions({
    originalEditable: canEditOrig,
    readOnly: !canEditMod
  })
}

function updateModels() {
  if (!origModel || !modModel) return
  const o = effectiveText(props.originalText)
  const m = effectiveText(props.modifiedText)
  syncingFromProps = true
  try {
    if (origModel.getValue() !== o) origModel.setValue(o)
    if (modModel.getValue() !== m) modModel.setValue(m)
  } finally {
    syncingFromProps = false
  }
}

function stepDiff(dir: 1 | -1) {
  if (!diffEditor) return
  const changes = diffEditor.getLineChanges()
  if (!changes || changes.length === 0) return
  diffIdx = (diffIdx + dir + changes.length) % changes.length
  const ch = changes[diffIdx]
  const line = ch.modifiedStartLineNumber > 0 ? ch.modifiedStartLineNumber : Math.max(1, ch.originalStartLineNumber)
  diffEditor.getModifiedEditor().revealLineInCenter(line)
  diffEditor.getModifiedEditor().setPosition({ lineNumber: line, column: 1 })
}

defineExpose({ stepDiff })

onMounted(() => {
  monacoApi = initMonaco()
  if (!hostRef.value) return

  origModel = monacoApi.editor.createModel(effectiveText(props.originalText), 'plsql')
  modModel = monacoApi.editor.createModel(effectiveText(props.modifiedText), 'plsql')

  diffEditor = monacoApi.editor.createDiffEditor(hostRef.value, {
    theme: props.theme === 'night' ? 'azursql-night' : 'azursql-classic',
    automaticLayout: true,
    fixedOverflowWidgets: true,
    originalEditable: Boolean(props.originalEditable) && !props.ignoreCase,
    readOnly: !(Boolean(props.modifiedEditable) && !props.ignoreCase),
    renderSideBySide: props.sideBySide,
    ignoreTrimWhitespace: props.ignoreWhitespace,
    fontFamily: 'Consolas, "Cascadia Mono", "Courier New", monospace',
    fontSize: 12,
    lineHeight: 18,
    minimap: { enabled: false },
    scrollBeyondLastLine: false
  })
  diffEditor.setModel({ original: origModel, modified: modModel })

  origChangeSub = origModel.onDidChangeContent(() => {
    if (!syncingFromProps && !props.ignoreCase && origModel) {
      emit('update:originalText', origModel.getValue())
    }
  })
  modChangeSub = modModel.onDidChangeContent(() => {
    if (!syncingFromProps && !props.ignoreCase && modModel) {
      emit('update:modifiedText', modModel.getValue())
    }
  })
})

watch(
  () => [props.originalEditable, props.modifiedEditable, props.ignoreCase],
  () => {
    applyEditableOptions()
  }
)

watch(
  () => [props.originalText, props.modifiedText, props.ignoreCase],
  () => {
    diffIdx = -1
    updateModels()
  }
)

watch(
  () => [props.ignoreWhitespace, props.sideBySide],
  () => {
    diffEditor?.updateOptions({
      ignoreTrimWhitespace: props.ignoreWhitespace,
      renderSideBySide: props.sideBySide
    })
  }
)

watch(
  () => props.theme,
  (t) => {
    monacoApi?.editor.setTheme(t === 'night' ? 'azursql-night' : 'azursql-classic')
  }
)

onUnmounted(() => {
  origChangeSub?.dispose()
  modChangeSub?.dispose()
  origChangeSub = null
  modChangeSub = null
  diffEditor?.dispose()
  origModel?.dispose()
  modModel?.dispose()
  diffEditor = null
  origModel = null
  modModel = null
})
</script>

<template>
  <div ref="hostRef" class="diff-host"></div>
</template>

<style scoped>
.diff-host {
  width: 100%;
  height: 100%;
  min-height: 120px;
}
</style>
