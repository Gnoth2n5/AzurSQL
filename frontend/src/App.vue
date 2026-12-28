<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue'
import { useConnectionStore, type WorkspaceTab } from './stores/connectionStore'
import { useWorkspaceStore } from './stores/workspaceStore'
import { useProgramStore } from './stores/programStore'
import { useTestStore } from './stores/testStore'
import { useToolsStore } from './stores/toolsStore'
import { useBrowserStore } from './stores/browserStore'
import { usePipelineStore } from './stores/pipelineStore'
import { useImportStore } from './stores/importStore'
import { useToastStore } from './stores/toastStore'
import { useDialogStore } from './stores/dialogStore'
import { azurApi, isWailsRuntime, type MemoryUsage, type OpenedFileResult } from './api/azursql'
import { DEFAULT_KEY_BINDINGS, matchesShortcut } from './utils/shortcuts'
import ConnectionTree from './components/connection/ConnectionTree.vue'
import LogonModal from './components/connection/LogonModal.vue'
import SettingsModal from './components/shell/SettingsModal.vue'
import TopNavigation from './components/shell/TopNavigation.vue'
import ToastHost from './components/shell/ToastHost.vue'
import AppDialogModal from './components/shell/AppDialogModal.vue'
import ObjectBrowser from './components/shell/ObjectBrowser.vue'
import FeatureErrorBoundary from './components/shell/FeatureErrorBoundary.vue'
import AppIcon from './components/shell/AppIcon.vue'
import SqlWindow from './components/windows/SqlWindow.vue'
import ProgramWindow from './components/windows/ProgramWindow.vue'
import TableInspectorWindow from './components/windows/TableInspectorWindow.vue'
import DiffWindow from './components/windows/DiffWindow.vue'
import TestWindow from './components/windows/TestWindow.vue'
import PlanWindow from './components/windows/PlanWindow.vue'
import QuickSearchWindow from './components/windows/QuickSearchWindow.vue'
import SessionMonitorWindow from './components/windows/SessionMonitorWindow.vue'
import PluginTabWindow from './components/windows/PluginTabWindow.vue'
import HistoryRecallModal from './components/windows/HistoryRecallModal.vue'
import WorkspaceModal from './components/windows/WorkspaceModal.vue'
import CompileInvalidModal from './components/windows/CompileInvalidModal.vue'

// Lazy-loaded so Task Pipeline stays fully isolated from initial boot and other windows.
const TaskPipelineWindow = defineAsyncComponent(() => import('./components/windows/TaskPipelineWindow.vue'))
const ImportDataModal = defineAsyncComponent(() => import('./components/windows/ImportDataModal.vue'))

const store = useConnectionStore()
const workspace = useWorkspaceStore()
const prog = useProgramStore()
const testStore = useTestStore()
const tools = useToolsStore()
const browser = useBrowserStore()
const pipelineStore = usePipelineStore()
const importStore = useImportStore()
const toast = useToastStore()
const dialog = useDialogStore()

const leftPanel = ref<'connections' | 'objects'>('connections')
const sidebarWidth = ref(240)
const sidebarCollapsed = ref(false)
const dragOverActive = ref(false)
const connMenuOpen = ref(false)
const winMenuOpen = ref(false)
const visibleTabs = computed(() => store.tabs.filter((t) => !t.hidden))

