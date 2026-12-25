import { defineStore } from 'pinia'
import { reactive, ref } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type CompileError,
  type InvalidCompileOutcome,
  type InvalidObject,
  type SchemaCatalogSummary
} from '../api/azursql'
import { useConnectionStore } from './connectionStore'
import { useToastStore } from './toastStore'
import { useWorkspaceStore } from './workspaceStore'
import { formatOracleSql } from '../components/editor/sqlFormatter'
import { resolveTablesAtCursor } from '../components/editor/codeAssistant'

export interface ProgramTabRuntime {
  tabId: string
  owner: string
  objectName: string
  objectType: string
  activeSection: 'spec' | 'body'
  hasBody: boolean
  specSource: string
  bodySource: string
  savedSpecSource: string
  savedBodySource: string
  filePath: string
  specStatus: string
  bodyStatus: string
  compiling: boolean
  lastMessage: string
  elapsedMs: number
  errors: CompileError[]
  cursorLine: number
  cursorCol: number
  showOutline: boolean
}

export interface DiffSideConfig {
  mode: 'tab' | 'db' | 'file'
  label: string
  text: string
  // mode === 'db'
  profileId: number
  owner: string
  objectType: string
  objectName: string
  section: 'spec' | 'body'
  // mode === 'file'
  filePath: string
}

export interface DiffTabRuntime {
  tabId: string
  left: DiffSideConfig
  right: DiffSideConfig
  ignoreWhitespace: boolean
  ignoreCase: boolean
  sideBySide: boolean
  loading: boolean
  statusMsg: string
}

