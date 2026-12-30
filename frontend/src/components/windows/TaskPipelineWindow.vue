<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type CellValue,
  type ColumnMeta,
  type PipelineParamKind,
  type PipelineStep,
  type PipelineStepType
} from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { usePipelineStore, type StepRuntimeState } from '../../stores/pipelineStore'
import { useImportStore } from '../../stores/importStore'
import { useToastStore } from '../../stores/toastStore'
import AppIcon from '../shell/AppIcon.vue'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const store = usePipelineStore()
const importStore = useImportStore()
const toast = useToastStore()

const st = computed(() => store.ensureTabState(props.tabId))
const tab = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)
const envTag = computed(() => (tab.value?.session?.envTag || '').trim().toUpperCase())
const isConnected = computed(() => tab.value?.session?.status === 'connected')
const isDirtyTx = computed(() => Boolean(tab.value?.session?.dirtyTx))

const addMenuOpen = ref(false)
const moreMenuOpen = ref(false)
const toolbarRef = ref<HTMLElement | null>(null)
const defaultExportDir = ref('')

// Drag-and-drop step reorder state
const dragIdx = ref<number | null>(null)
const dropTargetIdx = ref<number | null>(null)
const dropAfter = ref(false)

const STEP_CATALOG: Array<{ type: PipelineStepType; badge: string; label: string; desc: string }> = [
  { type: 'select', badge: 'SELECT', label: 'Query (SELECT)', desc: 'Fetch rows and optionally stop if 0 rows' },
  { type: 'import_file', badge: 'IMPORT', label: 'Import Excel / CSV', desc: 'Preview 10 rows, pick columns, insert or extract param' },
  { type: 'export', badge: 'EXPORT', label: 'Export File', desc: 'Save query results to .xlsx, .csv, or .sql' },
  { type: 'batch_export', badge: 'BATCH', label: 'Batch Export (Multi-Query)', desc: 'Run multiple SELECTs to multi-sheet .xlsx, .sql, or per-query files' },
  { type: 'dml', badge: 'DML', label: 'Execute DML', desc: 'Run UPDATE / DELETE / INSERT (uncommitted)' },
  { type: 'plsql', badge: 'PL/SQL', label: 'PL/SQL Block', desc: 'Execute BEGIN...END with DBMS_OUTPUT' },
  { type: 'condition', badge: 'IF', label: 'Condition Gate', desc: 'Check rowCount/value and stop if false' },
  { type: 'manual_commit', badge: 'MANUAL', label: 'Manual Review & Commit', desc: 'Pause for user inspection before Commit/Rollback' }
]

const sqlSteps = computed(() =>
  st.value.draft.steps
    .map((step, idx) => ({ step, idx }))
    .filter((e) => e.step.type === 'select' || e.step.type === 'batch_export' || e.step.type === 'dml' || e.step.type === 'plsql')
)

const activeConfigStepIndex = computed(() => {
  if (!st.value.configStepId) return -1
  return st.value.draft.steps.findIndex((s) => s.id === st.value.configStepId)
})

const activeConfigStep = computed(() =>
  activeConfigStepIndex.value >= 0 ? st.value.draft.steps[activeConfigStepIndex.value] : null
)

watch(
  () => tab.value?.session?.dirtyTx,
  (dirty, prevDirty) => {
    if (prevDirty && !dirty) {
      store.syncExternalTxChange(props.tabId, false)
    }
  }
)

function closePopovers(e?: MouseEvent) {
  if (!e) {
    addMenuOpen.value = false
    moreMenuOpen.value = false
    return
  }
  if (toolbarRef.value && !toolbarRef.value.contains(e.target as Node)) {
    addMenuOpen.value = false
    moreMenuOpen.value = false
  }
}

function onEscKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && connStore.activeTabId === props.tabId) {
    if (addMenuOpen.value || moreMenuOpen.value) {
      closePopovers()
      e.stopPropagation()
      return
    }
    if (st.value.drawerOpen) {
      st.value.drawerOpen = false
      e.stopPropagation()
    }
  }
}

onMounted(() => {
  window.addEventListener('keydown', onEscKey)
  window.addEventListener('mousedown', closePopovers)
  if (isWailsRuntime()) {
    azurApi.getDefaultExportDir().then((d) => { defaultExportDir.value = d }).catch(() => {})
  }
})

onUnmounted(() => {
  window.removeEventListener('keydown', onEscKey)
  window.removeEventListener('mousedown', closePopovers)
})

function rtOf(stepId: string): StepRuntimeState | null {
  return st.value.stepRuntime[stepId] || null
}

function stepBadgeLabel(step: PipelineStep): string {
  const rt = rtOf(step.id)
  if (!rt || rt.status === 'idle') return 'Pending'
  if (rt.status === 'running') return 'Running...'
  return rt.metric || rt.status
}

function stepTypeLabel(t: PipelineStepType): string {
  if (t === 'select') return 'SELECT'
  if (t === 'import_file') return 'IMPORT'
  if (t === 'export') return 'EXPORT'
  if (t === 'batch_export') return 'BATCH'
  if (t === 'dml') return 'DML'
  if (t === 'plsql') return 'PL/SQL'
  if (t === 'condition') return 'IF'
  return 'MANUAL'
}

function baseFileName(p?: string): string {
  if (!p) return 'No file selected'
  const parts = p.split(/[\\/]/)
  return parts[parts.length - 1] || p
}

function stepSubtitle(step: PipelineStep): string {
  if (step.type === 'select') {
    return step.stopIfEmpty ? 'Query rows · stop safely if 0 rows' : 'Query rows on current session'
  }
  if (step.type === 'import_file') {
    const mode = step.importTargetMode === 'param' ? `→ :${step.importTargetParam || 'IMPORT_KEYS'}` : `→ ${step.importTargetTable || 'target table'}`
    const colCount = (step.importColumns || []).filter((c) => c.include).length
    return `${baseFileName(step.importFilePath)}${colCount ? ` · ${colCount} col(s)` : ''} ${mode}`
  }
  if (step.type === 'export') {
    const dirLabel = step.exportDir ? baseFileName(step.exportDir) : 'data/export'
    return `Export .${step.exportFormat || 'xlsx'} · ${step.exportTemplate || ''} · ${dirLabel}`
  }
  if (step.type === 'batch_export') {
    const fmtLabel = step.exportFormat === 'both' ? '.xlsx + .sql' : `.${step.exportFormat || 'xlsx'}`
    const modeLabel = step.batchFileMode === 'per_query' ? 'per query' : 'combined'
    const dirLabel = step.exportDir ? baseFileName(step.exportDir) : 'data/export'
    return `Batch ${fmtLabel} (${modeLabel}) · ${step.exportTemplate || 'BATCH_{{date}}_{{time}}'} · ${dirLabel}`
  }
  if (step.type === 'dml') {
    return step.unsafeGuard ? 'Uncommitted DML · Unsafe Guard enabled' : 'Uncommitted DML'
  }
  if (step.type === 'plsql') {
    return step.enableDbmsOutput !== false ? 'PL/SQL block · DBMS_OUTPUT enabled' : 'PL/SQL block'
  }
  if (step.type === 'condition') {
    return `${step.conditionMetric || 'rowCount'} ${step.conditionOperator || '>'} ${step.conditionValue ?? '0'} · stop if false`
  }
  return 'Pause for manual review before Commit / Rollback'
}

function toggleExpand(stepId: string) {
  st.value.expanded[stepId] = !st.value.expanded[stepId]
}

function openImportModalForStep(step: PipelineStep) {
  importStore.openForPipelineStep(step, st.value.importPreviews[step.id] ?? null, (patch, prev) => {
    Object.assign(step, patch)
    if (prev) {
      st.value.importPreviews[step.id] = prev
    }
    store.markConfigDirty(props.tabId)
  })
}

function openStepConfig(stepId: string) {
  const step = st.value.draft.steps.find((s) => s.id === stepId)
  if (!step) return
  if (step.type === 'import_file') {
    openImportModalForStep(step)
    return
  }
  st.value.configStepId = stepId
  st.value.drawerMode = 'config'
  st.value.drawerOpen = true
}

function openParamsModal() {
  closePopovers()
  st.value.drawerMode = 'params'
  st.value.drawerOpen = true
}

function openStatementsDrawer() {
  closePopovers()
  st.value.drawerMode = 'statements'
  st.value.drawerOpen = true
  if (st.value.previewResolvedSql) {
    void store.refreshPreviewStatements(props.tabId)
  }
}

function closeDrawer() {
  st.value.drawerOpen = false
}

