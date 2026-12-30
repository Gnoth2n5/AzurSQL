import { defineStore } from 'pinia'
import { reactive, ref } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type MonitorLocksResponse,
  type MonitorSessionsResponse,
  type OracleSessionRow,
  type QueryHistoryEntry,
  type QuickSearchSummary,
  type RecoveryTab,
  type SearchHit,
  type SearchPreset,
  type SlowTableNotice,
  type SqlSnippet,
  type WorkspaceRecord
} from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useWorkspaceStore } from './workspaceStore'
import { useProgramStore } from './programStore'
import { useTestStore } from './testStore'
import { useToastStore } from './toastStore'

export interface SearchTabRuntime {
  tabId: string
  owner: string
  owners: string[]
  searchValue: string
  exactMatch: boolean
  tableFilter: string
  skipLog: boolean
  skipTemp: boolean
  skipHis: boolean
  customPatterns: string[]
  maxRows: number
  workers: number
  slowThresholdMs: number
  running: boolean
  searchId: string
  scanned: number
  total: number
  hitCount: number
  hits: SearchHit[]
  slowTables: SlowTableNotice[]
  summary: QuickSearchSummary | null
  errorText: string
}

export interface MonitorTabRuntime {
  tabId: string
  activeSubTab: 'sessions' | 'locks'
  userFilter: string
  machineFilter: string
  statusFilter: string
  autoRefreshSec: number
  loading: boolean
  sessionsRes: MonitorSessionsResponse
  locksRes: MonitorLocksResponse
  selectedSession: OracleSessionRow | null
  errorText: string
}