function onResizeSidebar(e: MouseEvent) {
  e.preventDefault()
  const startX = e.clientX
  const startW = sidebarWidth.value
  const onMove = (mv: MouseEvent) => {
    sidebarWidth.value = Math.min(460, Math.max(180, startW + (mv.clientX - startX)))
  }
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

function handleNewTab() {
  const prevSession = store.activeTab?.session
  const created = store.createSqlTab(false)
  if (prevSession?.profileId) {
    store.switchActiveTabProfile(prevSession.profileId).catch(() => {})
  }
  return created
}

function isTabUnsaved(tabId: string): boolean {
  const tab = store.tabs.find((t) => t.tabId === tabId)
  if (!tab) return false
  if (tab.kind === 'sql') {
    const ws = workspace.stateMap[tabId]
    return Boolean(ws && workspace.isSqlDirty(ws))
  }
  if (tab.kind === 'program') {
    const p = prog.programMap[tabId]
    return Boolean(p && (prog.isSpecDirty(p) || prog.isBodyDirty(p)))
  }
  if (tab.kind === 'test') {
    const ts = testStore.testMap[tabId]
    return Boolean(ts && testStore.isTestDirty(ts))
  }
  if (tab.kind === 'pipeline') {
    return pipelineStore.isTabDirtyConfig(tabId)
  }
  return false
}

function normalizeFilePath(p: string): string {
  return p.trim().replace(/\\/g, '/').toLowerCase()
}

function tabFilePath(tabId: string, kind: WorkspaceTab['kind']): string {
  if (kind === 'sql') return workspace.stateMap[tabId]?.filePath || ''
  if (kind === 'program') return prog.programMap[tabId]?.filePath || ''
  if (kind === 'test') return testStore.testMap[tabId]?.filePath || ''
  return ''
}

const canSaveActive = computed(() =>
  ['sql', 'program', 'test', 'pipeline'].includes(store.activeTab?.kind ?? '')
)

async function handleSaveActive(saveAs = false) {
  const tab = store.activeTab
  if (!tab) return
  let saved = false
  if (tab.kind === 'sql') {
    saved = await workspace.saveSqlFile(tab.tabId, saveAs)
  } else if (tab.kind === 'program') {
    saved = await prog.saveProgramFile(tab.tabId, saveAs)
  } else if (tab.kind === 'test') {
    saved = await testStore.saveTestFile(tab.tabId, saveAs)
  } else if (tab.kind === 'pipeline') {
    saved = await pipelineStore.saveCurrentPipeline(tab.tabId)
  }
  if (saved) {
    void tools.saveRecoveryNow()
  }
}

const dirtyUnsavedCount = computed(() => {
  let n = 0
  for (const t of store.tabs) {
    if (isTabUnsaved(t.tabId)) n++
  }
  return n
})

watch(
  dirtyUnsavedCount,
  (n) => {
    if (isWailsRuntime()) {
      azurApi.setDirtyEditorCount(n).catch(() => {})
    }
  },
  { immediate: true }
)

async function handleCloseTab(tabId: string) {
  const tab = store.tabs.find((t) => t.tabId === tabId)
  const hasTx = Boolean(tab?.session?.dirtyTx)
  const hasEdits = isTabUnsaved(tabId)
  if (hasTx || hasEdits) {
    const reasons: string[] = []
    if (hasEdits) reasons.push('unsaved changes')
    if (hasTx) reasons.push('an uncommitted Oracle transaction')
    const ok = await dialog.confirm({
      title: 'Close Tab — AzurSQL',
      message: `Close "${tab?.title || tabId}" with ${reasons.join(' and ')}?`,
      confirmLabel: 'Close Tab',
      cancelLabel: 'Keep Open',
      tone: hasTx ? 'danger' : 'warn'
    })
    if (!ok) return
  }
  workspace.removeTabState(tabId)
  prog.removeTabState(tabId)
  browser.removeTableTab(tabId)
  testStore.removeTabState(tabId)
  tools.removeTabState(tabId)
  pipelineStore.removeTabState(tabId)
  store.closeTab(tabId)
}

async function applyOpenedFile(res: OpenedFileResult) {
  if (!res || (!res.filePath && !res.text && !res.program)) return
  if (res.filePath) {
    const targetNorm = normalizeFilePath(res.filePath)
    const existing = store.tabs.find((t) => {
      const fp = tabFilePath(t.tabId, t.kind)
      return fp !== '' && normalizeFilePath(fp) === targetNorm
    })
    if (existing) {
      store.activeTabId = existing.tabId
      toast.info(`Switched to already open file: ${res.name || existing.title}`)
      await store.trackRecentFile(res.filePath)
      return
    }
  }
  if (res.kind === 'program' && res.program) {
    const tab = store.createProgramTab(res.program.objectName || res.name)
    const st = prog.ensureProgramState(tab.tabId)
    st.owner = res.program.owner
    st.objectName = res.program.objectName
    st.objectType = res.program.objectType || 'PROCEDURE'
    st.hasBody = res.program.hasBody
    st.specSource = res.program.specSource
    st.bodySource = res.program.bodySource
    st.savedSpecSource = res.program.specSource
    st.savedBodySource = res.program.bodySource
    st.filePath = res.filePath
    st.activeSection = !res.program.specSource && res.program.bodySource ? 'body' : 'spec'
    st.lastMessage = `Opened ${res.filePath}`
  } else if (res.kind === 'test') {
    const tab = store.createTestTab(res.name || 'Test Script')
    const st = testStore.ensureTestState(tab.tabId)
    st.script = res.text
    st.savedScript = res.text
    st.filePath = res.filePath
    st.scriptKey = res.filePath ? `file:${normalizeFilePath(res.filePath)}` : tab.tabId
    void testStore.scanBinds(tab.tabId)
  } else {
    workspace.openSqlInNewTab(res.name || 'SQL File', res.text, false, res.filePath)
  }
  if (res.filePath) {
    await store.trackRecentFile(res.filePath)
  }
}

async function handleOpenFile() {
  if (!isWailsRuntime()) return
  try {
    const res = await azurApi.openFile()
    await applyOpenedFile(res)
  } catch (e) {
    toast.error('Open file failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function openFileByPath(filePath: string) {
  if (!filePath) return
  try {
    const res = await azurApi.openFileByPath(filePath)
    await applyOpenedFile(res)
  } catch (e) {
    toast.error('Open file failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function onShellDragOver(e: DragEvent) {
  if (e.dataTransfer?.types?.includes('Files')) {
    e.preventDefault()
    dragOverActive.value = true
  }
}

async function onHtmlFileDrop(e: DragEvent) {
  dragOverActive.value = false
  const files = e.dataTransfer?.files
  if (!files || files.length === 0) return
  for (let i = 0; i < files.length; i++) {
    const f = files[i] as File & { path?: string }
    if (f.path && isWailsRuntime()) {
      await openFileByPath(f.path)
      continue
    }
    const ext = (f.name.split('.').pop() || '').toLowerCase()
    if (['sql', 'pck', 'spc', 'bdy', 'prc', 'fnc', 'trg', 'vw', 'tst'].includes(ext)) {
      const txt = await f.text()
      if (ext === 'tst') {
        const tab = store.createTestTab(f.name)
        const st = testStore.ensureTestState(tab.tabId)
        st.script = txt
        st.savedScript = txt
      } else {
        workspace.openSqlInNewTab(f.name, txt, false)
      }
    }
  }
}

function handleF8Action() {
  if (!store.activeTab) return
  if (store.activeTab.kind === 'program') {
    prog.compileProgram(store.activeTab.tabId)
  } else if (store.activeTab.kind === 'sql') {
    workspace.executeTab(store.activeTab.tabId)
  } else if (store.activeTab.kind === 'test') {
    testStore.executeTestTab(store.activeTab.tabId)
  } else if (store.activeTab.kind === 'plan') {
    testStore.runExplainPlan(store.activeTab.tabId)
  } else if (store.activeTab.kind === 'pipeline') {
    void pipelineStore.runPipeline(store.activeTab.tabId, false)
  }
}

function handleExplainAction() {
  if (!store.activeTab) return
  if (store.activeTab.kind === 'plan') {
    testStore.runExplainPlan(store.activeTab.tabId)
    return
  }
  let sqlTxt = ''
  if (store.activeTab.kind === 'sql') {
    const sel = workspace.getTabSelectedText(store.activeTab.tabId).trim()
    sqlTxt = sel || workspace.ensureTabState(store.activeTab.tabId).sqlText
  }
  testStore.openExplainPlan(sqlTxt, store.activeTab.tabId)
}

function isAnyModalOpen(): boolean {
  return Boolean(
    dialog.open ||
      store.logonOpen ||
      store.settingsOpen ||
      prog.invalidModalOpen ||
      tools.historyModalOpen ||
      tools.workspaceModalOpen ||
      importStore.open
  )
}

function onKeyDown(e: KeyboardEvent) {
  if (isAnyModalOpen()) {
    if (e.key === 'Escape' && !dialog.open && !store.settingsOpen) {
      if (importStore.open && !importStore.importing) {
        importStore.close()
      } else if (store.logonOpen) {
        store.logonOpen = false
      } else if (tools.historyModalOpen) {
        tools.historyModalOpen = false
      } else if (tools.workspaceModalOpen) {
        tools.workspaceModalOpen = false
      } else if (prog.invalidModalOpen && !prog.invalidCompiling) {
        prog.invalidModalOpen = false
      } else {
        return
      }
      e.preventDefault()
      e.stopPropagation()
    }
    return
  }

  const kb = { ...DEFAULT_KEY_BINDINGS, ...(store.settings.keyBindings || {}) }

  if (matchesShortcut(e, kb.execute)) {
    e.preventDefault()
    e.stopPropagation()
    handleF8Action()
  } else if (matchesShortcut(e, kb.explainPlan)) {
    e.preventDefault()
    e.stopPropagation()
    handleExplainAction()
  } else if (matchesShortcut(e, kb.breakExec)) {
    e.preventDefault()
    e.stopPropagation()
    if (store.activeTab?.kind === 'test') {
      testStore.cancelTestTab(store.activeTab.tabId)
    } else if (store.activeTab?.kind === 'pipeline') {
      pipelineStore.cancelTab(store.activeTab.tabId)
    } else if (store.activeTabId) {
      workspace.cancelTab(store.activeTabId)
    }
  } else if (matchesShortcut(e, kb.formatSql)) {
    e.preventDefault()
    e.stopPropagation()
    if (store.activeTabId) {
      workspace.formatTabEditor(store.activeTabId)
    }
  } else if (matchesShortcut(e, kb.toggleComment)) {
    e.preventDefault()
    e.stopPropagation()
    if (store.activeTabId) {
      workspace.toggleCommentTabEditor(store.activeTabId)
    }
  } else if (matchesShortcut(e, kb.pasteAsIn)) {
    e.preventDefault()
    e.stopPropagation()
    if (store.activeTabId) {
      workspace.pasteAsInTabEditor(store.activeTabId, true)
    }
  } else if (matchesShortcut(e, kb.reloadCols)) {
    e.preventDefault()
    e.stopPropagation()
    if (!prog.assistRefreshing) {
      void prog.refreshColumnsAtCursor()
    }
  } else if (matchesShortcut(e, kb.reloadAllCols)) {
    e.preventDefault()
    e.stopPropagation()
    if (!prog.assistRefreshing) {
      void prog.refreshAssistCache(undefined, true)
    }
  } else if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 's') {
    e.preventDefault()
    e.stopPropagation()
    if (canSaveActive.value) {
      void handleSaveActive(e.shiftKey)
    }
  } else if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'o') {
    e.preventDefault()
    e.stopPropagation()
    void handleOpenFile()
  } else if (matchesShortcut(e, kb.commit)) {
    e.preventDefault()
    e.stopPropagation()
    if (store.activeTab?.session?.dirtyTx) {
      store.commitActiveTab()
    } else {
      toast.info('No uncommitted changes to commit.')
    }
  } else if (matchesShortcut(e, kb.rollback)) {
    e.preventDefault()
    e.stopPropagation()
    if (store.activeTab?.session?.dirtyTx) {
      store.rollbackActiveTab()
    } else {
      toast.info('No uncommitted changes to rollback.')
    }
  } else if (matchesShortcut(e, kb.newSql)) {
    e.preventDefault()
    handleNewTab()
  } else if (matchesShortcut(e, kb.recallHistory)) {
    e.preventDefault()
    tools.openHistoryModal()
  } else if (matchesShortcut(e, kb.toggleSidebar)) {
    e.preventDefault()
    sidebarCollapsed.value = !sidebarCollapsed.value
  } else if (e.altKey && !e.ctrlKey && !e.metaKey && e.key.toLowerCase() === 'q') {
    if (store.togglePluginBossKey()) {
      e.preventDefault()
      e.stopPropagation()
    }
  } else if (e.altKey && !e.ctrlKey && !e.metaKey) {
    const matchedPlugin = store.plugins.find(
      (p) => !!p.shortcut && matchesShortcut(e, p.shortcut)
    )
    if (matchedPlugin) {
      e.preventDefault()
      e.stopPropagation()
      void store.openPluginTab(matchedPlugin.id)
    }
  } else if (e.ctrlKey && e.key === 'Tab') {
    e.preventDefault()
    const vis = visibleTabs.value
    const idx = vis.findIndex((t) => t.tabId === store.activeTabId)
    if (idx >= 0 && vis.length > 1) {
      const nextIdx = (idx + (e.shiftKey ? vis.length - 1 : 1)) % vis.length
      store.activeTabId = vis[nextIdx].tabId
    }
  }
}

let recoveryTimer: ReturnType<typeof setInterval> | null = null

function resetRecoveryTimer() {
  if (recoveryTimer) {
    clearInterval(recoveryTimer)
    recoveryTimer = null
  }
  const sec = store.settings.autoRecoverySeconds
  if (sec > 0) {
    recoveryTimer = setInterval(() => {
      tools.saveRecoveryNow()
    }, sec * 1000)
  }
}

function closeStripMenus() {
  connMenuOpen.value = false
  winMenuOpen.value = false
}

onMounted(async () => {
  window.addEventListener('keydown', onKeyDown, true)
  window.addEventListener('click', closeStripMenus)
  const t0 = performance.now()
  await store.init()
  const tInit = performance.now()
  await tools.restoreRecoveryIfAvailable()
  if (isWailsRuntime()) {
    try {
      const startupFiles = await azurApi.takeStartupFiles()
      if (Array.isArray(startupFiles)) {
        for (const p of startupFiles) {
          await openFileByPath(p)
        }
      }
    } catch {
      // Ignore startup file handoff errors so shell initialization continues.
    }
    azurApi
      .logClientEvent(
        'INFO',
        'PERF',
        'Frontend startup ready',
        `initMs=${Math.round(tInit - t0)} totalMs=${Math.round(performance.now() - t0)}`
      )
      .catch(() => {})
    azurApi.onEvent('app:file-dropped', (payload) => {
      const paths = Array.isArray(payload) ? (payload as string[]) : []
      for (const p of paths) {
        openFileByPath(p)
      }
    })
  }
  resetRecoveryTimer()
  void refreshMemoryStats()
  memTimer = window.setInterval(() => {
    if (document.visibilityState !== 'hidden') {
      void refreshMemoryStats()
    }
  }, 5000)
})

watch(
  () => store.settings.autoRecoverySeconds,
  () => {
    resetRecoveryTimer()
  }
)

watch(
  () => store.activeTabId,
  (id) => {
    const t = store.tabs.find((x) => x.tabId === id)
    if (t && t.kind !== 'plugin') {
      store.lastNonPluginTabId = id
    }
    tools.saveRecoveryNow()
  }
)

watch(
  () => `${store.activeTab?.tabId || ''}|${store.activeTab?.session?.status || ''}|${store.activeTab?.session?.profileId || ''}`,
  () => {
    const t = store.activeTab
    if (t?.tabId && t.session?.status === 'connected') {
      prog.refreshAssistCache(t.tabId).catch(() => {})
    }
  }
)

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown, true)
  window.removeEventListener('click', closeStripMenus)
  if (recoveryTimer) {
    clearInterval(recoveryTimer)
    recoveryTimer = null
  }
  if (memTimer) {
    clearInterval(memTimer)
    memTimer = null
  }
  stopUpdateTimer()
})

