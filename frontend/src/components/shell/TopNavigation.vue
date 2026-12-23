<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import { useToolsStore } from '../../stores/toolsStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { usePipelineStore } from '../../stores/pipelineStore'
import { useImportStore } from '../../stores/importStore'
import { useToastStore } from '../../stores/toastStore'
import { azurApi } from '../../api/azursql'
import { formatShortcutBadge } from '../../utils/shortcuts'
import appIcon from '../../assets/app-icon.png'

defineProps<{
  isConnected: boolean
  canExecute: boolean
  canSave: boolean
  isRunning: boolean
  isProgramTab: boolean
  dirtyTx: boolean
  sidebarCollapsed: boolean
}>()

const emit = defineEmits<{
  (e: 'newSql'): void
  (e: 'openFile'): void
  (e: 'save'): void
  (e: 'saveAs'): void
  (e: 'execute'): void
  (e: 'breakExec'): void
  (e: 'explain'): void
  (e: 'openPath', path: string): void
  (e: 'toggleSidebar'): void
}>()

const store = useConnectionStore()
const prog = useProgramStore()
const testStore = useTestStore()
const tools = useToolsStore()
const workspace = useWorkspaceStore()
const pipelineStore = usePipelineStore()
const importStore = useImportStore()
const toast = useToastStore()

function keyHint(action: string, fallback: string): string {
  return formatShortcutBadge(store.settings.keyBindings?.[action], fallback)
}

type MenuName = 'file' | 'session' | 'tools' | 'configure' | 'plugins' | null
const openMenu = ref<MenuName>(null)
const navRoot = ref<HTMLElement | null>(null)
const actionBarCollapsed = ref(false)
const isMaximised = ref(true)
let maxSyncTimer: number | null = null

const activeContextLabel = computed(() => {
  const tab = store.activeTab
  if (!tab) return ''
  if (tab.session?.status === 'connected' && tab.session.username && tab.session.database) {
    return `${tab.session.username}@${tab.session.database} — ${tab.title}`
  }
  return ''
})

const windowTitle = computed(() => {
  if (activeContextLabel.value) {
    return `${activeContextLabel.value} - AzurSQL`
  }
  return 'AzurSQL'
})

watch(
  windowTitle,
  (val) => {
    window.runtime?.WindowSetTitle?.(val)
  },
  { immediate: true }
)

async function syncMaximised() {
  try {
    if (window.runtime?.WindowIsMaximised) {
      isMaximised.value = Boolean(await window.runtime.WindowIsMaximised())
    }
  } catch {
    // Non-Wails browser preview fallback
  }
}

function onWindowResize() {
  if (maxSyncTimer !== null) {
    window.clearTimeout(maxSyncTimer)
  }
  maxSyncTimer = window.setTimeout(() => {
    maxSyncTimer = null
    void syncMaximised()
  }, 80)
}

function handleMinimise() {
  openMenu.value = null
  window.runtime?.WindowMinimise?.()
}

function handleToggleMaximise() {
  openMenu.value = null
  window.runtime?.WindowToggleMaximise?.()
}

function handleClose() {
  openMenu.value = null
  window.runtime?.Quit?.()
}

function toggleMenu(m: Exclude<MenuName, null>) {
  openMenu.value = openMenu.value === m ? null : m
}

function hoverMenu(m: Exclude<MenuName, null>) {
  if (openMenu.value !== null) {
    openMenu.value = m
  }
}

function runAndClose(fn: () => void) {
  openMenu.value = null
  fn()
}

function onDocClick(ev: MouseEvent) {
  if (openMenu.value && navRoot.value && !navRoot.value.contains(ev.target as Node)) {
    openMenu.value = null
  }
}

function onDocKey(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && openMenu.value) {
    openMenu.value = null
  }
}

onMounted(() => {
  window.addEventListener('mousedown', onDocClick)
  window.addEventListener('keydown', onDocKey)
  window.addEventListener('resize', onWindowResize)
  void syncMaximised()
})

onUnmounted(() => {
  window.removeEventListener('mousedown', onDocClick)
  window.removeEventListener('keydown', onDocKey)
  window.removeEventListener('resize', onWindowResize)
  if (maxSyncTimer !== null) {
    window.clearTimeout(maxSyncTimer)
  }
})

