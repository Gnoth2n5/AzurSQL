import { defineStore } from 'pinia'
import { reactive, ref } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type BatchExportProgressEvent,
  type BatchExportResult,
  type CellValue,
  type ColumnMeta,
  type ImportPreviewResult,
  type PipelineDefinition,
  type PipelineStep
} from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useToastStore } from './toastStore'
import { useDialogStore } from './dialogStore'

export type StepRunStatus =
  | 'idle'
  | 'running'
  | 'done'
  | 'paused'
  | 'stopped'
  | 'rolled_back'
  | 'skipped'
  | 'error'

export interface StepRuntimeState {
  status: StepRunStatus
  elapsedMs: number
  metric: string
  error: string
  columns: ColumnMeta[]
  rows: CellValue[][]
  hasMore: boolean
  resultId: string
  exportPath: string
  exportedRows: number
  rowsAffected: number
  importedRows: number
  extractedPreview: string
  dbmsOutput: string[]
  conditionActual: string
  conditionPassed: boolean | null
  renderedSql: string
  batchResult: BatchExportResult | null
}

export interface PipelineTabState {
  tabId: string
  selectedId: string
  hasActivePipeline: boolean
  draft: PipelineDefinition
  paramValues: Record<string, string>
  dirtyConfig: boolean
  running: boolean
  paused: boolean
  cancelRequested: boolean
  lastMode: 'none' | 'run' | 'dry'
  totalElapsedMs: number
  stepRuntime: Record<string, StepRuntimeState>
  importPreviews: Record<string, ImportPreviewResult>
  expanded: Record<string, boolean>
  drawerOpen: boolean
  drawerMode: 'config' | 'statements' | 'params'
  configStepId: string | null
  previewResolvedSql: boolean
  renderedPreviews: Record<string, string>
  afterGridMode: 'diff' | 'after' | 'before'
  afterFilter: string
  quickSqlOpen: boolean
  quickSqlText: string
  quickSqlRunning: boolean
  quickSqlError: string
  quickSqlCols: ColumnMeta[]
  quickSqlRows: CellValue[][]
  prdConfirmed: boolean
}

function cloneDef(def: PipelineDefinition): PipelineDefinition {
  return {
    id: def.id,
    name: def.name,
    description: def.description || '',
    updatedAt: def.updatedAt || '',
    params: (def.params || []).map((p) => ({ ...p })),
    steps: (def.steps || []).map((s) => ({
      ...s,
      importColumns: s.importColumns ? s.importColumns.map((c) => ({ ...c })) : undefined
    }))
  }
}

function createBlankDefinition(name = 'Untitled Pipeline'): PipelineDefinition {
  return {
    id: '',
    name,
    description: '',
    params: [],
    steps: []
  }
}

function emptyStepRuntime(): StepRuntimeState {
  return {
    status: 'idle',
    elapsedMs: 0,
    metric: '',
    error: '',
    columns: [],
    rows: [],
    hasMore: false,
    resultId: '',
    exportPath: '',
    exportedRows: 0,
    rowsAffected: 0,
    importedRows: 0,
    extractedPreview: '',
    dbmsOutput: [],
    conditionActual: '',
    conditionPassed: null,
    renderedSql: '',
    batchResult: null
  }
}

function initParamValues(def: PipelineDefinition): Record<string, string> {
  const out: Record<string, string> = {}
  for (const p of def.params || []) {
    out[p.key] = p.defaultValue ?? ''
  }
  return out
}

