import { defineStore } from 'pinia'
import { reactive } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type BindVariable,
  type ExplainPlanResult,
  type PlanNode,
  type PlanSnapshotRecord,
  type QueryResultSet
} from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useToastStore } from './toastStore'
import { formatOracleSql } from '../components/editor/sqlFormatter'

export interface TestTabRuntime {
  tabId: string
  script: string
  savedScript: string
  filePath: string
  scriptKey: string
  binds: BindVariable[]
  cursors: Record<string, QueryResultSet>
  dbmsOutput: string[]
  enableDbmsOutput: boolean
  running: boolean
  elapsedMs: number
  message: string
  errorText: string
  activeBottomTab: string // 'variables' | 'output' | 'cursor:<name>'
  cursorLine: number
  cursorCol: number
}

export interface PlanTabRuntime {
  tabId: string
  sqlText: string
  plan: ExplainPlanResult | null
  snapshots: PlanSnapshotRecord[]
  compareSnapId: number
  compareNodes: PlanNode[]
  viewMode: 'tree' | 'text' | 'compare'
  collapsedIds: Record<number, boolean>
  running: boolean
  errorText: string
}

export const useTestStore = defineStore('test', () => {
  const connStore = useConnectionStore()
  const toast = useToastStore()
  const testMap = reactive<Record<string, TestTabRuntime>>({})
  const planMap = reactive<Record<string, PlanTabRuntime>>({})

  function ensureTestState(tabId: string): TestTabRuntime {
    if (!testMap[tabId]) {
      const initialScript =
        "BEGIN\n  -- Example Test Script with Bind Variable & DBMS_OUTPUT\n  DBMS_OUTPUT.PUT_LINE('Hello ' || :p_name);\n  :p_out := UPPER(:p_name);\nEND;\n"
      testMap[tabId] = {
        tabId,
        script: initialScript,
        savedScript: initialScript,
        filePath: '',
        scriptKey: 'custom:default',
        binds: [
          { name: 'p_name', type: 'String', direction: 'IN', value: 'AzurSQL', isNull: false },
          { name: 'p_out', type: 'String', direction: 'OUT', value: '', isNull: false }
        ],
        cursors: {},
        dbmsOutput: [],
        enableDbmsOutput: true,
        running: false,
        elapsedMs: 0,
        message: '',
        errorText: '',
        activeBottomTab: 'variables',
        cursorLine: 1,
        cursorCol: 1
      }
    }
    return testMap[tabId]
  }

  function isTestDirty(st: TestTabRuntime): boolean {
    return st.script !== st.savedScript
  }

  function ensurePlanState(tabId: string): PlanTabRuntime {
    if (!planMap[tabId]) {
      planMap[tabId] = {
        tabId,
        sqlText: 'SELECT * FROM dual;',
        plan: null,
        snapshots: [],
        compareSnapId: 0,
        compareNodes: [],
        viewMode: 'tree',
        collapsedIds: {},
        running: false,
        errorText: ''
      }
    }
    return planMap[tabId]
  }

  function removeTabState(tabId: string) {
    delete testMap[tabId]
    delete planMap[tabId]
  }

  async function inheritConnection(targetTabId: string, sourceTabId?: string) {
    const srcId = sourceTabId || connStore.activeTabId
    const srcTab = connStore.tabs.find((t) => t.tabId === srcId)
    if (srcTab?.session?.profileId && isWailsRuntime()) {
      const info = await azurApi.switchTabConnection(targetTabId, srcTab.session.profileId, '')
      connStore.updateTabSession(info)
    }
  }

  function openBlankTestTab() {
    const prevId = connStore.activeTabId
    const tab = connStore.createTestTab()
    ensureTestState(tab.tabId)
    inheritConnection(tab.tabId, prevId).catch(() => {})
    return tab
  }

  async function openTestForObject(owner: string, packageName: string, objectName: string, overload = '') {
    const srcId = connStore.activeTabId
    const label = packageName ? `Test: ${packageName}.${objectName}` : `Test: ${objectName}`
    const tab = connStore.createTestTab(label)
    const st = ensureTestState(tab.tabId)
    st.running = true
    st.errorText = ''
    try {
      await inheritConnection(tab.tabId, srcId)
      const gen = await azurApi.generateTestScript(tab.tabId, owner, packageName, objectName, overload)
      st.script = gen.script
      st.savedScript = gen.script
      st.scriptKey = gen.scriptKey
      st.binds = gen.binds
      st.activeBottomTab = 'variables'
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
    } finally {
      st.running = false
    }
  }

  async function scanBinds(tabId: string) {
    const st = ensureTestState(tabId)
    let names: string[] = []
    if (isWailsRuntime()) {
      names = await azurApi.extractBinds(st.script)
    } else {
      const m = st.script.matchAll(/:([A-Za-z_][A-Za-z0-9_$#]*)/g)
      const seen = new Set<string>()
      for (const hit of m) {
        const up = hit[1].toUpperCase()
        if (up !== 'NEW' && up !== 'OLD' && !seen.has(up)) {
          seen.add(up)
          names.push(hit[1])
        }
      }
    }
    const existingByUpper = new Map<string, BindVariable>()
    for (const b of st.binds) {
      existingByUpper.set(b.name.toUpperCase(), b)
    }
    const merged: BindVariable[] = names.map((nm) => {
      const found = existingByUpper.get(nm.toUpperCase())
      if (found) return found
      return {
        name: nm,
        type: nm.toLowerCase().includes('cur') ? 'Cursor' : 'String',
        direction: nm.toLowerCase() === 'result' ? 'OUT' : 'IN',
        value: '',
        isNull: false
      }
    })
    st.binds = merged
  }

  async function executeTestTab(tabId: string) {
    const st = ensureTestState(tabId)
    if (st.running) return
    st.running = true
    st.errorText = ''
    st.message = ''
    try {
      await scanBinds(tabId)
      const resp = await azurApi.executeTest({
        tabId,
        script: st.script,
        scriptKey: st.scriptKey || tabId,
        binds: st.binds,
        enableDbmsOutput: st.enableDbmsOutput,
        maxCursorRows: 10000
      })
      st.binds = resp.binds ?? st.binds
      st.cursors = resp.cursors ?? {}
      st.dbmsOutput = resp.dbmsOutput ?? []
      st.elapsedMs = resp.elapsedMs
      st.message = resp.message
      st.errorText = resp.error
      const tabObj = connStore.tabs.find((t) => t.tabId === tabId)
      if (tabObj?.session) {
        tabObj.session.dirtyTx = resp.dirtyTx
      }
      if (resp.error) {
        toast.error(resp.error.slice(0, 140))
      } else {
        toast.success(`Test completed (${resp.elapsedMs} ms)`)
      }
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
      toast.error(st.errorText)
    } finally {
      st.running = false
    }
  }

  async function cancelTestTab(tabId: string) {
    if (isWailsRuntime()) {
      await azurApi.cancelTestTab(tabId)
    }
  }

  async function openExplainPlan(sqlText: string, sourceTabId?: string) {
    const srcId = sourceTabId || connStore.activeTabId
    const tab = connStore.createPlanTab()
    const st = ensurePlanState(tab.tabId)
    st.sqlText = sqlText.trim() || 'SELECT USER, SYSDATE FROM DUAL;'
    try {
      await inheritConnection(tab.tabId, srcId)
      await loadSnapshots(tab.tabId)
      if (sqlText.trim() && isWailsRuntime()) {
        await runExplainPlan(tab.tabId)
      }
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
    }
  }

  async function runExplainPlan(tabId: string) {
    const st = ensurePlanState(tabId)
    if (st.running) return
    st.running = true
    st.errorText = ''
    try {
      const res = await azurApi.explainPlan(tabId, st.sqlText)
      st.plan = res
      st.collapsedIds = {}
      st.viewMode = res.nodes.length > 0 ? 'tree' : 'text'
    } catch (e) {
      st.errorText = e instanceof Error ? e.message : String(e)
    } finally {
      st.running = false
    }
  }

  async function loadSnapshots(tabId: string) {
    if (!isWailsRuntime()) return
    const st = ensurePlanState(tabId)
    st.snapshots = await azurApi.listPlanSnapshots()
  }

  async function savePlanSnapshot(tabId: string, name: string) {
    const st = ensurePlanState(tabId)
    if (!st.plan) return
    await azurApi.savePlanSnapshot(name, st.sqlText, st.plan)
    await loadSnapshots(tabId)
    toast.success(`Explain Plan snapshot "${name}" saved.`)
  }

  async function deletePlanSnapshot(tabId: string, id: number) {
    await azurApi.deletePlanSnapshot(id)
    const st = ensurePlanState(tabId)
    if (st.compareSnapId === id) {
      st.compareSnapId = 0
      st.compareNodes = []
    }
    await loadSnapshots(tabId)
  }

  function selectCompareSnapshot(tabId: string, snapId: number) {
    const st = ensurePlanState(tabId)
    st.compareSnapId = snapId
    const found = st.snapshots.find((s) => s.id === snapId)
    if (!found) {
      st.compareNodes = []
      return
    }
    try {
      st.compareNodes = JSON.parse(found.planJson) as PlanNode[]
    } catch {
      st.compareNodes = []
    }
    st.viewMode = 'compare'
  }

  async function saveTestFile(tabId: string, saveAs = false): Promise<boolean> {
    if (!isWailsRuntime()) return false
    const st = ensureTestState(tabId)
    if (connStore.settings.sqlFormatBeforeSave && st.script.trim()) {
      st.script = formatOracleSql(st.script, {
        keywordCase: connStore.settings.sqlFormatKeywordCase,
        tabSize: connStore.settings.editorTabSize,
        insertSpaces: connStore.settings.editorInsertSpaces
      })
    }
    const tab = connStore.tabs.find((t) => t.tabId === tabId)
    const existingBase = st.filePath.split(/[/\\]/).pop() || ''
    const defaultName = existingBase || `${(tab?.title || 'test').replace(/\s+/g, '_').toLowerCase()}.tst`
    try {
      const path = await azurApi.saveTextFile(st.filePath, defaultName, st.script, saveAs)
      if (!path) return false
      st.filePath = path
      st.savedScript = st.script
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
    testMap,
    planMap,
    ensureTestState,
    ensurePlanState,
    isTestDirty,
    removeTabState,
    openBlankTestTab,
    openTestForObject,
    saveTestFile,
    scanBinds,
    executeTestTab,
    cancelTestTab,
    openExplainPlan,
    runExplainPlan,
    loadSnapshots,
    savePlanSnapshot,
    deletePlanSnapshot,
    selectCompareSnapshot
  }
})
