<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useConnectionStore } from './stores/connectionStore'
import { useWorkspaceStore } from './stores/workspaceStore'
import { useProgramStore } from './stores/programStore'
import { useTestStore } from './stores/testStore'
import { useToolsStore } from './stores/toolsStore'
import { azurApi, isWailsRuntime } from './api/azursql'
import ConnectionTree from './components/connection/ConnectionTree.vue'
import LogonModal from './components/connection/LogonModal.vue'
import SettingsModal from './components/shell/SettingsModal.vue'
import ObjectBrowser from './components/shell/ObjectBrowser.vue'
import WindowList from './components/shell/WindowList.vue'
import SqlWindow from './components/windows/SqlWindow.vue'
import ProgramWindow from './components/windows/ProgramWindow.vue'
import DiffWindow from './components/windows/DiffWindow.vue'
import TestWindow from './components/windows/TestWindow.vue'
import PlanWindow from './components/windows/PlanWindow.vue'
import QuickSearchWindow from './components/windows/QuickSearchWindow.vue'
import SessionMonitorWindow from './components/windows/SessionMonitorWindow.vue'
import HistoryRecallModal from './components/windows/HistoryRecallModal.vue'
import WorkspaceModal from './components/windows/WorkspaceModal.vue'
import CompileInvalidModal from './components/windows/CompileInvalidModal.vue'

const store = useConnectionStore()
const workspace = useWorkspaceStore()
const prog = useProgramStore()
const testStore = useTestStore()
const tools = useToolsStore()

const leftPanel = ref<'objects' | 'connections' | 'windows'>('objects')
const sidebarWidth = ref(250)
const dragOverActive = ref(false)
const recentOpen = ref(false)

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
    if (!ws) return false
    const trimmed = ws.sqlText.trim()
    return (
      trimmed !== '' &&
      trimmed !== '-- Press F8 to execute statement at cursor\nSELECT USER, SYSDATE FROM DUAL;'
    )
  }
  if (tab.kind === 'program') {
    const p = prog.programMap[tabId]
    if (!p) return false
    return p.specSource !== p.savedSpecSource || (p.hasBody && p.bodySource !== p.savedBodySource)
  }
  return false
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

function handleCloseTab(tabId: string) {
  const tab = store.tabs.find((t) => t.tabId === tabId)
  const hasTx = Boolean(tab?.session?.dirtyTx)
  const hasEdits = isTabUnsaved(tabId)
  if (hasTx || hasEdits) {
    const reasons: string[] = []
    if (hasEdits) reasons.push('unsaved changes')
    if (hasTx) reasons.push('an uncommitted Oracle transaction')
    if (!window.confirm(`Close "${tab?.title || tabId}" with ${reasons.join(' and ')}?`)) {
      return
    }
  }
  workspace.removeTabState(tabId)
  prog.removeTabState(tabId)
  testStore.removeTabState(tabId)
  tools.removeTabState(tabId)
  store.closeTab(tabId)
}

async function openFileByPath(filePath: string) {
  recentOpen.value = false
  if (!filePath) return
  try {
    const res = await azurApi.openFileByPath(filePath)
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
    } else {
      workspace.openSqlInNewTab(res.name || 'SQL File', res.text, false)
    }
    await store.trackRecentFile(res.filePath)
  } catch (e) {
    store.lastBannerError = e instanceof Error ? e.message : String(e)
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
    if (['sql', 'pck', 'spc', 'bdy', 'prc', 'fnc', 'trg', 'vw'].includes(ext)) {
      const txt = await f.text()
      workspace.openSqlInNewTab(f.name, txt, false)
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
  }
}

