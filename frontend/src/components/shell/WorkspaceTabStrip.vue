<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useConnectionStore, type WorkspaceTab } from '../../stores/connectionStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import { buildSqlSnippetPreview, inferSqlTabLabel } from '../../utils/sqlTabTitle'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  isTabUnsaved: (tabId: string) => boolean
  tabFilePath: (tabId: string, kind: WorkspaceTab['kind']) => string
  sessionTooltip: string
}>()

const emit = defineEmits<{
  'close-tab': [tabId: string]
  'close-tabs': [tabIds: string[]]
  'duplicate-sql-tab': [tabId: string]
}>()

const store = useConnectionStore()
const workspace = useWorkspaceStore()
const prog = useProgramStore()
const testStore = useTestStore()

const stripEl = ref<HTMLElement | null>(null)
const connMenuOpen = ref(false)
const winMenuOpen = ref(false)
const winSearch = ref('')
const winSearchRef = ref<HTMLInputElement | null>(null)
const winActiveIdx = ref(0)

// Inline rename state
const editingTabId = ref('')
const editingTitle = ref('')
const renameInputRef = ref<HTMLInputElement | null>(null)

// Drag reorder state
const dragTabId = ref('')
const dropTargetId = ref('')
const dropSide = ref<'before' | 'after'>('after')

// Context menu state
const ctxMenu = ref<{
  open: boolean
  x: number
  y: number
  tabId: string
}>({ open: false, x: 0, y: 0, tabId: '' })

const visibleTabs = computed(() => store.tabs.filter((t) => !t.hidden))

function getTabRawText(tab: WorkspaceTab): string {
  if (tab.kind === 'sql') return workspace.stateMap[tab.tabId]?.sqlText || ''
  if (tab.kind === 'program') {
    const p = prog.programMap[tab.tabId]
    return p ? `${p.owner}.${p.objectName}\n${p.specSource}\n${p.bodySource}` : ''
  }
  if (tab.kind === 'test') return testStore.testMap[tab.tabId]?.script || ''
  if (tab.kind === 'plan') return testStore.planMap[tab.tabId]?.sqlText || ''
  return ''
}

function getInferredSqlLabel(tab: WorkspaceTab): string {
  if (tab.kind !== 'sql' || tab.customTitle) return ''
  if (props.tabFilePath(tab.tabId, tab.kind)) return ''
  return inferSqlTabLabel(workspace.stateMap[tab.tabId]?.sqlText || '')
}

function displayTabTitle(tab: WorkspaceTab): string {
  const inferred = getInferredSqlLabel(tab)
  return inferred || tab.title
}

function tabTooltip(tab: WorkspaceTab): string {
  const parts: string[] = []
  const fp = props.tabFilePath(tab.tabId, tab.kind)
  const inferred = getInferredSqlLabel(tab)
  if (fp) {
    parts.push(fp)
  } else if (inferred) {
    parts.push(`${tab.title} · ${inferred}`)
  } else {
    parts.push(tab.title)
  }
  if (tab.session) {
    parts.push(`${tab.session.username}@${tab.session.database}`)
  }
  return parts.join(' | ')
}

function sqlSnippetForTab(tab: WorkspaceTab): string {
  if (tab.kind !== 'sql') return ''
  return buildSqlSnippetPreview(workspace.stateMap[tab.tabId]?.sqlText || '', 68)
}

const filteredWinTabs = computed(() => {
  const q = winSearch.value.trim().toLowerCase()
  if (!q) return visibleTabs.value
  return visibleTabs.value.filter((t) => {
    const hay = [
      displayTabTitle(t),
      t.title,
      props.tabFilePath(t.tabId, t.kind),
      t.session?.username || '',
      t.session?.database || '',
      t.session?.envTag || '',
      getTabRawText(t)
    ]
      .join(' ')
      .toLowerCase()
    return hay.includes(q)
  })
})

watch(filteredWinTabs, (list) => {
  if (list.length === 0) winActiveIdx.value = 0
  else if (winActiveIdx.value >= list.length) winActiveIdx.value = list.length - 1
})

watch(
  () => store.activeTabId,
  () => {
    nextTick(() => {
      const activeEl = stripEl.value?.querySelector('.tab-item.active') as HTMLElement | null
      activeEl?.scrollIntoView({ inline: 'nearest', block: 'nearest' })
    })
  }
)

