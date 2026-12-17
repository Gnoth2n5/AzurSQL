<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useConnectionStore } from './stores/connectionStore'
import { useWorkspaceStore } from './stores/workspaceStore'
import ConnectionTree from './components/connection/ConnectionTree.vue'
import LogonModal from './components/connection/LogonModal.vue'
import ObjectBrowser from './components/shell/ObjectBrowser.vue'
import WindowList from './components/shell/WindowList.vue'
import SqlWindow from './components/windows/SqlWindow.vue'

const store = useConnectionStore()
const workspace = useWorkspaceStore()

const leftPanel = ref<'objects' | 'connections' | 'windows'>('objects')
const sidebarWidth = ref(250)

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

function handleCloseTab(tabId: string) {
  workspace.removeTabState(tabId)
  store.closeTab(tabId)
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'F8') {
    e.preventDefault()
    if (store.activeTabId) {
      workspace.executeTab(store.activeTabId)
    }
  } else if (e.key === 'Escape' && e.shiftKey) {
    e.preventDefault()
    if (store.activeTabId) {
      workspace.cancelTab(store.activeTabId)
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
  } else if (e.ctrlKey && e.key === 'Tab') {
    e.preventDefault()
    const idx = store.tabs.findIndex((t) => t.tabId === store.activeTabId)
    if (idx >= 0 && store.tabs.length > 1) {
      const nextIdx = (idx + (e.shiftKey ? store.tabs.length - 1 : 1)) % store.tabs.length
      store.activeTabId = store.tabs[nextIdx].tabId
    }
  }
}

onMounted(() => {
  store.init()
  window.addEventListener('keydown', onKeyDown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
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

const activeWs = computed(() => (store.activeTabId ? workspace.ensureTabState(store.activeTabId) : null))
const activeGridRowCount = computed(() => {
  const ws = activeWs.value
  if (!ws || ws.activeResultIdx < 0) return null
  const r = ws.results[ws.activeResultIdx]
  if (!r || !r.columns?.length) return null
  return `${r.rows.length}${r.hasMore ? '+' : ''} rows`
})
</script>

<template>
  <div class="ide-shell">
    <!-- Top Compact Toolbar -->
    <header class="top-toolbar">
      <div class="brand mono">AzurSQL</div>
      <button class="primary" @click="store.openLogonModal(null)">Logon...</button>
      <button @click="handleNewTab">New SQL (Ctrl+N)</button>

      <div class="divider"></div>

      <button
        :disabled="!activeWs || activeWs.running || store.activeTab?.session?.status !== 'connected'"
        @click="store.activeTabId && workspace.executeTab(store.activeTabId)"
        title="Execute statement at cursor (F8)"
      >
        Execute (F8)
      </button>
      <button
        class="danger"
        :disabled="!activeWs?.running"
        @click="store.activeTabId && workspace.cancelTab(store.activeTabId)"
        title="Break running query (Shift+Esc)"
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

        <!-- SQL Window Body -->
        <div class="tab-content">
          <SqlWindow
            v-for="tab in store.tabs"
            v-show="tab.tabId === store.activeTabId"
            :key="tab.tabId"
            :tab-id="tab.tabId"
          />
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
      <template v-else>
        <div class="spacer"></div>
      </template>
      <span class="sb-sep">|</span>
      <span class="mono">{{ store.appInfo?.version || '0.2.0-g02' }}</span>
    </footer>

    <LogonModal />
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
</style>
