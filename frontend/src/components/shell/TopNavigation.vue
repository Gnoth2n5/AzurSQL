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
import AppIcon from './AppIcon.vue'
import { THEME_PRESETS } from '../../styles/themes'

const lightThemes = THEME_PRESETS.filter((t) => t.mode === 'light')
const darkThemes = THEME_PRESETS.filter((t) => t.mode === 'dark')

defineProps<{
  isConnected: boolean
  canExecute: boolean
  canSave: boolean
  isRunning: boolean
  isProgramTab: boolean
  dirtyTx: boolean
  sidebarCollapsed: boolean
  activeClipCount?: number
  activeClipName?: string
  clipsOpen?: boolean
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
  (e: 'toggleClips'): void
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

type MenuName = 'file' | 'session' | 'tools' | 'configure' | 'plugins' | 'theme' | 'reloadCols' | null
const openMenu = ref<MenuName>(null)
const reloadSplitRef = ref<HTMLElement | null>(null)
const reloadDropPos = ref<{ top: number; left: number }>({ top: 62, left: 8 })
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

function toggleReloadMenu() {
  if (openMenu.value === 'reloadCols') {
    openMenu.value = null
    return
  }
  const rect = reloadSplitRef.value?.getBoundingClientRect()
  if (rect) {
    const dropW = 285
    const left = Math.max(8, Math.min(window.innerWidth - dropW - 8, rect.right - dropW))
    reloadDropPos.value = { top: Math.round(rect.bottom + 2), left: Math.round(left) }
  }
  openMenu.value = 'reloadCols'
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
          <div class="m-item" @click="runAndClose(() => store.activeTabId && workspace.pasteAsInTabEditor(store.activeTabId, true))">
            <span>Paste as IN (...) List</span><span class="m-key">{{ keyHint('pasteAsIn', 'Ctrl+Shift+I') }}</span>
          </div>
          <div class="m-item" @click="runAndClose(() => store.activeTabId && workspace.pasteAsInTabEditor(store.activeTabId, false))">
            <span>Paste as IN (...) Numbers</span><span class="m-key"></span>
          </div>
          <div class="m-item" @click="runAndClose(() => emit('toggleClips'))">
            <span>Clipboard Lists (:CLIP / :CLIP_NUM)</span><span class="m-key"></span>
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
            @click="isConnected && !prog.assistRefreshing && runAndClose(() => prog.refreshColumnsAtCursor())"
          >
            <span>{{ prog.assistRefreshing ? 'Reloading Columns...' : 'Reload Columns at Cursor' }}</span><span class="m-key">{{ keyHint('reloadCols', 'Ctrl+Shift+R') }}</span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !isConnected || prog.assistRefreshing }"
            @click="isConnected && !prog.assistRefreshing && runAndClose(() => prog.refreshAssistCache(undefined, true))"
          >
            <span>Reload All Schema &amp; Columns</span><span class="m-key">{{ keyHint('reloadAllCols', 'Ctrl+Alt+Shift+R') }}</span>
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
            <span>Switch Light / Dark Mode ({{ store.activeTheme.mode === 'dark' ? 'Light' : 'Dark' }})</span>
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
          <AppIcon name="sidebar" :size="13" />
        </button>

        <div class="menu-wrap">
          <button
            class="dk-btn"
            :class="{ open: openMenu === 'theme' }"
            title="Quick Theme Switcher"
            aria-label="Switch theme"
            @click="toggleMenu('theme')"
          >
            <AppIcon :name="store.activeTheme.mode === 'dark' ? 'moon' : 'sun'" :size="13" />
            <span class="dk-txt">{{ store.settings.theme === 'system' ? 'System' : store.activeTheme.shortName }}</span>
          </button>
          <div v-if="openMenu === 'theme'" class="menu-drop theme-drop">
            <div class="m-hdr">Auto</div>
            <div
              class="m-item"
              :class="{ active: store.settings.theme === 'system' }"
              @click="runAndClose(() => void store.setTheme('system'))"
            >
              <span class="th-row">
                <span class="th-swatches" aria-hidden="true">
                  <span class="th-dot" style="background: #FFFFFF"></span>
                  <span class="th-dot" style="background: #1F3033"></span>
                  <span class="th-dot" style="background: #11769C"></span>
                </span>
                <span>System (Windows)</span>
              </span>
              <span class="th-chk">{{ store.settings.theme === 'system' ? '✓' : '' }}</span>
            </div>
            <div class="m-sep"></div>
            <div class="m-hdr">Light</div>
            <div
              v-for="t in lightThemes"
              :key="t.id"
              class="m-item"
              :class="{ active: store.settings.theme === t.id }"
              @click="runAndClose(() => void store.setTheme(t.id))"
            >
              <span class="th-row">
                <span class="th-swatches" aria-hidden="true">
                  <span class="th-dot" :style="{ background: t.swatches[0] }"></span>
                  <span class="th-dot" :style="{ background: t.swatches[1] }"></span>
                  <span class="th-dot" :style="{ background: t.swatches[2] }"></span>
                </span>
                <span>{{ t.name }}</span>
              </span>
              <span class="th-chk">{{ store.settings.theme === t.id ? '✓' : '' }}</span>
            </div>
            <div class="m-sep"></div>
            <div class="m-hdr">Dark</div>
            <div
              v-for="t in darkThemes"
              :key="t.id"
              class="m-item"
              :class="{ active: store.settings.theme === t.id }"
              @click="runAndClose(() => void store.setTheme(t.id))"
            >
              <span class="th-row">
                <span class="th-swatches" aria-hidden="true">
                  <span class="th-dot" :style="{ background: t.swatches[0] }"></span>
                  <span class="th-dot" :style="{ background: t.swatches[1] }"></span>
                  <span class="th-dot" :style="{ background: t.swatches[2] }"></span>
                </span>
                <span>{{ t.name }}</span>
              </span>
              <span class="th-chk">{{ store.settings.theme === t.id ? '✓' : '' }}</span>
            </div>
            <template v-if="store.customThemes.length > 0">
              <div class="m-sep"></div>
              <div class="m-hdr">Custom</div>
              <div
                v-for="t in store.customThemes"
                :key="t.id"
                class="m-item"
                :class="{ active: store.settings.theme === t.id }"
                :title="t.fileName || t.name"
                @click="runAndClose(() => void store.setTheme(t.id))"
              >
                <span class="th-row">
                  <span class="th-swatches" aria-hidden="true">
                    <span class="th-dot" :style="{ background: t.swatches[0] }"></span>
                    <span class="th-dot" :style="{ background: t.swatches[1] }"></span>
                    <span class="th-dot" :style="{ background: t.swatches[2] }"></span>
                  </span>
                  <span>{{ t.name }}</span>
                </span>
                <span class="th-chk">{{ store.settings.theme === t.id ? '✓' : '' }}</span>
              </div>
            </template>
            <div class="m-sep"></div>
            <div class="m-item" @click="runAndClose(() => void store.loadCustomThemes(true))">
              <span>Reload Custom Themes</span>
            </div>
            <div class="m-item" @click="runAndClose(() => void azurApi.openThemesFolder())">
              <span>Open Themes Folder...</span>
            </div>
          </div>
        </div>

        <button class="dk-btn" title="Preferences & Fonts" aria-label="Settings" @click="store.settingsOpen = true">
          <AppIcon name="settings" :size="13" />
          <span class="dk-txt">Settings</span>
        </button>

        <button
          class="dk-btn"
          :title="actionBarCollapsed ? 'Show Action Toolbar' : 'Collapse Action Toolbar'"
          aria-label="Toggle action toolbar"
          @click="actionBarCollapsed = !actionBarCollapsed"
        >
          <AppIcon :name="actionBarCollapsed ? 'chevron-down' : 'chevron-up'" :size="12" />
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
      <button :class="{ primary: !isConnected }" title="Connect / Logon to Oracle" aria-label="Logon" @click="store.openLogonModal(null)">
        <AppIcon name="key" :size="13" />
        <span>Logon</span>
      </button>

      <button title="New SQL Window (Ctrl+N)" aria-label="New SQL" @click="emit('newSql')">
        <AppIcon name="file-plus" :size="13" color="var(--accent)" fill="var(--accent-lime)" />
        <span>New SQL</span>
      </button>

      <button title="Open .sql / .pck / .prc / .tst file (Ctrl+O)" aria-label="Open file" @click="emit('openFile')">
        <AppIcon name="folder-open" :size="13" color="var(--accent)" />
        <span class="tb-txt-opt">Open</span>
      </button>

      <button :disabled="!canSave" title="Save File (Ctrl+S)" aria-label="Save file" @click="emit('save')">
        <AppIcon name="save" :size="13" color="var(--accent)" />
        <span class="tb-txt-opt">Save</span>
      </button>

      <div class="tb-sep"></div>

      <button
        :disabled="!canExecute"
        :title="isProgramTab ? 'Compile PL/SQL (F8)' : 'Execute Statement (F8)'"
        :aria-label="isProgramTab ? 'Compile' : 'Execute'"
        @click="emit('execute')"
      >
        <AppIcon name="play" :size="12" color="var(--success)" fill="var(--accent-lime)" />
        <span>{{ isProgramTab ? 'Compile' : 'Execute' }}</span>
      </button>

      <button
        class="danger"
        :disabled="!isRunning"
        title="Break Execution (Shift+Esc)"
        aria-label="Break execution"
        @click="emit('breakExec')"
      >
        <AppIcon name="stop" :size="11" />
        <span class="tb-txt-opt">Break</span>
      </button>

      <button :disabled="!isConnected" title="Explain Plan (F5)" aria-label="Explain plan" @click="emit('explain')">
        <AppIcon name="plan" :size="13" color="var(--accent)" />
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
        <AppIcon name="check" :size="13" color="var(--success)" />
        <span>Commit</span>
      </button>

      <button
        :class="{ 'tb-rollback-dirty': dirtyTx }"
        :disabled="!dirtyTx"
        title="Rollback Transaction (Shift+F10)"
        aria-label="Rollback transaction"
        @click="store.rollbackActiveTab"
      >
        <AppIcon name="rollback" :size="13" color="var(--danger)" />
        <span class="tb-txt-opt">Rollback</span>
      </button>

      <div class="tb-sep"></div>

      <button :disabled="!isConnected" title="Quick Data Search (Multi-Thread)" aria-label="Quick search" @click="tools.openQuickSearchTab()">
        <AppIcon name="search" :size="13" color="var(--accent)" />
        <span class="tb-txt-opt">Search</span>
      </button>

      <button title="Query History & Snippets (Ctrl+E)" aria-label="Query history" @click="tools.openHistoryModal()">
        <AppIcon name="history" :size="13" color="var(--accent)" />
        <span class="tb-txt-opt">History</span>
      </button>

      <button
        :class="{ 'tb-btn-active': clipsOpen }"
        :title="activeClipCount ? `Clipboard Lists — Active :CLIP = :${activeClipName} (${activeClipCount} items)` : 'Clipboard Lists (:CLIP / :CLIP_NUM)'"
        aria-label="Clipboard lists"
        @click="emit('toggleClips')"
      >
        <AppIcon name="clipboard" :size="13" color="var(--accent)" />
        <span class="tb-txt-opt">Clips</span>
        <span v-if="activeClipCount && activeClipCount > 0" class="tb-clip-badge mono">{{ activeClipCount }}</span>
      </button>

      <button title="Compare / Diff Viewer" aria-label="Compare diff" @click="prog.openDiffTab()">
        <AppIcon name="diff" :size="13" color="var(--accent)" />
        <span class="tb-txt-opt">Diff</span>
      </button>

      <div ref="reloadSplitRef" class="tb-split">
        <button
          class="tb-split-main"
          :disabled="!isConnected || prog.assistRefreshing"
          :title="`Reload Columns at Cursor (${keyHint('reloadCols', 'Ctrl+Shift+R')})`"
          aria-label="Reload columns at cursor"
          @click="prog.refreshColumnsAtCursor()"
        >
          <AppIcon name="refresh" :size="13" color="var(--accent)" />
          <span class="tb-txt-opt">Reload Cols</span>
        </button>
        <button
          class="tb-split-caret"
          :disabled="!isConnected || prog.assistRefreshing"
          title="Reload options"
          aria-label="Reload columns menu"
          @click.stop="toggleReloadMenu"
        >
          <AppIcon name="chevron-down" :size="10" />
        </button>
      </div>

      <Teleport to="body">
        <div
          v-if="openMenu === 'reloadCols'"
          class="tb-split-drop"
          :style="{ top: reloadDropPos.top + 'px', left: reloadDropPos.left + 'px' }"
          @mousedown.stop
        >
          <div
            class="m-item"
            :class="{ disabled: !isConnected || prog.assistRefreshing }"
            @click="isConnected && !prog.assistRefreshing && runAndClose(() => prog.refreshColumnsAtCursor())"
          >
            <span>Reload Columns at Cursor</span>
            <span class="m-key">{{ keyHint('reloadCols', 'Ctrl+Shift+R') }}</span>
          </div>
          <div
            class="m-item"
            :class="{ disabled: !isConnected || prog.assistRefreshing }"
            @click="isConnected && !prog.assistRefreshing && runAndClose(() => prog.refreshAssistCache(undefined, true))"
          >
            <span>Reload All Schema &amp; Columns</span>
            <span class="m-key">{{ keyHint('reloadAllCols', 'Ctrl+Alt+Shift+R') }}</span>
          </div>
        </div>
      </Teleport>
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
  color: var(--sb-text-strong);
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
  color: var(--sb-text-strong);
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
  color: var(--sb-text-strong);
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
.dk-btn:hover,
.dk-btn.open {
  background: var(--sb-hover);
  border-color: var(--sb-border);
  color: var(--sb-text-strong);
}
.theme-drop {
  left: auto;
  right: 0;
  min-width: 210px;
}
.theme-drop .m-item.active {
  background: var(--bg-selected);
  font-weight: 600;
}
.th-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.th-swatches {
  display: inline-flex;
  align-items: center;
  gap: 2px;
}
.th-dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  border: 1px solid rgba(128, 128, 128, 0.45);
  display: inline-block;
}
.th-chk {
  font-size: 11px;
  color: var(--accent);
  font-weight: 700;
  min-width: 12px;
  text-align: right;
}