function onStripWheel(e: WheelEvent) {
  const el = stripEl.value
  if (!el || el.scrollWidth <= el.clientWidth) return
  const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY
  if (delta !== 0) {
    e.preventDefault()
    el.scrollLeft += delta
  }
}

function onTabAuxClick(e: MouseEvent, tab: WorkspaceTab) {
  if (e.button === 1 && !tab.pinned) {
    emit('close-tab', tab.tabId)
  }
}

// Inline rename
function startRename(tab: WorkspaceTab) {
  closeMenus()
  editingTabId.value = tab.tabId
  editingTitle.value = tab.customTitle ? tab.title : displayTabTitle(tab)
  nextTick(() => {
    const inp = renameInputRef.value
    if (inp) {
      inp.focus()
      inp.select()
    }
  })
}

function commitRename() {
  const id = editingTabId.value
  if (!id) return
  const val = editingTitle.value
  editingTabId.value = ''
  store.renameTab(id, val)
}

function cancelRename() {
  editingTabId.value = ''
}

// Drag & drop reorder (respecting pinned/unpinned boundary)
function onDragStart(e: DragEvent, tab: WorkspaceTab) {
  if (editingTabId.value === tab.tabId) {
    e.preventDefault()
    return
  }
  dragTabId.value = tab.tabId
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', tab.tabId)
  }
}

function onDragOver(e: DragEvent, target: WorkspaceTab) {
  if (!dragTabId.value || dragTabId.value === target.tabId) return
  const from = store.tabs.find((t) => t.tabId === dragTabId.value)
  if (!from || Boolean(from.pinned) !== Boolean(target.pinned)) return
  e.preventDefault()
  const el = e.currentTarget as HTMLElement | null
  if (!el) return
  const rect = el.getBoundingClientRect()
  dropTargetId.value = target.tabId
  dropSide.value = e.clientX < rect.left + rect.width / 2 ? 'before' : 'after'
}

function onDrop(e: DragEvent, target: WorkspaceTab) {
  if (!dragTabId.value || dragTabId.value === target.tabId) {
    onDragEnd()
    return
  }
  e.preventDefault()
  store.reorderTab(dragTabId.value, target.tabId)
  onDragEnd()
}

function onDragEnd() {
  dragTabId.value = ''
  dropTargetId.value = ''
}

// Tab context menu
const ctxTab = computed(() => store.tabs.find((t) => t.tabId === ctxMenu.value.tabId) ?? null)

const otherClosableIds = computed(() => {
  const t = ctxTab.value
  if (!t) return []
  return visibleTabs.value.filter((x) => x.tabId !== t.tabId && !x.pinned).map((x) => x.tabId)
})

const rightClosableIds = computed(() => {
  const t = ctxTab.value
  if (!t) return []
  const idx = visibleTabs.value.findIndex((x) => x.tabId === t.tabId)
  if (idx === -1) return []
  return visibleTabs.value
    .slice(idx + 1)
    .filter((x) => !x.pinned)
    .map((x) => x.tabId)
})

const cleanClosableIds = computed(() =>
  visibleTabs.value
    .filter((x) => !x.pinned && !props.isTabUnsaved(x.tabId) && !x.session?.dirtyTx)
    .map((x) => x.tabId)
)

function openTabContextMenu(e: MouseEvent, tab: WorkspaceTab) {
  e.preventDefault()
  e.stopPropagation()
  connMenuOpen.value = false
  winMenuOpen.value = false
  const menuW = 216
  const menuH = 260
  ctxMenu.value = {
    open: true,
    x: Math.max(6, Math.min(window.innerWidth - menuW - 6, e.clientX)),
    y: Math.max(6, Math.min(window.innerHeight - menuH - 6, e.clientY)),
    tabId: tab.tabId
  }
}

function runCtxRename() {
  const t = ctxTab.value
  if (t) startRename(t)
}

function runCtxPin() {
  const t = ctxTab.value
  closeMenus()
  if (t) store.togglePinTab(t.tabId)
}

function runCtxDuplicate() {
  const t = ctxTab.value
  closeMenus()
  if (t && t.kind === 'sql') emit('duplicate-sql-tab', t.tabId)
}

function runCtxClose() {
  const t = ctxTab.value
  closeMenus()
  if (t && !t.pinned) emit('close-tab', t.tabId)
}