let updateStartupTimer: number | null = null
let updatePollTimer: number | null = null

function stopUpdateTimer() {
  if (updateStartupTimer !== null) {
    clearTimeout(updateStartupTimer)
    updateStartupTimer = null
  }
  if (updatePollTimer !== null) {
    clearInterval(updatePollTimer)
    updatePollTimer = null
  }
}

watch(
  () => [store.settings.autoCheckUpdates, store.settings.updateChannelUrl] as const,
  ([autoOn, url]) => {
    stopUpdateTimer()
    if (!isWailsRuntime() || !autoOn || !(url || '').trim()) return
    updateStartupTimer = window.setTimeout(() => {
      void store.checkForUpdate(true)
    }, 2500)
    updatePollTimer = window.setInterval(() => {
      void store.checkForUpdate(true)
    }, 30000)
  },
  { immediate: true }
)

const memUsage = ref<MemoryUsage | null>(null)
let memTimer: number | null = null

async function refreshMemoryStats() {
  if (!isWailsRuntime()) return
  try {
    memUsage.value = await azurApi.getMemoryUsage()
  } catch {
    // Ignore transient sampling errors
  }
}

function formatMemCompact(bytes: number): string {
  const mb = bytes / (1024 * 1024)
  if (mb >= 1024) {
    return `${(mb / 1024).toFixed(2)} GB`
  }
  return `${Math.round(mb)} MB`
}