export const usePipelineStore = defineStore('pipeline', () => {
  const connStore = useConnectionStore()
  const toast = useToastStore()
  const dialog = useDialogStore()

  const definitions = ref<PipelineDefinition[]>([])
  const loaded = ref(false)
  const tabsMap = reactive<Record<string, PipelineTabState>>({})

  function ensureTabState(tabId: string): PipelineTabState {
    if (!tabsMap[tabId]) {
      const existing = definitions.value[0]
      const seed = existing ? cloneDef(existing) : createBlankDefinition()
      tabsMap[tabId] = {
        tabId,
        selectedId: existing ? seed.id : '',
        hasActivePipeline: Boolean(existing),
        draft: seed,
        paramValues: initParamValues(seed),
        dirtyConfig: false,
        running: false,
        paused: false,
        cancelRequested: false,
        lastMode: 'none',
        totalElapsedMs: 0,
        stepRuntime: {},
        importPreviews: {},
        expanded: {},
        drawerOpen: false,
        drawerMode: 'config',
        configStepId: seed.steps[0]?.id ?? null,
        previewResolvedSql: false,
        renderedPreviews: {},
        afterGridMode: 'diff',
        afterFilter: '',
        quickSqlOpen: false,
        quickSqlText: '',
        quickSqlRunning: false,
        quickSqlError: '',
        quickSqlCols: [],
        quickSqlRows: [],
        prdConfirmed: false
      }
    }
    return tabsMap[tabId]
  }

  function updateTabTitle(tabId: string, name: string) {
    const tab = connStore.tabs.find((t) => t.tabId === tabId)
    if (tab) {
      const short = name.trim() || 'Task Pipeline'
      tab.title = short.length > 26 ? short.slice(0, 25) + '…' : short
    }
  }

  async function loadDefinitions(force = false) {
    if (!isWailsRuntime()) {
      loaded.value = true
      return
    }
    if (loaded.value && !force) return
    try {
      const res = await azurApi.listPipelines()
      definitions.value = res.pipelines || []
      loaded.value = true
      if (res.warnings?.length) {
        toast.warn(`Skipped ${res.warnings.length} invalid pipeline file(s). Check log for details.`)
      }
    } catch (e) {
      toast.error('Failed to load pipelines: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function openPipelineTab(pipelineId?: string) {
    const prevProfileId = connStore.activeTab?.session?.profileId ?? null
    await loadDefinitions()
    const tab = connStore.createPipelineTab('Task Pipeline')
    const st = ensureTabState(tab.tabId)
    const target =
      (pipelineId ? definitions.value.find((d) => d.id === pipelineId) : undefined) ||
      definitions.value[0]
    if (target) {
      applyDefinitionToTab(st, target)
    } else {
      st.hasActivePipeline = false
      st.selectedId = ''
      st.draft = createBlankDefinition()
      updateTabTitle(tab.tabId, 'Task Pipeline')
    }
    if (prevProfileId) {
      connStore.switchActiveTabProfile(prevProfileId).catch(() => {})
    }
    return tab
  }

  function applyDefinitionToTab(st: PipelineTabState, def: PipelineDefinition) {
    st.selectedId = def.id
    st.hasActivePipeline = true
    st.draft = cloneDef(def)
    st.paramValues = initParamValues(st.draft)
    st.dirtyConfig = false
    st.configStepId = st.draft.steps[0]?.id ?? null
    st.renderedPreviews = {}
    st.importPreviews = {}
    resetRuntime(st.tabId)
    updateTabTitle(st.tabId, st.draft.name)
  }

  function selectPipeline(tabId: string, defId: string) {
    const st = ensureTabState(tabId)
    if (st.running) {
      toast.warn('Wait for the current run to finish before switching pipelines.')
      return
    }
    const found = definitions.value.find((d) => d.id === defId)
    if (!found) return
    applyDefinitionToTab(st, found)
  }

  function markConfigDirty(tabId: string) {
    const st = ensureTabState(tabId)
    st.dirtyConfig = true
  }

  function setPipelineName(tabId: string, name: string) {
    const st = ensureTabState(tabId)
    st.draft.name = name
    st.dirtyConfig = true
    updateTabTitle(tabId, name.trim() || 'Task Pipeline')
  }

  async function renameCurrentPipeline(tabId: string) {
    const st = ensureTabState(tabId)
    if (!st.hasActivePipeline || st.running) return
    const next = await dialog.prompt({
      title: 'Rename Pipeline',
      message: 'Enter a name for this pipeline:',
      defaultValue: st.draft.name || '',
      placeholder: 'e.g. Daily Inventory Export',
      confirmLabel: 'Rename'
    })
    if (!next || !next.trim()) return
    setPipelineName(tabId, next.trim())
  }

  function reorderStep(tabId: string, fromIdx: number, toIdx: number) {
    const st = ensureTabState(tabId)
    if (st.running) return
    const steps = st.draft.steps
    if (fromIdx < 0 || fromIdx >= steps.length || toIdx < 0 || toIdx >= steps.length || fromIdx === toIdx) {
      return
    }
    const [moved] = steps.splice(fromIdx, 1)
    steps.splice(toIdx, 0, moved)
    st.dirtyConfig = true
  }

  function resetRuntime(tabId: string) {
    const st = ensureTabState(tabId)
    st.running = false
    st.paused = false
    st.cancelRequested = false
    st.lastMode = 'none'
    st.totalElapsedMs = 0
    st.stepRuntime = {}
    st.expanded = {}
    st.quickSqlError = ''
    st.quickSqlCols = []
    st.quickSqlRows = []
    st.prdConfirmed = false
  }

  async function saveCurrentPipeline(tabId: string): Promise<boolean> {
    const st = ensureTabState(tabId)
    if (!st.hasActivePipeline) return false
    if (!st.draft.name.trim()) {
      const chosen = await dialog.prompt({
        title: 'Save Pipeline',
        message: 'Enter a name for this pipeline before saving:',
        defaultValue: '',
        placeholder: 'e.g. Daily Inventory Export',
        confirmLabel: 'Save'
      })
      if (!chosen || !chosen.trim()) return false
      st.draft.name = chosen.trim()
      updateTabTitle(tabId, st.draft.name)
    }
    if (!isWailsRuntime()) {
      toast.info('Saved locally (preview mode).')
      st.dirtyConfig = false
      return true
    }
    try {
      const saved = await azurApi.savePipeline(cloneDef(st.draft))
      st.selectedId = saved.id
      st.draft = cloneDef(saved)
      st.dirtyConfig = false
      updateTabTitle(tabId, saved.name)
      const idx = definitions.value.findIndex((d) => d.id === saved.id)
      if (idx >= 0) definitions.value[idx] = saved
      else definitions.value.push(saved)
      definitions.value.sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()))
      toast.success(`Saved pipeline "${saved.name}".`)
      return true
    } catch (e) {
      toast.error('Save pipeline failed: ' + (e instanceof Error ? e.message : String(e)))
      return false
    }
  }

  async function startBlankPipeline(tabId: string) {
    const st = ensureTabState(tabId)
    if (st.running) return
    const name = await dialog.prompt({
      title: 'New Blank Pipeline',
      message: 'Enter a name for the new pipeline:',
      defaultValue: 'My Pipeline',
      confirmLabel: 'Create'
    })
    if (!name || !name.trim()) return
    const fresh = createBlankDefinition(name.trim())
    st.selectedId = ''
    st.hasActivePipeline = true
    st.draft = fresh
    st.paramValues = {}
    st.dirtyConfig = true
    st.configStepId = null
    st.drawerOpen = false
    st.importPreviews = {}
    resetRuntime(tabId)
    updateTabTitle(tabId, fresh.name)
  }

  async function loadStarterTemplate(tabId: string) {
    const st = ensureTabState(tabId)
    if (st.running) return
    try {
      const tpl = await azurApi.getStarterTemplate()
      tpl.id = ''
      st.selectedId = ''
      st.hasActivePipeline = true
      st.draft = cloneDef(tpl)
      st.paramValues = initParamValues(st.draft)
      st.dirtyConfig = true
      st.configStepId = st.draft.steps[0]?.id ?? null
      st.importPreviews = {}
      resetRuntime(tabId)
      updateTabTitle(tabId, st.draft.name)
      toast.info('Loaded CR starter template (not yet saved to disk).')
    } catch (e) {
      toast.error('Failed to load template: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function deleteCurrentPipeline(tabId: string) {
    const st = ensureTabState(tabId)
    if (!st.selectedId) return
    const ok = await dialog.confirm({
      title: 'Delete Task Pipeline',
      message: `Delete pipeline "${st.draft.name}" from disk?`,
      confirmLabel: 'Delete',
      tone: 'danger'
    })
    if (!ok) return
    try {
      await azurApi.deletePipeline(st.selectedId)
      definitions.value = definitions.value.filter((d) => d.id !== st.selectedId)
      if (definitions.value[0]) {
        applyDefinitionToTab(st, definitions.value[0])
      } else {
        st.hasActivePipeline = false
        st.selectedId = ''
        st.draft = createBlankDefinition()
        st.dirtyConfig = false
        st.drawerOpen = false
        resetRuntime(tabId)
        updateTabTitle(tabId, 'Task Pipeline')
      }
      toast.info('Pipeline deleted.')
    } catch (e) {
      toast.error('Delete pipeline failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function importPipeline(tabId: string) {
    const st = ensureTabState(tabId)
    try {
      const imported = await azurApi.importPipelineJSON()
      if (!imported || !imported.name) return
      await loadDefinitions(true)
      applyDefinitionToTab(st, imported)
      toast.success(`Imported pipeline "${imported.name}".`)
    } catch (e) {
      toast.error('Import pipeline failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function exportPipeline(tabId: string) {
    const st = ensureTabState(tabId)
    if (!st.hasActivePipeline) return
    try {
      const path = await azurApi.exportPipelineJSON(cloneDef(st.draft))
      if (path) {
        toast.success(`Exported pipeline JSON to ${path}`)
      }
    } catch (e) {
      toast.error('Export pipeline failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  function findPriorSelectStep(steps: PipelineStep[], beforeIdx: number, sourceStepId?: string): PipelineStep | null {
    if (sourceStepId) {
      const hit = steps.slice(0, beforeIdx).find((s) => s.id === sourceStepId && s.type === 'select')
      if (hit) return hit
    }
    for (let i = beforeIdx - 1; i >= 0; i--) {
      if (steps[i].type === 'select') return steps[i]
    }
    return null
  }

  async function refreshPreviewStatements(tabId: string) {
    const st = ensureTabState(tabId)
    if (!isWailsRuntime()) return
    const next: Record<string, string> = {}
    for (const step of st.draft.steps) {
      if (step.type !== 'select' && step.type !== 'batch_export' && step.type !== 'dml' && step.type !== 'plsql') continue
      try {
        next[step.id] = await azurApi.renderPipelineSQL(step.sql || '', st.draft.params, st.paramValues)
      } catch (e) {
        next[step.id] = `-- Parameter error: ${e instanceof Error ? e.message : String(e)}`
      }
    }
    st.renderedPreviews = next
  }

  function buildExportTokenValues(
    tabId: string,
    paramValues: Record<string, string>,
    tableName?: string
  ): Record<string, string> {
    const out: Record<string, string> = {}
    const sess = connStore.tabs.find((t) => t.tabId === tabId)?.session
    if (sess?.profileName) {
      out.CONN = sess.profileName
      out.CONNECTION = sess.profileName
    }
    if (sess?.envTag) out.ENV = sess.envTag
    const schema = sess?.actualUser || sess?.username || ''
    if (schema) {
      out.SCHEMA = schema
      out.OWNER = schema
      out.USER = schema
    }
    const dbName = sess?.actualDb || sess?.database || ''
    if (dbName) {
      out.DB = dbName
      out.DATABASE = dbName
    }
    if (tableName && tableName.trim()) {
      out.TABLE = tableName.trim()
    }
    for (const [k, v] of Object.entries(paramValues || {})) {
      out[k] = v
    }
    return out
  }

  async function runPipeline(tabId: string, dryRun: boolean) {
    const st = ensureTabState(tabId)
    if (st.running || !st.hasActivePipeline) return
    if (st.draft.steps.length === 0) {
      toast.warn('Add at least one step before running.')
      return
    }

    const tab = connStore.tabs.find((t) => t.tabId === tabId)
    const needsDb = st.draft.steps.some(
      (s) =>
        s.enabled &&
        (s.type === 'select' ||
          s.type === 'batch_export' ||
          s.type === 'dml' ||
          s.type === 'plsql' ||
          (s.type === 'import_file' && s.importTargetMode !== 'param'))
    )
    if (needsDb && (!tab || tab.session?.status !== 'connected')) {
      toast.warn('Connect this tab to an Oracle database before running the pipeline.')
      return
    }

    if (needsDb && connStore.settings.sessionMode === 'single') {
      const otherDirty = connStore.tabs.find((t) => t.tabId !== tabId && t.session?.dirtyTx)
      if (otherDirty) {
        await dialog.alert({
          title: 'Uncommitted Transaction Detected',
          message: `Single-session mode is active and "${otherDirty.title}" has uncommitted changes. Commit or rollback that tab before running this pipeline.`,
          tone: 'warn'
        })
        return
      }
    }

    resetRuntime(tabId)
    st.running = true
    st.lastMode = dryRun ? 'dry' : 'run'
    const runStart = performance.now()
    let hasExecutedAutoRollbackDml = false
    if (isWailsRuntime()) {
      azurApi.logClientEvent('INFO', 'PIPELINE', dryRun ? 'Dry-run started' : 'Run started', `name=${st.draft.name} steps=${st.draft.steps.length}`).catch(() => {})
    }

    const steps = st.draft.steps
    const getRT = (stepId: string): StepRuntimeState => {
      if (!st.stepRuntime[stepId]) {
        st.stepRuntime[stepId] = emptyStepRuntime()
      }
      return st.stepRuntime[stepId]
    }

    const skipRemaining = (fromIdx: number, reason: string) => {
      for (let k = fromIdx; k < steps.length; k++) {
        const rt = getRT(steps[k].id)
        rt.status = 'skipped'
        rt.metric = reason
      }
    }

    const maybeAutoRollback = async (errMsg: string) => {
      if (!hasExecutedAutoRollbackDml) return
      const curTab = connStore.tabs.find((t) => t.tabId === tabId)
      if (!curTab?.session?.dirtyTx) return
      try {
        const info = await azurApi.rollbackTab(tabId)
        connStore.updateTabSession(info)
        toast.warn(`Step failed — transaction automatically rolled back. (${errMsg})`)
      } catch (rbErr) {
        toast.error('Auto-rollback failed: ' + (rbErr instanceof Error ? rbErr.message : String(rbErr)))
      }
    }

    try {
      for (let i = 0; i < steps.length; i++) {
        if (st.cancelRequested) {
          skipRemaining(i, 'Cancelled')
          await maybeAutoRollback('Cancelled by user')
          toast.warn('Pipeline execution cancelled.')
          break
        }

        const step = steps[i]
        const rt = getRT(step.id)

        if (!step.enabled) {
          rt.status = 'skipped'
          rt.metric = 'Disabled'
          continue
        }

        rt.status = 'running'
        rt.error = ''
        const stepStart = performance.now()

        if (step.type === 'select') {
          const rendered = await azurApi.renderPipelineSQL(step.sql || '', st.draft.params, st.paramValues)
          rt.renderedSql = rendered
          const resp = await azurApi.executeSQL({
            tabId,
            sql: rendered,
            selectedText: '',
            cursorLine: 1,
            cursorCol: 1,
            autoSelect: false,
            pageSize: 200
          })
          rt.elapsedMs = Math.round(performance.now() - stepStart)
          const res0 = resp.results?.[0]
          if (!res0) throw new Error(`Step "${step.name}" returned no result set.`)
          if (res0.error) {
            if (step.continueOnError) {
              rt.status = 'error'
              rt.error = res0.error
              rt.metric = 'Error (continued)'
              st.expanded[step.id] = true
              continue
            }
            throw new Error(res0.error)
          }
          rt.columns = res0.columns || []
          rt.rows = res0.rows || []
          rt.hasMore = Boolean(res0.hasMore)
          rt.resultId = res0.resultId || ''

          if (step.stopIfEmpty && rt.rows.length === 0) {
            rt.status = 'stopped'
            rt.metric = `0 rows · ${rt.elapsedMs}ms`
            st.expanded[step.id] = true
            skipRemaining(i + 1, 'Skipped (0 rows)')
            toast.warn(`"${step.name}" returned 0 rows — pipeline stopped safely.`)
            break
          }

          rt.status = 'done'
          rt.metric = `${rt.rows.length}${rt.hasMore ? '+' : ''} rows · ${rt.elapsedMs}ms`
        } else if (step.type === 'import_file') {
          const mode: 'table' | 'param' = step.importTargetMode === 'param' ? 'param' : 'table'
          const dupMode = step.importDuplicateMode || 'normal'
          const buildReq = {
            filePath: step.importFilePath || '',
            sheetName: step.importSheet || '',
            delimiter: step.importDelimiter || ',',
            hasHeader: step.importHasHeader !== false,
            trimValues: step.importTrimValues !== false,
            skipEmptyLines: true,
            targetMode: mode,
            targetOwner: step.importTargetOwner || tab?.session?.username || '',
            targetTable: step.importTargetTable || '',
            duplicateMode: dupMode,
            batchSize: step.importBatchSize || (dupMode === 'normal' ? 500 : 100),
            columns: step.importColumns || []
          }
          if (!dryRun && mode === 'table' && dupMode === 'normal' && isWailsRuntime()) {
            const res = await azurApi.executeBulkImport({
              tabId,
              build: buildReq,
              beforeMode: 'keep',
              commitAfterImport: false
            })
            if (tab?.session && Boolean(tab.session.dirtyTx) !== Boolean(res.dirtyTx)) {
              connStore.updateTabSession({ ...tab.session, dirtyTx: res.dirtyTx })
            }
            if (res.cancelled) {
              throw new Error('Import cancelled by user.')
            }
            if (step.autoRollback && res.insertedRows > 0) {
              hasExecutedAutoRollbackDml = true
            }
            rt.importedRows = res.insertedRows
            rt.elapsedMs = res.elapsedMs || Math.round(performance.now() - stepStart)
            rt.status = 'done'
            rt.metric = `${res.insertedRows} inserted · ${rt.elapsedMs}ms`
            continue
          }
          const built = await azurApi.buildImportBatches(buildReq)
          if (mode === 'param') {
            const pKey = (step.importTargetParam || 'IMPORT_KEYS').trim().toUpperCase()
            st.paramValues[pKey] = built.extractedValues || ''
            if (!st.draft.params.some((p) => p.key.toUpperCase() === pKey)) {
              st.draft.params.push({
                key: pKey,
                label: pKey,
                kind: 'csv_strings',
                defaultValue: ''
              })
            }
            rt.importedRows = built.extractedCount || 0
            rt.extractedPreview = built.extractedValues || ''
            rt.elapsedMs = Math.round(performance.now() - stepStart)
            rt.status = 'done'
            rt.metric = `${rt.importedRows} values → :${pKey}`
          } else {
            const batches = built.batches || []
            if (dryRun) {
              rt.importedRows = built.totalRows
              rt.elapsedMs = Math.round(performance.now() - stepStart)
              rt.status = 'done'
              rt.metric = `Dry-run: ${built.totalRows} rows / ${batches.length} batch(es)`
              st.expanded[step.id] = true
            } else {
              for (const sqlBatch of batches) {
                if (st.cancelRequested) {
                  throw new Error('Import cancelled by user.')
                }
                const resp = await azurApi.executeSQL({
                  tabId,
                  sql: sqlBatch,
                  selectedText: '',
                  cursorLine: 1,
                  cursorCol: 1,
                  autoSelect: false,
                  pageSize: 50
                })
                const res0 = resp.results?.[0]
                if (res0?.error) throw new Error(res0.error)
                if (resp.dirtyTx && tab?.session && !tab.session.dirtyTx) {
                  connStore.updateTabSession({ ...tab.session, dirtyTx: true })
                }
                if (step.autoRollback) {
                  hasExecutedAutoRollbackDml = true
                }
              }
              rt.importedRows = built.totalRows
              rt.elapsedMs = Math.round(performance.now() - stepStart)
              rt.status = 'done'
              rt.metric = `${built.totalRows} inserted · ${rt.elapsedMs}ms`
            }
          }
        } else if (step.type === 'export') {
          const srcStep = findPriorSelectStep(steps, i, step.sourceStepId)
          if (!srcStep) throw new Error(`Export step "${step.name}" requires an earlier SELECT step.`)
          const srcRT = getRT(srcStep.id)
          if (srcStep.continueOnError && (srcRT.status === 'error' || srcRT.columns.length === 0)) {
            rt.status = 'skipped'
            rt.metric = 'Skipped (source error)'
            continue
          }
          if (srcRT.columns.length === 0) {
            throw new Error(`Source step "${srcStep.name}" has no columns to export.`)
          }
          const outPath = await azurApi.prepareExportPath(
            step.exportTemplate || 'EXPORT_{{date}}.xlsx',
            step.exportDir || '',
            buildExportTokenValues(tabId, st.paramValues, srcStep.name)
          )
          rt.exportPath = outPath
          if (dryRun) {
            rt.elapsedMs = Math.round(performance.now() - stepStart)
            rt.status = 'done'
            rt.metric = 'Preview path'
            st.expanded[step.id] = true
          } else {
            const singleFmt: 'xlsx' | 'csv' | 'sql' =
              step.exportFormat === 'csv' || step.exportFormat === 'sql' ? step.exportFormat : 'xlsx'
            const summary = await azurApi.exportResult({
              filePath: outPath,
              format: singleFmt,
              tableName: srcStep.name.replace(/\s+/g, '_').toUpperCase(),
              resultId: srcRT.resultId,
              streamAll: Boolean(srcRT.hasMore && srcRT.resultId),
              columns: srcRT.columns,
              rows: srcRT.rows
            })
            srcRT.hasMore = false
            rt.exportedRows = summary.rowCount
            rt.elapsedMs = Math.round(performance.now() - stepStart)
            rt.status = 'done'
            rt.metric = `${summary.rowCount} rows · .${summary.format}`
          }
        } else if (step.type === 'batch_export') {
          const rendered = await azurApi.renderPipelineSQL(step.sql || '', st.draft.params, st.paramValues)
          rt.renderedSql = rendered
          const fmt: 'xlsx' | 'sql' | 'both' =
            step.exportFormat === 'sql' || step.exportFormat === 'both' ? step.exportFormat : 'xlsx'
          const fileMode: 'combined' | 'per_query' =
            step.batchFileMode === 'per_query' ? 'per_query' : 'combined'
          const basePath = await azurApi.prepareExportPath(
            step.exportTemplate || 'BATCH_{{date}}_{{time}}',
            step.exportDir || '',
            buildExportTokenValues(tabId, st.paramValues)
          )
          rt.exportPath = basePath
          if (dryRun) {
            rt.elapsedMs = Math.round(performance.now() - stepStart)
            rt.status = 'done'
            rt.metric = `Dry-run (${fileMode === 'per_query' ? 'per query' : 'combined'} · ${fmt})`
            st.expanded[step.id] = true
            continue
          }
          const offProgress = azurApi.onEvent('batch-export:progress', (raw) => {
            const ev = raw as BatchExportProgressEvent | undefined
            if (!ev || ev.tabId !== tabId) return
            rt.metric = `${ev.current}/${ev.total} · ${ev.name}`
          })
          try {
            const res = await azurApi.executeBatchExport({
              tabId,
              sql: rendered,
              format: fmt,
              fileMode,
              basePath,
              continueOnError: step.continueOnError !== false,
              skipEmpty: step.skipEmpty !== false
            })
            rt.batchResult = res
            rt.exportPath = res.primaryFiles?.[0] || res.outputDir
            rt.exportedRows = res.totalRows
            rt.elapsedMs = res.totalElapsedMs || Math.round(performance.now() - stepStart)
            st.expanded[step.id] = true
            if (res.cancelled) {
              throw new Error('Batch export cancelled by user.')
            }
            if (step.continueOnError === false && res.errorCount > 0) {
              const firstErr = res.items.find((it) => it.status === 'error')?.error || 'Batch export failed.'
              rt.status = 'error'
              rt.error = firstErr
              throw new Error(firstErr)
            }
            rt.status = 'done'
            rt.metric = `${res.successCount}/${res.totalQueries} OK${res.errorCount ? ` · ${res.errorCount} err` : ''} · ${res.totalRows} rows`
          } finally {
            offProgress()
          }
        } else if (step.type === 'dml') {
          if (dryRun) {
            rt.status = 'skipped'
            rt.metric = 'Dry-run skip'
            continue
          }
          const rendered = await azurApi.renderPipelineSQL(step.sql || '', st.draft.params, st.paramValues)
          rt.renderedSql = rendered
          if (step.unsafeGuard) {
            const chk = await azurApi.checkPipelineUnsafeDML(rendered)
            if (chk.unsafe) {
              throw new Error(chk.reason || 'DML statement blocked by Unsafe DML Guard.')
            }
          }
          const resp = await azurApi.executeSQL({
            tabId,
            sql: rendered,
            selectedText: '',
            cursorLine: 1,
            cursorCol: 1,
            autoSelect: false,
            pageSize: 100
          })
          rt.elapsedMs = Math.round(performance.now() - stepStart)
          const res0 = resp.results?.[0]
          if (res0?.error) throw new Error(res0.error)
          if (resp.dirtyTx && tab?.session && !tab.session.dirtyTx) {
            connStore.updateTabSession({ ...tab.session, dirtyTx: true })
          }
          if (step.autoRollback) {
            hasExecutedAutoRollbackDml = true
          }
          rt.rowsAffected = res0?.rowsAffected ?? 0
          rt.status = 'done'
          rt.metric = `${rt.rowsAffected} affected · ${rt.elapsedMs}ms`
        } else if (step.type === 'plsql') {
          if (dryRun) {
            rt.status = 'skipped'
            rt.metric = 'Dry-run skip'
            continue
          }
          const rendered = await azurApi.renderPipelineSQL(step.sql || '', st.draft.params, st.paramValues)
          rt.renderedSql = rendered
          const resp = await azurApi.executeSQL({
            tabId,
            sql: rendered,
            selectedText: '',
            cursorLine: 1,
            cursorCol: 1,
            autoSelect: false,
            pageSize: 50,
            enableDbmsOutput: step.enableDbmsOutput !== false
          })
          rt.elapsedMs = Math.round(performance.now() - stepStart)
          const res0 = resp.results?.[0]
          if (res0?.error) throw new Error(res0.error)
          if (resp.dirtyTx && tab?.session && !tab.session.dirtyTx) {
            connStore.updateTabSession({ ...tab.session, dirtyTx: true })
          }
          if (step.autoRollback) {
            hasExecutedAutoRollbackDml = true
          }
          rt.dbmsOutput = resp.dbmsOutput || []
          rt.status = 'done'
          rt.metric = rt.dbmsOutput.length
            ? `OK · ${rt.dbmsOutput.length} output line(s)`
            : `OK · ${rt.elapsedMs}ms`
        } else if (step.type === 'condition') {
          const srcId = step.conditionSourceStepId || (i > 0 ? steps[i - 1].id : '')
          const srcRT = srcId ? getRT(srcId) : null
          const metric = step.conditionMetric || 'rowCount'
          let actual = ''
          if (srcRT) {
            if (metric === 'rowCount') actual = String(srcRT.rows.length)
            else if (metric === 'rowsAffected') actual = String(srcRT.rowsAffected)
            else if (metric === 'importedRows') actual = String(srcRT.importedRows)
            else if (metric === 'firstCell') actual = srcRT.rows[0]?.[0]?.isNull ? '' : (srcRT.rows[0]?.[0]?.text ?? '')
          }
          const op = step.conditionOperator || '>'
          const exp = step.conditionValue ?? '0'
          const passed = await azurApi.evaluateCondition(actual, op, exp)
          rt.conditionActual = actual
          rt.conditionPassed = passed
          rt.elapsedMs = Math.round(performance.now() - stepStart)
          if (!passed) {
            rt.status = 'stopped'
            rt.metric = `False (${actual} ${op} ${exp})`
            st.expanded[step.id] = true
            skipRemaining(i + 1, 'Skipped (condition false)')
            toast.warn(step.conditionFailMessage || `Condition "${step.name}" evaluated to false — pipeline stopped.`)
            break
          }
          rt.status = 'done'
          rt.metric = `True (${actual} ${op} ${exp})`
        } else if (step.type === 'manual_commit') {
          if (dryRun) {
            rt.status = 'skipped'
            rt.metric = 'Dry-run skip'
            toast.success('Dry-run completed — no database changes were made.')
            continue
          }
          rt.status = 'paused'
          rt.metric = 'PAUSED — Review'
          st.paused = true
          st.expanded[step.id] = true
          const afterStep = findPriorSelectStep(steps, i)
          if (afterStep) {
            st.expanded[afterStep.id] = true
            st.afterGridMode = 'diff'
          }
          toast.warn('Pipeline paused before Commit. Review the results, then Commit or Rollback.')
          break
        }
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      const runningStep = steps.find((s) => st.stepRuntime[s.id]?.status === 'running')
      if (runningStep) {
        const rt = getRT(runningStep.id)
        rt.status = 'error'
        rt.error = msg
        rt.metric = 'Error'
        st.expanded[runningStep.id] = true
        const rIdx = steps.indexOf(runningStep)
        skipRemaining(rIdx + 1, 'Skipped (error)')
      }
      await maybeAutoRollback(msg)
      if (isWailsRuntime()) {
        azurApi.logClientEvent('ERROR', 'PIPELINE', 'Pipeline failed', `name=${st.draft.name} err=${msg}`).catch(() => {})
      }
      toast.error('Pipeline failed: ' + msg)
    } finally {
      st.running = false
      st.totalElapsedMs = Math.round(performance.now() - runStart)
    }
  }

  function syncExternalTxChange(tabId: string, dirtyTx: boolean) {
    const st = tabsMap[tabId]
    if (!st || dirtyTx || !st.paused) return
    st.paused = false
    const manualStep = st.draft.steps.find((s) => s.type === 'manual_commit')
    if (manualStep && st.stepRuntime[manualStep.id]) {
      st.stepRuntime[manualStep.id].status = 'done'
      st.stepRuntime[manualStep.id].metric = 'Resolved (TX closed)'
    }
  }

  async function runQuickCheck(tabId: string) {
    const st = ensureTabState(tabId)
    const sqlText = st.quickSqlText.trim()
    if (!sqlText) {
      st.quickSqlError = 'Enter a SELECT query first.'
      return
    }
    const tab = connStore.tabs.find((t) => t.tabId === tabId)
    if (!tab || tab.session?.status !== 'connected') {
      st.quickSqlError = 'Tab is not connected to Oracle.'
      return
    }
    st.quickSqlRunning = true
    st.quickSqlError = ''
    st.quickSqlCols = []
    st.quickSqlRows = []
    try {
      await azurApi.validateQuickCheckSQL(sqlText)
      const rendered = await azurApi.renderPipelineSQL(sqlText, st.draft.params, st.paramValues)
      const resp = await azurApi.executeSQL({
        tabId,
        sql: rendered,
        selectedText: '',
        cursorLine: 1,
        cursorCol: 1,
        autoSelect: false,
        pageSize: 100
      })
      const res0 = resp.results?.[0]
      if (!res0) throw new Error('No result returned.')
      if (res0.error) throw new Error(res0.error)
      st.quickSqlCols = res0.columns || []
      st.quickSqlRows = res0.rows || []
    } catch (e) {
      st.quickSqlError = e instanceof Error ? e.message : String(e)
    } finally {
      st.quickSqlRunning = false
    }
  }

  function cancelTab(tabId: string) {
    const st = tabsMap[tabId]
    if (!st || !st.running) return
    st.cancelRequested = true
    azurApi.cancelImport(tabId).catch(() => {})
    azurApi.cancelTab(tabId).catch(() => {})
  }

  function isTabRunning(tabId: string): boolean {
    return Boolean(tabsMap[tabId]?.running)
  }

  function isTabDirtyConfig(tabId: string): boolean {
    return Boolean(tabsMap[tabId]?.hasActivePipeline && tabsMap[tabId]?.dirtyConfig)
  }

  function removeTabState(tabId: string) {
    delete tabsMap[tabId]
  }

  return {
    definitions,
    loaded,
    tabsMap,
    ensureTabState,
    loadDefinitions,
    openPipelineTab,
    selectPipeline,
    markConfigDirty,
    setPipelineName,
    renameCurrentPipeline,
    reorderStep,
    resetRuntime,
    saveCurrentPipeline,
    startBlankPipeline,
    loadStarterTemplate,
    deleteCurrentPipeline,
    importPipeline,
    exportPipeline,
    refreshPreviewStatements,
    runPipeline,
    syncExternalTxChange,
    runQuickCheck,
    cancelTab,
    isTabRunning,
    isTabDirtyConfig,
    removeTabState
  }
})