function runCtxCloseOthers() {
  const ids = otherClosableIds.value
  closeMenus()
  if (ids.length > 0) emit('close-tabs', ids)
}

function runCtxCloseRight() {
  const ids = rightClosableIds.value
  closeMenus()
  if (ids.length > 0) emit('close-tabs', ids)
}

function runCtxCloseClean() {
  const ids = cleanClosableIds.value
  closeMenus()
  if (ids.length > 0) emit('close-tabs', ids)
}

// Switcher dropdown
function openWindowSwitcher() {
  ctxMenu.value.open = false
  connMenuOpen.value = false
  winMenuOpen.value = true
  winSearch.value = ''
  const curIdx = visibleTabs.value.findIndex((t) => t.tabId === store.activeTabId)
  winActiveIdx.value = curIdx >= 0 ? curIdx : 0
  nextTick(() => {
    winSearchRef.value?.focus()
    winSearchRef.value?.select()
  })
}

function toggleWinMenu() {
  if (winMenuOpen.value) {
    winMenuOpen.value = false
  } else {
    openWindowSwitcher()
  }
}

function toggleConnMenu() {
  ctxMenu.value.open = false
  winMenuOpen.value = false
  connMenuOpen.value = !connMenuOpen.value
}

function selectSwitcherTab(tabId: string) {
  store.activeTabId = tabId
  winMenuOpen.value = false
}

function onWinSearchKey(e: KeyboardEvent) {
  const list = filteredWinTabs.value
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (list.length > 0) winActiveIdx.value = (winActiveIdx.value + 1) % list.length
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (list.length > 0) winActiveIdx.value = (winActiveIdx.value + list.length - 1) % list.length
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const picked = list[winActiveIdx.value] || list[0]
    if (picked) selectSwitcherTab(picked.tabId)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    winMenuOpen.value = false
  }
}

function closeMenus() {
  connMenuOpen.value = false
  winMenuOpen.value = false
  ctxMenu.value.open = false
}

function onGlobalKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape' && (ctxMenu.value.open || winMenuOpen.value || connMenuOpen.value)) {
    closeMenus()
  }
}

onMounted(() => {
  window.addEventListener('click', closeMenus)
  window.addEventListener('keydown', onGlobalKeyDown)
})

onUnmounted(() => {
  window.removeEventListener('click', closeMenus)
  window.removeEventListener('keydown', onGlobalKeyDown)
})

defineExpose({
  openWindowSwitcher,
  closeMenus
})
</script>

