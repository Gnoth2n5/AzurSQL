import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type ColumnDetail,
  type ImportColumnMap,
  type ImportPreviewResult,
  type PipelineStep
} from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useWorkspaceStore } from './workspaceStore'
import { useToastStore } from './toastStore'
import { useDialogStore } from './dialogStore'

export type ImportModalMode = 'standalone' | 'pipeline_step'

export interface ImportStepPatch {
  importFilePath: string
  importSheet: string
  importDelimiter: string
  importHasHeader: boolean
  importTrimValues: boolean
  importTargetMode: 'table' | 'param'
  importTargetOwner: string
  importTargetTable: string
  importTargetParam: string
  importDuplicateMode: 'normal' | 'overwrite' | 'ignore'
  importBatchSize: number
  importColumns: ImportColumnMap[]
}

function mapOracleType(oracleType: string): 'VARCHAR2' | 'NUMBER' | 'DATE' {
  const up = (oracleType || '').toUpperCase()
  if (up.includes('NUMBER') || up.includes('INT') || up.includes('FLOAT') || up.includes('DEC')) {
    return 'NUMBER'
  }
  if (up.includes('DATE') || up.includes('TIMESTAMP')) {
    return 'DATE'
  }
  return 'VARCHAR2'
}

export const useImportStore = defineStore('importer', () => {
  const connStore = useConnectionStore()
  const workspace = useWorkspaceStore()
  const toast = useToastStore()
  const dialog = useDialogStore()

  const open = ref(false)
  const mode = ref<ImportModalMode>('standalone')
  const title = ref('Import Data (Excel / CSV)')
  const activeStepTab = ref<'source' | 'target'>('source')

  const filePath = ref('')
  const sheetName = ref('')
  const delimiter = ref(',')
  const hasHeader = ref(true)
  const trimValues = ref(true)
  const skipEmptyLines = ref(true)
  const startRow = ref<number>(0)
  const endRow = ref<number>(0)

  const targetMode = ref<'table' | 'param'>('table')
  const targetOwner = ref('')
  const targetTable = ref('')
  const targetParam = ref('IMPORT_KEYS')
  const duplicateMode = ref<'normal' | 'overwrite' | 'ignore'>('normal')
  const batchSize = ref(100)
  const deleteBeforeInsert = ref(false)
  const truncateBeforeInsert = ref(false)
  const commitAfterImport = ref(false)

  const columns = ref<ImportColumnMap[]>([])
  const preview = ref<ImportPreviewResult | null>(null)
  const tableColumns = ref<ColumnDetail[]>([])

  const loadingPreview = ref(false)
  const loadingTableCols = ref(false)
  const importing = ref(false)
  const cancelRequested = ref(false)
  const statusText = ref('')
  const errorText = ref('')

  let applyCallback: ((patch: ImportStepPatch, prev: ImportPreviewResult | null) => void) | null = null

  function logClient(level: 'INFO' | 'WARN' | 'ERROR', msg: string, detail = '') {
    if (isWailsRuntime()) {
      azurApi.logClientEvent(level, 'IMPORT', msg, detail).catch(() => {})
    }
  }

  function setDeleteBefore(v: boolean) {
    deleteBeforeInsert.value = v
    if (v) truncateBeforeInsert.value = false
  }

  function setTruncateBefore(v: boolean) {
    truncateBeforeInsert.value = v
    if (v) deleteBeforeInsert.value = false
  }

  function resetCommon() {
    activeStepTab.value = 'source'
    errorText.value = ''
    statusText.value = ''
    loadingPreview.value = false
    loadingTableCols.value = false
    importing.value = false
    cancelRequested.value = false
    tableColumns.value = []
  }

  function openStandalone(opts?: { owner?: string; tableName?: string }) {
    resetCommon()
    applyCallback = null
    mode.value = 'standalone'
    title.value = opts?.tableName
      ? `Import Data — ${opts.owner ? opts.owner + '.' : ''}${opts.tableName}`
      : 'Import Data (Excel / CSV)'
    targetMode.value = 'table'
    targetOwner.value = opts?.owner || connStore.activeTab?.session?.username || ''
    targetTable.value = opts?.tableName || ''
    duplicateMode.value = 'normal'
    deleteBeforeInsert.value = false
    truncateBeforeInsert.value = false
    commitAfterImport.value = false
    startRow.value = 0
    endRow.value = 0
    open.value = true
    if (opts?.tableName && connStore.activeTab?.session?.status === 'connected') {
      void loadOracleTableColumns()
    }
  }

  function openForPipelineStep(
    step: PipelineStep,
    existingPreview: ImportPreviewResult | null,
    onApply: (patch: ImportStepPatch, prev: ImportPreviewResult | null) => void
  ) {
    resetCommon()
    mode.value = 'pipeline_step'
    title.value = `Configure Import Step — ${step.name}`
    applyCallback = onApply

    filePath.value = step.importFilePath || ''
    sheetName.value = step.importSheet || ''
    delimiter.value = step.importDelimiter || ','
    hasHeader.value = step.importHasHeader !== false
    trimValues.value = step.importTrimValues !== false
    skipEmptyLines.value = true
    startRow.value = 0
    endRow.value = 0

    targetMode.value = step.importTargetMode === 'param' ? 'param' : 'table'
    targetOwner.value = step.importTargetOwner || connStore.activeTab?.session?.username || ''
    targetTable.value = step.importTargetTable || ''
    targetParam.value = step.importTargetParam || 'IMPORT_KEYS'
    duplicateMode.value = step.importDuplicateMode || 'normal'
    batchSize.value = step.importBatchSize || 100
    deleteBeforeInsert.value = false
    truncateBeforeInsert.value = false
    commitAfterImport.value = false

    columns.value = (step.importColumns || []).map((c) => ({ ...c }))
    preview.value = existingPreview
    open.value = true

    if (filePath.value && !preview.value) {
      void refreshPreview(columns.value.length === 0)
    }
    if (targetTable.value && connStore.activeTab?.session?.status === 'connected') {
      void loadOracleTableColumns()
    }
  }

  function close() {
    if (importing.value) return
    open.value = false
    applyCallback = null
  }

  async function browseFile() {
    try {
      const chosen = await azurApi.chooseImportFile()
      if (!chosen) return
      filePath.value = chosen
      sheetName.value = ''
      columns.value = []
      await refreshPreview(true)
    } catch (e) {
      errorText.value = e instanceof Error ? e.message : String(e)
    }
  }

  async function refreshPreview(resetColumns = false) {
    if (!filePath.value.trim()) {
      errorText.value = 'Choose an Excel or CSV file first.'
      return
    }
    loadingPreview.value = true
    errorText.value = ''
    try {
      const res = await azurApi.previewImportFile({
        filePath: filePath.value,
        sheetName: sheetName.value,
        delimiter: delimiter.value,
        hasHeader: hasHeader.value,
        skipEmptyLines: skipEmptyLines.value,
        maxRows: 10
      })
      preview.value = res
      if (res.activeSheet && !sheetName.value) {
        sheetName.value = res.activeSheet
      }
      if (resetColumns || columns.value.length === 0) {
        columns.value = res.suggestedColumns.map((c) => ({ ...c }))
        autoMatchColumns()
      }
      statusText.value = `Preview loaded: ${res.rows.length} of ${res.totalRows} row(s).`
    } catch (e) {
      errorText.value = e instanceof Error ? e.message : String(e)
    } finally {
      loadingPreview.value = false
    }
  }

  function autoMatchColumns() {
    if (!tableColumns.value.length || !columns.value.length) return
    const byName = new Map<string, ColumnDetail>()
    for (const tc of tableColumns.value) {
      byName.set(tc.columnName.toUpperCase(), tc)
    }
    for (const col of columns.value) {
      const hit =
        byName.get((col.targetColumn || '').toUpperCase()) ||
        byName.get((col.sourceName || '').toUpperCase())
      if (hit) {
        col.targetColumn = hit.columnName
        col.dataType = mapOracleType(hit.dataType)
        col.isKey = Boolean(hit.isPk)
      }
    }
  }

  async function loadOracleTableColumns() {
    const tab = connStore.activeTab
    if (!tab || tab.session?.status !== 'connected') {
      errorText.value = 'Connect the active tab to Oracle to load table columns.'
      return
    }
    let owner = targetOwner.value.trim().toUpperCase()
    let tbl = targetTable.value.trim().toUpperCase()
    if (!tbl) return
    if (tbl.includes('.') && !owner) {
      const parts = tbl.split('.')
      owner = parts[0]
      tbl = parts[1]
      targetOwner.value = owner
      targetTable.value = tbl
    }
    loadingTableCols.value = true
    errorText.value = ''
    try {
      const cols = await azurApi.listTableColumns(tab.tabId, owner || tab.session.username, tbl)
      tableColumns.value = cols || []
      autoMatchColumns()
      statusText.value = `Loaded ${tableColumns.value.length} column(s) from ${owner ? owner + '.' : ''}${tbl}.`
    } catch (e) {
      errorText.value = 'Load columns failed: ' + (e instanceof Error ? e.message : String(e))
    } finally {
      loadingTableCols.value = false
    }
  }

  function buildRequest() {
    return {
      filePath: filePath.value,
      sheetName: sheetName.value,
      delimiter: delimiter.value,
      hasHeader: hasHeader.value,
      trimValues: trimValues.value,
      skipEmptyLines: skipEmptyLines.value,
      startRow: startRow.value > 0 ? startRow.value : 0,
      endRow: endRow.value > 0 ? endRow.value : 0,
      targetMode: targetMode.value,
      targetOwner: targetOwner.value,
      targetTable: targetTable.value,
      duplicateMode: duplicateMode.value,
      batchSize: batchSize.value || 100,
      columns: columns.value.map((c) => ({ ...c }))
    }
  }

  function applyToPipelineStep() {
    if (!applyCallback) return
    applyCallback(
      {
        importFilePath: filePath.value,
        importSheet: sheetName.value,
        importDelimiter: delimiter.value,
        importHasHeader: hasHeader.value,
        importTrimValues: trimValues.value,
        importTargetMode: targetMode.value,
        importTargetOwner: targetOwner.value,
        importTargetTable: targetTable.value,
        importTargetParam: targetParam.value.trim().toUpperCase() || 'IMPORT_KEYS',
        importDuplicateMode: duplicateMode.value,
        importBatchSize: batchSize.value || 100,
        importColumns: columns.value.map((c) => ({ ...c }))
      },
      preview.value
    )
    open.value = false
    applyCallback = null
  }

  function cancelImport() {
    if (!importing.value) return
    cancelRequested.value = true
    statusText.value = 'Cancelling import...'
    const tabId = connStore.activeTab?.tabId
    if (tabId && isWailsRuntime()) {
      azurApi.cancelTab(tabId).catch(() => {})
    }
    logClient('WARN', 'Import cancel requested', `table=${targetOwner.value}.${targetTable.value}`)
  }

  async function importToScript() {
    errorText.value = ''
    try {
      const built = await azurApi.buildImportBatches(buildRequest())
      const fullTarget = targetOwner.value.trim() && !targetTable.value.includes('.')
        ? `${targetOwner.value.trim().toUpperCase()}.${targetTable.value.trim().toUpperCase()}`
        : targetTable.value.trim().toUpperCase()
      const header = `-- Imported ${built.totalRows} row(s) into ${fullTarget} (mode=${duplicateMode.value}) from ${filePath.value}\n\n`
      const script = header + (built.batches || []).map((b) => b + ';').join('\n\n')
      workspace.openSqlInNewTab(`Import_${targetTable.value || 'script'}.sql`, script, false)
      logClient('INFO', 'Generated SQL import script', `target=${fullTarget} dupMode=${duplicateMode.value} rows=${built.totalRows} batches=${built.batches?.length || 0}`)
      toast.success(`Generated SQL script for ${built.totalRows} row(s).`)
      open.value = false
    } catch (e) {
      errorText.value = e instanceof Error ? e.message : String(e)
      logClient('ERROR', 'Generate SQL import script failed', errorText.value)
    }
  }

  async function executeImportNow() {
    const tab = connStore.activeTab
    if (!tab || tab.session?.status !== 'connected') {
      errorText.value = 'Active tab must be connected to Oracle before importing.'
      return
    }
    errorText.value = ''
    cancelRequested.value = false
    const fullTarget = targetOwner.value.trim() && !targetTable.value.includes('.')
      ? `${targetOwner.value.trim().toUpperCase()}.${targetTable.value.trim().toUpperCase()}`
      : targetTable.value.trim().toUpperCase()

    if (truncateBeforeInsert.value) {
      const ok = await dialog.confirm({
        title: 'Confirm TRUNCATE Table',
        message: `TRUNCATE TABLE ${fullTarget} removes ALL rows immediately and AUTO-COMMITS in Oracle (cannot be rolled back). Continue?`,
        confirmLabel: 'Truncate & Import',
        tone: 'danger'
      })
      if (!ok) return
    } else if (deleteBeforeInsert.value) {
      const ok = await dialog.confirm({
        title: 'Confirm Delete Before Import',
        message: `Execute DELETE FROM ${fullTarget} before inserting rows?`,
        confirmLabel: 'Delete & Import',
        tone: 'danger'
      })
      if (!ok) return
    }

    const env = (tab.session.envTag || '').toUpperCase()
    if (commitAfterImport.value && (env === 'PRD' || env === 'QAS')) {
      const ok = await dialog.confirm({
        title: `Auto-Commit on ${env}`,
        message: `Import will automatically COMMIT into ${fullTarget} on ${env}. Continue?`,
        confirmLabel: 'Import & Commit',
        tone: env === 'PRD' ? 'danger' : 'warn'
      })
      if (!ok) return
    }

    importing.value = true
    const startedAt = performance.now()
    try {
      const built = await azurApi.buildImportBatches(buildRequest())
      const batches = built.batches || []
      if (batches.length === 0) {
        statusText.value = 'No non-empty rows found to import.'
        logClient('WARN', 'Import skipped (0 rows)', `target=${fullTarget} file=${filePath.value}`)
        return
      }

      logClient(
        'INFO',
        'Import started',
        `target=${fullTarget} env=${env} file=${filePath.value} dupMode=${duplicateMode.value} rows=${built.totalRows} batches=${batches.length} truncate=${truncateBeforeInsert.value} delete=${deleteBeforeInsert.value} commit=${commitAfterImport.value}`
      )

      if (truncateBeforeInsert.value) {
        statusText.value = `Truncating ${fullTarget}...`
        const trResp = await azurApi.executeSQL({
          tabId: tab.tabId,
          sql: `TRUNCATE TABLE ${fullTarget}`,
          selectedText: '',
          cursorLine: 1,
          cursorCol: 1,
          autoSelect: false,
          pageSize: 50
        })
        if (trResp.results?.[0]?.error) {
          throw new Error(`TRUNCATE failed: ${trResp.results[0].error}`)
        }
        logClient('WARN', 'Executed TRUNCATE TABLE', `target=${fullTarget}`)
      } else if (deleteBeforeInsert.value) {
        statusText.value = `Deleting existing rows from ${fullTarget}...`
        const delResp = await azurApi.executeSQL({
          tabId: tab.tabId,
          sql: `DELETE FROM ${fullTarget}`,
          selectedText: '',
          cursorLine: 1,
          cursorCol: 1,
          autoSelect: false,
          pageSize: 50
        })
        if (delResp.results?.[0]?.error) {
          throw new Error(`DELETE failed: ${delResp.results[0].error}`)
        }
        logClient('WARN', 'Executed DELETE FROM', `target=${fullTarget}`)
      }

      for (let i = 0; i < batches.length; i++) {
        if (cancelRequested.value) {
          statusText.value = `Cancelled at batch ${i} / ${batches.length}.`
          logClient('WARN', 'Import cancelled', `target=${fullTarget} completedBatches=${i}/${batches.length}`)
          toast.warn(`Import cancelled at batch ${i} / ${batches.length}. Existing uncommitted work can be rolled back (Shift+F10).`)
          return
        }
        statusText.value = `Importing batch ${i + 1} / ${batches.length} (${duplicateMode.value})...`
        const resp = await azurApi.executeSQL({
          tabId: tab.tabId,
          sql: batches[i],
          selectedText: '',
          cursorLine: 1,
          cursorCol: 1,
          autoSelect: false,
          pageSize: 50
        })
        if (cancelRequested.value) {
          statusText.value = `Cancelled during batch ${i + 1} / ${batches.length}.`
          logClient('WARN', 'Import cancelled mid-batch', `target=${fullTarget} batch=${i + 1}/${batches.length}`)
          toast.warn('Import cancelled.')
          return
        }
        if (resp.results?.[0]?.error) {
          throw new Error(`Batch ${i + 1} failed: ${resp.results[0].error}`)
        }
        if (resp.dirtyTx && tab.session) {
          connStore.updateTabSession({ ...tab.session, dirtyTx: true })
        }
      }

      const elapsedMs = Math.round(performance.now() - startedAt)
      if (commitAfterImport.value && isWailsRuntime()) {
        const info = await azurApi.commitTab(tab.tabId)
        connStore.updateTabSession(info)
        logClient('INFO', 'Import completed & committed', `target=${fullTarget} rows=${built.totalRows} elapsedMs=${elapsedMs}`)
        toast.success(`Imported & committed ${built.totalRows} row(s) into ${fullTarget}.`)
      } else {
        logClient('INFO', 'Import completed (uncommitted)', `target=${fullTarget} rows=${built.totalRows} elapsedMs=${elapsedMs}`)
        toast.success(`Imported ${built.totalRows} row(s) into ${fullTarget} (uncommitted — F10 to Commit).`)
      }
      open.value = false
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      errorText.value = msg
      logClient('ERROR', 'Import failed', `target=${fullTarget} err=${msg}`)
      toast.error('Import failed: ' + msg)
    } finally {
      importing.value = false
    }
  }

  return {
    open,
    mode,
    title,
    activeStepTab,
    filePath,
    sheetName,
    delimiter,
    hasHeader,
    trimValues,
    skipEmptyLines,
    startRow,
    endRow,
    targetMode,
    targetOwner,
    targetTable,
    targetParam,
    duplicateMode,
    batchSize,
    deleteBeforeInsert,
    truncateBeforeInsert,
    commitAfterImport,
    columns,
    preview,
    tableColumns,
    loadingPreview,
    loadingTableCols,
    importing,
    cancelRequested,
    statusText,
    errorText,
    openStandalone,
    openForPipelineStep,
    close,
    browseFile,
    refreshPreview,
    loadOracleTableColumns,
    autoMatchColumns,
    setDeleteBefore,
    setTruncateBefore,
    cancelImport,
    applyToPipelineStep,
    importToScript,
    executeImportNow
  }
})
