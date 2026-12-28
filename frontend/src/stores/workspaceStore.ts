import { defineStore } from 'pinia'
import { reactive } from 'vue'
import { azurApi, isWailsRuntime, type QueryResultSet } from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useToastStore } from './toastStore'
import { useDialogStore } from './dialogStore'
import { formatOracleSql } from '../components/editor/sqlFormatter'

export interface SqlEditorSnapshot {
  text: string
  selectedText: string
  cursorLine: number
  cursorCol: number
}

export interface SqlTabRuntime {
  tabId: string
  sqlText: string
  savedSqlText: string
  filePath: string
  cursorLine: number
  cursorCol: number
  autoSelect: boolean
  enableDbmsOutput: boolean
  running: boolean
  progressCount: number
  totalElapsedMs: number
  results: QueryResultSet[]
  dbmsOutput: string[]
  activeResultIdx: number // -1 = Output/Stats tab, -2 = DBMS_OUTPUT tab
  errorText: string
}

export interface EditorActionsProvider {
  formatSql: () => void
  toggleComment: () => void
  triggerSuggest?: () => void
  pasteAsInList?: (quoteStrings?: boolean) => void
}

function matchesEnvGuard(mode: string | undefined, envTag: string | undefined): boolean {
  const m = (mode || '').trim().toLowerCase()
  const env = (envTag || '').trim().toUpperCase()
  if (m === 'all' || m === 'always') return true
  if (m === 'qas_prd') return env === 'QAS' || env === 'PRD'
  if (m === 'prd') return env === 'PRD'
  return false
}

function cursorToOffset(sql: string, line: number, col: number): number {
  let curLine = 1
  let i = 0
  while (i < sql.length && curLine < line) {
    if (sql[i] === '\n') curLine++
    i++
  }
  return Math.min(sql.length, i + Math.max(0, col - 1))
}

function extractStatementAtCursor(sql: string, cursorLine: number, cursorCol: number): string {
  const offset = cursorToOffset(sql, cursorLine, cursorCol)
  const ranges: Array<{ start: number; end: number }> = []
  let segStart = 0
  let i = 0
  while (i < sql.length) {
    const ch = sql[i]
    const next = sql[i + 1]
    if (ch === '-' && next === '-') {
      i += 2
      while (i < sql.length && sql[i] !== '\n') i++
      continue
    }
    if (ch === '/' && next === '*') {
      i += 2
      while (i < sql.length && !(sql[i] === '*' && sql[i + 1] === '/')) i++
      i = Math.min(sql.length, i + 2)
      continue
    }
    if (ch === "'") {
      i++
      while (i < sql.length) {
        if (sql[i] === "'") {
          if (sql[i + 1] === "'") {
            i += 2
            continue
          }
          i++
          break
        }
        i++
      }
      continue
    }
    if (ch === ';') {
      ranges.push({ start: segStart, end: i })
      segStart = i + 1
    }
    i++
  }
  if (segStart < sql.length) {
    ranges.push({ start: segStart, end: sql.length })
  }
  const hit = ranges.find((r) => offset >= r.start && offset <= r.end && sql.slice(r.start, r.end).trim() !== '')
  if (hit) return sql.slice(hit.start, hit.end)
  for (let k = ranges.length - 1; k >= 0; k--) {
    if (ranges[k].end <= offset) {
      const txt = sql.slice(ranges[k].start, ranges[k].end)
      if (txt.trim() !== '') return txt
    }
  }
  const first = ranges.find((r) => sql.slice(r.start, r.end).trim() !== '')
  return first ? sql.slice(first.start, first.end) : sql
}