const memDisplay = computed(() => (memUsage.value ? formatMemCompact(memUsage.value.totalBytes) : ''))

const memLevelClass = computed(() => {
  if (!memUsage.value) return ''
  const mb = memUsage.value.totalBytes / (1024 * 1024)
  if (mb >= 1200) return 'mem-high'
  if (mb >= 600) return 'mem-warn'
  return ''
})

const memTooltip = computed(() => {
  const u = memUsage.value
  if (!u) return ''
  const toMb = (b: number) => (b / (1024 * 1024)).toFixed(1)
  return `Total RAM: ${toMb(u.totalBytes)} MB (App: ${toMb(u.appBytes)} MB + WebView2: ${toMb(u.webViewBytes)} MB, ${u.webViewProcesses} WebView proc) — Click to refresh`
})

const sessionVerifiedTooltip = computed(() => {
  const s = store.activeTab?.session
  if (!s) return 'Switch / Pin Connection for current tab'
  const parts = [`${s.username}@${s.database}`, `SID ${s.sid}`]
  if (s.actualUser || s.actualDb || s.actualService) {
    const dbPart = s.actualService && s.actualService !== s.actualDb ? `${s.actualDb} (${s.actualService})` : (s.actualDb || s.actualService || '')
    parts.push(`Oracle: ${s.actualUser || s.username}@${dbPart}`)
  }
  return parts.join(' | ')
})

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value
}