.action-bar {
  height: 32px;
  padding: 0 8px;
  background: var(--bg-subbar);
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
  background: var(--success-bg);
  border-color: var(--success);
  color: var(--success);
  font-weight: 600;
}
.tb-rollback-dirty {
  background: var(--danger-bg);
  border-color: var(--danger);
  color: var(--danger);
  font-weight: 600;
}
.tb-btn-active {
  background: var(--bg-selected);
  border-color: var(--accent);
  color: var(--accent);
}
.tb-clip-badge {
  font-size: 9.5px;
  font-weight: 700;
  line-height: 1;
  padding: 2px 4px;
  border-radius: 8px;
  background: var(--accent);
  color: #fff;
}
.tb-split {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}
.tb-split-main {
  border-top-right-radius: 0;
  border-bottom-right-radius: 0;
  border-right: none;
}
.tb-split-caret {
  border-top-left-radius: 0;
  border-bottom-left-radius: 0;
  padding: 0 5px;
  min-width: 18px;
}
.tb-split-drop {
  position: fixed;
  z-index: var(--z-dropdown);
  min-width: 285px;
  background: var(--sb-bg);
  color: var(--sb-text);
  border: 1px solid var(--sb-border);
  border-radius: 3px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.3);
  padding: 3px 0;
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