function handleExplainAction() {
  if (!store.activeTab) return
  if (store.activeTab.kind === 'plan') {
    testStore.runExplainPlan(store.activeTab.tabId)
    return
  }
  const sqlTxt =
    store.activeTab.kind === 'sql'
      ? workspace.ensureTabState(store.activeTab.tabId).sqlText
      : ''
  testStore.openExplainPlan(sqlTxt, store.activeTab.tabId)
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'F8') {
    e.preventDefault()
    handleF8Action()
  } else if (e.key === 'F5') {
    e.preventDefault()
    handleExplainAction()
  } else if (e.key === 'Escape' && e.shiftKey) {
    e.preventDefault()
    if (store.activeTab?.kind === 'test') {
      testStore.cancelTestTab(store.activeTab.tabId)
    } else if (store.activeTabId) {
      workspace.cancelTab(store.activeTabId)
    }
  } else if (e.ctrlKey && e.key.toLowerCase() === 's') {
    if (store.activeTab?.kind === 'program') {
      e.preventDefault()
      prog.saveProgramFile(store.activeTab.tabId, e.shiftKey)
    }
  } else if (e.key === 'F10' && !e.shiftKey) {
    e.preventDefault()
    if (store.activeTab?.session?.dirtyTx) {
      store.commitActiveTab()
    }
  } else if (e.key === 'F10' && e.shiftKey) {
    e.preventDefault()
    if (store.activeTab?.session?.dirtyTx) {
      store.rollbackActiveTab()
    }
  } else if (e.ctrlKey && e.key.toLowerCase() === 'n') {
    e.preventDefault()
    handleNewTab()
  } else if (e.ctrlKey && e.key.toLowerCase() === 'e') {
    e.preventDefault()
    tools.openHistoryModal()
  } else if (e.ctrlKey && e.key === 'Tab') {
    e.preventDefault()
    const idx = store.tabs.findIndex((t) => t.tabId === store.activeTabId)
    if (idx >= 0 && store.tabs.length > 1) {
      const nextIdx = (idx + (e.shiftKey ? store.tabs.length - 1 : 1)) % store.tabs.length
      store.activeTabId = store.tabs[nextIdx].tabId
    }
  }
}

let recoveryTimer: ReturnType<typeof setInterval> | null = null

onMounted(async () => {
  await store.init()
  await tools.restoreRecoveryIfAvailable()
  if (isWailsRuntime()) {
    azurApi.onEvent('app:file-dropped', (payload) => {
      const paths = Array.isArray(payload) ? (payload as string[]) : []
      for (const p of paths) {
        openFileByPath(p)
      }
    })
  }
  window.addEventListener('keydown', onKeyDown)
  recoveryTimer = setInterval(() => {
    tools.saveRecoveryNow()
  }, 20000)
})

watch(
  () => store.activeTabId,
  () => {
    tools.saveRecoveryNow()
  }
)

watch(
  () => [store.activeTab?.tabId, store.activeTab?.session?.status, store.activeTab?.session?.profileId] as const,
  ([tId, status]) => {
    if (tId && status === 'connected') {
      prog.refreshAssistCache(tId).catch(() => {})
    }
  }
)

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  if (recoveryTimer) {
    clearInterval(recoveryTimer)
    recoveryTimer = null
  }
})

function onChangeSessionMode(ev: Event) {
  const val = (ev.target as HTMLSelectElement).value as 'multi' | 'dual' | 'single'
  store.setSessionMode(val)
}

