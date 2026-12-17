import { defineStore } from 'pinia'
import { reactive, computed } from 'vue'
import { azurApi, isWailsRuntime, type QueryResultSet } from '../api/azursql'
import { useConnectionStore } from './connectionStore'

export interface SqlTabRuntime {
  tabId: string
  sqlText: string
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

export const useWorkspaceStore = defineStore('workspace', () => {
  const connStore = useConnectionStore()
  const stateMap = reactive<Record<string, SqlTabRuntime>>({})
  let eventHooked = false

  function ensureTabState(tabId: string): SqlTabRuntime {
    if (!stateMap[tabId]) {
      stateMap[tabId] = {
        tabId,
        sqlText: '-- Press F8 to execute statement at cursor\nSELECT USER, SYSDATE FROM DUAL;\n',
        cursorLine: 2,
        cursorCol: 1,
        autoSelect: true,
        enableDbmsOutput: false,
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

  const activeState = computed(() => ensureTabState(connStore.activeTabId))

  async function executeTab(tabId: string, selectedText = '') {
    hookProgressEvents()
    const st = ensureTabState(tabId)
    if (st.running) return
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
        pageSize: 100,
        enableDbmsOutput: st.enableDbmsOutput
      })
      st.results = resp.results
      st.dbmsOutput = resp.dbmsOutput ?? []
      st.totalElapsedMs = resp.totalElapsedMs
      const firstGrid = resp.results.findIndex((r) => r.columns && r.columns.length > 0 && !r.error)
      st.activeResultIdx = firstGrid >= 0 ? firstGrid : st.enableDbmsOutput && st.dbmsOutput.length > 0 ? -2 : -1

      const activeTabObj = connStore.tabs.find((t) => t.tabId === tabId)
      if (activeTabObj?.session) {
        activeTabObj.session.dirtyTx = resp.dirtyTx
      }
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
      st.activeResultIdx = -1
    } finally {
      st.running = false
    }
  }

  async function cancelTab(tabId: string) {
    if (!isWailsRuntime()) return
    await azurApi.cancelTab(tabId)
  }

  async function fetchNext(tabId: string, resultIdx: number, pageSize = 100) {
    const st = ensureTabState(tabId)
    const rs = st.results[resultIdx]
    if (!rs || !rs.hasMore) return
    const page = await azurApi.fetchNextPage(rs.resultId, pageSize)
    rs.rows.push(...page.rows)
    rs.hasMore = page.hasMore
    rs.totalFetched = page.totalFetched
    rs.elapsedMs += page.elapsedMs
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
    } finally {
      st.running = false
    }
  }

  function openSqlInNewTab(title: string, sqlText: string, autoExec = false) {
    const prevTab = connStore.tabs.find((t) => t.tabId === connStore.activeTabId)
    const created = connStore.createSqlTab(false)
    created.title = title
    const st = ensureTabState(created.tabId)
    st.sqlText = sqlText
    st.autoSelect = false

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
  }

  return {
    stateMap,
    activeState,
    ensureTabState,
    removeTabState,
    executeTab,
    cancelTab,
    fetchNext,
    fetchAll,
    openSqlInNewTab
  }
})