const activeWs = computed(() =>
  store.activeTabId && store.activeTab?.kind === 'sql' ? workspace.ensureTabState(store.activeTabId) : null
)
const activeProg = computed(() =>
  store.activeTabId && store.activeTab?.kind === 'program' ? prog.ensureProgramState(store.activeTabId) : null
)
const activeTest = computed(() =>
  store.activeTabId && store.activeTab?.kind === 'test' ? testStore.ensureTestState(store.activeTabId) : null
)
const activePlan = computed(() =>
  store.activeTabId && store.activeTab?.kind === 'plan' ? testStore.ensurePlanState(store.activeTabId) : null
)
const isConnected = computed(() => store.activeTab?.session?.status === 'connected')
const isRunning = computed(() =>
  Boolean(
    activeWs.value?.running ||
      activeTest.value?.running ||
      (store.activeTab?.kind === 'pipeline' && pipelineStore.isTabRunning(store.activeTab.tabId))
  )
)
const canExecuteActive = computed(() => {
  if (!isConnected.value || !store.activeTab) return false
  const k = store.activeTab.kind
  if (k === 'sql') return !activeWs.value?.running
  if (k === 'program') return !activeProg.value?.compiling
  if (k === 'test') return !activeTest.value?.running
  if (k === 'plan') return !activePlan.value?.running
  if (k === 'pipeline') return !pipelineStore.isTabRunning(store.activeTab.tabId)
  return false
})
function handleBreakActive() {
  if (!store.activeTabId) return
  if (store.activeTab?.kind === 'test') {
    testStore.cancelTestTab(store.activeTabId)
  } else if (store.activeTab?.kind === 'pipeline') {
    pipelineStore.cancelTab(store.activeTabId)
  } else {
    workspace.cancelTab(store.activeTabId)
  }
}
const activeGridRowCount = computed(() => {
  const ws = activeWs.value
  if (!ws || ws.activeResultIdx < 0) return null
  const r = ws.results[ws.activeResultIdx]
  if (!r || !r.columns?.length) return null
  return `${r.rows.length}${r.hasMore ? '+' : ''} rows`
})
</script>