function onPinConnection(ev: Event) {
  const id = Number((ev.target as HTMLSelectElement).value)
  if (id > 0) {
    store.switchActiveTabProfile(id)
  }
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
    @dragover.prevent="dragOverActive = true"
    @dragleave.self="dragOverActive = false"
    @drop.prevent="onHtmlFileDrop"
  >
    <div v-if="dragOverActive" class="drop-overlay">Drop .sql / .pck / .prc / .fnc / .trg / .vw files to open</div>
    <!-- Top Compact Toolbar -->
    <header class="top-toolbar">
      <div class="brand mono">AzurSQL</div>
      <button class="primary" @click="store.openLogonModal(null)">Logon...</button>
      <button @click="handleNewTab">New SQL (Ctrl+N)</button>
      <button @click="prog.createBlankProgram('PACKAGE')">New Program</button>
      <button @click="testStore.openBlankTestTab()">New Test</button>
      <button :disabled="!isConnected" title="Explain Plan (F5)" @click="handleExplainAction">Explain (F5)</button>
      <button @click="prog.openProgramFromFile()">Open...</button>
      <div class="recent-wrap">
        <button @click="recentOpen = !recentOpen">Recent ({{ store.settings.recentFiles?.length ?? 0 }})</button>
        <div v-if="recentOpen" class="recent-menu">
          <div v-if="!store.settings.recentFiles?.length" class="recent-empty">No recent files</div>
          <div
            v-for="rf in store.settings.recentFiles"
            :key="rf"
            class="recent-item mono"
            :title="rf"
            @click="openFileByPath(rf)"
          >
            {{ rf }}
          </div>
          <div v-if="store.settings.recentFiles?.length" class="recent-clear" @click="store.clearRecentFiles(); recentOpen = false">
            Clear Recent Files
          </div>
        </div>
      </div>
      <button @click="prog.openDiffTab()">Diff</button>
      <button :disabled="!isConnected" @click="prog.openInvalidModal()">Invalid Objects</button>
      <button :disabled="!isConnected" @click="tools.openQuickSearchTab()">Quick Search</button>
      <button :disabled="!isConnected" @click="tools.openMonitorTab()">Sessions</button>
      <button title="Recall History & Snippets (Ctrl+E)" @click="tools.openHistoryModal()">History (Ctrl+E)</button>
      <button @click="tools.openWorkspaceModal()">Workspace</button>
      <button
        :disabled="!isConnected || prog.assistRefreshing"
        title="Refresh Code Assistant schema metadata cache"
        @click="prog.refreshAssistCache()"
      >
        {{ prog.assistRefreshing ? 'Assist...' : '↻ Assist' }}
      </button>

      <div class="divider"></div>

      <button
        :disabled="
          !isConnected ||
          (store.activeTab?.kind === 'sql' && Boolean(activeWs?.running)) ||
          (store.activeTab?.kind === 'program' && Boolean(activeProg?.compiling)) ||
          (store.activeTab?.kind === 'test' && Boolean(activeTest?.running)) ||
          (store.activeTab?.kind === 'plan' && Boolean(activePlan?.running)) ||
          store.activeTab?.kind === 'diff' ||
          store.activeTab?.kind === 'search' ||
          store.activeTab?.kind === 'monitor'
        "
        @click="handleF8Action"
        title="SQL/Test Execute or Program Compile (F8)"
      >
        {{ store.activeTab?.kind === 'program' ? 'Compile (F8)' : 'Execute (F8)' }}
      </button>
      <button
        class="danger"
        :disabled="!(activeWs?.running || activeTest?.running)"
        @click="store.activeTabId && (store.activeTab?.kind === 'test' ? testStore.cancelTestTab(store.activeTabId) : workspace.cancelTab(store.activeTabId))"
        title="Break running execution (Shift+Esc)"
      >
        Break
      </button>

      <div class="divider"></div>

      <label class="tb-lbl">Mode:</label>
      <select :value="store.settings.sessionMode" @change="onChangeSessionMode">
        <option value="multi">Multi Session</option>
        <option value="dual">Dual Session</option>
        <option value="single">Single Session</option>
      </select>

      <button
        :disabled="!store.activeTab?.session?.dirtyTx"
        @click="store.commitActiveTab"
        title="Commit transaction (F10)"
      >
        Commit (F10)
      </button>
      <button
        :disabled="!store.activeTab?.session?.dirtyTx"
        @click="store.rollbackActiveTab"
        title="Rollback transaction (Shift+F10)"
      >
        Rollback
      </button>

      <div class="spacer"></div>

      <button @click="store.settingsOpen = true">Settings</button>
      <button @click="store.toggleTheme">
        Theme: {{ store.settings.theme === 'classic' ? 'Classic Light' : 'Night' }}
      </button>
    </header>

    <!-- Main Split Workspace -->
    <div class="workspace-main">
      <!-- Left Resizable Sidebar: Object Browser | Connections | Window List -->
      <div class="left-sidebar" :style="{ width: sidebarWidth + 'px' }">
        <div class="sb-switcher">
          <button :class="{ active: leftPanel === 'objects' }" @click="leftPanel = 'objects'">Objects</button>
          <button :class="{ active: leftPanel === 'connections' }" @click="leftPanel = 'connections'">Connections</button>
          <button :class="{ active: leftPanel === 'windows' }" @click="leftPanel = 'windows'">
            Windows ({{ store.tabs.length }})
          </button>
        </div>
        <div class="sb-body">
          <ObjectBrowser v-if="leftPanel === 'objects'" />
          <ConnectionTree v-else-if="leftPanel === 'connections'" />
          <WindowList v-else />
        </div>
      </div>

      <div class="v-splitter" @mousedown="onResizeSidebar"></div>

      <section class="center-pane">
        <!-- MDI Tab Strip -->
        <div class="tab-strip">
          <div
            v-for="tab in store.tabs"
            :key="tab.tabId"
            class="tab-item"
            :class="[
              { active: tab.tabId === store.activeTabId },
              tab.session ? 'stripe-' + tab.session.envTag : ''
            ]"
            @click="store.activeTabId = tab.tabId"
          >
            <span class="dot" :class="tab.session ? 'st-' + tab.session.status : 'st-none'"></span>
            <span>{{ tab.title }}</span>
            <span v-if="tab.session?.dirtyTx" class="dirty-mark">*</span>
            <button class="tab-close" @click.stop="handleCloseTab(tab.tabId)">×</button>
          </div>
        </div>

        <!-- Per-Tab Connection Pinning Bar -->
        <div v-if="store.activeTab" class="tab-bar-sub">
          <span class="sub-lbl">Tab Connection:</span>
          <select :value="store.activeTab.session?.profileId ?? 0" @change="onPinConnection">
            <option :value="0">-- Select saved connection or Logon --</option>
            <option v-for="c in store.connections" :key="c.id" :value="c.id">
              [{{ c.envTag }}] {{ c.name }} ({{ c.username }})
            </option>
          </select>

          <template v-if="store.activeTab.session">
            <span class="env-badge" :class="'env-' + store.activeTab.session.envTag">
              {{ store.activeTab.session.envTag }}
            </span>
            <span class="mono">
              {{ store.activeTab.session.username }}@{{ store.activeTab.session.database }} (SID {{ store.activeTab.session.sid }})
            </span>
          </template>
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
        <span class="mono">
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
      <span class="sb-sep">|</span>
      <span class="mono">{{ store.appInfo?.version || '1.0.0' }}</span>
    </footer>

    <LogonModal />
    <SettingsModal />
    <CompileInvalidModal />
    <HistoryRecallModal />
    <WorkspaceModal />
  </div>