<template>
  <div class="tab-strip-wrap">
    <div ref="stripEl" class="tab-strip" @wheel="onStripWheel">
      <div
        v-for="tab in visibleTabs"
        :key="tab.tabId"
        class="tab-item"
        :class="[
          {
            active: tab.tabId === store.activeTabId,
            'is-pinned': Boolean(tab.pinned),
            'is-dragging': dragTabId === tab.tabId,
            'drop-before': dropTargetId === tab.tabId && dropSide === 'before',
            'drop-after': dropTargetId === tab.tabId && dropSide === 'after'
          },
          tab.session ? 'stripe-' + tab.session.envTag : ''
        ]"
        :title="tabTooltip(tab)"
        :draggable="editingTabId !== tab.tabId"
        @click="store.activeTabId = tab.tabId"
        @mousedown.middle.prevent
        @auxclick="onTabAuxClick($event, tab)"
        @contextmenu="openTabContextMenu($event, tab)"
        @dragstart="onDragStart($event, tab)"
        @dragover="onDragOver($event, tab)"
        @drop="onDrop($event, tab)"
        @dragend="onDragEnd"
      >
        <span class="dot" :class="tab.session ? 'st-' + tab.session.status : 'st-none'"></span>
        <span v-if="tab.pinned" class="pin-mark" title="Pinned tab">
          <svg viewBox="0 0 16 16" width="10" height="10" fill="currentColor" aria-hidden="true">
            <path d="M9.8 1.5l4.7 4.7-1.1 1.1-.8-.8-2.9 2.9.6 2.1-1.1 1.1-2.5-2.5L3 13.8l-.8-.8 3.7-3.7-2.5-2.5 1.1-1.1 2.1.6 2.9-2.9-.8-.8 1.1-1.1z" />
          </svg>
        </span>
        <input
          v-if="editingTabId === tab.tabId"
          ref="renameInputRef"
          v-model="editingTitle"
          class="tab-rename-inp"
          type="text"
          @click.stop
          @mousedown.stop
          @keydown.enter.prevent="commitRename"
          @keydown.esc.prevent="cancelRename"
          @blur="commitRename"
        />
        <span v-else class="tab-title" @dblclick.stop="startRename(tab)">{{ displayTabTitle(tab) }}</span>
        <span v-if="isTabUnsaved(tab.tabId)" class="unsaved-mark" title="Unsaved file changes">•</span>
        <span v-if="tab.session?.dirtyTx" class="dirty-mark" title="Uncommitted transaction">*</span>
        <button
          v-if="!tab.pinned"
          class="tab-close"
          title="Close Tab (Ctrl+W)"
          @click.stop="emit('close-tab', tab.tabId)"
        >
          ×
        </button>
      </div>
    </div>

    <div class="strip-right">
      <!-- Compact Connection Pin Pill -->
      <div class="strip-pop-wrap" @click.stop>
        <button
          class="conn-pill"
          :class="store.activeTab?.session ? 'pill-' + store.activeTab.session.envTag : ''"
          :title="sessionTooltip"
          @click="toggleConnMenu"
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
          <div v-if="store.connections.length" class="sd-sep"></div>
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

      <!-- Searchable Open Windows Switcher (Ctrl+K) -->
      <div class="strip-pop-wrap" @click.stop>
        <button
          class="win-drop-btn"
          title="Open Windows List (Ctrl+K)"
          @click="toggleWinMenu"
        >
          <span>{{ visibleTabs.length }}</span>
          <AppIcon name="chevron-down" :size="11" />
        </button>
        <div v-if="winMenuOpen" class="strip-drop switcher-drop">
          <div class="sd-search-wrap">
            <input
              ref="winSearchRef"
              v-model="winSearch"
              class="sd-search"
              type="text"
              placeholder="Filter tabs, DB, or SQL... (↑↓ Enter)"
              @keydown="onWinSearchKey"
            />
          </div>
          <div class="sd-list">
            <div v-if="filteredWinTabs.length === 0" class="sd-empty">No matching tabs</div>
            <div
              v-for="(t, i) in filteredWinTabs"
              :key="t.tabId"
              class="sd-item switcher-item"
              :class="{ active: i === winActiveIdx, current: t.tabId === store.activeTabId }"
              @mouseenter="winActiveIdx = i"
              @click="selectSwitcherTab(t.tabId)"
            >
              <div class="sw-row-top">
                <span class="dot" :class="t.session ? 'st-' + t.session.status : 'st-none'"></span>
                <span v-if="t.pinned" class="pin-mark" title="Pinned">•</span>
                <span class="sd-txt sw-title">{{ displayTabTitle(t) }}</span>
                <span v-if="isTabUnsaved(t.tabId)" class="unsaved-mark" title="Unsaved">•</span>
                <span v-if="t.session?.dirtyTx" class="dirty-mark" title="Uncommitted">*</span>
                <span v-if="t.session" class="env-badge" :class="'env-' + t.session.envTag">{{ t.session.envTag }}</span>
                <button
                  v-if="!t.pinned"
                  class="sd-x"
                  title="Close Tab"
                  @click.stop="emit('close-tab', t.tabId)"
                >
                  ×
                </button>
              </div>
              <div v-if="sqlSnippetForTab(t)" class="sw-snippet mono">{{ sqlSnippetForTab(t) }}</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Tab Right-Click Context Menu -->
    <div
      v-if="ctxMenu.open && ctxTab"
      class="ctx-menu tab-ctx-menu"
      :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }"
      role="menu"
      @click.stop
    >
      <button type="button" class="tcm-item" @click="runCtxRename">Rename Tab</button>
      <button type="button" class="tcm-item" @click="runCtxPin">
        {{ ctxTab.pinned ? 'Unpin Tab' : 'Pin Tab' }}
      </button>
      <button v-if="ctxTab.kind === 'sql'" type="button" class="tcm-item" @click="runCtxDuplicate">
        Duplicate SQL Tab
      </button>
      <div class="tcm-sep"></div>
      <button type="button" class="tcm-item" :disabled="Boolean(ctxTab.pinned)" @click="runCtxClose">
        <span>Close</span>
        <span class="tcm-kbd mono">Ctrl+W</span>
      </button>
      <button type="button" class="tcm-item" :disabled="otherClosableIds.length === 0" @click="runCtxCloseOthers">
        Close Others
      </button>
      <button type="button" class="tcm-item" :disabled="rightClosableIds.length === 0" @click="runCtxCloseRight">
        Close Tabs to the Right
      </button>
      <button type="button" class="tcm-item" :disabled="cleanClosableIds.length === 0" @click="runCtxCloseClean">
        Close Clean / Saved Tabs
      </button>
    </div>
  </div>