function addStep(type: PipelineStepType) {
  closePopovers()
  const steps = st.value.draft.steps
  const id = `s_${Date.now().toString(36)}_${Math.floor(Math.random() * 100)}`
  const defaultName: Record<PipelineStepType, string> = {
    select: 'Query Step',
    import_file: 'Import Excel / CSV',
    export: 'Export File',
    batch_export: 'Batch Export',
    dml: 'Update Data',
    plsql: 'PL/SQL Block',
    condition: 'Condition Gate',
    manual_commit: 'Manual Review & Commit'
  }
  const next: PipelineStep = {
    id,
    type,
    name: defaultName[type],
    enabled: true,
    sql:
      type === 'select'
        ? 'SELECT * FROM dual'
        : type === 'batch_export'
          ? "-- Optional hints: -- @sheet: MY_SHEET  /  -- @table: OWNER.TABLE\nSELECT * FROM dual;"
        : type === 'dml'
          ? 'UPDATE target_table\nSET status = 1\nWHERE id = 1'
          : type === 'plsql'
            ? "BEGIN\n  DBMS_OUTPUT.PUT_LINE('Step completed');\nEND;"
            : '',
    stopIfEmpty: type === 'select',
    exportFormat: type === 'export' || type === 'batch_export' ? 'xlsx' : undefined,
    exportDir: type === 'export' || type === 'batch_export' ? '' : undefined,
    exportTemplate:
      type === 'export'
        ? 'EXPORT_{{date}}.xlsx'
        : type === 'batch_export'
          ? 'BATCH_{{date}}_{{time}}'
          : undefined,
    continueOnError: type === 'batch_export' ? true : undefined,
    batchFileMode: type === 'batch_export' ? 'combined' : undefined,
    skipEmpty: type === 'batch_export' ? true : undefined,
    unsafeGuard: type === 'dml',
    autoRollback: type === 'dml' || type === 'plsql' || type === 'import_file',
    requireCheckOnPrd: type === 'manual_commit',
    enableDbmsOutput: type === 'plsql',
    importHasHeader: type === 'import_file' ? true : undefined,
    importTrimValues: type === 'import_file' ? true : undefined,
    importDelimiter: type === 'import_file' ? ',' : undefined,
    importTargetMode: type === 'import_file' ? 'table' : undefined,
    importTargetParam: type === 'import_file' ? 'IMPORT_KEYS' : undefined,
    importDuplicateMode: type === 'import_file' ? 'normal' : undefined,
    importBatchSize: type === 'import_file' ? 100 : undefined,
    importColumns: type === 'import_file' ? [] : undefined,
    conditionSourceStepId: type === 'condition' ? steps[steps.length - 1]?.id || '' : undefined,
    conditionMetric: type === 'condition' ? 'rowCount' : undefined,
    conditionOperator: type === 'condition' ? '>' : undefined,
    conditionValue: type === 'condition' ? '0' : undefined
  }
  steps.push(next)
  store.markConfigDirty(props.tabId)
  if (type === 'import_file') {
    openImportModalForStep(next)
  } else {
    st.value.configStepId = id
    st.value.drawerMode = 'config'
    st.value.drawerOpen = true
  }
}

function moveStep(idx: number, dir: -1 | 1) {
  store.reorderStep(props.tabId, idx, idx + dir)
}