export const useWorkspaceStore = defineStore('workspace', () => {
  const connStore = useConnectionStore()
  const toast = useToastStore()
  const dialog = useDialogStore()
  const stateMap = reactive<Record<string, SqlTabRuntime>>({})
  const snapshotProviders = new Map<string, () => SqlEditorSnapshot>()
  const editorActionProviders = new Map<string, EditorActionsProvider>()
  let eventHooked = false

  function registerSnapshotProvider(tabId: string, fn: () => SqlEditorSnapshot) {
    snapshotProviders.set(tabId, fn)
  }

  function unregisterSnapshotProvider(tabId: string) {
    snapshotProviders.delete(tabId)
  }

  function registerEditorActions(tabId: string, actions: EditorActionsProvider) {
    editorActionProviders.set(tabId, actions)
  }

  function unregisterEditorActions(tabId: string) {
    editorActionProviders.delete(tabId)
  }

  function formatTabEditor(tabId: string) {
    editorActionProviders.get(tabId)?.formatSql()
  }

  function toggleCommentTabEditor(tabId: string) {
    editorActionProviders.get(tabId)?.toggleComment()
  }

  function triggerSuggestTabEditor(tabId: string) {
    editorActionProviders.get(tabId)?.triggerSuggest?.()
  }

  function pasteAsInTabEditor(tabId: string, quoteStrings = true) {
    editorActionProviders.get(tabId)?.pasteAsInList?.(quoteStrings)
  }

  function getTabSelectedText(tabId: string): string {
    return snapshotProviders.get(tabId)?.().selectedText ?? ''
  }

  function getTabEditorSnapshot(tabId: string): SqlEditorSnapshot | null {
    return snapshotProviders.get(tabId)?.() ?? null
  }

  function ensureTabState(tabId: string): SqlTabRuntime {
    if (!stateMap[tabId]) {
      const initialSql = '-- Press F8 to execute statement at cursor\nSELECT USER, SYSDATE FROM DUAL;\n'
      stateMap[tabId] = {
        tabId,
        sqlText: initialSql,
        savedSqlText: initialSql,
        filePath: '',
        cursorLine: 2,
        cursorCol: 1,
        autoSelect: connStore.settings.autoSelectDefault,
        enableDbmsOutput: connStore.settings.dbmsOutputDefault,
        running: false,
        progressCount: 0,
        totalElapsedMs: 0,
        results: [],
        dbmsOutput: [],
        activeResultIdx: 0,
        errorText: ''
      }
    }
    return stateMap[tabId]
  }

  function isSqlDirty(st: SqlTabRuntime): boolean {
    return st.sqlText !== st.savedSqlText
  }

  function removeTabState(tabId: string) {
    delete stateMap[tabId]
  }

  function hookProgressEvents() {
    if (eventHooked || !isWailsRuntime()) return
    eventHooked = true
    azurApi.onEvent('query:progress', (payload) => {
      const p = payload as { tabId: string; totalFetched: number }
      if (stateMap[p.tabId]) {
        stateMap[p.tabId].progressCount = p.totalFetched
      }
    })
  }

  async function executeTab(tabId: string, selectedTextOverride?: string) {
    hookProgressEvents()
    const st = ensureTabState(tabId)
    if (st.running) return

    const tabObj = connStore.tabs.find((t) => t.tabId === tabId)
    if (isWailsRuntime() && (!tabObj?.session || tabObj.session.status !== 'connected')) {
      const msg = 'Tab is not connected — select a connection first.'
      st.errorText = msg
      st.activeResultIdx = -1
      toast.warn(msg)
      return
    }

    const snap = snapshotProviders.get(tabId)?.()
    if (snap) {
      st.sqlText = snap.text
      st.cursorLine = snap.cursorLine
      st.cursorCol = snap.cursorCol
    }
    const selectedText = selectedTextOverride !== undefined ? selectedTextOverride : (snap?.selectedText ?? '')
    const sqlCandidate =
      selectedText.trim() ||
      (st.autoSelect ? extractStatementAtCursor(st.sqlText, st.cursorLine, st.cursorCol) : st.sqlText)
    const sqlToCheck = sqlCandidate
      .replace(/--[^\n]*/g, ' ')
      .replace(/\/\*[\s\S]*?\*\//g, ' ')
      .replace(/'(?:''|[^'])*'/g, "''")
    const statements = sqlToCheck.split(';').map((s) => s.trim()).filter(Boolean)
    const envTag = (tabObj?.session?.envTag || '').trim().toUpperCase()
    const envLabel = envTag || 'current'
    const isPrd = envTag === 'PRD'

    const dmlMode = connStore.settings.unsafeDmlGuardMode || 'all'
    if (matchesEnvGuard(dmlMode, envTag)) {
      const hasTruncate = statements.some((s) => /^TRUNCATE\s+TABLE\b/i.test(s))
      const hasNoWhere = statements.some((s) => /^(DELETE|UPDATE)\b/i.test(s) && !/\bWHERE\b/i.test(s))
      if (hasTruncate || hasNoWhere) {
        const what = hasTruncate && hasNoWhere
          ? 'TRUNCATE TABLE and UPDATE/DELETE without a WHERE clause'
          : hasTruncate
            ? 'TRUNCATE TABLE'
            : 'UPDATE/DELETE without a WHERE clause'
        const proceed = await dialog.confirm({
          title: envTag ? `${envTag} Safety Warning` : 'Unsafe DML Warning',
          message: `Detected ${what} on ${envLabel} connection. Execute anyway?`,
          confirmLabel: envTag ? `Execute on ${envTag}` : 'Execute',
          tone: isPrd ? 'danger' : 'warn'
        })
        if (!proceed) return
      }
    }

    if (matchesEnvGuard(connStore.settings.confirmCommitMode, envTag)) {
      const hasCommit = statements.some((s) => /^COMMIT(?:\s+WORK)?$/i.test(s))
      if (hasCommit) {
        const target = `${tabObj?.session?.username || ''}@${tabObj?.session?.database || tabObj?.title || tabId}`
        const proceed = await dialog.confirm({
          title: envTag ? `Confirm Commit on ${envTag}` : 'Confirm Commit',
          message: `Execute COMMIT on ${target}?`,
          confirmLabel: 'Commit',
          tone: isPrd ? 'danger' : 'warn'
        })
        if (!proceed) return
      }
    }

    st.running = true
    st.errorText = ''
    st.progressCount = 0

    try {
      const resp = await azurApi.executeSQL({
        tabId,
        sql: st.sqlText,
        selectedText,
        cursorLine: st.cursorLine,
        cursorCol: st.cursorCol,
        autoSelect: st.autoSelect,
        pageSize: connStore.settings.defaultPageSize || 100,
        enableDbmsOutput: st.enableDbmsOutput
      })
      const results = (resp.results ?? []).map((r) => ({
        ...r,
        columns: r.columns ?? [],
        rows: r.rows ?? []
      }))
      st.results = results
      st.dbmsOutput = resp.dbmsOutput ?? []
      st.totalElapsedMs = resp.totalElapsedMs
      const firstGrid = results.findIndex((r) => r.columns.length > 0 && !r.error)
      st.activeResultIdx = firstGrid >= 0 ? firstGrid : st.enableDbmsOutput && st.dbmsOutput.length > 0 ? -2 : -1

      const activeTabObj = connStore.tabs.find((t) => t.tabId === tabId)
      if (activeTabObj?.session) {
        activeTabObj.session.dirtyTx = resp.dirtyTx
      }

      const firstErr = results.find((r) => Boolean(r.error) && !r.cancelled)
      const cancelledRes = results.find((r) => Boolean(r.cancelled))
      if (firstErr?.error) {
        toast.error(firstErr.error.slice(0, 140))
      } else if (cancelledRes) {
        toast.warn('Query cancelled by user.')
      } else if (results.length > 0) {
        const nonQuery = results.filter((r) => r.columns.length === 0)
        if (nonQuery.length === results.length) {
          const msg = nonQuery.map((r) => r.message).filter(Boolean).join('; ') || 'Statement executed'
          toast.success(`${msg} (${resp.totalElapsedMs} ms)`)
        } else if (firstGrid >= 0) {
          const rs = results[firstGrid]
          if (rs.rows.length === 0) {
            toast.info(`Query returned 0 rows (${resp.totalElapsedMs} ms)`)
          } else {
            const lockNote = rs.editable?.isForUpdate && resp.dirtyTx ? ' — locked for update' : ''
            toast.success(
              `Returned ${rs.rows.length}${rs.hasMore ? '+' : ''} rows${lockNote} (${resp.totalElapsedMs} ms)`
            )
          }
        }
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      st.errorText = msg
      st.activeResultIdx = -1
      toast.error(msg)
    } finally {
      st.running = false
    }
  }

  async function cancelTab(tabId: string) {
    if (!isWailsRuntime()) return
    await azurApi.cancelTab(tabId)
    toast.info('Cancellation requested.')
  }

  async function fetchNext(tabId: string, resultIdx: number, pageSize = 100) {
    const st = ensureTabState(tabId)
    const rs = st.results[resultIdx]
    if (!rs || !rs.hasMore) return
    try {
      const page = await azurApi.fetchNextPage(rs.resultId, pageSize)
      rs.rows.push(...page.rows)
      rs.hasMore = page.hasMore
      rs.totalFetched = page.totalFetched
      rs.elapsedMs += page.elapsedMs
      toast.info(`Fetched +${page.rows.length} row(s) (total ${rs.rows.length})`)
    } catch (e) {
      toast.error('Fetch failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function fetchAll(tabId: string, resultIdx: number) {
    hookProgressEvents()
    const st = ensureTabState(tabId)
    const rs = st.results[resultIdx]
    if (!rs || !rs.hasMore || st.running) return
    st.running = true
    try {
      const page = await azurApi.fetchAll(rs.resultId, 100000)
      rs.rows.push(...page.rows)
      rs.hasMore = page.hasMore
      rs.totalFetched = page.totalFetched
      rs.elapsedMs += page.elapsedMs
      toast.success(`Fetched all loaded rows (+${page.rows.length}, total ${rs.rows.length})`)
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      if (msg.includes('ORA-01013') || msg.toLowerCase().includes('context canceled')) {
        toast.warn('Fetch All cancelled.')
      } else {
        toast.error('Fetch All failed: ' + msg)
      }
    } finally {
      st.running = false
    }
  }

  function openSqlInNewTab(
    title: string,
    sqlText: string,
    autoExec = false,
    filePath = '',
    autoSelectOverride?: boolean
  ) {
    const prevTab = connStore.tabs.find((t) => t.tabId === connStore.activeTabId)
    const created = connStore.createSqlTab(false)
    created.title = title
    const st = ensureTabState(created.tabId)
    st.sqlText = sqlText
    st.savedSqlText = sqlText
    st.filePath = filePath
    if (autoSelectOverride !== undefined) {
      st.autoSelect = autoSelectOverride
    }

    const pinAndRun = async () => {
      if (prevTab?.session?.profileId) {
        try {
          const info = await azurApi.switchTabConnection(created.tabId, prevTab.session.profileId, '')
          created.session = info
          if (autoExec) {
            await executeTab(created.tabId)
          }
        } catch (e) {
          st.errorText = e instanceof Error ? e.message : String(e)
        }
      }
    }
    if (isWailsRuntime()) {
      pinAndRun()
    }
    return created
  }

  async function saveSqlFile(tabId: string, saveAs = false): Promise<boolean> {
    if (!isWailsRuntime()) return false
    const st = ensureTabState(tabId)
    const snap = snapshotProviders.get(tabId)?.()
    if (snap) {
      st.sqlText = snap.text
      st.cursorLine = snap.cursorLine
      st.cursorCol = snap.cursorCol
    }
    if (connStore.settings.sqlFormatBeforeSave && st.sqlText.trim()) {
      st.sqlText = formatOracleSql(st.sqlText, {
        keywordCase: connStore.settings.sqlFormatKeywordCase,
        tabSize: connStore.settings.editorTabSize,
        insertSpaces: connStore.settings.editorInsertSpaces
      })
    }
    const tab = connStore.tabs.find((t) => t.tabId === tabId)
    const existingBase = st.filePath.split(/[/\\]/).pop() || ''
    const defaultName = existingBase || `${(tab?.title || 'query').replace(/\s+/g, '_').toLowerCase()}.sql`
    try {
      const path = await azurApi.saveTextFile(st.filePath, defaultName, st.sqlText, saveAs)
      if (!path) return false
      st.filePath = path
      st.savedSqlText = st.sqlText
      const base = path.split(/[/\\]/).pop()
      if (tab && base) tab.title = base
      toast.success(`Saved ${path}`)
      connStore.trackRecentFile(path).catch(() => {})
      return true
    } catch (e) {
      toast.error('Save failed: ' + (e instanceof Error ? e.message : String(e)))
      return false
    }
  }

  return {
    stateMap,
    ensureTabState,
    isSqlDirty,
    removeTabState,
    registerSnapshotProvider,
    unregisterSnapshotProvider,
    registerEditorActions,
    unregisterEditorActions,
    formatTabEditor,
    toggleCommentTabEditor,
    triggerSuggestTabEditor,
    pasteAsInTabEditor,
    getTabSelectedText,
    getTabEditorSnapshot,
    executeTab,
    cancelTab,
    fetchNext,
    fetchAll,
    openSqlInNewTab,
    saveSqlFile
  }
})