</template>

<style scoped>
.ide-shell {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
}
.top-toolbar {
  height: 30px;
  padding: 0 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 5px;
}
.brand {
  font-weight: 700;
  font-size: 12px;
  margin-right: 6px;
}
.divider {
  width: 1px;
  height: 18px;
  background: var(--border-color);
  margin: 0 3px;
}
.tb-lbl {
  color: var(--text-muted);
  font-size: 11px;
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
  background: var(--bg-surface);
}
.sb-switcher {
  display: flex;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.sb-switcher button {
  flex: 1;
  height: 24px;
  border: none;
  border-right: 1px solid var(--border-color);
  background: var(--bg-chrome);
  border-radius: 0;
  font-size: 11px;
}
.sb-switcher button:last-child {
  border-right: none;
}
.sb-switcher button.active {
  background: var(--bg-surface);
  font-weight: 600;
  border-bottom: 2px solid var(--accent);
}
.sb-body {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.v-splitter {
  width: 4px;
  background: var(--bg-chrome);
  border-left: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
  cursor: col-resize;
}
.center-pane {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface);
}
.tab-strip {
  height: 26px;
  display: flex;
  align-items: flex-end;
  gap: 2px;
  padding: 2px 6px 0;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  overflow-x: auto;
}
.tab-item {
  height: 23px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 0 7px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-color);
  border-bottom: none;
  cursor: pointer;
  white-space: nowrap;
}
.tab-item.active {
  background: var(--bg-surface);
  font-weight: 600;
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
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  display: inline-block;
}
.st-connected {
  background: #2e7d32;
}
.st-disconnected {
  background: #c62828;
}
.st-reconnecting {
  background: #b26a00;
}
.st-none {
  background: #9aa4b2;
}
.dirty-mark {
  color: var(--danger);
  font-weight: 700;
}
.tab-close {
  border: none;
  background: transparent;
  height: 16px;
  padding: 0 3px;
  font-size: 12px;
}
.tab-bar-sub {
  padding: 3px 8px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 8px;
}
.sub-lbl {
  color: var(--text-muted);
}
.disconnect-banner,
.error-banner {
  padding: 5px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--env-prd-bg);
  color: var(--danger);
  border-bottom: 1px solid var(--danger);
}
.info-banner {
  padding: 5px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--env-dev-bg);
  color: var(--env-dev-fg);
  border-bottom: 1px solid var(--env-dev-fg);
}
.tab-content {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.status-bar {
  height: 22px;
  padding: 0 8px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
}
.sb-sep {
  color: var(--border-color);
}
.drop-overlay {
  position: fixed;
  inset: 0;
  z-index: 120;
  background: rgba(31, 111, 235, 0.14);
  border: 2px dashed var(--accent);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 16px;
  font-weight: 700;
  color: var(--accent);
  pointer-events: none;
}
.recent-wrap {
  position: relative;
}
.recent-menu {
  position: absolute;
  top: 24px;
  left: 0;
  z-index: 90;
  min-width: 280px;
  max-width: 440px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.2);
}
.recent-item {
  padding: 4px 8px;
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  border-bottom: 1px solid var(--border-color);
}
.recent-item:hover {
  background: var(--bg-selected);
}
.recent-empty {
  padding: 8px;
  color: var(--text-muted);
  font-size: 11px;
}
.recent-clear {
  padding: 4px 8px;
  font-size: 11px;
  color: var(--danger);
  cursor: pointer;
  text-align: center;
}
.recent-clear:hover {
  background: var(--bg-subtle);
}
</style>