export const useProgramStore = defineStore('program', () => {
  const connStore = useConnectionStore()
  const toast = useToastStore()
  const programMap = reactive<Record<string, ProgramTabRuntime>>({})
  const diffMap = reactive<Record<string, DiffTabRuntime>>({})

  // Compile Invalid Objects modal state
  const invalidModalOpen = ref(false)
  const invalidOwnerScope = ref('MY')
  const invalidItems = ref<InvalidObject[]>([])
  const invalidSelectedKeys = ref<Record<string, boolean>>({})
  const invalidOutcomes = ref<Record<string, InvalidCompileOutcome>>({})
  const invalidLoading = ref(false)
  const invalidCompiling = ref(false)
  const invalidProgress = ref({ index: 0, total: 0, current: '' })
  const invalidError = ref('')

  // Metadata / Code Assistant cache status per profileKey
  const assistRefreshing = ref(false)
  const assistRefreshInFlight = new Set<string>()
  const assistSummary = ref<SchemaCatalogSummary | null>(null)
  let invalidEventsHooked = false

  function profileKeyForTab(tabId: string): string {
    const t = connStore.tabs.find((x) => x.tabId === tabId)
    if (!t?.session) return 'default'
    if (t.session.profileId > 0) return `prof_${t.session.profileId}`
    return `${t.session.username}@${t.session.database}`
  }

  function ensureProgramState(tabId: string): ProgramTabRuntime {
    if (!programMap[tabId]) {
      const tpl =
        'CREATE OR REPLACE PROCEDURE p_demo IS\nBEGIN\n  NULL;\nEND p_demo;\n'
      programMap[tabId] = {
        tabId,
        owner: '',
        objectName: '',
        objectType: 'PROCEDURE',
        activeSection: 'spec',
        hasBody: false,
        specSource: tpl,
        bodySource: '',
        savedSpecSource: tpl,
        savedBodySource: '',
        filePath: '',
        specStatus: '',
        bodyStatus: '',
        compiling: false,
        lastMessage: 'Ready (F8 Compile, Ctrl+S Save)',
        elapsedMs: 0,
        errors: [],
        cursorLine: 1,
        cursorCol: 1,
        showOutline: true
      }
    }
    return programMap[tabId]
  }

  function ensureDiffState(tabId: string): DiffTabRuntime {
    if (!diffMap[tabId]) {
      const profId = connStore.activeTab?.session?.profileId ?? connStore.connections[0]?.id ?? 0
      const owner = connStore.activeTab?.session?.username?.toUpperCase() ?? ''
      diffMap[tabId] = {
        tabId,
        left: {
          mode: 'tab',
          label: 'Editor Buffer',
          text: '',
          profileId: profId,
          owner,
          objectType: 'PACKAGE',
          objectName: '',
          section: 'body',
          filePath: ''
        },
        right: {
          mode: 'db',
          label: 'DB Source',
          text: '',
          profileId: profId,
          owner,
          objectType: 'PACKAGE',
          objectName: '',
          section: 'body',
          filePath: ''
        },
        ignoreWhitespace: false,
        ignoreCase: false,
        sideBySide: true,
        loading: false,
        statusMsg: 'Select left & right sources then click Compare.'
      }
    }
    return diffMap[tabId]
  }

  function removeTabState(tabId: string) {
    delete programMap[tabId]
    delete diffMap[tabId]
  }

  function isSpecDirty(st: ProgramTabRuntime): boolean {
    return st.specSource !== st.savedSpecSource
  }

  function isBodyDirty(st: ProgramTabRuntime): boolean {
    return st.hasBody && st.bodySource !== st.savedBodySource
  }

  async function pinTabToActiveProfile(newTabId: string, sourceTabId?: string) {
    if (!isWailsRuntime()) return
    const srcTab = connStore.tabs.find((t) => t.tabId === (sourceTabId ?? connStore.activeTabId))
    const targetTab = connStore.tabs.find((t) => t.tabId === newTabId)
    if (!targetTab || !srcTab?.session?.profileId) return
    const info = await azurApi.switchTabConnection(newTabId, srcTab.session.profileId, '')
    targetTab.session = info
  }

  function createBlankProgram(kind: 'PACKAGE' | 'PROCEDURE' | 'FUNCTION' | 'TRIGGER' | 'VIEW' = 'PROCEDURE') {
    const prevTabId = connStore.activeTabId
    const tab = connStore.createProgramTab(`New ${kind.toLowerCase()}`)
    const st = ensureProgramState(tab.tabId)
    st.objectType = kind
    if (kind === 'PACKAGE') {
      st.hasBody = true
      st.specSource = 'CREATE OR REPLACE PACKAGE pkg_new AS\n  PROCEDURE p_run(p_id IN NUMBER);\nEND pkg_new;\n'
      st.bodySource =
        'CREATE OR REPLACE PACKAGE BODY pkg_new AS\n  PROCEDURE p_run(p_id IN NUMBER) IS\n  BEGIN\n    NULL;\n  END p_run;\nEND pkg_new;\n'
    } else if (kind === 'FUNCTION') {
      st.specSource =
        'CREATE OR REPLACE FUNCTION fn_new(p_id IN NUMBER) RETURN NUMBER IS\nBEGIN\n  RETURN p_id;\nEND fn_new;\n'
    } else if (kind === 'TRIGGER') {
      st.specSource =
        'CREATE OR REPLACE TRIGGER trg_new\nBEFORE INSERT ON my_table\nFOR EACH ROW\nBEGIN\n  NULL;\nEND;\n'
    } else if (kind === 'VIEW') {
      st.specSource = 'CREATE OR REPLACE FORCE VIEW v_new AS\nSELECT SYSDATE AS dt FROM DUAL;\n'
    }
    st.savedSpecSource = st.specSource
    st.savedBodySource = st.bodySource
    pinTabToActiveProfile(tab.tabId, prevTabId).catch(() => {})
    return tab
  }

  async function openDbObject(owner: string, objectType: string, objectName: string) {
    const sourceTabId = connStore.activeTabId
    const norm = objectType.toUpperCase()
    const tab = connStore.createProgramTab(`${objectName} (${norm === 'PACKAGE BODY' ? 'PACKAGE' : norm})`)
    const st = ensureProgramState(tab.tabId)
    st.owner = owner.toUpperCase()
    st.objectName = objectName.toUpperCase()
    st.objectType = norm === 'PACKAGE BODY' ? 'PACKAGE' : norm === 'TYPE BODY' ? 'TYPE' : norm
    st.activeSection = norm === 'PACKAGE BODY' || norm === 'TYPE BODY' ? 'body' : 'spec'
    st.lastMessage = 'Loading source from Oracle...'

    if (!isWailsRuntime()) return
    try {
      await pinTabToActiveProfile(tab.tabId, sourceTabId)
      const loaded = await azurApi.loadProgramSource(tab.tabId, owner, objectType, objectName)
      st.owner = loaded.owner
      st.objectName = loaded.objectName
      st.objectType = loaded.objectType
      st.hasBody = loaded.hasBody
      st.specSource = loaded.specSource
      st.bodySource = loaded.bodySource
      st.savedSpecSource = loaded.specSource
      st.savedBodySource = loaded.bodySource
      st.specStatus = loaded.specStatus
      st.bodyStatus = loaded.bodyStatus
      st.errors = loaded.errors ?? []
      if (!loaded.hasBody) {
        st.activeSection = 'spec'
      } else if (!loaded.specSource && loaded.bodySource) {
        st.activeSection = 'body'
      }
      st.lastMessage =
        st.errors.length > 0
          ? `Loaded with ${st.errors.length} error(s)`
          : `Loaded ${loaded.owner}.${loaded.objectName}`
    } catch (e) {
      st.lastMessage = e instanceof Error ? e.message : String(e)
    }
  }

  async function saveProgramFile(tabId: string, saveAs = false): Promise<boolean> {
    if (!isWailsRuntime()) return false
    const st = ensureProgramState(tabId)
    if (connStore.settings.sqlFormatBeforeSave) {
      const fmtOpts = {
        keywordCase: connStore.settings.sqlFormatKeywordCase,
        tabSize: connStore.settings.editorTabSize,
        insertSpaces: connStore.settings.editorInsertSpaces
      }
      if (st.specSource.trim()) st.specSource = formatOracleSql(st.specSource, fmtOpts)
      if (st.hasBody && st.bodySource.trim()) st.bodySource = formatOracleSql(st.bodySource, fmtOpts)
    }
    try {
      const path = await azurApi.saveProgramFile(
        {
          owner: st.owner,
          objectName: st.objectName,
          objectType: st.objectType,
          specSource: st.specSource,
          bodySource: st.bodySource,
          hasBody: st.hasBody,
          filePath: st.filePath,
          specStatus: st.specStatus,
          bodyStatus: st.bodyStatus,
          errors: st.errors
        },
        saveAs
      )
      if (!path) return false
      st.filePath = path
      st.savedSpecSource = st.specSource
      st.savedBodySource = st.bodySource
      st.lastMessage = `Saved to ${path}`
      const tab = connStore.tabs.find((t) => t.tabId === tabId)
      const base = path.split(/[/\\]/).pop()
      if (tab && !st.objectName && base) {
        tab.title = base
      }
      toast.success(`Saved ${path}`)
      connStore.trackRecentFile(path).catch(() => {})
      return true
    } catch (e) {
      const msg = 'Save failed: ' + (e instanceof Error ? e.message : String(e))
      st.lastMessage = msg
      toast.error(msg)
      return false
    }
  }

  async function compileProgram(tabId: string, sectionOverride?: 'spec' | 'body' | 'both') {
    const st = ensureProgramState(tabId)
    if (st.compiling || !isWailsRuntime()) return
    const section = sectionOverride ?? (st.hasBody ? st.activeSection : 'spec')
    st.compiling = true
    st.lastMessage = `Compiling ${section}...`
    try {
      const res = await azurApi.compileProgram(tabId, {
        owner: st.owner,
        objectName: st.objectName,
        objectType: st.objectType,
        section,
        specSource: st.specSource,
        bodySource: st.bodySource
      })
      st.owner = res.owner || st.owner
      st.objectName = res.objectName || st.objectName
      st.objectType = res.objectType || st.objectType
      if (res.specStatus) st.specStatus = res.specStatus
      if (res.bodyStatus) st.bodyStatus = res.bodyStatus
      st.elapsedMs = res.elapsedMs
      st.lastMessage = res.message
      // Keep errors from untouched section when compiling single section
      if (section === 'both') {
        st.errors = res.errors ?? []
      } else {
        st.errors = [...st.errors.filter((e) => e.section !== section), ...(res.errors ?? [])]
      }
      const tab = connStore.tabs.find((t) => t.tabId === tabId)
      if (tab && st.objectName) {
        tab.title = `${st.objectName} (${st.objectType})`
      }
      // Invalidate/refresh assist metadata cleanly if needed
      if (res.ok) {
        toast.success(res.message || `Compiled successfully (${res.elapsedMs} ms)`)
        refreshAssistCache(tabId).catch(() => {})
      } else {
        toast.error(res.message || `Compiled with ${res.errors?.length ?? 0} error(s)`)
      }
    } catch (e) {
      st.lastMessage = e instanceof Error ? e.message : String(e)
      toast.error(st.lastMessage)
    } finally {
      st.compiling = false
    }
  }

  function openDiffTab(title = 'Compare / Diff') {
    const tab = connStore.createDiffTab(title)
    ensureDiffState(tab.tabId)
    return tab
  }

  async function openDiffForProgram(programTabId: string) {
    const pst = ensureProgramState(programTabId)
    const progTab = connStore.tabs.find((t) => t.tabId === programTabId)
    const sec = pst.activeSection
    const localSrc = sec === 'body' ? pst.bodySource : pst.specSource
    const diffTab = openDiffTab(`Diff: ${pst.objectName || 'Program'}`)
    const dst = ensureDiffState(diffTab.tabId)
    const profId = progTab?.session?.profileId ?? connStore.connections[0]?.id ?? 0

    dst.left = {
      mode: 'tab',
      label: `Editor (${sec})`,
      text: localSrc,
      profileId: profId,
      owner: pst.owner,
      objectType: pst.objectType,
      objectName: pst.objectName,
      section: sec,
      filePath: ''
    }
    dst.right = {
      mode: 'db',
      label: `DB ${pst.owner || 'USER'}.${pst.objectName}`,
      text: '',
      profileId: profId,
      owner: pst.owner,
      objectType: pst.objectType,
      objectName: pst.objectName,
      section: sec,
      filePath: ''
    }
    if (profId > 0 && pst.objectName) {
      await loadDiffSide(diffTab.tabId, 'right')
    }
  }

  async function openDiffForBrowserObject(owner: string, objectType: string, objectName: string) {
    const activeProf = connStore.activeTab?.session?.profileId ?? connStore.connections[0]?.id ?? 0
    const diffTab = openDiffTab(`Diff: ${objectName}`)
    const dst = ensureDiffState(diffTab.tabId)
    const norm = objectType.toUpperCase()
    const sec: 'spec' | 'body' = norm === 'PACKAGE BODY' || norm === 'TYPE BODY' ? 'body' : 'spec'
    const baseType = norm === 'PACKAGE BODY' ? 'PACKAGE' : norm === 'TYPE BODY' ? 'TYPE' : norm

    dst.left = {
      mode: 'db',
      label: `${owner}.${objectName}`,
      text: '',
      profileId: activeProf,
      owner,
      objectType: baseType,
      objectName,
      section: sec,
      filePath: ''
    }
    dst.right = {
      mode: 'db',
      label: `Compare Target`,
      text: '',
      profileId: activeProf,
      owner,
      objectType: baseType,
      objectName,
      section: sec,
      filePath: ''
    }
    if (activeProf > 0) {
      await loadDiffSide(diffTab.tabId, 'left')
    }
  }

  async function loadDiffSide(diffTabId: string, sideKey: 'left' | 'right') {
    if (!isWailsRuntime()) return
    const dst = ensureDiffState(diffTabId)
    const side = dst[sideKey]
    dst.loading = true
    try {
      if (side.mode === 'db') {
        if (!side.profileId || !side.objectName.trim()) {
          throw new Error('Select a connection profile and enter object name')
        }
        const txt = await azurApi.loadObjectSourceFromProfile(
          side.profileId,
          '',
          side.owner,
          side.objectType,
          side.objectName,
          side.section
        )
        side.text = txt
        const prof = connStore.connections.find((c) => c.id === side.profileId)
        side.label = `[${prof?.envTag ?? 'DB'}] ${side.owner || prof?.username?.toUpperCase() || ''}.${side.objectName.toUpperCase()} (${side.section})`
        dst.statusMsg = `Loaded ${sideKey} side from ${prof?.name ?? 'DB'}`
      } else if (side.mode === 'file') {
        const f = await azurApi.openTextFile()
        if (f && f.filePath) {
          side.filePath = f.filePath
          side.text = f.content
          side.label = f.name
          dst.statusMsg = `Loaded ${f.filePath}`
        }
      }
    } catch (e) {
      dst.statusMsg = e instanceof Error ? e.message : String(e)
    } finally {
      dst.loading = false
    }
  }

  function invalidKey(it: InvalidObject): string {
    return `${it.owner}.${it.objectType}:${it.objectName}`
  }

  function hookInvalidEvents() {
    if (invalidEventsHooked || !isWailsRuntime()) return
    invalidEventsHooked = true
    azurApi.onEvent('compiler:invalid-progress', (payload) => {
      const p = payload as {
        index: number
        total: number
        owner: string
        objectName: string
        objectType: string
        status: string
        errorCount: number
        message: string
      }
      invalidProgress.value = {
        index: p.index,
        total: p.total,
        current: `${p.owner}.${p.objectName} (${p.objectType})`
      }
      const key = invalidKey({
        owner: p.owner,
        objectName: p.objectName,
        objectType: p.objectType,
        status: p.status
      })
      invalidOutcomes.value[key] = {
        owner: p.owner,
        objectName: p.objectName,
        objectType: p.objectType,
        status: p.status,
        errorCount: p.errorCount,
        message: p.message
      }
    })
  }

  async function openInvalidModal() {
    hookInvalidEvents()
    invalidModalOpen.value = true
    await loadInvalidObjects()
  }

  async function loadInvalidObjects() {
    const tabId = connStore.activeTabId
    if (!tabId || !isWailsRuntime()) return
    invalidLoading.value = true
    invalidError.value = ''
    try {
      const list = await azurApi.listInvalidObjects(tabId, invalidOwnerScope.value)
      invalidItems.value = list
      const sel: Record<string, boolean> = {}
      for (const it of list) {
        sel[invalidKey(it)] = true
      }
      invalidSelectedKeys.value = sel
      invalidOutcomes.value = {}
      invalidProgress.value = { index: 0, total: list.length, current: '' }
    } catch (e) {
      invalidError.value = e instanceof Error ? e.message : String(e)
    } finally {
      invalidLoading.value = false
    }
  }

  async function runInvalidCompile(onlySelected = true) {
    const tabId = connStore.activeTabId
    if (!tabId || !isWailsRuntime() || invalidCompiling.value) return
    const items = onlySelected
      ? invalidItems.value.filter((it) => invalidSelectedKeys.value[invalidKey(it)])
      : invalidItems.value
    if (items.length === 0) return

    invalidCompiling.value = true
    invalidError.value = ''
    invalidProgress.value = { index: 0, total: items.length, current: 'Starting...' }
    try {
      const out = await azurApi.compileInvalidObjects(tabId, items)
      for (const o of out) {
        invalidOutcomes.value[invalidKey({ ...o })] = o
      }
      toast.success(`Compiled ${items.length} invalid object(s).`)
    } catch (e) {
      invalidError.value = e instanceof Error ? e.message : String(e)
      toast.error(invalidError.value)
    } finally {
      invalidCompiling.value = false
    }
  }

  async function cancelInvalidCompile() {
    const tabId = connStore.activeTabId
    if (!tabId || !isWailsRuntime()) return
    await azurApi.cancelInvalidCompile(tabId)
  }

  async function refreshAssistCache(tabId = connStore.activeTabId, notify = false) {
    if (!tabId || !isWailsRuntime()) return
    const t = connStore.tabs.find((x) => x.tabId === tabId)
    if (!t?.session || t.session.status !== 'connected') {
      if (notify) toast.warn('Tab is not connected — select a connection first.')
      return
    }
    const pk = profileKeyForTab(tabId)
    if (assistRefreshInFlight.has(tabId)) return
    assistRefreshInFlight.add(tabId)
    assistRefreshing.value = assistRefreshInFlight.size > 0
    try {
      if (notify) {
        await azurApi.invalidateColumnCache(pk, '', '')
      }
      assistSummary.value = await azurApi.refreshSchemaMetadata(tabId, pk)
      if (notify) {
        toast.success(`Reloaded columns & schema cache (${assistSummary.value.objectCount} objects)`)
        useWorkspaceStore().triggerSuggestTabEditor(tabId)
      }
    } catch (e) {
      if (notify) {
        toast.error('Reload columns failed: ' + (e instanceof Error ? e.message : String(e)))
      }
    } finally {
      assistRefreshInFlight.delete(tabId)
      assistRefreshing.value = assistRefreshInFlight.size > 0
    }
  }

  async function refreshColumnsAtCursor(tabId = connStore.activeTabId) {
    if (!tabId || !isWailsRuntime()) return
    const t = connStore.tabs.find((x) => x.tabId === tabId)
    if (!t?.session || t.session.status !== 'connected') {
      toast.warn('Tab is not connected — select a connection first.')
      return
    }
    if (assistRefreshInFlight.has(tabId)) return
    const ws = useWorkspaceStore()
    const snap = ws.getTabEditorSnapshot(tabId)
    const targets = snap ? resolveTablesAtCursor(snap.text, snap.cursorLine, snap.cursorCol) : []
    if (targets.length === 0) {
      toast.info('No table found at cursor — use Reload All to refresh entire schema.')
      return
    }
    const pk = profileKeyForTab(tabId)
    assistRefreshInFlight.add(tabId)
    assistRefreshing.value = assistRefreshInFlight.size > 0
    try {
      let totalCols = 0
      for (const target of targets) {
        await azurApi.invalidateColumnCache(pk, target.owner, target.table)
        const cols = await azurApi.getTableColumns(tabId, pk, target.owner, target.table)
        totalCols += cols.length
      }
      if (targets.length === 1) {
        const label = targets[0].owner ? `${targets[0].owner}.${targets[0].table}` : targets[0].table
        if (totalCols === 0) {
          toast.warn(`No columns found for ${label}. Try Reload All Schema & Columns.`)
        } else {
          toast.success(`Reloaded ${label} (${totalCols} cols)`)
        }
      } else {
        toast.success(`Reloaded ${targets.length} table(s) at cursor (${totalCols} cols)`)
      }
      ws.triggerSuggestTabEditor(tabId)
    } catch (e) {
      toast.error('Reload columns failed: ' + (e instanceof Error ? e.message : String(e)))
    } finally {
      assistRefreshInFlight.delete(tabId)
      assistRefreshing.value = assistRefreshInFlight.size > 0
    }
  }

  return {
    programMap,
    diffMap,
    invalidModalOpen,
    invalidOwnerScope,
    invalidItems,
    invalidSelectedKeys,
    invalidOutcomes,
    invalidLoading,
    invalidCompiling,
    invalidProgress,
    invalidError,
    assistRefreshing,
    assistSummary,
    profileKeyForTab,
    ensureProgramState,
    ensureDiffState,
    removeTabState,
    isSpecDirty,
    isBodyDirty,
    createBlankProgram,
    openDbObject,
    saveProgramFile,
    compileProgram,
    openDiffTab,
    openDiffForProgram,
    openDiffForBrowserObject,
    loadDiffSide,
    invalidKey,
    openInvalidModal,
    loadInvalidObjects,
    runInvalidCompile,
    cancelInvalidCompile,
    refreshAssistCache,
    refreshColumnsAtCursor
  }
})