export const useToolsStore = defineStore('tools', () => {
  const connStore = useConnectionStore()
  const toast = useToastStore()

  const searchMap = reactive<Record<string, SearchTabRuntime>>({})
  const monitorMap = reactive<Record<string, MonitorTabRuntime>>({})
  const searchPresets = ref<SearchPreset[]>([])

  // History Recall (Ctrl+E) & Snippets
  const historyModalOpen = ref(false)
  const historyQuery = ref('')
  const historyItems = ref<QueryHistoryEntry[]>([])
  const snippets = ref<SqlSnippet[]>([])

  // Workspaces
  const workspaceModalOpen = ref(false)
  const workspaces = ref<WorkspaceRecord[]>([])
  const recoveryNotice = ref('')

  let eventsHooked = false

  function hookSearchEvents() {
    if (eventsHooked || !isWailsRuntime()) return
    eventsHooked = true
    azurApi.onEvent('search:progress', (payload) => {
      const p = payload as { tabId: string; searchId: string; scanned: number; total: number; hits: number }
      const st = searchMap[p.tabId]
      if (st) {
        st.searchId = p.searchId
        st.scanned = p.scanned
        st.total = p.total
        st.hitCount = p.hits
      }
    })
    azurApi.onEvent('search:hit', (payload) => {
      const p = payload as { tabId: string; hit: SearchHit }
      const st = searchMap[p.tabId]
      if (st && p.hit) {
        st.hits.push(p.hit)
      }
    })
    azurApi.onEvent('search:slow', (payload) => {
      const p = payload as { tabId: string; notice: SlowTableNotice }
      const st = searchMap[p.tabId]
      if (st && p.notice) {
        st.slowTables.push(p.notice)
      }
    })
  }

  function ensureSearchState(tabId: string): SearchTabRuntime {
    if (!searchMap[tabId]) {
      searchMap[tabId] = {
        tabId,
        owner: 'MY',
        owners: ['MY'],
        searchValue: '',
        exactMatch: false,
        tableFilter: '',
        skipLog: true,
        skipTemp: true,
        skipHis: false,
        customPatterns: [],
        maxRows: 2000000,
        workers: 4,
        slowThresholdMs: 2000,
        running: false,
        searchId: '',
        scanned: 0,
        total: 0,
        hitCount: 0,
        hits: [],
        slowTables: [],
        summary: null,
        errorText: ''
      }
    }
    return searchMap[tabId]
  }

  function ensureMonitorState(tabId: string): MonitorTabRuntime {
    if (!monitorMap[tabId]) {
      monitorMap[tabId] = {
        tabId,
        activeSubTab: 'sessions',
        userFilter: '',
        machineFilter: '',
        statusFilter: 'ALL',
        autoRefreshSec: 0,
        loading: false,
        sessionsRes: { sessions: [], permissionDenied: false, permissionMessage: '' },
        locksRes: { locks: [], permissionDenied: false, permissionMessage: '' },
        selectedSession: null,
        errorText: ''
      }
    }
    return monitorMap[tabId]
  }

  function removeTabState(tabId: string) {
    delete searchMap[tabId]
    delete monitorMap[tabId]
  }

  async function inheritConnection(targetTabId: string, sourceTabId?: string) {
    const srcId = sourceTabId || connStore.activeTabId
    const srcTab = connStore.tabs.find((t) => t.tabId === srcId)
    if (srcTab?.session?.profileId && isWailsRuntime()) {
      const info = await azurApi.switchTabConnection(targetTabId, srcTab.session.profileId, '')
      connStore.updateTabSession(info)
    }
  }

  async function openQuickSearchTab() {
    hookSearchEvents()
    const prevId = connStore.activeTabId
    const tab = connStore.createSearchTab()
    const st = ensureSearchState(tab.tabId)
    try {
      await inheritConnection(tab.tabId, prevId)
      if (isWailsRuntime()) {
        const [owners, presets] = await Promise.all([
          azurApi.listOwners(tab.tabId).catch(() => ['MY']),
          azurApi.listSearchPresets().catch(() => [])
        ])
        st.owners = owners.length ? owners : ['MY']
        searchPresets.value = presets
      }
    } catch {
      // ignore if disconnected
    }
  }

  async function openMonitorTab() {
    const prevId = connStore.activeTabId
    const tab = connStore.createMonitorTab()
    ensureMonitorState(tab.tabId)
    try {
      await inheritConnection(tab.tabId, prevId)
      await refreshMonitor(tab.tabId)
    } catch {
      // ignore if disconnected
    }
  }

  function effectiveSkipPatterns(st: SearchTabRuntime): string[] {
    const out: string[] = []
    if (st.skipLog) out.push('*_LOG')
    if (st.skipTemp) out.push('*TEMP*')
    if (st.skipHis) out.push('*_HIS')
    for (const c of st.customPatterns) {
      if (c.trim()) out.push(c.trim())
    }
    return out
  }

  async function runQuickSearch(tabId: string) {
    hookSearchEvents()
    const st = ensureSearchState(tabId)
    if (st.running || !st.searchValue.trim()) return
    st.running = true
    st.errorText = ''
    st.hits = []
    st.slowTables = []
    st.scanned = 0
    st.total = 0
    st.hitCount = 0
    st.summary = null

    try {
      const res = await azurApi.startQuickSearch({
        tabId,
        owner: st.owner,
        searchValue: st.searchValue,
        exactMatch: st.exactMatch,
        tableFilter: st.tableFilter,
        skipPatterns: effectiveSkipPatterns(st),
        maxRows: st.maxRows,
        workers: st.workers,
        slowThresholdMs: st.slowThresholdMs
      })
      st.summary = res
      st.hits = res.hits ?? st.hits
      st.slowTables = res.slowTables ?? st.slowTables
      st.errorText = res.error || ''
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
    } finally {
      st.running = false
    }
  }

  async function stopQuickSearch(tabId: string) {
    const st = ensureSearchState(tabId)
    if (st.searchId && isWailsRuntime()) {
      await azurApi.cancelQuickSearch(st.searchId)
    }
  }

  async function saveSearchPreset(tabId: string, name: string) {
    const st = ensureSearchState(tabId)
    await azurApi.saveSearchPreset({
      id: 0,
      name,
      skipPatterns: effectiveSkipPatterns(st),
      maxRows: st.maxRows,
      workerCount: st.workers,
      slowThresholdMs: st.slowThresholdMs,
      updatedAt: ''
    })
    searchPresets.value = await azurApi.listSearchPresets()
    toast.success(`Search preset "${name}" saved.`)
  }

  function applySearchPreset(tabId: string, p: SearchPreset) {
    const st = ensureSearchState(tabId)
    st.maxRows = p.maxRows
    st.workers = p.workerCount
    st.slowThresholdMs = p.slowThresholdMs
    const set = new Set(p.skipPatterns.map((x) => x.toUpperCase()))
    st.skipLog = set.has('*_LOG')
    st.skipTemp = set.has('*TEMP*')
    st.skipHis = set.has('*_HIS')
    st.customPatterns = p.skipPatterns.filter((x) => !['*_LOG', '*TEMP*', '*_HIS'].includes(x.toUpperCase()))
  }

  async function refreshMonitor(tabId: string) {
    const st = ensureMonitorState(tabId)
    if (!isWailsRuntime()) return
    st.loading = true
    st.errorText = ''
    try {
      const [sRes, lRes] = await Promise.all([
        azurApi.listOracleSessions(tabId, st.userFilter, st.machineFilter, st.statusFilter),
        azurApi.listOracleLocks(tabId)
      ])
      st.sessionsRes = sRes
      st.locksRes = lRes
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
    } finally {
      st.loading = false
    }
  }

  async function killOracleSession(tabId: string, sid: number, serial: number, immediate: boolean) {
    await azurApi.killOracleSession(tabId, sid, serial, immediate)
    await refreshMonitor(tabId)
    toast.success(`Session SID ${sid} killed.`)
  }

  // --- History (Ctrl+E) & Snippets ---
  async function openHistoryModal() {
    historyModalOpen.value = true
    await Promise.all([refreshHistory(), refreshSnippets()])
  }

  async function refreshHistory() {
    if (!isWailsRuntime()) return
    historyItems.value = await azurApi.searchQueryHistory(historyQuery.value, 200)
  }

  async function refreshSnippets() {
    if (!isWailsRuntime()) return
    snippets.value = await azurApi.listSnippets()
  }

  function insertSqlIntoActiveOrNewTab(sqlText: string, title = 'History SQL') {
    const workspace = useWorkspaceStore()
    const testStore = useTestStore()
    const active = connStore.activeTab
    if (active?.kind === 'sql') {
      const st = workspace.ensureTabState(active.tabId)
      st.sqlText = sqlText
    } else if (active?.kind === 'test') {
      const st = testStore.ensureTestState(active.tabId)
      st.script = sqlText
    } else {
      workspace.openSqlInNewTab(title, sqlText, false)
    }
    historyModalOpen.value = false
  }

  // --- Crash Auto-Recovery & Named Workspaces ---
  function serializeOpenTabs(): RecoveryTab[] {
    const workspace = useWorkspaceStore()
    const prog = useProgramStore()
    const testStore = useTestStore()

    return connStore.tabs.map((tab, idx) => {
      let content: Record<string, unknown> = {}
      let filePath = ''
      let isDirty = Boolean(tab.session?.dirtyTx)
      if (tab.kind === 'sql') {
        const st = workspace.ensureTabState(tab.tabId)
        filePath = st.filePath
        content = {
          sqlText: st.sqlText,
          savedSqlText: st.savedSqlText,
          filePath: st.filePath,
          autoSelect: st.autoSelect,
          enableDbmsOutput: st.enableDbmsOutput
        }
        isDirty = isDirty || workspace.isSqlDirty(st)
      } else if (tab.kind === 'program') {
        const st = prog.ensureProgramState(tab.tabId)
        filePath = st.filePath
        const progDirty = st.specSource !== st.savedSpecSource || (st.hasBody && st.bodySource !== st.savedBodySource)
        content = {
          owner: st.owner,
          objectName: st.objectName,
          objectType: st.objectType,
          activeSection: st.activeSection,
          hasBody: st.hasBody,
          specSource: st.specSource,
          bodySource: st.bodySource,
          savedSpecSource: st.savedSpecSource,
          savedBodySource: st.savedBodySource,
          filePath: st.filePath
        }
        isDirty = isDirty || progDirty
      } else if (tab.kind === 'test') {
        const st = testStore.ensureTestState(tab.tabId)
        filePath = st.filePath
        content = {
          script: st.script,
          savedScript: st.savedScript,
          filePath: st.filePath,
          scriptKey: st.scriptKey,
          binds: st.binds,
          enableDbmsOutput: st.enableDbmsOutput
        }
        isDirty = isDirty || testStore.isTestDirty(st)
      } else if (tab.kind === 'plan') {
        const st = testStore.ensurePlanState(tab.tabId)
        content = { sqlText: st.sqlText }
      }
      content.pinned = Boolean(tab.pinned)
      content.customTitle = Boolean(tab.customTitle)
      return {
        tabId: tab.tabId,
        kind: tab.kind,
        title: tab.title,
        profileId: tab.session?.profileId ?? 0,
        filePath,
        contentJson: JSON.stringify(content),
        isDirty,
        sortOrder: idx,
        updatedAt: ''
      }
    })
  }

  async function applyRecoveredTabs(list: RecoveryTab[]) {
    if (!list || list.length === 0) return
    const workspace = useWorkspaceStore()
    const prog = useProgramStore()
    const testStore = useTestStore()

    const firstId = connStore.tabs[0]?.tabId
    for (const r of list) {
      let tabId = ''
      if (r.kind === 'sql') {
        const t = connStore.createSqlTab(false)
        t.title = r.title || t.title
        const st = workspace.ensureTabState(t.tabId)
        try {
          const parsed = JSON.parse(r.contentJson || '{}')
          if (typeof parsed.sqlText === 'string') st.sqlText = parsed.sqlText
          st.filePath = typeof parsed.filePath === 'string' ? parsed.filePath : (r.filePath || '')
          if (typeof parsed.savedSqlText === 'string') {
            st.savedSqlText = parsed.savedSqlText
          } else if (st.filePath && !r.isDirty) {
            st.savedSqlText = st.sqlText
          }
          if (typeof parsed.autoSelect === 'boolean') st.autoSelect = parsed.autoSelect
          if (typeof parsed.enableDbmsOutput === 'boolean') st.enableDbmsOutput = parsed.enableDbmsOutput
        } catch {
          // ignore
        }
        tabId = t.tabId
      } else if (r.kind === 'program') {
        const t = connStore.createProgramTab(r.title)
        const st = prog.ensureProgramState(t.tabId)
        try {
          const parsed = JSON.parse(r.contentJson || '{}')
          if (typeof parsed.owner === 'string') st.owner = parsed.owner
          if (typeof parsed.objectName === 'string') st.objectName = parsed.objectName
          if (typeof parsed.objectType === 'string') st.objectType = parsed.objectType
          if (parsed.activeSection === 'spec' || parsed.activeSection === 'body') st.activeSection = parsed.activeSection
          if (typeof parsed.hasBody === 'boolean') st.hasBody = parsed.hasBody
          if (typeof parsed.specSource === 'string') st.specSource = parsed.specSource
          if (typeof parsed.bodySource === 'string') st.bodySource = parsed.bodySource
          if (typeof parsed.savedSpecSource === 'string') st.savedSpecSource = parsed.savedSpecSource
          if (typeof parsed.savedBodySource === 'string') st.savedBodySource = parsed.savedBodySource
          if (typeof parsed.filePath === 'string') st.filePath = parsed.filePath
        } catch {
          // ignore
        }
        tabId = t.tabId
      } else if (r.kind === 'test') {
        const t = connStore.createTestTab(r.title)
        const st = testStore.ensureTestState(t.tabId)
        try {
          const parsed = JSON.parse(r.contentJson || '{}')
          if (typeof parsed.script === 'string') st.script = parsed.script
          st.filePath = typeof parsed.filePath === 'string' ? parsed.filePath : (r.filePath || '')
          if (typeof parsed.savedScript === 'string') {
            st.savedScript = parsed.savedScript
          } else if (st.filePath && !r.isDirty) {
            st.savedScript = st.script
          }
          if (typeof parsed.scriptKey === 'string') st.scriptKey = parsed.scriptKey
          if (Array.isArray(parsed.binds)) st.binds = parsed.binds
          if (typeof parsed.enableDbmsOutput === 'boolean') st.enableDbmsOutput = parsed.enableDbmsOutput
        } catch {
          // ignore
        }
        tabId = t.tabId
      } else if (r.kind === 'plan') {
        const t = connStore.createPlanTab(r.title)
        const st = testStore.ensurePlanState(t.tabId)
        try {
          const parsed = JSON.parse(r.contentJson || '{}')
          if (typeof parsed.sqlText === 'string') st.sqlText = parsed.sqlText
        } catch {
          // ignore
        }
        tabId = t.tabId
      }

      let parsedMeta: Record<string, unknown> | null = null
      try {
        parsedMeta = JSON.parse(r.contentJson || '{}') as Record<string, unknown>
      } catch {
        parsedMeta = null
      }
      if (tabId && parsedMeta) {
        const restored = connStore.tabs.find((x) => x.tabId === tabId)
        if (restored) {
          if (typeof parsedMeta.pinned === 'boolean') restored.pinned = parsedMeta.pinned
          if (typeof parsedMeta.customTitle === 'boolean') restored.customTitle = parsedMeta.customTitle
        }
      }

      if (tabId && r.profileId > 0 && isWailsRuntime()) {
        const prof = connStore.connections.find((c) => c.id === r.profileId)
        if (prof && prof.hasPassword) {
          azurApi
            .switchTabConnection(tabId, r.profileId, '')
            .then((info) => connStore.updateTabSession(info))
            .catch(() => {})
        }
      }
    }

    // Remove untouched default initial blank tab if we restored real tabs
    if (firstId && connStore.tabs.length > 1) {
      const defWs = workspace.stateMap[firstId]
      const isUntouchedDefault =
        defWs &&
        !defWs.filePath &&
        !workspace.isSqlDirty(defWs) &&
        defWs.results.length === 0
      if (isUntouchedDefault) {
        workspace.removeTabState(firstId)
        await connStore.closeTab(firstId)
      }
    }

    // Keep restored pinned tabs stably grouped on the left
    const pinned = connStore.tabs.filter((t) => Boolean(t.pinned))
    if (pinned.length > 0) {
      const unpinned = connStore.tabs.filter((t) => !t.pinned)
      connStore.tabs.splice(0, connStore.tabs.length, ...pinned, ...unpinned)
    }
  }

  async function saveRecoveryNow() {
    if (!isWailsRuntime()) return
    try {
      const tabs = serializeOpenTabs()
      await azurApi.saveRecoverySnapshot(tabs)
    } catch {
      // ignore background save errors
    }
  }

  async function restoreRecoveryIfAvailable() {
    if (!isWailsRuntime()) return
    try {
      const saved = await azurApi.loadRecoverySnapshot()
      if (!saved || saved.length === 0) return
      const hasMeaningful = saved.some((t) => t.isDirty || t.kind !== 'sql' || saved.length > 1)
      if (!hasMeaningful) return
      await applyRecoveredTabs(saved)
      recoveryNotice.value = `Auto-Recovery restored ${saved.length} tab(s) from your previous session.`
    } catch {
      // ignore
    }
  }

  async function openWorkspaceModal() {
    workspaceModalOpen.value = true
    if (isWailsRuntime()) {
      workspaces.value = await azurApi.listWorkspaces()
    }
  }

  async function saveCurrentWorkspace(name: string) {
    const layout = {
      tabs: serializeOpenTabs(),
      activeTabId: connStore.activeTabId
    }
    await azurApi.saveWorkspace({
      id: 0,
      name,
      layoutJson: JSON.stringify(layout),
      updatedAt: ''
    })
    workspaces.value = await azurApi.listWorkspaces()
    toast.success(`Workspace "${name}" saved.`)
  }

  async function loadSavedWorkspace(w: WorkspaceRecord) {
    try {
      const parsed = JSON.parse(w.layoutJson) as { tabs?: RecoveryTab[] }
      if (parsed.tabs && parsed.tabs.length > 0) {
        await applyRecoveredTabs(parsed.tabs)
      }
      workspaceModalOpen.value = false
      toast.success(`Loaded workspace "${w.name}".`)
    } catch {
      toast.error(`Failed to load workspace "${w.name}".`)
    }
  }

  async function deleteSavedWorkspace(id: number) {
    await azurApi.deleteWorkspace(id)
    workspaces.value = await azurApi.listWorkspaces()
  }

  return {
    searchMap,
    monitorMap,
    searchPresets,
    historyModalOpen,
    historyQuery,
    historyItems,
    snippets,
    workspaceModalOpen,
    workspaces,
    recoveryNotice,
    ensureSearchState,
    ensureMonitorState,
    removeTabState,
    openQuickSearchTab,
    openMonitorTab,
    runQuickSearch,
    stopQuickSearch,
    saveSearchPreset,
    applySearchPreset,
    refreshMonitor,
    killOracleSession,
    openHistoryModal,
    refreshHistory,
    refreshSnippets,
    insertSqlIntoActiveOrNewTab,
    saveRecoveryNow,
    restoreRecoveryIfAvailable,
    openWorkspaceModal,
    saveCurrentWorkspace,
    loadSavedWorkspace,
    deleteSavedWorkspace
  }
})