<template>
  <div
    class="ide-shell"
    style="--wails-drop-target: drop"
    @dragover="onShellDragOver"
    @dragleave.self="dragOverActive = false"
    @drop.prevent="onHtmlFileDrop"
  >
    <div v-if="dragOverActive" class="drop-overlay">Drop .sql / .pck / .prc / .fnc / .trg / .vw files to open</div>

    <TopNavigation
      :is-connected="isConnected"
      :can-execute="canExecuteActive"
      :can-save="canSaveActive"
      :is-running="isRunning"
      :is-program-tab="store.activeTab?.kind === 'program'"
      :dirty-tx="Boolean(store.activeTab?.session?.dirtyTx)"
      :sidebar-collapsed="sidebarCollapsed"
      @new-sql="handleNewTab"
      @open-file="handleOpenFile"
      @save="handleSaveActive(false)"
      @save-as="handleSaveActive(true)"
      @execute="handleF8Action"
      @break-exec="handleBreakActive"
      @explain="handleExplainAction"
      @open-path="openFileByPath"
      @toggle-sidebar="toggleSidebar"
    />

    <!-- Main Split Workspace -->
    <div class="workspace-main">
      <!-- Left Resizable Dark Slate Sidebar (#1F3033) — PL/SQL Dev 2-Tab Standard -->
      <div v-show="!sidebarCollapsed" class="left-sidebar" :style="{ width: sidebarWidth + 'px' }">
        <div class="sb-switcher">
          <button :class="{ active: leftPanel === 'connections' }" @click="leftPanel = 'connections'">Connections</button>
          <button :class="{ active: leftPanel === 'objects' }" @click="leftPanel = 'objects'">Objects</button>
        </div>
        <div class="sb-body">
          <ConnectionTree v-if="leftPanel === 'connections'" />
          <ObjectBrowser v-else />
        </div>
      </div>

      <div v-show="!sidebarCollapsed" class="v-splitter" @mousedown="onResizeSidebar"></div>

      <section class="center-pane">
        <!-- Streamlined MDI Tab Strip + Right Connection Pill + Window List Dropdown (▾) -->
        <div class="tab-strip-wrap">
          <div class="tab-strip">
            <div
              v-for="tab in visibleTabs"
              :key="tab.tabId"
              class="tab-item"
              :class="[
                { active: tab.tabId === store.activeTabId },
                tab.session ? 'stripe-' + tab.session.envTag : ''
              ]"
              :title="tabFilePath(tab.tabId, tab.kind) || tab.title"
              @click="store.activeTabId = tab.tabId"
            >
              <span class="dot" :class="tab.session ? 'st-' + tab.session.status : 'st-none'"></span>
              <span class="tab-title">{{ tab.title }}</span>
              <span v-if="isTabUnsaved(tab.tabId)" class="unsaved-mark" title="Unsaved file changes">•</span>
              <span v-if="tab.session?.dirtyTx" class="dirty-mark" title="Uncommitted transaction">*</span>
              <button class="tab-close" @click.stop="handleCloseTab(tab.tabId)">×</button>
            </div>
          </div>

          <div class="strip-right">
            <!-- Compact Connection Pin Pill -->
            <div class="strip-pop-wrap" @click.stop>
              <button
                class="conn-pill"
                :class="store.activeTab?.session ? 'pill-' + store.activeTab.session.envTag : ''"
                :title="sessionVerifiedTooltip"
                @click="connMenuOpen = !connMenuOpen; winMenuOpen = false"
              >
                <span
                  class="dot"
                  :class="store.activeTab?.session ? 'st-' + store.activeTab.session.status : 'st-none'"
                ></span>
                <span v-if="store.activeTab?.session" class="mono">
                  {{ store.activeTab.session.username }}@{{ store.activeTab.session.database }}
                </span>
                <span v-else>Connect</span>
                <span class="chev"><AppIcon name="chevron-down" :size="11" /></span>
              </button>
              <div v-if="connMenuOpen" class="strip-drop">
                <div class="sd-item sd-hdr" @click="connMenuOpen = false; store.openLogonModal(null)">
                  + New Oracle Logon...
                </div>
                <div class="sd-sep" v-if="store.connections.length"></div>
                <div
                  v-for="c in store.connections"
                  :key="c.id"
                  class="sd-item"
                  :class="{ active: store.activeTab?.session?.profileId === c.id }"
                  @click="connMenuOpen = false; store.switchActiveTabProfile(c.id)"
                >
                  <span class="env-badge" :class="'env-' + c.envTag">{{ c.envTag }}</span>
                  <span class="sd-txt">{{ c.name }} ({{ c.username }})</span>
                </div>
              </div>
            </div>

            <!-- Open Windows Switcher Button (matches PL/SQL Dev ∨) -->
            <div class="strip-pop-wrap" @click.stop>
              <button
                class="win-drop-btn"
                title="Open Windows List"
                @click="winMenuOpen = !winMenuOpen; connMenuOpen = false"
              >
                <span>{{ visibleTabs.length }}</span>
                <AppIcon name="chevron-down" :size="11" />
              </button>
              <div v-if="winMenuOpen" class="strip-drop">
                <div class="sd-hdr-static">Open Windows ({{ visibleTabs.length }})</div>
                <div
                  v-for="t in visibleTabs"
                  :key="t.tabId"
                  class="sd-item"
                  :class="{ active: t.tabId === store.activeTabId }"
                  @click="store.activeTabId = t.tabId; winMenuOpen = false"
                >
                  <span class="dot" :class="t.session ? 'st-' + t.session.status : 'st-none'"></span>
                  <span class="sd-txt">{{ t.title }}<span v-if="t.session?.dirtyTx" class="dirty-mark">*</span></span>
                  <button class="sd-x" @click.stop="handleCloseTab(t.tabId)">×</button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div v-if="store.activeTab?.session?.status === 'disconnected'" class="disconnect-banner">
          <span>
            Session disconnected safely ({{ store.activeTab.session.lastError }}).
          </span>
          <button class="primary" @click="store.reconnectActiveTab">Reconnect Tab</button>
        </div>

        <div v-if="store.lastBannerError" class="error-banner">
          <span>{{ store.lastBannerError }}</span>
          <button @click="store.lastBannerError = ''">Dismiss</button>
        </div>

        <div v-if="tools.recoveryNotice" class="info-banner">
          <span>{{ tools.recoveryNotice }}</span>
          <button @click="tools.recoveryNotice = ''">Dismiss</button>
        </div>

        <!-- Window Body (SQL | Program | Diff | Test | Plan | Search | Monitor) -->
        <div class="tab-content">
          <template v-for="tab in store.tabs" :key="tab.tabId">
            <ProgramWindow
              v-if="tab.kind === 'program'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <TableInspectorWindow
              v-else-if="tab.kind === 'table'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <DiffWindow
              v-else-if="tab.kind === 'diff'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <TestWindow
              v-else-if="tab.kind === 'test'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <PlanWindow
              v-else-if="tab.kind === 'plan'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <QuickSearchWindow
              v-else-if="tab.kind === 'search'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <SessionMonitorWindow
              v-else-if="tab.kind === 'monitor'"
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
            <PluginTabWindow
              v-else-if="tab.kind === 'plugin'"
              :active="tab.tabId === store.activeTabId && !tab.hidden"
              :tab-id="tab.tabId"
            />
            <FeatureErrorBoundary
              v-else-if="tab.kind === 'pipeline'"
              v-show="tab.tabId === store.activeTabId"
              feature-name="Task Pipeline"
              @close="handleCloseTab(tab.tabId)"
            >
              <TaskPipelineWindow :tab-id="tab.tabId" />
            </FeatureErrorBoundary>
            <SqlWindow
              v-else
              v-show="tab.tabId === store.activeTabId"
              :tab-id="tab.tabId"
            />
          </template>
        </div>
      </section>
    </div>

    <!-- Bottom Compact Status Bar -->
    <footer class="status-bar">
      <template v-if="store.activeTab?.session">
        <span class="env-badge" :class="'env-' + store.activeTab.session.envTag">
          {{ store.activeTab.session.envTag }}
        </span>
        <span class="mono" :title="sessionVerifiedTooltip">
          {{ store.activeTab.session.username }}@{{ store.activeTab.session.database }} | SID {{ store.activeTab.session.sid }}
        </span>
        <span class="sb-sep">|</span>
        <span>Tx: {{ store.activeTab.session.dirtyTx ? 'Uncommitted (F10)' : 'Clean' }}</span>
      </template>
      <template v-else>
        <span>Disconnected — Ready</span>
      </template>

      <template v-if="activeWs">
        <span class="sb-sep">|</span>
        <span class="mono">{{ activeWs.totalElapsedMs }} ms</span>
        <template v-if="activeGridRowCount">
          <span class="sb-sep">|</span>
          <span class="mono">{{ activeGridRowCount }}</span>
        </template>
        <div class="spacer"></div>
        <span class="mono">Ln {{ activeWs.cursorLine }}, Col {{ activeWs.cursorCol }}</span>
      </template>
      <template v-else-if="activeProg">
        <span class="sb-sep">|</span>
        <span class="mono">{{ activeProg.elapsedMs }} ms</span>
        <div class="spacer"></div>
        <span class="mono">Ln {{ activeProg.cursorLine }}, Col {{ activeProg.cursorCol }}</span>
      </template>
      <template v-else-if="activeTest">
        <span class="sb-sep">|</span>
        <span class="mono">{{ activeTest.elapsedMs }} ms</span>
        <div class="spacer"></div>
        <span class="mono">Ln {{ activeTest.cursorLine }}, Col {{ activeTest.cursorCol }}</span>
      </template>
      <template v-else-if="activePlan && activePlan.plan">
        <span class="sb-sep">|</span>
        <span class="mono">Cost {{ Math.round(activePlan.plan.totalCost) }} | {{ activePlan.plan.elapsedMs }} ms</span>
        <div class="spacer"></div>
      </template>
      <template v-else>
        <div class="spacer"></div>
      </template>
      <template v-if="memUsage">
        <span class="sb-sep">|</span>
        <span
          class="sb-mem mono"
          :class="memLevelClass"
          :title="memTooltip"
          @click="refreshMemoryStats"
        >RAM {{ memDisplay }}</span>
      </template>
      <template v-if="store.updateInfo?.available">
        <span class="sb-sep">|</span>
        <button
          type="button"
          class="sb-update-pill"
          :disabled="store.updateApplying"
          :title="store.updateInfo.summary + ' — Click to download & restart'"
          @click="store.applyUpdateNow()"
        >
          <AppIcon v-if="!store.updateApplying" name="arrow-up" :size="10" />
          {{ store.updateApplying ? 'Updating...' : 'Update' }}
        </button>
      </template>
      <span class="sb-sep">|</span>
      <span
        class="sb-ver mono"
        title="Click to check for local updates"
        @click="store.checkForUpdate(false)"
      >{{ store.appInfo?.version || '1.6.0' }}</span>
    </footer>

    <LogonModal />
    <SettingsModal />
    <CompileInvalidModal />
    <HistoryRecallModal />
    <WorkspaceModal />
    <FeatureErrorBoundary v-if="importStore.open" floating feature-name="Import Data" @close="importStore.close()">
      <ImportDataModal />
    </FeatureErrorBoundary>
    <ToastHost />
    <AppDialogModal />
  </div>