</template>

<style scoped>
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
  scrollbar-width: thin;
}
.tab-strip::-webkit-scrollbar {
  height: 3px;
}
.tab-item {
  height: 24px;
  flex: 0 1 175px;
  min-width: 96px;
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
  position: relative;
  user-select: none;
}
.tab-item.is-pinned {
  flex: 0 0 auto;
  min-width: 58px;
  max-width: 120px;
  padding: 0 8px;
}
.tab-item.is-dragging {
  opacity: 0.45;
}
.tab-item.drop-before::before,
.tab-item.drop-after::after {
  content: '';
  position: absolute;
  top: 2px;
  bottom: 0;
  width: 2px;
  background: var(--accent);
  pointer-events: none;
}
.tab-item.drop-before::before { left: -2px; }
.tab-item.drop-after::after { right: -2px; }
.tab-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.tab-rename-inp {
  flex: 1;
  min-width: 48px;
  height: 18px;
  padding: 0 4px;
  font-size: 11px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--accent);
  border-radius: 2px;
  outline: none;
}
.pin-mark {
  display: inline-flex;
  align-items: center;
  color: var(--accent);
  flex-shrink: 0;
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
.conn-pill.pill-DEV { border-color: var(--env-dev-fg); }
.conn-pill.pill-QAS { border-color: var(--env-qas-fg); }
.conn-pill.pill-PRD { border-color: var(--env-prd-fg); }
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
  min-width: 240px;
  max-width: 360px;
  max-height: 360px;
  overflow-y: auto;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.22);
  padding: 3px 0;
}
.switcher-drop {
  width: 340px;
  max-height: 420px;
  display: flex;
  flex-direction: column;
  padding: 0;
  overflow: hidden;
}
.sd-search-wrap {
  padding: 6px 8px;
  border-bottom: 1px solid var(--border-color);
  background: var(--bg-chrome);
}
.sd-search {
  width: 100%;
  height: 24px;
  padding: 0 7px;
  font-size: 11px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
  outline: none;
}
.sd-search:focus {
  border-color: var(--accent);
}
.sd-list {
  flex: 1;
  overflow-y: auto;
  padding: 3px 0;
}
.sd-empty {
  padding: 12px 10px;
  text-align: center;
  font-size: 11px;
  color: var(--text-muted);
}
.sd-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  font-size: 11px;
  cursor: pointer;
}
.switcher-item {
  flex-direction: column;
  align-items: stretch;
  gap: 2px;
}
.sw-row-top {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.sw-title {
  font-weight: 500;
}
.switcher-item.current .sw-title {
  font-weight: 700;
}
.sw-snippet {
  font-size: 10px;
  color: var(--text-muted);
  padding-left: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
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
  color: var(--text-muted);
}
.sd-x:hover {
  color: var(--danger);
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
.st-connected { background: var(--accent-lime); }
.st-disconnected { background: var(--danger); }
.st-reconnecting { background: var(--warning); }
.st-none { background: var(--sb-muted); }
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
  width: 16px;
  height: 16px;
  padding: 0;
  font-size: 12px;
  color: var(--text-muted);
  flex-shrink: 0;
}
.tab-close:hover {
  color: var(--danger);
}
.tab-ctx-menu {
  position: fixed;
  z-index: 600;
  min-width: 210px;
  padding: 4px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.28);
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.tcm-item {
  width: 100%;
  height: 25px;
  padding: 0 9px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 11.5px;
  text-align: left;
  border: none;
  border-radius: 2px;
  background: transparent;
  color: var(--text-primary);
  cursor: pointer;
}
.tcm-item:hover:not(:disabled) {
  background: var(--bg-selected);
}
.tcm-item:disabled {
  opacity: 0.42;
  cursor: default;
}
.tcm-kbd {
  font-size: 10px;
  color: var(--text-muted);
}
.tcm-sep {
  height: 1px;
  margin: 3px 4px;
  background: var(--border-color);
}
</style>