function setMode(m: 'multi' | 'dual' | 'single') {
  openMenu.value = null
  store.setSessionMode(m)
}

async function openDebugLog() {
  openMenu.value = null
  try {
    await azurApi.openLogFile()
  } catch (e) {
    toast.error('Cannot open log file: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function openLogFolder() {
  openMenu.value = null
  try {
    await azurApi.openLogFolder()
  } catch (e) {
    toast.error('Cannot open log folder: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function openPluginsFolder() {
  openMenu.value = null
  try {
    await azurApi.openPluginsFolder()
  } catch (e) {
    toast.error('Cannot open plug-ins folder: ' + (e instanceof Error ? e.message : String(e)))
  }
}
</script>

<template>
  <div ref="navRoot" class="top-nav">
    <!-- Tier 1: Merged Frameless Title & Dark Slate Teal Menu Bar (#1F3033) -->
    <div class="menu-bar">
      <div class="brand mono" title="AzurSQL Portable Oracle IDE (Double-click to Maximize/Restore)" @dblclick="handleToggleMaximise">
        <img :src="appIcon" alt="AzurSQL" class="brand-icon" />
        <span>AzurSQL</span>
      </div>

      <!-- File Menu -->
      <div class="menu-wrap">
        <button
          class="menu-btn"
          :class="{ open: openMenu === 'file' }"
          @click="toggleMenu('file')"
          @mouseenter="hoverMenu('file')"
        >
          File
        </button>
        <div v-if="openMenu === 'file'" class="menu-drop">
          <div class="m-item" @click="runAndClose(() => emit('newSql'))">
            <span>New SQL Window</span><span class="m-key">{{ keyHint('newSql', 'Ctrl+N') }}</span>
          </div>
          <div class="m-item" @click="runAndClose(() => prog.createBlankProgram('PACKAGE'))">
            <span>New Program (Package)</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => prog.createBlankProgram('PROCEDURE'))">
            <span>New Procedure / Function</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => testStore.openBlankTestTab())">
            <span>New Test Window</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => void pipelineStore.openPipelineTab())">
            <span>New Task Pipeline (Runbook)</span><span class="m-key"></span>
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="runAndClose(() => emit('openFile'))">
            <span>Open File...</span><span class="m-key">Ctrl+O</span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !canSave }"
            @click="canSave && runAndClose(() => emit('save'))"
          >
            <span>Save</span><span class="m-key">Ctrl+S</span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !canSave }"
            @click="canSave && runAndClose(() => emit('saveAs'))"
          >
            <span>Save As...</span><span class="m-key">Ctrl+Shift+S</span>
          </div>
          <div v-if="store.settings.recentFiles?.length" class="m-hdr">Recent Files</div>
          <div
            v-for="rf in (store.settings.recentFiles ?? []).slice(0, 6)"
            :key="rf"
            class="m-item m-sub mono"
            :title="rf"
            @click="runAndClose(() => emit('openPath', rf))"
          >
            {{ rf }}
          </div>
          <div
            v-if="store.settings.recentFiles?.length"
            class="m-item m-danger"
            @click="runAndClose(() => store.clearRecentFiles())"
          >
            Clear Recent Files
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="runAndClose(() => tools.openWorkspaceModal())">
            <span>Workspaces (Save / Load)...</span><span class="m-key"></span>
          </div>
        </div>
      </div>

      <!-- Session Menu -->
      <div class="menu-wrap">
        <button
          class="menu-btn"
          :class="{ open: openMenu === 'session' }"
          @click="toggleMenu('session')"
          @mouseenter="hoverMenu('session')"
        >
          Session
        </button>
        <div v-if="openMenu === 'session'" class="menu-drop">
          <div class="m-item" @click="runAndClose(() => store.openLogonModal(null))">
            <span>Logon...</span><span class="m-key"></span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !canExecute }"
            @click="canExecute && runAndClose(() => emit('execute'))"
          >
            <span>{{ isProgramTab ? 'Compile' : 'Execute' }}</span><span class="m-key">{{ keyHint('execute', 'F8') }}</span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !isRunning }"
            @click="isRunning && runAndClose(() => emit('breakExec'))"
          >
            <span>Break Execution</span><span class="m-key">{{ keyHint('breakExec', 'Shift+Esc') }}</span>
          </div>
          <div class="m-sep"></div>
          <div
            class="m-item"
            :class="{ disabled: !dirtyTx }"
            @click="dirtyTx && runAndClose(() => store.commitActiveTab())"
          >
            <span>Commit</span><span class="m-key">{{ keyHint('commit', 'F10') }}</span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !dirtyTx }"
            @click="dirtyTx && runAndClose(() => store.rollbackActiveTab())"
          >
            <span>Rollback</span><span class="m-key">{{ keyHint('rollback', 'Shift+F10') }}</span>
          </div>
          <div class="m-sep"></div>
          <div
            class="m-item"
            :class="{ disabled: !isConnected }"
            @click="isConnected && runAndClose(() => emit('explain'))"
          >
            <span>Explain Plan</span><span class="m-key">{{ keyHint('explainPlan', 'F5') }}</span>
          </div>
          <div class="m-sep"></div>
          <div class="m-hdr">Session Mode</div>
          <div class="m-item" @click="setMode('multi')">
            <span>{{ store.settings.sessionMode === 'multi' ? '✓ ' : '  ' }}Multi Session (1 per tab)</span>
          </div>
          <div class="m-item" @click="setMode('dual')">
            <span>{{ store.settings.sessionMode === 'dual' ? '✓ ' : '  ' }}Dual Session</span>
          </div>
          <div class="m-item" @click="setMode('single')">
            <span>{{ store.settings.sessionMode === 'single' ? '✓ ' : '  ' }}Single Session</span>
          </div>
        </div>
      </div>

      <!-- Tools Menu -->
      <div class="menu-wrap">
        <button
          class="menu-btn"
          :class="{ open: openMenu === 'tools' }"
          @click="toggleMenu('tools')"
          @mouseenter="hoverMenu('tools')"
        >
          Tools
        </button>
        <div v-if="openMenu === 'tools'" class="menu-drop">
          <div
            class="m-item"
            :class="{ disabled: !isConnected }"
            @click="isConnected && runAndClose(() => tools.openQuickSearchTab())"
          >
            <span>Quick Data Search (Multi-Thread)</span><span class="m-key"></span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !isConnected }"
            @click="isConnected && runAndClose(() => tools.openMonitorTab())"
          >
            <span>Session Monitor & Locks</span><span class="m-key"></span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !isConnected }"
            @click="isConnected && runAndClose(() => prog.openInvalidModal())"
          >
            <span>Compile Invalid Objects...</span><span class="m-key"></span>
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="runAndClose(() => store.activeTabId && workspace.formatTabEditor(store.activeTabId))">
            <span>Format / Beautify SQL</span><span class="m-key">{{ keyHint('formatSql', 'Ctrl+Shift+F') }}</span>
          </div>
          <div class="m-item" @click="runAndClose(() => store.activeTabId && workspace.toggleCommentTabEditor(store.activeTabId))">
            <span>Toggle Line Comment</span><span class="m-key">{{ keyHint('toggleComment', 'Ctrl+/') }}</span>
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="runAndClose(() => tools.openHistoryModal())">
            <span>Query History (FTS5) & Snippets</span><span class="m-key">{{ keyHint('recallHistory', 'Ctrl+E') }}</span>
          </div>
          <div class="m-item" @click="runAndClose(() => prog.openDiffTab())">
            <span>Compare / Diff Viewer...</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => void pipelineStore.openPipelineTab())">
            <span>Task Pipeline (Runbook)...</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => importStore.openStandalone())">
            <span>Import Data (Excel / CSV)...</span><span class="m-key"></span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !isConnected || prog.assistRefreshing }"
            @click="isConnected && !prog.assistRefreshing && runAndClose(() => prog.refreshAssistCache(undefined, true))"
          >
            <span>{{ prog.assistRefreshing ? 'Refreshing Code Assistant...' : 'Refresh Code Assistant Cache' }}</span><span class="m-key">{{ keyHint('reloadCols', 'Ctrl+Shift+R') }}</span>
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="openDebugLog()">
            <span>Open Debug Log (.txt)</span>
          </div>
          <div class="m-item" @click="openLogFolder()">
            <span>Open Log Folder</span>
          </div>
        </div>
      </div>

      <!-- Configure Menu -->
      <div class="menu-wrap">
        <button
          class="menu-btn"
          :class="{ open: openMenu === 'configure' }"
          @click="toggleMenu('configure')"
          @mouseenter="hoverMenu('configure')"
        >
          Configure
        </button>
        <div v-if="openMenu === 'configure'" class="menu-drop">
          <div class="m-item" @click="runAndClose(() => { store.settingsOpen = true })">
            <span>Preferences & Fonts...</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => store.toggleTheme())">
            <span>Switch Theme ({{ store.settings.theme === 'classic' ? 'Night' : 'Azur Teal Light' }})</span>
          </div>
          <div class="m-item" @click="runAndClose(() => void store.checkForUpdate(false))">
            <span>{{ store.updateChecking ? 'Checking for Updates...' : 'Check for Updates...' }}</span>
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="runAndClose(() => emit('toggleSidebar'))">
            <span>{{ sidebarCollapsed ? 'Show Sidebar' : 'Hide Sidebar' }}</span><span class="m-key">{{ keyHint('toggleSidebar', 'Ctrl+B') }}</span>
          </div>
        </div>
      </div>

      <!-- Plug-Ins Menu -->
      <div class="menu-wrap">
        <button
          class="menu-btn"
          :class="{ open: openMenu === 'plugins' }"
          @click="toggleMenu('plugins')"
          @mouseenter="hoverMenu('plugins')"
        >
          Plug-Ins
        </button>
        <div v-if="openMenu === 'plugins'" class="menu-drop">
          <div v-if="store.plugins.length === 0" class="m-item disabled">
            <span>No plug-ins in .\plugins\</span>
          </div>
          <div
            v-for="p in store.plugins"
            :key="p.id"
            class="m-item"
            :title="p.description || p.name"
            @click="runAndClose(() => store.openPluginTab(p.id))"
          >
            <span>{{ p.name }}</span><span class="m-key">{{ p.shortcut || '' }}</span>
          </div>
          <div class="m-sep"></div>
          <div class="m-item" @click="runAndClose(() => store.refreshPlugins(true))">
            <span>Reload Plug-Ins</span>
          </div>
          <div class="m-item" @click="openPluginsFolder()">
            <span>Open Plug-Ins Folder...</span>
          </div>
        </div>
      </div>

      <div class="title-drag-area" @dblclick="handleToggleMaximise">
        <span v-if="activeContextLabel" class="win-ctx-title mono">{{ activeContextLabel }}</span>
      </div>

      <!-- Right Utility Controls in Dark Menu Bar -->
      <div class="menu-right">
        <button class="dk-btn" title="Toggle Sidebar (Ctrl+B)" aria-label="Toggle sidebar" @click="emit('toggleSidebar')">
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
            <rect x="1.5" y="2.5" width="13" height="11" rx="1.5" stroke="currentColor" stroke-width="1.3" />
            <path d="M5.5 2.5v11" stroke="currentColor" stroke-width="1.3" />
          </svg>
        </button>

        <button class="dk-btn" title="Switch Theme" aria-label="Switch theme" @click="store.toggleTheme">
          <svg v-if="store.settings.theme === 'classic'" width="13" height="13" viewBox="0 0 16 16" fill="none">
            <path d="M12.5 10.2A5 5 0 015.8 3.5a5.5 5.5 0 106.7 6.7z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" />
          </svg>
          <svg v-else width="13" height="13" viewBox="0 0 16 16" fill="none">
            <circle cx="8" cy="8" r="3" stroke="currentColor" stroke-width="1.3" />
            <path d="M8 1.8v1.5M8 12.7v1.5M1.8 8h1.5M12.7 8h1.5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
          </svg>
          <span class="dk-txt">{{ store.settings.theme === 'classic' ? 'Night' : 'Light' }}</span>
        </button>

        <button class="dk-btn" title="Preferences & Fonts" aria-label="Settings" @click="store.settingsOpen = true">
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
            <circle cx="8" cy="8" r="2.2" stroke="currentColor" stroke-width="1.3" />
            <path d="M8 1.8v1.6M8 12.6v1.6M1.8 8h1.6M12.6 8h1.6M3.6 3.6l1.1 1.1M11.3 11.3l1.1 1.1M12.4 3.6l-1.1 1.1M4.7 11.3l-1.1 1.1" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
          </svg>
          <span class="dk-txt">Settings</span>
        </button>

        <button
          class="dk-btn"
          :title="actionBarCollapsed ? 'Show Action Toolbar' : 'Collapse Action Toolbar'"
          aria-label="Toggle action toolbar"
          @click="actionBarCollapsed = !actionBarCollapsed"
        >
          {{ actionBarCollapsed ? '▾' : '▴' }}
        </button>
      </div>

      <!-- Native-style Frameless Window Caption Controls -->
      <div class="win-controls">
        <button class="win-btn" title="Minimize" aria-label="Minimize window" @click="handleMinimise">
          <svg width="10" height="10" viewBox="0 0 10 10" fill="none">
            <path d="M1.5 5h7" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
          </svg>
        </button>
        <button
          class="win-btn"
          :title="isMaximised ? 'Restore Down' : 'Maximize'"
          :aria-label="isMaximised ? 'Restore window' : 'Maximize window'"
          @click="handleToggleMaximise"
        >
          <svg v-if="isMaximised" width="10" height="10" viewBox="0 0 10 10" fill="none">
            <path d="M3 2.5h4.5V7" stroke="currentColor" stroke-width="1.1" />
            <rect x="1.8" y="3.5" width="4.7" height="4.7" stroke="currentColor" stroke-width="1.1" />
          </svg>
          <svg v-else width="10" height="10" viewBox="0 0 10 10" fill="none">
            <rect x="1.8" y="1.8" width="6.4" height="6.4" stroke="currentColor" stroke-width="1.1" />
          </svg>
        </button>
        <button class="win-btn win-btn-close" title="Close" aria-label="Close application" @click="handleClose">
          <svg width="10" height="10" viewBox="0 0 10 10" fill="none">
            <path d="M2 2l6 6M8 2L2 8" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
          </svg>
        </button>
      </div>
    </div>

    <!-- Tier 2: Compact PL/SQL Dev Action Toolbar (#F0F2F5) -->
    <div v-show="!actionBarCollapsed" class="action-bar">
      <button class="primary" title="Connect / Logon to Oracle" aria-label="Logon" @click="store.openLogonModal(null)">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M6.5 7.5a3 3 0 112.8 4L8 12.8l-1.5 1.5H4.8v-1.7l2-2" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <span>Logon</span>
      </button>

      <button title="New SQL Window (Ctrl+N)" aria-label="New SQL" @click="emit('newSql')">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M3.5 2h6l3 3v9h-9V2z" stroke="var(--accent)" stroke-width="1.3" />
          <path d="M8 6.5v4M6 8.5h4" stroke="var(--accent-lime)" stroke-width="1.5" stroke-linecap="round" />
        </svg>
        <span>New SQL</span>
      </button>

      <button title="Open .sql / .pck / .prc / .tst file (Ctrl+O)" aria-label="Open file" @click="emit('openFile')">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M2 4.5h4l1.3 1.5H14v7H2v-8.5z" stroke="var(--accent)" stroke-width="1.3" stroke-linejoin="round" />
        </svg>
        <span class="tb-txt-opt">Open</span>
      </button>

      <button :disabled="!canSave" title="Save File (Ctrl+S)" aria-label="Save file" @click="emit('save')">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M3 2.5h8l2.5 2.5v8.5h-10.5v-11z" stroke="var(--accent)" stroke-width="1.3" stroke-linejoin="round" />
          <path d="M5.5 2.5v3.5h4.5v-3.5" stroke="var(--accent)" stroke-width="1.2" />
          <rect x="5" y="9" width="6" height="4.5" stroke="var(--accent)" stroke-width="1.2" />
        </svg>
        <span class="tb-txt-opt">Save</span>
      </button>

      <div class="tb-sep"></div>

      <button
        :disabled="!canExecute"
        :title="isProgramTab ? 'Compile PL/SQL (F8)' : 'Execute Statement (F8)'"
        :aria-label="isProgramTab ? 'Compile' : 'Execute'"
        @click="emit('execute')"
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M4 3l9 5-9 5V3z" fill="var(--accent-lime)" stroke="var(--env-dev-fg)" stroke-width="1" stroke-linejoin="round" />
        </svg>
        <span>{{ isProgramTab ? 'Compile' : 'Execute' }}</span>
      </button>

      <button
        class="danger"
        :disabled="!isRunning"
        title="Break Execution (Shift+Esc)"
        aria-label="Break execution"
        @click="emit('breakExec')"
      >
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none">
          <rect x="3" y="3" width="10" height="10" rx="1" fill="currentColor" />
        </svg>
        <span class="tb-txt-opt">Break</span>
      </button>

      <button :disabled="!isConnected" title="Explain Plan (F5)" aria-label="Explain plan" @click="emit('explain')">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <rect x="2" y="2.5" width="4" height="3" stroke="var(--accent)" stroke-width="1.3" />
          <rect x="10" y="6.5" width="4" height="3" stroke="var(--accent)" stroke-width="1.3" />
          <rect x="10" y="11" width="4" height="3" stroke="var(--accent)" stroke-width="1.3" />
          <path d="M4 5.5v7h6M4 8h6" stroke="var(--accent)" stroke-width="1.2" />
        </svg>
        <span class="tb-txt-opt">Explain</span>
      </button>

      <div class="tb-sep"></div>

      <button
        :class="{ 'tb-commit-dirty': dirtyTx }"
        :disabled="!dirtyTx"
        title="Commit Transaction (F10)"
        aria-label="Commit transaction"
        @click="store.commitActiveTab"
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M3 8.5l3.2 3.2L13 4.5" stroke="var(--env-dev-fg)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <span>Commit</span>
      </button>

      <button
        :class="{ 'tb-rollback-dirty': dirtyTx }"
        :disabled="!dirtyTx"
        title="Rollback Transaction (Shift+F10)"
        aria-label="Rollback transaction"
        @click="store.rollbackActiveTab"
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M6 4L2.5 7.5 6 11" stroke="var(--danger)" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
          <path d="M3 7.5h6.5a3.5 3.5 0 010 7H8" stroke="var(--danger)" stroke-width="1.4" stroke-linecap="round" />
        </svg>
        <span class="tb-txt-opt">Rollback</span>
      </button>

      <div class="tb-sep"></div>

      <button :disabled="!isConnected" title="Quick Data Search (Multi-Thread)" aria-label="Quick search" @click="tools.openQuickSearchTab()">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <circle cx="7" cy="7" r="4.3" stroke="var(--accent)" stroke-width="1.4" />
          <path d="M10.4 10.4l3.3 3.3" stroke="var(--accent)" stroke-width="1.5" stroke-linecap="round" />
        </svg>
        <span class="tb-txt-opt">Search</span>
      </button>

      <button title="Query History & Snippets (Ctrl+E)" aria-label="Query history" @click="tools.openHistoryModal()">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <circle cx="8" cy="8" r="5.5" stroke="var(--accent)" stroke-width="1.3" />
          <path d="M8 4.8V8l2.4 1.6" stroke="var(--accent)" stroke-width="1.4" stroke-linecap="round" />
        </svg>
        <span class="tb-txt-opt">History</span>
      </button>

      <button title="Compare / Diff Viewer" aria-label="Compare diff" @click="prog.openDiffTab()">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <rect x="2" y="2.5" width="5" height="11" stroke="var(--accent)" stroke-width="1.2" />
          <rect x="9" y="2.5" width="5" height="11" stroke="var(--accent)" stroke-width="1.2" />
        </svg>
        <span class="tb-txt-opt">Diff</span>
      </button>

      <button
        :disabled="!isConnected || prog.assistRefreshing"
        :title="`Reload Columns & Schema Cache (${keyHint('reloadCols', 'Ctrl+Shift+R')})`"
        aria-label="Reload columns"
        @click="prog.refreshAssistCache(undefined, true)"
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none">
          <path d="M13 8a5 5 0 11-1.35-3.42" stroke="var(--accent)" stroke-width="1.4" stroke-linecap="round" />
          <path d="M13 2.5v3h-3" stroke="var(--accent)" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <span class="tb-txt-opt">Reload Cols</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.top-nav {
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
  user-select: none;
}
.menu-bar {
  height: 30px;
  padding: 0 0 0 8px;
  background: var(--sb-bg);
  color: var(--sb-text);
  border-bottom: 1px solid var(--sb-deep);
  display: flex;
  align-items: center;
  gap: 2px;
  --wails-draggable: drag;
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 700;
  font-size: 12px;
  color: #FFFFFF;
  margin-right: 10px;
  white-space: nowrap;
  --wails-draggable: drag;
}
.brand-icon {
  width: 16px;
  height: 16px;
  border-radius: 3px;
  flex-shrink: 0;
  display: block;
}
.menu-wrap {
  position: relative;
  --wails-draggable: no-drag;
}
.menu-btn {
  height: 22px;
  padding: 0 8px;
  background: transparent;
  border: 1px solid transparent;
  color: var(--sb-text);
  font-size: 11px;
  border-radius: 2px;
  --wails-draggable: no-drag;
}
.menu-btn:hover,
.menu-btn.open {
  background: var(--sb-hover);
  border-color: var(--sb-border);
  color: #FFFFFF;
}
.menu-drop {
  position: absolute;
  top: 28px;
  left: 0;
  z-index: var(--z-dropdown);
  min-width: 240px;
  max-width: 340px;
  --wails-draggable: no-drag;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.22);
  padding: 3px 0;
}
.m-hdr {
  padding: 3px 10px;
  font-size: 10px;
  font-weight: 700;
  color: var(--text-muted);
  text-transform: uppercase;
}
.m-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 5px 10px;
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
}
.m-item:hover:not(.disabled) {
  background: var(--bg-selected);
  color: var(--text-primary);
}
.m-item.disabled {
  opacity: 0.45;
  cursor: default;
}
.m-item.m-sub {
  font-size: 10px;
  overflow: hidden;
  text-overflow: ellipsis;
  display: block;
}
.m-item.m-danger {
  color: var(--danger);
}
.m-key {
  font-size: 10px;
  color: var(--text-muted);
}
.m-sep {
  border-top: 1px solid var(--border-color);
  margin: 3px 0;
}
.title-drag-area {
  flex: 1;
  height: 100%;
  min-width: 24px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  --wails-draggable: drag;
}
.win-ctx-title {
  font-size: 11px;
  color: var(--sb-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  pointer-events: none;
}
.menu-right {
  display: flex;
  align-items: center;
  gap: 5px;
  --wails-draggable: no-drag;
}
.win-controls {
  display: flex;
  align-items: stretch;
  height: 100%;
  margin-left: 6px;
  border-left: 1px solid var(--sb-deep);
  --wails-draggable: no-drag;
}
.win-btn {
  width: 40px;
  height: 100%;
  padding: 0;
  border: none;
  border-radius: 0;
  background: transparent;
  color: var(--sb-text);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  --wails-draggable: no-drag;
}
.win-btn:hover {
  background: var(--sb-hover);
  color: #FFFFFF;
}
.win-btn-close:hover {
  background: #C42B1C;
  color: #FFFFFF;
}
.dk-lbl {
  font-size: 11px;
  color: var(--sb-muted);
  white-space: nowrap;
}
.dk-select {
  height: 20px;
  padding: 0 4px;
  font-size: 11px;
  background: var(--sb-deep);
  color: var(--sb-text);
  border: 1px solid var(--sb-border);
}
.dk-btn {
  height: 20px;
  padding: 0 6px;
  font-size: 11px;
  background: transparent;
  color: var(--sb-text);
  border: 1px solid transparent;
  --wails-draggable: no-drag;
}
.dk-btn:hover {
  background: var(--sb-hover);
  border-color: var(--sb-border);
  color: #FFFFFF;
}

.action-bar {
  height: 32px;
  padding: 0 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 4px;
  overflow-x: auto;
  overflow-y: hidden;
}
.action-bar::-webkit-scrollbar {
  height: 4px;
}
.tb-sep {
  width: 1px;
  height: 18px;
  background: var(--border-color);
  margin: 0 3px;
  flex-shrink: 0;
}
.tb-commit-dirty {
  background: var(--env-dev-bg);
  border-color: var(--env-dev-fg);
  color: var(--env-dev-fg);
  font-weight: 600;
}
.tb-rollback-dirty {
  background: var(--env-prd-bg);
  border-color: var(--danger);
  color: var(--danger);
  font-weight: 600;
}

@media (max-width: 1120px) {
  .tb-txt-opt,
  .dk-txt,
  .dk-lbl {
    display: none;
  }
}
@media (max-width: 980px) {
  .win-ctx-title {
    display: none;
  }
}
</style>