async function browseExportDir(step: PipelineStep) {
  try {
    const chosen = await azurApi.chooseDirectory('Select Export Folder')
    if (!chosen) return
    step.exportDir = chosen
    store.markConfigDirty(props.tabId)
  } catch (e) {
    toast.error('Choose folder failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function onExportFormatChange(step: PipelineStep) {
  store.markConfigDirty(props.tabId)
  const ext = step.exportFormat || 'xlsx'
  if (step.exportTemplate && /\.(xlsx|csv|sql)$/i.test(step.exportTemplate)) {
    step.exportTemplate = step.exportTemplate.replace(/\.(xlsx|csv|sql)$/i, `.${ext}`)
  }
}

function deleteStep(idx: number) {
  const steps = st.value.draft.steps
  steps.splice(idx, 1)
  st.value.configStepId = steps[Math.min(idx, steps.length - 1)]?.id ?? null
  if (!st.value.configStepId) st.value.drawerOpen = false
  store.markConfigDirty(props.tabId)
}

// Drag-and-drop handlers
function onCardDragStart(e: DragEvent, idx: number) {
  if (st.value.running) {
    e.preventDefault()
    return
  }
  const target = e.target as HTMLElement | null
  if (target?.closest('button, input, select, textarea')) {
    e.preventDefault()
    return
  }
  dragIdx.value = idx
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', String(idx))
  }
}

function onCardDragOver(e: DragEvent, idx: number) {
  if (dragIdx.value === null || dragIdx.value === idx) return
  e.preventDefault()
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const after = e.clientY > rect.top + rect.height / 2
  dropTargetIdx.value = idx
  dropAfter.value = after
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
}

function onCardDrop(e: DragEvent, idx: number) {
  e.preventDefault()
  if (dragIdx.value === null) return
  const from = dragIdx.value
  let to = dropAfter.value ? idx + 1 : idx
  if (from < to) to--
  if (from !== to) {
    store.reorderStep(props.tabId, from, to)
  }
  dragIdx.value = null
  dropTargetIdx.value = null
}

function onCardDragEnd() {
  dragIdx.value = null
  dropTargetIdx.value = null
}

function addParam() {
  const params = st.value.draft.params
  const key = `PARAM_${params.length + 1}`
  params.push({ key, label: `Parameter ${params.length + 1}`, kind: 'string', defaultValue: '' })
  st.value.paramValues[key] = ''
  store.markConfigDirty(props.tabId)
}

function removeParam(idx: number) {
  const [removed] = st.value.draft.params.splice(idx, 1)
  if (removed) delete st.value.paramValues[removed.key]
  store.markConfigDirty(props.tabId)
}

function renameParamKey(idx: number, raw: string) {
  const p = st.value.draft.params[idx]
  if (!p) return
  const nextKey = raw.toUpperCase().replace(/[^A-Z0-9_]/g, '_')
  if (nextKey === p.key) return
  const oldVal = st.value.paramValues[p.key] ?? p.defaultValue ?? ''
  delete st.value.paramValues[p.key]
  p.key = nextKey
  if (nextKey) st.value.paramValues[nextKey] = oldVal
  store.markConfigDirty(props.tabId)
}

function insertToken(step: PipelineStep, token: string) {
  step.sql = (step.sql || '') + (step.sql && !step.sql.endsWith(' ') && !step.sql.endsWith('\n') ? ' ' : '') + token
  store.markConfigDirty(props.tabId)
}

function isColumnIncluded(step: PipelineStep, colIdx: number): boolean {
  const map = step.importColumns || []
  if (map.length === 0) return true
  const hit = map.find((c) => c.sourceIndex === colIdx)
  return hit ? hit.include : false
}

function isAfterSelectStep(idx: number): boolean {
  const steps = st.value.draft.steps
  if (steps[idx]?.type !== 'select') return false
  return steps.slice(0, idx).some((s) => s.type === 'dml' || s.type === 'import_file' || s.type === 'plsql')
}

function priorSelectBefore(idx: number): StepRuntimeState | null {
  const steps = st.value.draft.steps
  for (let i = idx - 1; i >= 0; i--) {
    if (steps[i].type === 'select' && rtOf(steps[i].id)?.columns.length) {
      return rtOf(steps[i].id)
    }
  }
  return null
}

function buildDisplayRows(
  cols: ColumnMeta[],
  rows: CellValue[][],
  beforeRT: StepRuntimeState | null,
  mode: 'diff' | 'after' | 'before',
  filterText: string
): Array<{ rowIdx: number; cells: Array<{ text: string; oldText?: string; isNull: boolean; changed: boolean }> }> {
  const q = filterText.trim().toLowerCase()
  const baseRows = mode === 'before' && beforeRT ? beforeRT.rows : rows
  const out: Array<{ rowIdx: number; cells: Array<{ text: string; oldText?: string; isNull: boolean; changed: boolean }> }> = []
  for (let r = 0; r < baseRows.length; r++) {
    const curRow = baseRows[r] || []
    const prevRow = beforeRT?.rows[r] || null
    if (q) {
      const hit = curRow.some((c) => (c?.text || '').toLowerCase().includes(q)) ||
        (prevRow ? prevRow.some((c) => (c?.text || '').toLowerCase().includes(q)) : false)
      if (!hit) continue
    }
    const cells = cols.map((_, cIdx) => {
      const cur = curRow[cIdx]
      const prev = prevRow ? prevRow[cIdx] : null
      const text = cur?.isNull ? 'NULL' : (cur?.text ?? '')
      const oldText = prev?.isNull ? 'NULL' : (prev?.text ?? '')
      const changed = mode === 'diff' && prev !== null && (Boolean(cur?.isNull) !== Boolean(prev?.isNull) || (cur?.text ?? '') !== (prev?.text ?? ''))
      return { text, oldText, isNull: Boolean(cur?.isNull), changed }
    })
    out.push({ rowIdx: r + 1, cells })
  }
  return out
}

async function copyAllStatements() {
  const entries = sqlSteps.value
  const lines = entries.map(({ step, idx }) => {
    const body = st.value.previewResolvedSql
      ? st.value.renderedPreviews[step.id] || step.sql || ''
      : step.sql || ''
    return `-- Step ${idx + 1}: ${step.name} [${stepTypeLabel(step.type)}]\n${body.trim()};`
  })
  try {
    await navigator.clipboard.writeText(lines.join('\n\n'))
    toast.success(`Copied ${entries.length} SQL statement(s).`)
  } catch {
    toast.warn('Clipboard copy is unavailable in this environment.')
  }
}

async function openExportedFile(path: string) {
  if (!path) return
  try {
    await azurApi.openLocalFile(path)
  } catch (e) {
    toast.error('Cannot open file: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function openFolder() {
  closePopovers()
  try {
    await azurApi.openPipelinesFolder()
  } catch (e) {
    toast.error('Cannot open pipelines folder: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function togglePreviewResolved() {
  st.value.previewResolvedSql = !st.value.previewResolvedSql
  if (st.value.previewResolvedSql) {
    void store.refreshPreviewStatements(props.tabId)
  }
}

function canCommitStep(step: PipelineStep): boolean {
  if (!isDirtyTx.value) return false
  if (step.requireCheckOnPrd && envTag.value === 'PRD' && !st.value.prdConfirmed) return false
  return true
}

function handleSwitchPipeline(e: Event) {
  const val = (e.target as HTMLSelectElement).value
  store.selectPipeline(props.tabId, val)
}

function handleStepTypeChange(step: PipelineStep, raw: string) {
  step.type = raw as PipelineStepType
  if (step.type === 'batch_export') {
    if (!step.exportFormat || step.exportFormat === 'csv') step.exportFormat = 'xlsx'
    if (!step.batchFileMode) step.batchFileMode = 'combined'
    if (!step.exportTemplate) step.exportTemplate = 'BATCH_{{date}}_{{time}}'
    if (step.continueOnError === undefined) step.continueOnError = true
    if (step.skipEmpty === undefined) step.skipEmpty = true
  }
  store.markConfigDirty(props.tabId)
}

function handleParamKindChange(idx: number, raw: string) {
  st.value.draft.params[idx].kind = raw as PipelineParamKind
  store.markConfigDirty(props.tabId)
}

function priorStepsForCondition(idx: number): PipelineStep[] {
  return st.value.draft.steps.slice(0, Math.max(0, idx))
}

const expandedBatchSql = ref<Record<string, boolean>>({})

function batchSqlKey(stepId: string, idx: number): string {
  return `${stepId}:${idx}`
}

function toggleBatchItemSql(stepId: string, idx: number) {
  const k = batchSqlKey(stepId, idx)
  expandedBatchSql.value[k] = !expandedBatchSql.value[k]
}

async function copyBuiltSql(sql: string) {
  try {
    await navigator.clipboard.writeText(sql)
    toast.success('Copied built SQL')
  } catch (e) {
    toast.error('Copy failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}
</script>

<template>
  <div class="pipe-window">
    <!-- Clean Empty State (No auto-created template) -->
    <div v-if="!st.hasActivePipeline" class="empty-landing">
      <div class="empty-card">
        <div class="empty-badge mono">RUNBOOK</div>
        <h2 class="empty-title">Task Pipeline</h2>
        <p class="empty-desc">
          Build repeatable Oracle workflows by combining query, Excel/CSV import, backup export, DML, PL/SQL, condition gates, and manual Commit review.
        </p>
        <div class="empty-actions">
          <button class="primary empty-btn" @click="store.startBlankPipeline(tabId)">+ New Blank Pipeline</button>
          <button class="empty-btn" @click="store.importPipeline(tabId)">Import JSON</button>
        </div>
        <button class="empty-tpl-link" @click="store.loadStarterTemplate(tabId)">
          Or load optional 5-step CR template →
        </button>
      </div>
    </div>

    <!-- Active Pipeline Workspace -->
    <template v-else>
      <!-- De-cluttered Toolbar (6 core controls) -->
      <div ref="toolbarRef" class="pipe-toolbar">
        <div class="pt-group">
          <select
            class="pt-select"
            aria-label="Select pipeline"
            :value="st.selectedId"
            :disabled="st.running"
            @change="handleSwitchPipeline"
          >
            <option v-if="!st.selectedId" value="">{{ st.draft.name.trim() || 'Untitled Pipeline' }} (unsaved)</option>
            <option v-for="d in store.definitions" :key="d.id" :value="d.id">
              {{ d.id === st.selectedId ? (st.draft.name.trim() || d.name) : d.name }}
            </option>
          </select>
          <button
            class="icon-btn"
            title="Rename Pipeline"
            aria-label="Rename Pipeline"
            :disabled="st.running"
            @click="store.renameCurrentPipeline(tabId)"
          >
            <AppIcon name="edit" :size="13" />
          </button>

          <button class="primary" :disabled="st.running" @click="store.runPipeline(tabId, false)">
            <AppIcon name="play" :size="11" /> Run
          </button>
          <button v-if="st.running" class="danger-btn" @click="store.cancelTab(tabId)">
            <AppIcon name="stop" :size="11" /> Break
          </button>
          <button v-else @click="store.runPipeline(tabId, true)">Dry-Run</button>

          <div class="menu-anchor">
            <button :disabled="st.running" @click="addMenuOpen = !addMenuOpen; moreMenuOpen = false">
              + Add Step <AppIcon name="chevron-down" :size="11" />
            </button>
            <div v-if="addMenuOpen" class="pop-menu pop-wide">
              <button v-for="item in STEP_CATALOG" :key="item.type" class="pop-item" @click="addStep(item.type)">
                <span class="sc-type mono" :class="'ty-' + item.type">{{ item.badge }}</span>
                <span class="pop-item-txt">
                  <span class="pop-item-title">{{ item.label }}</span>
                  <span class="pop-item-desc">{{ item.desc }}</span>
                </span>
              </button>
            </div>
          </div>

          <button
            :class="{ 'btn-active': st.drawerOpen && st.drawerMode === 'statements' }"
            @click="openStatementsDrawer"
          >
            { } Statements ({{ sqlSteps.length }})
          </button>
          <button
            :class="{ 'btn-active': st.drawerOpen && st.drawerMode === 'params' }"
            @click="openParamsModal"
          >
            Params ({{ st.draft.params.length }})
          </button>
        </div>

        <div class="pt-group">
          <button :class="{ 'btn-dirty': st.dirtyConfig }" @click="store.saveCurrentPipeline(tabId)">
            Save{{ st.dirtyConfig ? ' •' : '' }}
          </button>
          <div class="menu-anchor">
            <button class="more-btn" title="More actions" aria-label="More actions" @click="moreMenuOpen = !moreMenuOpen; addMenuOpen = false">
              <AppIcon name="more" :size="14" />
            </button>
            <div v-if="moreMenuOpen" class="pop-menu pop-right">
              <button class="pop-item-sm" @click="moreMenuOpen = false; store.startBlankPipeline(tabId)">New Blank Pipeline</button>
              <button class="pop-item-sm" :disabled="st.running" @click="moreMenuOpen = false; store.renameCurrentPipeline(tabId)">Rename Pipeline...</button>
              <button class="pop-item-sm" @click="moreMenuOpen = false; store.loadStarterTemplate(tabId)">Load CR Template</button>
              <button class="pop-item-sm" @click="moreMenuOpen = false; store.resetRuntime(tabId)">Reset Run State</button>
              <div class="pop-sep"></div>
              <button class="pop-item-sm" @click="moreMenuOpen = false; store.importPipeline(tabId)">Import JSON...</button>
              <button class="pop-item-sm" @click="moreMenuOpen = false; store.exportPipeline(tabId)">Export JSON...</button>
              <button class="pop-item-sm" @click="openFolder">Open Pipelines Folder</button>
              <div class="pop-sep"></div>
              <button class="pop-item-sm pop-danger" :disabled="!st.selectedId || st.running" @click="moreMenuOpen = false; store.deleteCurrentPipeline(tabId)">
                Delete Pipeline
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- Inline Runtime Parameters -->
      <div v-if="st.draft.params.length" class="pipe-params">
        <div class="pp-grid">
          <label v-for="p in st.draft.params" :key="p.key" class="pp-item">
            <span class="pp-label">
              <span>{{ p.label || p.key }}</span>
              <span class="mono pp-key">:{{ p.key }}</span>
            </span>
            <input
              v-model="st.paramValues[p.key]"
              class="mono pp-input"
              :placeholder="p.kind === 'csv_strings' ? 'VAL1, VAL2' : p.kind === 'number' ? '0' : ''"
            />
          </label>
        </div>
      </div>

      <!-- Full-Width Step List + Overlay Right Drawer -->
      <div class="pipe-body">
        <div class="pipe-list-scroll">
          <div class="pipe-hint">
            <span>Drag <AppIcon name="grip" :size="11" /> to reorder · Click card to expand results · Click <AppIcon name="settings" :size="11" /> to configure</span>
            <span class="mono">
              {{ st.draft.steps.length }} step(s)<template v-if="st.totalElapsedMs > 0"> · {{ st.totalElapsedMs }} ms</template>
            </span>
          </div>

          <div v-if="!st.draft.steps.length" class="steps-empty">
            No steps yet. Click <strong>+ Add Step</strong> above to add a Query, Import Excel/CSV, Export, DML, PL/SQL, Condition, or Manual Review step.
          </div>

          <div v-else class="pipe-steps">
            <div
              v-for="(step, idx) in st.draft.steps"
              :key="step.id"
              class="step-card"
              :class="[
                'st-' + (rtOf(step.id)?.status || 'idle'),
                {
                  disabled: !step.enabled,
                  'cfg-selected': st.drawerOpen && st.drawerMode === 'config' && st.configStepId === step.id,
                  'is-dragging': dragIdx === idx,
                  'drop-before': dropTargetIdx === idx && !dropAfter,
                  'drop-after': dropTargetIdx === idx && dropAfter
                }
              ]"
              @dragover="onCardDragOver($event, idx)"
              @drop="onCardDrop($event, idx)"
            >
              <div
                class="sc-head"
                :class="{ open: st.expanded[step.id] }"
                draggable="true"
                @dragstart="onCardDragStart($event, idx)"
                @dragend="onCardDragEnd"
                @click="toggleExpand(step.id)"
              >
                <div class="sc-left">
                  <span class="drag-handle" title="Drag to reorder"><AppIcon name="grip" :size="13" /></span>
                  <span class="sc-idx mono">{{ idx + 1 }}</span>
                  <span class="sc-type mono" :class="'ty-' + step.type">{{ stepTypeLabel(step.type) }}</span>
                  <div class="sc-title-wrap">
                    <div class="sc-name">{{ step.name }}</div>
                    <div class="sc-sub">{{ stepSubtitle(step) }}</div>
                  </div>
                </div>
                <div class="sc-right">
                  <span class="sc-badge mono" :class="'bg-' + (rtOf(step.id)?.status || 'idle')">
                    {{ stepBadgeLabel(step) }}
                  </span>
                  <button class="sc-icon-btn" title="Configure Step" @click.stop="openStepConfig(step.id)"><AppIcon name="settings" :size="13" /></button>
                  <span class="sc-chev"><AppIcon :name="st.expanded[step.id] ? 'chevron-down' : 'chevron-right'" :size="12" /></span>
                </div>
              </div>

              <!-- Thin 3px progress bar -->
              <div class="sc-progress-track">
                <div class="sc-progress-fill" :class="rtOf(step.id)?.status || 'idle'"></div>
              </div>

              <!-- Inline Expandable Result -->
              <div v-if="st.expanded[step.id]" class="sc-body">
                <div v-if="rtOf(step.id)?.error" class="sc-error mono">{{ rtOf(step.id)?.error }}</div>

                <!-- IMPORT EXCEL/CSV preview inside card -->
                <template v-else-if="step.type === 'import_file'">
                  <div class="sc-import-head">
                    <span>
                      File: <strong class="mono">{{ baseFileName(step.importFilePath) }}</strong>
                      <template v-if="st.importPreviews[step.id]">
                        · {{ st.importPreviews[step.id].totalRows }} total row(s)
                      </template>
                    </span>
                    <button @click="openImportModalForStep(step)">Configure Import...</button>
                  </div>
                  <div v-if="rtOf(step.id)?.extractedPreview" class="sc-sql-pre mono" style="margin: 0 10px 8px;">
                    {{ rtOf(step.id)?.extractedPreview }}
                  </div>
                  <div v-if="st.importPreviews[step.id]?.rows.length" class="sc-table-wrap">
                    <table class="sc-table">
                      <thead>
                        <tr>
                          <th class="col-num">#</th>
                          <th
                            v-for="(h, hi) in st.importPreviews[step.id].headers"
                            :key="hi"
                            :class="{ 'col-excluded': !isColumnIncluded(step, hi) }"
                          >
                            {{ h }}
                          </th>
                        </tr>
                      </thead>
                      <tbody>
                        <tr v-for="(r, ri) in st.importPreviews[step.id].rows" :key="ri">
                          <td class="col-num mono">{{ ri + 1 }}</td>
                          <td
                            v-for="(cell, ci) in r"
                            :key="ci"
                            class="mono"
                            :class="{ 'col-excluded': !isColumnIncluded(step, ci) }"
                          >
                            {{ cell }}
                          </td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                  <div v-else class="sc-empty">Click <strong>Configure Import...</strong> (or the gear icon) to open the Excel/CSV Import Wizard.</div>
                </template>

                <template v-else-if="!rtOf(step.id) || rtOf(step.id)?.status === 'idle'">
                  <div class="sc-empty">Not executed yet. Click <strong>Run</strong> (or <strong>Dry-Run</strong>) to execute.</div>
                </template>

                <template v-else-if="rtOf(step.id)?.status === 'skipped'">
                  <div class="sc-empty">Skipped ({{ rtOf(step.id)?.metric || 'skipped' }}).</div>
                </template>

                <!-- SELECT result -->
                <template v-else-if="step.type === 'select'">
                  <div v-if="rtOf(step.id)!.rows.length === 0" class="sc-empty">
                    0 rows returned{{ step.stopIfEmpty ? ' — pipeline stopped safely.' : '.' }}
                  </div>
                  <template v-else>
                    <div v-if="isAfterSelectStep(idx)" class="sc-grid-bar">
                      <div class="sc-pill-group">
                        <button :class="{ active: st.afterGridMode === 'diff' }" @click="st.afterGridMode = 'diff'">Compare (Before → After)</button>
                        <button :class="{ active: st.afterGridMode === 'after' }" @click="st.afterGridMode = 'after'">After Update</button>
                        <button :class="{ active: st.afterGridMode === 'before' }" @click="st.afterGridMode = 'before'">Before Update</button>
                      </div>
                      <input v-model="st.afterFilter" class="sc-filter" placeholder="Filter rows..." />
                    </div>
                    <!-- ponytail: lightweight inline HTML table keeps step cards fast & isolated; swap to VirtualDataGrid for >10k inline rows -->
                    <div class="sc-table-wrap">
                      <table class="sc-table">
                        <thead>
                          <tr>
                            <th class="col-num">#</th>
                            <th v-for="col in rtOf(step.id)!.columns" :key="col.name">{{ col.name }}</th>
                          </tr>
                        </thead>
                        <tbody>
                          <tr
                            v-for="row in buildDisplayRows(
                              rtOf(step.id)!.columns,
                              rtOf(step.id)!.rows,
                              isAfterSelectStep(idx) ? priorSelectBefore(idx) : null,
                              isAfterSelectStep(idx) ? st.afterGridMode : 'after',
                              isAfterSelectStep(idx) ? st.afterFilter : ''
                            )"
                            :key="row.rowIdx"
                          >
                            <td class="col-num mono">{{ row.rowIdx }}</td>
                            <td v-for="(cell, cIdx) in row.cells" :key="cIdx" class="mono" :class="{ 'cell-changed': cell.changed, 'cell-null': cell.isNull }">
                              <template v-if="cell.changed">
                                <span class="val-old">{{ cell.oldText }}</span>
                                <span class="val-arr"> → </span>
                                <span class="val-new">{{ cell.text }}</span>
                              </template>
                              <template v-else>{{ cell.text }}</template>
                            </td>
                          </tr>
                        </tbody>
                      </table>
                    </div>
                  </template>
                </template>

                <!-- EXPORT result -->
                <template v-else-if="step.type === 'export'">
                  <div class="sc-export-row">
                    <div>
                      <span class="muted-txt">{{ st.lastMode === 'dry' ? 'Preview path: ' : 'Saved backup: ' }}</span>
                      <button class="link-btn mono" @click="openExportedFile(rtOf(step.id)!.exportPath)">
                        {{ rtOf(step.id)!.exportPath }}
                      </button>
                    </div>
                    <span class="mono">{{ rtOf(step.id)!.exportedRows }} row(s) · .{{ step.exportFormat || 'xlsx' }}</span>
                  </div>
                </template>

                <!-- BATCH EXPORT result -->
                <template v-else-if="step.type === 'batch_export'">
                  <div v-if="st.lastMode === 'dry' && !rtOf(step.id)?.batchResult" class="sc-export-row">
                    <div>
                      <span class="muted-txt">Preview base path: </span>
                      <span class="mono">{{ rtOf(step.id)?.exportPath }}</span>
                    </div>
                    <span class="mono">
                      {{ step.batchFileMode === 'per_query' ? 'per query' : 'combined' }} ·
                      {{ step.exportFormat === 'both' ? '.xlsx + .sql' : '.' + (step.exportFormat || 'xlsx') }}
                    </span>
                  </div>
                  <div v-else-if="rtOf(step.id)?.batchResult" class="be-res">
                    <div class="be-summary-bar">
                      <div class="be-files">
                        <span class="muted-txt">{{ step.batchFileMode === 'per_query' ? 'Output: ' : 'Saved: ' }}</span>
                        <button
                          v-for="fp in rtOf(step.id)!.batchResult!.primaryFiles"
                          :key="fp"
                          class="link-btn mono"
                          @click="openExportedFile(fp)"
                        >
                          {{ fp }}
                        </button>
                      </div>
                      <div class="be-stats mono">
                        <span>{{ rtOf(step.id)!.batchResult!.totalQueries }} queries</span>
                        <span class="be-ok">{{ rtOf(step.id)!.batchResult!.successCount }} OK</span>
                        <span v-if="rtOf(step.id)!.batchResult!.emptyCount" class="muted-txt">{{ rtOf(step.id)!.batchResult!.emptyCount }} empty</span>
                        <span v-if="rtOf(step.id)!.batchResult!.errorCount" class="be-err">{{ rtOf(step.id)!.batchResult!.errorCount }} err</span>
                        <span>{{ rtOf(step.id)!.batchResult!.totalRows }} rows</span>
                        <span>{{ rtOf(step.id)!.batchResult!.totalElapsedMs }}ms</span>
                      </div>
                    </div>
                    <div class="sc-table-wrap">
                      <table class="sc-table">
                        <thead>
                          <tr>
                            <th class="col-num">#</th>
                            <th>Sheet / File</th>
                            <th>Target Table</th>
                            <th>Status</th>
                            <th>Rows</th>
                            <th>Time</th>
                            <th>Details / Error</th>
                            <th style="width: 52px;">SQL</th>
                          </tr>
                        </thead>
                        <tbody>
                          <template v-for="it in rtOf(step.id)!.batchResult!.items" :key="it.index">
                            <tr>
                              <td class="col-num mono">{{ it.index }}</td>
                              <td class="mono">{{ it.name }}</td>
                              <td class="mono">{{ it.tableName }}</td>
                              <td>
                                <span class="be-badge mono" :class="'be-st-' + it.status">{{ it.status.toUpperCase() }}</span>
                              </td>
                              <td class="mono">{{ it.rowCount }}</td>
                              <td class="mono">{{ it.elapsedMs }}ms</td>
                              <td class="mono">
                                <span v-if="it.error" class="be-err">{{ it.error }}</span>
                                <template v-else-if="step.batchFileMode === 'per_query' && it.files?.length">
                                  <button
                                    v-for="qf in it.files"
                                    :key="qf"
                                    class="link-btn mono be-qf-link"
                                    @click="openExportedFile(qf)"
                                  >
                                    {{ baseFileName(qf) }}
                                  </button>
                                </template>
                                <span v-else class="muted-txt">—</span>
                              </td>
                              <td>
                                <button
                                  v-if="it.sql"
                                  type="button"
                                  class="be-sql-btn mono"
                                  :class="{ active: expandedBatchSql[batchSqlKey(step.id, it.index)] }"
                                  title="Toggle built SQL"
                                  @click="toggleBatchItemSql(step.id, it.index)"
                                >
                                  SQL
                                </button>
                                <span v-else class="muted-txt">—</span>
                              </td>
                            </tr>
                            <tr v-if="it.sql && expandedBatchSql[batchSqlKey(step.id, it.index)]" class="be-sql-row">
                              <td colspan="8">
                                <div class="be-item-sql-head">
                                  <span class="muted-txt">Built SQL — #{{ it.index }}</span>
                                  <button type="button" class="sc-sql-copy-btn" @click="copyBuiltSql(it.sql!)">Copy</button>
                                </div>
                                <pre class="sc-sql-pre mono be-item-sql">{{ it.sql }}</pre>
                              </td>
                            </tr>
                          </template>
                        </tbody>
                      </table>
                    </div>
                  </div>
                </template>

                <!-- DML result -->
                <template v-else-if="step.type === 'dml'">
                  <div class="sc-dml-box">
                    <div class="sc-dml-meta">
                      <span><strong>{{ rtOf(step.id)!.rowsAffected }}</strong> row(s) affected ({{ isDirtyTx ? 'uncommitted' : 'transaction closed' }})</span>
                      <div style="display: inline-flex; align-items: center; gap: 8px;">
                        <span class="mono muted-txt">{{ rtOf(step.id)!.elapsedMs }} ms</span>
                        <button
                          v-if="rtOf(step.id)!.renderedSql"
                          type="button"
                          class="sc-sql-copy-btn"
                          @click="copyBuiltSql(rtOf(step.id)!.renderedSql)"
                        >
                          Copy
                        </button>
                      </div>
                    </div>
                    <pre class="sc-sql-pre mono">{{ rtOf(step.id)!.renderedSql }}</pre>
                  </div>
                </template>

                <!-- PL/SQL result -->
                <template v-else-if="step.type === 'plsql'">
                  <div class="sc-dml-box">
                    <div class="sc-dml-meta">
                      <span>PL/SQL completed · <strong>{{ rtOf(step.id)!.dbmsOutput.length }}</strong> DBMS_OUTPUT line(s)</span>
                      <span class="mono muted-txt">{{ rtOf(step.id)!.elapsedMs }} ms</span>
                    </div>
                    <pre v-if="rtOf(step.id)!.dbmsOutput.length" class="sc-sql-pre mono">{{ rtOf(step.id)!.dbmsOutput.join('\n') }}</pre>
                  </div>
                </template>

                <!-- CONDITION result -->
                <template v-else-if="step.type === 'condition'">
                  <div class="sc-export-row">
                    <span>
                      Evaluated: <code class="mono">{{ rtOf(step.id)!.conditionActual || '(empty)' }} {{ step.conditionOperator || '>' }} {{ step.conditionValue ?? '0' }}</code>
                    </span>
                    <strong :class="rtOf(step.id)!.conditionPassed ? 'val-new' : 'txt-danger'">
                      {{ rtOf(step.id)!.conditionPassed ? 'TRUE (Continued)' : 'FALSE (Stopped)' }}
                    </strong>
                  </div>
                </template>

                <!-- MANUAL REVIEW & COMMIT -->
                <template v-else-if="step.type === 'manual_commit'">
                  <div class="sc-manual-box">
                    <div v-if="isDirtyTx" class="sc-callout warn">
                      <strong>Paused — uncommitted changes open.</strong> Review the results above (or run a read-only Quick Check query below), then choose Commit or Rollback. Also synced with <strong>Commit (F10)</strong> / <strong>Rollback (Shift+F10)</strong> in the top toolbar.
                    </div>
                    <div v-else class="sc-callout info">
                      No active uncommitted transaction (status: <strong>{{ rtOf(step.id)?.metric }}</strong>).
                    </div>

                    <div class="sc-quick-wrap">
                      <button class="sc-quick-toggle" @click="st.quickSqlOpen = !st.quickSqlOpen">
                        <span style="display: inline-flex; align-items: center; gap: 4px;">
                          <AppIcon :name="st.quickSqlOpen ? 'chevron-down' : 'chevron-right'" :size="12" />
                          Quick Check SQL (Read-only, same session)
                        </span>
                        <span class="muted-txt">Optional</span>
                      </button>
                      <div v-if="st.quickSqlOpen" class="sc-quick-body">
                        <div class="sc-quick-row">
                          <textarea
                            v-model="st.quickSqlText"
                            rows="3"
                            class="mono sc-textarea"
                            placeholder="SELECT COUNT(*) FROM target_table WHERE plant = :PLANT"
                          ></textarea>
                          <button :disabled="st.quickSqlRunning || !isConnected" @click="store.runQuickCheck(tabId)">
                            <AppIcon v-if="!st.quickSqlRunning" name="play" :size="11" />
                            {{ st.quickSqlRunning ? 'Running...' : 'Run SELECT' }}
                          </button>
                        </div>
                        <div v-if="st.quickSqlError" class="sc-error mono">{{ st.quickSqlError }}</div>
                        <div v-else-if="st.quickSqlCols.length" class="sc-table-wrap">
                          <table class="sc-table">
                            <thead>
                              <tr>
                                <th v-for="c in st.quickSqlCols" :key="c.name">{{ c.name }}</th>
                              </tr>
                            </thead>
                            <tbody>
                              <tr v-for="(r, ri) in st.quickSqlRows" :key="ri">
                                <td v-for="(c, ci) in r" :key="ci" class="mono" :class="{ 'cell-null': c.isNull }">
                                  {{ c.isNull ? 'NULL' : c.text }}
                                </td>
                              </tr>
                            </tbody>
                          </table>
                        </div>
                      </div>
                    </div>

                    <div v-if="isDirtyTx" class="sc-decision-bar">
                      <label v-if="step.requireCheckOnPrd && envTag === 'PRD'" class="sc-check">
                        <input v-model="st.prdConfirmed" type="checkbox" />
                        <span>I have verified the updated rows on <span class="env-badge env-PRD">PRD</span></span>
                      </label>
                      <span v-else class="muted-txt">Environment: {{ envTag || 'Unknown' }}</span>
                      <div class="sc-decision-btns">
                        <button class="danger-btn" @click="connStore.rollbackActiveTab()">↩ Rollback</button>
                        <button class="commit-btn" :disabled="!canCommitStep(step)" @click="connStore.commitActiveTab()">✓ Commit</button>
                      </div>
                    </div>
                  </div>
                </template>

                <details
                  v-if="rtOf(step.id)?.renderedSql && step.type !== 'dml'"
                  class="sc-sql-details"
                  :open="st.lastMode === 'dry' || rtOf(step.id)?.status === 'error'"
                >
                  <summary class="sc-sql-summary">
                    <span>Built SQL</span>
                    <button
                      type="button"
                      class="sc-sql-copy-btn"
                      @click.prevent.stop="copyBuiltSql(rtOf(step.id)!.renderedSql)"
                    >
                      Copy
                    </button>
                  </summary>
                  <pre class="sc-sql-pre mono">{{ rtOf(step.id)!.renderedSql }}</pre>
                </details>
              </div>
            </div>
          </div>
        </div>

        <!-- Draggable Modals (Config / All Statements / Parameters) -->
        <div v-if="st.drawerOpen" class="pipe-modal-backdrop" @mousedown.self="closeDrawer">
          <!-- MODAL 1: STEP CONFIG -->
          <div
            v-if="st.drawerMode === 'config' && activeConfigStep"
            v-draggable-modal.resizable
            class="pipe-modal pipe-modal-md"
            role="dialog"
            aria-modal="true"
            aria-label="Step Configuration"
          >
            <div class="modal-hdr">
              <div class="pm-title-wrap">
                <span class="sc-type mono" :class="'ty-' + activeConfigStep.type">{{ stepTypeLabel(activeConfigStep.type) }}</span>
                <span>Step {{ activeConfigStepIndex + 1 }} — {{ activeConfigStep.name }}</span>
              </div>
              <button class="pm-close" title="Close (Esc)" @click="closeDrawer">×</button>
            </div>
            <div class="rd-body">
              <div class="rd-row">
                <label class="rd-field flex-1">
                  <span>Step Name</span>
                  <input v-model="activeConfigStep.name" @input="store.markConfigDirty(tabId)" />
                </label>
                <label class="rd-field" style="width: 210px;">
                  <span>Step Type</span>
                  <select :value="activeConfigStep.type" @change="handleStepTypeChange(activeConfigStep, ($event.target as HTMLSelectElement).value)">
                    <option v-for="item in STEP_CATALOG" :key="item.type" :value="item.type">{{ item.label }}</option>
                  </select>
                </label>
                <label class="rd-inline-check" style="height: 26px;">
                  <input v-model="activeConfigStep.enabled" type="checkbox" @change="store.markConfigDirty(tabId)" />
                  <span>Enabled</span>
                </label>
              </div>

              <!-- SQL Editor for select / dml / plsql -->
              <template v-if="activeConfigStep.type === 'select' || activeConfigStep.type === 'dml' || activeConfigStep.type === 'plsql'">
                <div class="rd-field">
                  <span>SQL / PL/SQL <span class="muted-txt">(click chip to insert parameter)</span></span>
                  <div v-if="st.draft.params.length" class="chip-row">
                    <button v-for="p in st.draft.params" :key="p.key" class="chip mono" @click="insertToken(activeConfigStep, ':' + p.key)">
                      :{{ p.key }}
                    </button>
                  </div>
                  <!-- ponytail: plain monospace textarea keeps modal lightweight; swap to MonacoSqlEditor if full autocomplete is needed -->
                  <textarea v-model="activeConfigStep.sql" rows="10" class="mono sc-textarea" @input="store.markConfigDirty(tabId)"></textarea>
                </div>
                <template v-if="activeConfigStep.type === 'select'">
                  <label class="rd-check">
                    <input v-model="activeConfigStep.stopIfEmpty" type="checkbox" @change="store.markConfigDirty(tabId)" />
                    <span>Stop pipeline safely if 0 rows returned</span>
                  </label>
                  <label class="rd-check">
                    <input v-model="activeConfigStep.continueOnError" type="checkbox" @change="store.markConfigDirty(tabId)" />
                    <span>Continue pipeline if this query fails (e.g. ORA-00942)</span>
                  </label>
                </template>
                <template v-else-if="activeConfigStep.type === 'dml'">
                  <label class="rd-check">
                    <input v-model="activeConfigStep.unsafeGuard" type="checkbox" @change="store.markConfigDirty(tabId)" />
                    <span>Enable Unsafe DML Guard (block missing WHERE / TRUNCATE / DROP)</span>
                  </label>
                  <label class="rd-check">
                    <input v-model="activeConfigStep.autoRollback" type="checkbox" @change="store.markConfigDirty(tabId)" />
                    <span>Auto-rollback transaction if a later step fails</span>
                  </label>
                </template>
                <template v-else>
                  <label class="rd-check">
                    <input v-model="activeConfigStep.enableDbmsOutput" type="checkbox" @change="store.markConfigDirty(tabId)" />
                    <span>Capture DBMS_OUTPUT lines</span>
                  </label>
                  <label class="rd-check">
                    <input v-model="activeConfigStep.autoRollback" type="checkbox" @change="store.markConfigDirty(tabId)" />
                    <span>Auto-rollback transaction if a later step fails</span>
                  </label>
                </template>
              </template>

              <!-- Batch Export Config -->
              <template v-else-if="activeConfigStep.type === 'batch_export'">
                <div class="rd-field">
                  <span>SELECT Statements <span class="muted-txt">(separated by <code>;</code> — optional <code>-- @sheet:</code> / <code>-- @table:</code> hints)</span></span>
                  <div v-if="st.draft.params.length" class="chip-row">
                    <button v-for="p in st.draft.params" :key="p.key" class="chip mono" @click="insertToken(activeConfigStep, ':' + p.key)">
                      :{{ p.key }}
                    </button>
                  </div>
                  <textarea
                    v-model="activeConfigStep.sql"
                    rows="12"
                    class="mono sc-textarea"
                    placeholder="-- @sheet: SERVICE_TAG&#10;SELECT * FROM ppservicetag WHERE plant = :PLANT;&#10;&#10;SELECT * FROM tibcoeai.tmpps021_n WHERE pino IN (:DN) AND ncmp = :PLANT;"
                    @input="store.markConfigDirty(tabId)"
                  ></textarea>
                </div>
                <div class="rd-row">
                  <label class="rd-field flex-1">
                    <span>Output Format</span>
                    <select v-model="activeConfigStep.exportFormat" @change="store.markConfigDirty(tabId)">
                      <option value="xlsx">Excel (.xlsx)</option>
                      <option value="sql">SQL Inserts (.sql)</option>
                      <option value="both">Both (.xlsx + .sql)</option>
                    </select>
                  </label>
                  <label class="rd-field flex-1">
                    <span>File Layout</span>
                    <select v-model="activeConfigStep.batchFileMode" @change="store.markConfigDirty(tabId)">
                      <option value="combined">Combined (1 multi-sheet .xlsx / 1 .sql)</option>
                      <option value="per_query">Split per Query (1 file per query in subfolder)</option>
                    </select>
                  </label>
                </div>
                <div class="rd-field">
                  <span>Output Folder</span>
                  <div class="rd-row" style="align-items: center;">
                    <input
                      v-model="activeConfigStep.exportDir"
                      class="mono flex-1"
                      :placeholder="defaultExportDir || 'Default: data/export'"
                      @input="store.markConfigDirty(tabId)"
                    />
                    <button @click="browseExportDir(activeConfigStep)">Browse...</button>
                    <button
                      v-if="activeConfigStep.exportDir"
                      title="Use default data/export folder"
                      @click="activeConfigStep.exportDir = ''; store.markConfigDirty(tabId)"
                    >
                      Reset
                    </button>
                  </div>
                </div>
                <label class="rd-field">
                  <span>Output Name Template <span v-pre class="muted-txt">(base name without extension — supports {{timestamp}}, {{date}}, {{time}}, {{conn}}, {{env}}, {{schema}}, {{PARAM}})</span></span>
                  <input v-model="activeConfigStep.exportTemplate" class="mono" placeholder="BATCH_{{PLANT}}_{{date}}_{{time}}" @input="store.markConfigDirty(tabId)" />
                </label>
                <label class="rd-check">
                  <input
                    :checked="activeConfigStep.continueOnError !== false"
                    type="checkbox"
                    @change="activeConfigStep.continueOnError = ($event.target as HTMLInputElement).checked; store.markConfigDirty(tabId)"
                  />
                  <span>Continue on error (skip missing tables like ORA-00942 and record in summary)</span>
                </label>
                <label class="rd-check">
                  <input
                    :checked="activeConfigStep.skipEmpty !== false"
                    type="checkbox"
                    @change="activeConfigStep.skipEmpty = ($event.target as HTMLInputElement).checked; store.markConfigDirty(tabId)"
                  />
                  <span>Skip empty results (do not create empty sheets or files for 0-row queries)</span>
                </label>
              </template>

              <!-- Export Config -->
              <template v-else-if="activeConfigStep.type === 'export'">
                <label class="rd-field">
                  <span>Export Format</span>
                  <select v-model="activeConfigStep.exportFormat" @change="onExportFormatChange(activeConfigStep)">
                    <option value="xlsx">Excel (.xlsx)</option>
                    <option value="csv">CSV (.csv)</option>
                    <option value="sql">SQL Inserts (.sql)</option>
                  </select>
                </label>
                <div class="rd-field">
                  <span>Output Folder</span>
                  <div class="rd-row" style="align-items: center;">
                    <input
                      v-model="activeConfigStep.exportDir"
                      class="mono flex-1"
                      :placeholder="defaultExportDir || 'Default: data/export'"
                      @input="store.markConfigDirty(tabId)"
                    />
                    <button @click="browseExportDir(activeConfigStep)">Browse...</button>
                    <button
                      v-if="activeConfigStep.exportDir"
                      title="Use default data/export folder"
                      @click="activeConfigStep.exportDir = ''; store.markConfigDirty(tabId)"
                    >
                      Reset
                    </button>
                  </div>
                </div>
                <label class="rd-field">
                  <span>File Name Template <span v-pre class="muted-txt">(supports {{timestamp}}, {{date}}, {{time}}, {{conn}}, {{env}}, {{schema}}, {{PARAM}})</span></span>
                  <input v-model="activeConfigStep.exportTemplate" class="mono" @input="store.markConfigDirty(tabId)" />
                </label>
              </template>

              <!-- Condition Config -->
              <template v-else-if="activeConfigStep.type === 'condition'">
                <label class="rd-field">
                  <span>Source Step</span>
                  <select v-model="activeConfigStep.conditionSourceStepId" @change="store.markConfigDirty(tabId)">
                    <option v-for="ps in priorStepsForCondition(activeConfigStepIndex)" :key="ps.id" :value="ps.id">
                      {{ ps.name }} ({{ stepTypeLabel(ps.type) }})
                    </option>
                  </select>
                </label>
                <div class="rd-row">
                  <label class="rd-field flex-1">
                    <span>Metric</span>
                    <select v-model="activeConfigStep.conditionMetric" @change="store.markConfigDirty(tabId)">
                      <option value="rowCount">rowCount</option>
                      <option value="rowsAffected">rowsAffected</option>
                      <option value="importedRows">importedRows</option>
                      <option value="firstCell">firstCell</option>
                    </select>
                  </label>
                  <label class="rd-field" style="width: 100px;">
                    <span>Operator</span>
                    <select v-model="activeConfigStep.conditionOperator" @change="store.markConfigDirty(tabId)">
                      <option value=">">&gt;</option>
                      <option value=">=">&gt;=</option>
                      <option value="==">==</option>
                      <option value="!=">!=</option>
                      <option value="<">&lt;</option>
                      <option value="<=">&lt;=</option>
                      <option value="contains">contains</option>
                      <option value="is_empty">is_empty</option>
                    </select>
                  </label>
                  <label class="rd-field flex-1">
                    <span>Expected</span>
                    <input v-model="activeConfigStep.conditionValue" class="mono" @input="store.markConfigDirty(tabId)" />
                  </label>
                </div>
                <label class="rd-field">
                  <span>Message When False (Stop)</span>
                  <input v-model="activeConfigStep.conditionFailMessage" placeholder="Condition not met — pipeline stopped." @input="store.markConfigDirty(tabId)" />
                </label>
              </template>

              <!-- Manual Commit Config -->
              <template v-else-if="activeConfigStep.type === 'manual_commit'">
                <label class="rd-check">
                  <input v-model="activeConfigStep.requireCheckOnPrd" type="checkbox" @change="store.markConfigDirty(tabId)" />
                  <span>Require verification checkbox before Commit on PRD</span>
                </label>
              </template>

              <!-- Fallback button if user switches step type to import_file -->
              <template v-else>
                <button class="primary" @click="closeDrawer(); openImportModalForStep(activeConfigStep)">
                  Open Import Excel / CSV Wizard...
                </button>
              </template>
            </div>
            <div class="pm-footer">
              <div class="pm-foot-left">
                <button :disabled="activeConfigStepIndex <= 0" @click="moveStep(activeConfigStepIndex, -1)">
                  <AppIcon name="arrow-up" :size="12" /> Up
                </button>
                <button :disabled="activeConfigStepIndex >= st.draft.steps.length - 1" @click="moveStep(activeConfigStepIndex, 1)">
                  <AppIcon name="arrow-down" :size="12" /> Down
                </button>
                <button class="danger-btn" @click="deleteStep(activeConfigStepIndex)">Delete Step</button>
              </div>
              <button class="primary" @click="closeDrawer">Done</button>
            </div>
          </div>

          <!-- MODAL 2: PARAMETERS & PIPELINE INFO -->
          <div
            v-else-if="st.drawerMode === 'params'"
            v-draggable-modal.resizable
            class="pipe-modal pipe-modal-sm"
            role="dialog"
            aria-modal="true"
            aria-label="Pipeline Parameters"
          >
            <div class="modal-hdr">
              <span>Pipeline Info &amp; Parameters</span>
              <button class="pm-close" title="Close (Esc)" @click="closeDrawer">×</button>
            </div>
            <div class="rd-body">
              <label class="rd-field">
                <span>Pipeline Name</span>
                <input v-model="st.draft.name" @input="store.setPipelineName(tabId, st.draft.name)" />
              </label>
              <label class="rd-field">
                <span>Description</span>
                <input v-model="st.draft.description" placeholder="Optional description..." @input="store.markConfigDirty(tabId)" />
              </label>
              <div class="rd-divider"></div>
              <div class="rd-section-hdr">
                <span>Parameters ({{ st.draft.params.length }})</span>
                <button @click="addParam">+ Add Param</button>
              </div>
              <div v-if="!st.draft.params.length" class="sc-empty" style="padding: 8px 0;">
                No runtime parameters defined. Click <strong>+ Add Param</strong> to declare placeholders like <code>:PLANT</code>.
              </div>
              <div v-else class="param-editor-list">
                <div v-for="(p, pi) in st.draft.params" :key="pi" class="pe-row">
                  <input :value="p.key" class="mono" placeholder="KEY" @input="renameParamKey(pi, ($event.target as HTMLInputElement).value)" />
                  <input v-model="p.label" placeholder="Label" @input="store.markConfigDirty(tabId)" />
                  <select :value="p.kind" @change="handleParamKindChange(pi, ($event.target as HTMLSelectElement).value)">
                    <option value="string">string</option>
                    <option value="number">number</option>
                    <option value="csv_strings">csv_strings</option>
                    <option value="raw">raw</option>
                  </select>
                  <button class="danger-btn" @click="removeParam(pi)">×</button>
                </div>
              </div>
            </div>
            <div class="pm-footer">
              <span class="muted-txt" style="font-size: 11px;">Parameter inputs appear inline above the step list.</span>
              <button class="primary" @click="closeDrawer">Done</button>
            </div>
          </div>

          <!-- MODAL 3: ALL STATEMENTS -->
          <div
            v-else
            v-draggable-modal.resizable
            class="pipe-modal pipe-modal-lg"
            role="dialog"
            aria-modal="true"
            aria-label="All SQL Statements"
          >
            <div class="modal-hdr">
              <span>All Statements ({{ sqlSteps.length }})</span>
              <button class="pm-close" title="Close (Esc)" @click="closeDrawer">×</button>
            </div>
            <div class="rd-body">
              <div class="stmt-top-bar">
                <label class="rd-check">
                  <input :checked="st.previewResolvedSql" type="checkbox" @change="togglePreviewResolved" />
                  <span>Preview with Params</span>
                </label>
                <button class="primary" @click="copyAllStatements">Copy All SQL</button>
              </div>

              <div v-if="!sqlSteps.length" class="sc-empty">No SQL or PL/SQL steps in this pipeline yet.</div>

              <div v-for="entry in sqlSteps" :key="entry.step.id" class="stmt-card">
                <div class="stmt-head">
                  <div class="sc-left">
                    <span class="sc-idx mono">{{ entry.idx + 1 }}</span>
                    <span class="sc-type mono" :class="'ty-' + entry.step.type">{{ stepTypeLabel(entry.step.type) }}</span>
                    <span class="sc-name">{{ entry.step.name }}</span>
                  </div>
                  <button class="sc-icon-btn" title="Open Step Config" @click="openStepConfig(entry.step.id)"><AppIcon name="settings" :size="13" /></button>
                </div>

                <pre v-if="st.previewResolvedSql" class="sc-sql-pre mono">{{ st.renderedPreviews[entry.step.id] || entry.step.sql }}</pre>
                <template v-else>
                  <div v-if="st.draft.params.length" class="chip-row">
                    <button v-for="p in st.draft.params" :key="p.key" class="chip mono" @click="insertToken(entry.step, ':' + p.key)">
                      :{{ p.key }}
                    </button>
                  </div>
                  <textarea v-model="entry.step.sql" rows="6" class="mono sc-textarea" @input="store.markConfigDirty(tabId)"></textarea>
                </template>
              </div>
            </div>
            <div class="pm-footer">
              <span class="muted-txt" style="font-size: 11px;">Edits sync live with each step card.</span>
              <button class="primary" @click="closeDrawer">Close</button>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.pipe-window {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  background: var(--bg-surface);
  color: var(--text-primary);
}
.pipe-window button,
.pipe-window input,
.pipe-window select,
.pipe-window textarea {
  border-radius: 4px;
}
.pipe-window button:focus-visible,
.pipe-window input:focus-visible,
.pipe-window select:focus-visible,
.pipe-window textarea:focus-visible {
  outline: 1px solid var(--accent);
  outline-offset: 1px;
}

/* Empty landing state */
.empty-landing {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: var(--bg-surface);
}
.empty-card {
  max-width: 440px;
  width: 100%;
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  padding: 28px 24px;
  text-align: center;
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.1);
}
.empty-badge {
  display: inline-block;
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.08em;
  padding: 2px 8px;
  border-radius: 4px;
  background: var(--bg-selected);
  color: var(--accent);
  margin-bottom: 10px;
}
.empty-title {
  margin: 0 0 8px;
  font-size: 17px;
  font-weight: 600;
}
.empty-desc {
  margin: 0 0 18px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-muted);
}
.empty-actions {
  display: flex;
  justify-content: center;
  gap: 8px;
  margin-bottom: 12px;
}
.empty-btn {
  height: 28px;
  padding: 0 14px;
}
.empty-tpl-link {
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: 11px;
  cursor: pointer;
}
.empty-tpl-link:hover {
  text-decoration: underline;
}

/* Toolbar */
.pipe-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.pt-group {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
.pt-group > button,
.menu-anchor > button,
.pipe-toolbar select {
  height: 26px;
  padding: 0 10px;
}
.more-btn {
  width: 28px;
  padding: 0 !important;
  font-size: 14px;
  letter-spacing: 0.02em;
}
.icon-btn {
  width: 28px;
  min-width: 28px;
  padding: 0 !important;
  font-size: 13px;
}
.pt-select {
  min-width: 190px;
  max-width: 260px;
}
.btn-active {
  border-color: var(--accent) !important;
  color: var(--accent) !important;
}
.btn-dirty {
  border-color: var(--env-qas-fg) !important;
  color: var(--env-qas-fg) !important;
}
.danger-btn {
  color: var(--danger);
  border-color: var(--danger);
}
.commit-btn {
  color: var(--env-dev-fg);
  background: var(--env-dev-bg);
  border-color: var(--env-dev-fg);
  font-weight: 600;
}

/* Dropdown menus */
.menu-anchor {
  position: relative;
}
.pop-menu {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  z-index: var(--z-dropdown, 120);
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 5px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.22);
  padding: 4px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pop-wide {
  width: 325px;
  overflow: hidden;
}
.pop-right {
  left: auto;
  right: 0;
  width: 205px;
}
.pop-menu .pop-item {
  width: 100%;
  border: none;
  background: transparent;
  display: flex;
  align-items: flex-start;
  justify-content: flex-start;
  gap: 10px;
  padding: 6px 10px;
  text-align: left;
  height: auto;
  line-height: 1.35;
  border-radius: 4px;
  white-space: normal;
  box-sizing: border-box;
}
.pop-menu .sc-type {
  min-width: 58px;
  text-align: center;
  margin-top: 1px;
}
.pop-menu .pop-item:hover {
  background: var(--bg-subtle);
}
.pop-item-txt {
  display: flex;
  flex-direction: column;
  gap: 1px;
  flex: 1;
  min-width: 0;
}
.pop-item-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}
.pop-item-desc {
  font-size: 11px;
  color: var(--text-muted);
  white-space: normal;
  word-break: break-word;
}
.pop-menu .pop-item-sm {
  width: 100%;
  border: none;
  background: transparent;
  display: flex;
  align-items: center;
  justify-content: flex-start;
  text-align: left;
  padding: 6px 10px;
  height: auto;
  line-height: 1.35;
  border-radius: 4px;
  font-size: 11px;
  color: var(--text-primary);
}
.pop-menu .pop-item-sm:hover:not(:disabled) {
  background: var(--bg-subtle);
}
.pop-menu .pop-danger {
  color: var(--danger);
}
.pop-sep {
  border-top: 1px solid var(--border-color);
  margin: 2px 4px;
}

/* Inline parameters */
.pipe-params {
  padding: 8px 12px;
  background: var(--bg-subbar);
  border-bottom: 1px solid var(--border-color);
}
.pp-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
  gap: 8px;
}
.pp-item {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}
.pp-label {
  display: flex;
  justify-content: space-between;
  gap: 6px;
  font-size: 11px;
  color: var(--text-muted);
}
.pp-key {
  color: var(--accent);
}
.pp-input {
  width: 100%;
  height: 26px;
  padding: 2px 8px;
}

/* Workspace body */
.pipe-body {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
  display: flex;
}
.pipe-list-scroll {
  flex: 1;
  min-width: 0;
  overflow-y: auto;
  padding: 12px 14px;
}
.pipe-hint {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--text-muted);
  margin-bottom: 10px;
}
.steps-empty {
  border: 1px dashed var(--border-color);
  border-radius: 5px;
  padding: 28px 18px;
  text-align: center;
  font-size: 12px;
  color: var(--text-muted);
  background: var(--bg-subbar);
}
.pipe-steps {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

/* Rounded Step Cards */
.step-card {
  border: 1px solid var(--border-color);
  border-radius: 5px;
  background: var(--bg-surface);
  overflow: hidden;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.08);
  transition: border-color 0.15s ease, box-shadow 0.15s ease, opacity 0.15s ease;
}
.step-card:hover {
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.12);
}
.step-card.st-paused {
  border-color: var(--env-qas-fg);
}
.step-card.st-error {
  border-color: var(--danger);
}
.step-card.cfg-selected {
  border-color: var(--accent);
}
.step-card.disabled {
  opacity: 0.58;
}
.step-card.is-dragging {
  opacity: 0.42;
}
.step-card.drop-before {
  border-top: 2px solid var(--accent);
}
.step-card.drop-after {
  border-bottom: 2px solid var(--accent);
}
.sc-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 12px;
  cursor: pointer;
  background: var(--bg-surface);
  user-select: none;
}
.sc-head.open,
.sc-head:hover {
  background: var(--bg-chrome);
}
.sc-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.drag-handle {
  cursor: grab;
  color: var(--text-muted);
  font-size: 13px;
  line-height: 1;
  padding: 2px 2px;
  opacity: 0.6;
  flex-shrink: 0;
}
.sc-head:hover .drag-handle {
  opacity: 1;
}
.sc-idx {
  width: 22px;
  height: 22px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-subtle);
  border-radius: 5px;
  font-weight: 600;
  flex-shrink: 0;
}
.sc-type {
  padding: 2px 6px;
  border-radius: 4px;
  font-size: 10px;
  font-weight: 700;
  flex-shrink: 0;
}
.ty-select { background: var(--bg-selected); color: var(--accent); }
.ty-import_file { background: var(--env-qas-bg); color: var(--env-qas-fg); }
.ty-export { background: var(--env-dev-bg); color: var(--env-dev-fg); }
.ty-batch_export { background: #e6f4ea; color: #137333; }
[data-color-scheme='dark'] .ty-batch_export { background: #1d3525; color: #81c995; }
.ty-dml { background: var(--env-prd-bg); color: var(--env-prd-fg); }
.ty-plsql { background: var(--bg-subtle); color: var(--text-primary); }
.ty-condition { background: var(--bg-selected); color: var(--env-dev-fg); }
.ty-manual_commit { background: var(--env-qas-bg); color: var(--env-qas-fg); }

.sc-title-wrap { min-width: 0; }
.sc-name {
  font-weight: 600;
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sc-sub {
  font-size: 11px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sc-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.sc-badge {
  padding: 2px 7px;
  border-radius: 4px;
  font-size: 11px;
  background: var(--bg-subtle);
  color: var(--text-muted);
}
.bg-running { color: var(--accent); }
.bg-done { color: var(--env-dev-fg); background: var(--env-dev-bg); }
.bg-paused { color: var(--env-qas-fg); background: var(--env-qas-bg); }
.bg-stopped, .bg-error, .bg-rolled_back { color: var(--env-prd-fg); background: var(--env-prd-bg); }
.sc-icon-btn {
  padding: 2px 6px;
  height: 24px;
}
.sc-chev {
  width: 12px;
  text-align: center;
  color: var(--text-muted);
}

/* Progress bar */
.sc-progress-track {
  height: 3px;
  width: 100%;
  background: var(--bg-subtle);
  position: relative;
  overflow: hidden;
}
.sc-progress-fill { height: 100%; width: 0; transition: width 0.2s ease; }
.sc-progress-fill.running {
  width: 45%;
  position: absolute;
  left: -45%;
  background: var(--accent);
  animation: pipe-indet 1.1s linear infinite;
}
.sc-progress-fill.done { width: 100%; background: var(--accent-lime); }
.sc-progress-fill.paused { width: 100%; background: var(--warning); }
.sc-progress-fill.stopped, .sc-progress-fill.error, .sc-progress-fill.rolled_back {
  width: 100%;
  background: var(--danger);
}
@keyframes pipe-indet {
  0% { left: -45%; }
  100% { left: 100%; }
}

/* Inline body */
.sc-body {
  border-top: 1px solid var(--border-color);
  background: var(--bg-surface);
}
.sc-empty { padding: 10px 12px; font-size: 11px; color: var(--text-muted); }
.sc-error {
  padding: 10px 12px;
  font-size: 11px;
  color: var(--danger);
  background: var(--danger-bg);
  white-space: pre-wrap;
}
.sc-import-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  font-size: 11px;
  background: var(--bg-subbar);
  border-bottom: 1px solid var(--border-color);
}
.sc-grid-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 6px 10px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.sc-pill-group { display: flex; gap: 4px; }
.sc-pill-group button.active {
  background: var(--accent-btn);
  color: var(--accent-text);
  border-color: var(--accent-btn);
}
.sc-filter { width: 170px; height: 24px; padding: 2px 8px; }
.sc-table-wrap { max-height: 250px; overflow: auto; }
.sc-table { width: 100%; border-collapse: collapse; font-size: 11px; }
.sc-table th {
  position: sticky;
  top: 0;
  text-align: left;
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  white-space: nowrap;
}
.sc-table td {
  padding: 4px 8px;
  border-bottom: 1px solid var(--border-color);
  white-space: nowrap;
}
.col-excluded { opacity: 0.4; text-decoration: line-through; }
.col-num { width: 34px; color: var(--text-muted); }
.cell-null { color: var(--text-muted); font-style: italic; }
.cell-changed { background: var(--env-qas-bg); }
.val-old { text-decoration: line-through; color: var(--text-muted); }
.val-arr { color: var(--text-muted); }
.val-new { color: var(--env-dev-fg); font-weight: 600; }
.txt-danger { color: var(--danger); }
.sc-export-row {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 12px;
  font-size: 11px;
}
.link-btn {
  border: none;
  background: transparent;
  color: var(--accent);
  text-decoration: underline;
  cursor: pointer;
  padding: 0;
}
.sc-dml-box, .sc-manual-box {
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.sc-dml-meta { display: flex; justify-content: space-between; font-size: 11px; }
.sc-sql-pre {
  margin: 0;
  padding: 8px 10px;
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  border-radius: 5px;
  font-size: 11px;
  overflow-x: auto;
  white-space: pre-wrap;
}
.sc-callout { padding: 8px 10px; border-radius: 4px; font-size: 11px; }
.sc-callout.warn {
  background: var(--env-qas-bg);
  border: 1px solid var(--env-qas-fg);
  color: var(--text-primary);
}
.sc-callout.info {
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  color: var(--text-muted);
}
.sc-quick-wrap { border: 1px solid var(--border-color); border-radius: 4px; overflow: hidden; }
.sc-quick-toggle {
  width: 100%;
  height: auto;
  border: none;
  border-radius: 0 !important;
  background: var(--bg-chrome);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px;
  text-align: left;
  line-height: 1.3;
}
.sc-quick-body {
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  border-top: 1px solid var(--border-color);
}
.sc-quick-row { display: flex; gap: 6px; }
.sc-textarea {
  width: 100%;
  padding: 7px 8px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  font-size: 11px;
  resize: vertical;
}
.sc-decision-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--border-color);
}
.sc-decision-btns { display: flex; gap: 6px; }
.sc-check, .rd-check, .rd-inline-check {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  cursor: pointer;
}
.muted-txt { color: var(--text-muted); }

/* Draggable Modals (Config / Params / All Statements) */
.pipe-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal, 300);
  background: rgba(0, 0, 0, 0.36);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 18px;
}
.pipe-modal {
  max-width: 100%;
  max-height: 84vh;
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.32);
}
.pipe-modal-sm { width: 580px; }
.pipe-modal-md { width: 680px; }
.pipe-modal-lg { width: 780px; }
.modal-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 12px;
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  border-bottom: 1px solid var(--sb-border);
  font-size: 12px;
  font-weight: 600;
  flex-shrink: 0;
}
.pm-title-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.pm-close {
  border: none;
  background: transparent;
  color: var(--sb-text);
  font-size: 16px;
  width: 24px;
  height: 24px;
  padding: 0;
}
.pm-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 14px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  flex-shrink: 0;
}
.pm-foot-left {
  display: flex;
  gap: 6px;
}
.rd-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 14px;
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.rd-section-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
  font-size: 12px;
}
.rd-field { display: flex; flex-direction: column; gap: 4px; font-size: 11px; }
.rd-field input, .rd-field select { height: 26px; padding: 2px 7px; }
.rd-row { display: flex; align-items: flex-end; gap: 8px; }
.flex-1 { flex: 1; min-width: 0; }
.rd-divider { border-top: 1px solid var(--border-color); margin: 4px 0; }
.chip-row { display: flex; flex-wrap: wrap; gap: 4px; }
.chip { padding: 1px 6px; font-size: 10px; color: var(--accent); }
.param-editor-list { display: flex; flex-direction: column; gap: 5px; }
.pe-row { display: grid; grid-template-columns: 105px 1fr 90px 26px; gap: 4px; }
.stmt-top-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 8px;
  border-bottom: 1px solid var(--border-color);
}
.stmt-card {
  border: 1px solid var(--border-color);
  background: var(--bg-surface);
  border-radius: 5px;
  padding: 9px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.stmt-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.be-res { display: flex; flex-direction: column; }
.be-summary-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 7px 10px;
  background: var(--bg-subbar);
  border-bottom: 1px solid var(--border-color);
  font-size: 11px;
}
.be-files { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; min-width: 0; }
.be-stats { display: flex; align-items: center; gap: 10px; font-size: 11px; }
.be-ok { color: var(--env-dev-fg); font-weight: 600; }
.be-err { color: var(--danger); font-weight: 600; }
.be-badge {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 3px;
  font-size: 10px;
  font-weight: 600;
}
.be-st-ok { background: var(--env-dev-bg); color: var(--env-dev-fg); }
.be-st-empty { background: var(--bg-subtle); color: var(--text-muted); }
.be-st-error { background: var(--env-prd-bg); color: var(--danger); }
.be-st-cancelled { background: var(--env-qas-bg); color: var(--env-qas-fg); }
.be-qf-link { margin-right: 8px; }
.sc-sql-details {
  border-top: 1px solid var(--border-color);
  background: var(--bg-surface);
}
.sc-sql-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
  background: var(--bg-chrome);
  cursor: pointer;
  user-select: none;
  list-style: none;
}
.sc-sql-summary::-webkit-details-marker { display: none; }
.sc-sql-summary:hover { color: var(--text-primary); }
.sc-sql-copy-btn,
.be-sql-btn {
  height: 20px;
  padding: 0 7px;
  font-size: 10px;
  border-radius: 3px;
  border: 1px solid var(--border-color);
  background: var(--bg-surface);
  color: var(--text-primary);
  cursor: pointer;
}
.sc-sql-copy-btn:hover,
.be-sql-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}
.be-sql-btn.active {
  background: var(--accent-btn);
  border-color: var(--accent-btn);
  color: var(--accent-text);
}
.be-sql-row td {
  padding: 6px 10px 8px;
  background: var(--bg-chrome);
}
.be-item-sql-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
  font-size: 11px;
}
.be-item-sql {
  max-height: 220px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