</template>

<style scoped>
.ide-shell {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
}
.spacer {
  flex: 1;
}
.workspace-main {
  flex: 1;
  min-height: 0;
  display: flex;
}
.left-sidebar {
  min-width: 180px;
  display: flex;
  flex-direction: column;
  background: var(--sb-bg);
  color: var(--sb-text);
}
.sb-switcher {
  display: flex;
  background: var(--sb-deep);
  border-bottom: 1px solid var(--sb-border);
}
.sb-switcher button {
  flex: 1;
  height: 26px;
  border: none;
  border-right: 1px solid var(--sb-border);
  background: var(--sb-deep);
  color: var(--sb-muted);
  border-radius: 0;
  font-size: 11px;
  font-weight: 500;
}
.sb-switcher button:hover:not(.active) {
  background: var(--sb-hover);
  color: var(--sb-text);
}
.sb-switcher button:last-child {
  border-right: none;
}
.sb-switcher button.active {
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  font-weight: 600;
  border-bottom: 2px solid var(--accent-lime);
}
.sb-body {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.v-splitter {
  width: 3px;
  background: var(--border-color);
  border: none;
  cursor: col-resize;
  transition: background 0.12s ease;
}
.v-splitter:hover {
  background: var(--accent);
}
.center-pane {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface);
}
.tab-strip-wrap {
  height: 28px;
  display: flex;
  align-items: flex-end;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  padding: 0 4px 0 6px;
  gap: 6px;
}
.tab-strip {
  flex: 1;
  min-width: 0;
  height: 28px;
  display: flex;
  align-items: flex-end;
  gap: 2px;
  padding-top: 3px;
  overflow-x: auto;
  overflow-y: hidden;
}
.tab-strip::-webkit-scrollbar {
  height: 4px;
}
.tab-item {
  height: 24px;
  max-width: 210px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 0 7px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-color);
  border-bottom: none;
  border-radius: 3px 3px 0 0;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}
