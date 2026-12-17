<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { useConnectionStore } from './stores/connectionStore'
import ConnectionTree from './components/connection/ConnectionTree.vue'
import LogonModal from './components/connection/LogonModal.vue'

const store = useConnectionStore()

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'F10' && !e.shiftKey) {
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
    store.createSqlTab(false)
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
</script>

<template>
  <div class="ide-shell">
    <!-- Top Compact Toolbar -->
    <header class="top-toolbar">
      <div class="brand mono">AzurSQL</div>
      <button class="primary" @click="store.openLogonModal(null)">Logon...</button>
      <button @click="store.createSqlTab(false)">New Tab (Ctrl+N)</button>

      <div class="divider"></div>

      <label class="tb-lbl">Session Mode:</label>
      <select :value="store.settings.sessionMode" @change="onChangeSessionMode">
        <option value="multi">Multi Session</option>
        <option value="dual">Dual Session</option>
        <option value="single">Single Session</option>
      </select>

      <div class="divider"></div>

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
        Rollback (Shift+F10)
      </button>

      <div class="spacer"></div>

      <button @click="store.toggleTheme">
        Theme: {{ store.settings.theme === 'classic' ? 'Classic Light' : 'Night' }}
      </button>
    </header>

    <!-- Main Split Workspace -->
    <div class="workspace-main">
      <ConnectionTree />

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
            <span
              class="dot"
              :class="tab.session ? 'st-' + tab.session.status : 'st-none'"
            ></span>
            <span>{{ tab.title }}</span>
            <span v-if="tab.session?.dirtyTx" class="dirty-mark">*</span>
            <button class="tab-close" @click.stop="store.closeTab(tab.tabId)">×</button>
          </div>
        </div>

        <!-- Per-Tab Connection Header & Disconnect Guard -->
        <div v-if="store.activeTab" class="tab-bar-sub">
          <span class="sub-lbl">Tab Connection Pin:</span>
          <select
            :value="store.activeTab.session?.profileId ?? 0"
            @change="onPinConnection"
          >
            <option :value="0">-- Select saved profile or click Logon --</option>
            <option v-for="c in store.connections" :key="c.id" :value="c.id">
              [{{ c.envTag }}] {{ c.name }} ({{ c.username }})
            </option>
          </select>

          <template v-if="store.activeTab.session">
            <span class="env-badge" :class="'env-' + store.activeTab.session.envTag">
              {{ store.activeTab.session.envTag }}
            </span>
            <span class="mono">
              {{ store.activeTab.session.username }}@{{ store.activeTab.session.database }}
              (SID: {{ store.activeTab.session.sid }})
            </span>
          </template>
        </div>

        <div
          v-if="store.activeTab?.session?.status === 'disconnected'"
          class="disconnect-banner"
        >
          <span>
            Session disconnected safely ({{ store.activeTab.session.lastError }}). No application crash.
          </span>
          <button class="primary" @click="store.reconnectActiveTab">Reconnect Tab</button>
        </div>

        <div v-if="store.lastBannerError" class="error-banner">
          <span>{{ store.lastBannerError }}</span>
          <button @click="store.lastBannerError = ''">Dismiss</button>
        </div>

        <!-- Workspace Body (Goal 1 Foundation View; Goal 2 adds Monaco + Virtual Grid here) -->
        <div class="tab-content">
          <div class="foundation-card">
            <h3>AzurSQL — Goal 1 Foundation Ready</h3>
            <p>
              Portable Windows x64 architecture (Zero-CGO: <b>go-ora/v2</b> + <b>modernc.org/sqlite</b> + <b>Windows DPAPI</b>).
            </p>
            <table class="kv-table mono">
              <tbody>
                <tr>
                  <td>Data Directory</td>
                  <td>{{ store.appInfo?.dataDir || '(Browser preview - launch AzurSQL.exe)' }}</td>
                </tr>
                <tr>
                  <td>SQLite Database</td>
                  <td>{{ store.appInfo?.dbPath || 'data/azursql.db' }}</td>
                </tr>
                <tr>
                  <td>Active TNS File</td>
                  <td>{{ store.tnsDiscovery.activeFile || 'None loaded' }} ({{ store.tnsEntries.length }} aliases)</td>
                </tr>
                <tr>
                  <td>Session Mode</td>
                  <td>{{ store.settings.sessionMode }} (Keep-Alive: {{ store.settings.keepAliveSeconds }}s)</td>
                </tr>
                <tr>
                  <td>Tab Status</td>
                  <td>
                    <template v-if="store.activeTab?.session">
                      {{ store.activeTab.session.status }} | SID={{ store.activeTab.session.sid }} |
                      DirtyTx={{ store.activeTab.session.dirtyTx }}
                    </template>
                    <template v-else>Not connected (double-click a profile or click Logon...)</template>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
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
        <span class="sb-sep">|</span>
        <span>Status: {{ store.activeTab.session.status }}</span>
      </template>
      <template v-else>
        <span>Disconnected — Ready</span>
      </template>
      <div class="spacer"></div>
      <span class="mono">{{ store.appInfo?.version || '0.1.0-g01' }}</span>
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
  padding: 4px 8px;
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
  padding: 12px;
  overflow: auto;
}
.foundation-card {
  max-width: 720px;
  padding: 12px 14px;
  border: 1px solid var(--border-color);
  background: var(--bg-chrome);
}
.foundation-card h3 {
  margin: 0 0 6px;
  font-size: 13px;
}
.foundation-card p {
  margin: 0 0 10px;
  color: var(--text-muted);
}
.kv-table {
  width: 100%;
  border-collapse: collapse;
  background: var(--bg-surface);
}
.kv-table td {
  border: 1px solid var(--border-color);
  padding: 4px 8px;
  font-size: 11px;
}
.kv-table td:first-child {
  width: 150px;
  color: var(--text-muted);
  background: var(--bg-subtle);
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