.tab-title {
  overflow: hidden;
  text-overflow: ellipsis;
}
.tab-item:hover:not(.active) {
  background: var(--bg-subbar);
}
.tab-item.active {
  background: var(--bg-surface);
  font-weight: 600;
  border-top: 2px solid var(--accent);
}
.tab-item.stripe-DEV {
  border-top: 2px solid var(--env-dev-fg);
}
.tab-item.stripe-QAS {
  border-top: 2px solid var(--env-qas-fg);
}
.tab-item.stripe-PRD {
  border-top: 2px solid var(--env-prd-fg);
}
.strip-right {
  display: flex;
  align-items: center;
  gap: 4px;
  padding-bottom: 2px;
  flex-shrink: 0;
}
.strip-pop-wrap {
  position: relative;
}
.conn-pill {
  height: 22px;
  padding: 0 7px;
  font-size: 11px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  gap: 5px;
}
.conn-pill.pill-DEV {
  border-color: var(--env-dev-fg);
}
.conn-pill.pill-QAS {
  border-color: var(--env-qas-fg);
}
.conn-pill.pill-PRD {
  border-color: var(--env-prd-fg);
}
.win-drop-btn {
  height: 22px;
  padding: 0 6px;
  font-size: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
}
.chev {
  font-size: 10px;
  color: var(--text-muted);
}
.strip-drop {
  position: absolute;
  top: 23px;
  right: 0;
  z-index: var(--z-dropdown);
  min-width: 220px;
  max-width: 320px;
  max-height: 300px;
  overflow-y: auto;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.22);
  padding: 3px 0;
}
.sd-hdr-static {
  padding: 4px 10px;
  font-size: 10px;
  font-weight: 700;
  color: var(--text-muted);
  border-bottom: 1px solid var(--border-color);
}
.sd-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  font-size: 11px;
  cursor: pointer;
}
.sd-item.sd-hdr {
  font-weight: 600;
  color: var(--accent);
}
.sd-item:hover,
.sd-item.active {
  background: var(--bg-selected);
}
.sd-txt {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sd-x {
  height: 16px;
  padding: 0 4px;
  border: none;
  background: transparent;
}
.sd-sep {
  border-top: 1px solid var(--border-color);
  margin: 2px 0;
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  display: inline-block;
  flex-shrink: 0;
}
.st-connected {
  background: var(--accent-lime);
}
.st-disconnected {
  background: var(--danger);
}
.st-reconnecting {
  background: var(--warning);
}
.st-none {
  background: var(--sb-muted);
}
.unsaved-mark {
  color: var(--accent);
  font-weight: 700;
  line-height: 1;
}
.dirty-mark {
  color: var(--danger);
  font-weight: 700;
}
.tab-close {
  border: none;
  background: transparent;
  width: 18px;
  height: 18px;
  padding: 0;
  font-size: 12px;
}
.disconnect-banner,
.error-banner {
  padding: 5px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--danger-bg);
  color: var(--danger);
  border-bottom: 1px solid var(--danger);
}
.info-banner {
  padding: 5px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--success-bg);
  color: var(--success);
  border-bottom: 1px solid var(--success);
}
.tab-content {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.status-bar {
  height: 23px;
  padding: 0 8px;
  background: var(--sb-bg);
  color: var(--sb-text);
  border-top: 1px solid var(--sb-deep);
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  white-space: nowrap;
  overflow: hidden;
}
.sb-sep {
  color: var(--sb-border);
}
.sb-mem {
  cursor: pointer;
  padding: 0 4px;
  border-radius: 2px;
  color: var(--sb-text);
}
.sb-mem:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.sb-mem.mem-warn {
  color: var(--sb-warn);
}
.sb-mem.mem-high {
  color: var(--sb-danger);
}
.sb-update-pill {
  height: 17px;
  padding: 0 6px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--success);
  background: var(--success-bg);
  color: var(--success);
  font-size: 10px;
  font-weight: 600;
  cursor: pointer;
}
.sb-update-pill:hover:not(:disabled) {
  filter: brightness(1.08);
}
.sb-ver {
  cursor: pointer;
  padding: 0 3px;
  border-radius: var(--radius-xs);
}
.sb-ver:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.drop-overlay {
  position: fixed;
  inset: 0;
  z-index: var(--z-dropdown);
  background: rgba(17, 118, 156, 0.14);
  border: 2px dashed var(--accent);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 16px;
  font-weight: 700;
  color: var(--accent);
  pointer-events: none;
}
</style>
