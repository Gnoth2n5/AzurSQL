<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { azurApi, type ConnectionProfile, type Folder } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useDialogStore } from '../../stores/dialogStore'
import { useToastStore } from '../../stores/toastStore'

const store = useConnectionStore()
const dialog = useDialogStore()
const toast = useToastStore()

const filter = ref('')
const collapsedFolders = ref<Record<number, boolean>>({})

function toggleFolder(id: number) {
  collapsedFolders.value[id] = !collapsedFolders.value[id]
}

function expandAllFolders() {
  for (const f of store.folders) {
    collapsedFolders.value[f.id] = false
  }
}

function collapseAllFolders() {
  for (const f of store.folders) {
    collapsedFolders.value[f.id] = true
  }
}

const filteredConnections = computed(() => {
  const q = filter.value.trim().toLowerCase()
  if (!q) return store.connections
  return store.connections.filter(
    (c) =>
      c.name.toLowerCase().includes(q) ||
      c.username.toLowerCase().includes(q) ||
      c.tnsAlias.toLowerCase().includes(q) ||
      c.host.toLowerCase().includes(q)
  )
})

function connectionsInFolder(folderId: number | null) {
  return filteredConnections.value.filter((c) => (c.folderId ?? null) === folderId)
}

function isConnActiveOnTab(c: ConnectionProfile): boolean {
  return (
    store.activeTab?.session?.profileId === c.id &&
    store.activeTab?.session?.status === 'connected'
  )
}

function envBarColor(envTag: string): string {
  if (envTag === 'PRD') return '#E05A5A'
  if (envTag === 'QAS') return '#E6A23C'
  return '#8CC63E'
}

function openNewConnModal(folderId: number | null = null) {
  if (folderId === null) {
    store.openLogonModal(null)
    return
  }
  store.openLogonModal({
    id: 0,
    folderId,
    name: '',
    envTag: 'DEV',
    connType: 'tns',
    tnsAlias: store.tnsEntries[0]?.alias ?? '',
    tnsDescriptor: '',
    host: '',
    port: 1521,
    serviceName: '',
    sid: '',
    username: '',
    password: '',
    savePassword: true,
    hasPassword: false,
    connectAs: 'NORMAL',
    lastUsedAt: ''
  })
}

async function handleNewFolder() {
  const name = await dialog.prompt({
    title: 'New Folder — AzurSQL',
    message: 'Enter connection folder name:',
    placeholder: 'e.g. Factory_QAS',
    confirmLabel: 'Create'
  })
  if (!name?.trim()) return
  await azurApi.saveFolder({ id: 0, name: name.trim(), sortOrder: store.folders.length })
  await store.refreshCatalog()
  toast.success(`Folder "${name.trim()}" created.`)
}

async function handleRenameFolder(fld: Folder) {
  const name = await dialog.prompt({
    title: 'Rename Folder — AzurSQL',
    message: `Rename folder "${fld.name}" to:`,
    defaultValue: fld.name,
    confirmLabel: 'Rename'
  })
  if (!name?.trim() || name.trim() === fld.name) return
  await azurApi.saveFolder({ id: fld.id, name: name.trim(), sortOrder: fld.sortOrder })
  await store.refreshCatalog()
  toast.success(`Renamed folder to "${name.trim()}".`)
}

async function handleDeleteFolder(fld: Folder) {
  const count = store.connections.filter((c) => (c.folderId ?? null) === fld.id).length
  const ok = await dialog.confirm({
    title: 'Delete Folder — AzurSQL',
    message:
      count > 0
        ? `Delete folder "${fld.name}"?\nIts ${count} connection(s) will move back to Root.`
        : `Delete empty folder "${fld.name}"?`,
    confirmLabel: 'Delete',
    tone: 'danger'
  })
  if (!ok) return
  await azurApi.deleteFolder(fld.id)
  await store.refreshCatalog()
  toast.info(`Folder "${fld.name}" deleted.`)
}

async function handleConnectProfile(p: ConnectionProfile, inNewTab = false) {
  const targetTab = inNewTab ? store.createSqlTab(false).tabId : store.activeTabId
  if (!p.hasPassword) {
    store.openLogonModal(p, targetTab)
    return
  }
  try {
    await store.connectWithProfile(p, '', targetTab)
  } catch (e) {
    store.lastBannerError = e instanceof Error ? e.message : String(e)
  }
}

async function handleDeleteProfile(c: ConnectionProfile) {
  const ok = await dialog.confirm({
    title: 'Delete Connection — AzurSQL',
    message: `Delete saved connection "${c.name}"?`,
    confirmLabel: 'Delete',
    tone: 'danger'
  })
  if (!ok) return
  await azurApi.deleteConnection(c.id)
  await store.refreshCatalog()
  toast.info(`Deleted "${c.name}".`)
}

async function handleRefresh() {
  await store.refreshCatalog()
  toast.info('Connection catalog refreshed.')
}

// Pointer-based Drag-and-Drop (WebView2-safe)
let dragCandidate: { conn: ConnectionProfile; startX: number; startY: number } | null = null
const draggingConn = ref<ConnectionProfile | null>(null)
const dragPos = reactive({ x: 0, y: 0 })
const dropTarget = ref<string | null>(null) // 'root' | String(folderId)

const dropTargetLabel = computed(() => {
  if (!dropTarget.value) return ''
  if (dropTarget.value === 'root') return 'Root'
  const id = Number(dropTarget.value)
  return store.folders.find((f) => f.id === id)?.name ?? 'Folder'
})

function onConnMouseDown(e: MouseEvent, conn: ConnectionProfile) {
  const target = e.target as HTMLElement | null
  if (target?.closest('.row-acts')) return
  dragCandidate = { conn, startX: e.clientX, startY: e.clientY }
}

function onPointerMove(e: MouseEvent) {
  if (!dragCandidate && !draggingConn.value) return
  if (dragCandidate && !draggingConn.value) {
    const dist = Math.hypot(e.clientX - dragCandidate.startX, e.clientY - dragCandidate.startY)
    if (dist < 5) return
    draggingConn.value = dragCandidate.conn
  }
  if (draggingConn.value) {
    dragPos.x = e.clientX
    dragPos.y = e.clientY
    const el = document.elementFromPoint(e.clientX, e.clientY)
    const dropEl = el?.closest('[data-drop-folder]') as HTMLElement | null
    dropTarget.value = dropEl?.dataset.dropFolder ?? null
  }
}

async function onPointerUp() {
  const conn = draggingConn.value
  const target = dropTarget.value
  dragCandidate = null
  draggingConn.value = null
  dropTarget.value = null
  if (!conn || !target) return

  const targetFolderId = target === 'root' ? null : Number(target)
  if ((conn.folderId ?? null) === targetFolderId) return
  if (targetFolderId !== null) {
    collapsedFolders.value[targetFolderId] = false
  }
  await store.moveConnectionToFolder(conn, targetFolderId)
}

// Right-click Context Menu
const ctxMenu = reactive<{
  open: boolean
  x: number
  y: number
  kind: 'conn' | 'folder'
  conn: ConnectionProfile | null
  folder: Folder | null
  moveSubOpen: boolean
}>({
  open: false,
  x: 0,
  y: 0,
  kind: 'conn',
  conn: null,
  folder: null,
  moveSubOpen: false
})

function openConnContextMenu(e: MouseEvent, c: ConnectionProfile) {
  const menuW = 200
  const menuH = 210
  ctxMenu.x = Math.min(e.clientX, Math.max(4, window.innerWidth - menuW - 6))
  ctxMenu.y = Math.min(e.clientY, Math.max(4, window.innerHeight - menuH - 6))
  ctxMenu.kind = 'conn'
  ctxMenu.conn = c
  ctxMenu.folder = null
  ctxMenu.moveSubOpen = false
  ctxMenu.open = true
}

function openFolderContextMenu(e: MouseEvent, f: Folder) {
  const menuW = 190
  const menuH = 120
  ctxMenu.x = Math.min(e.clientX, Math.max(4, window.innerWidth - menuW - 6))
  ctxMenu.y = Math.min(e.clientY, Math.max(4, window.innerHeight - menuH - 6))
  ctxMenu.kind = 'folder'
  ctxMenu.conn = null
  ctxMenu.folder = f
  ctxMenu.moveSubOpen = false
  ctxMenu.open = true
}

function closeCtxMenu() {
  ctxMenu.open = false
}

onMounted(() => {
  window.addEventListener('mousemove', onPointerMove)
  window.addEventListener('mouseup', onPointerUp)
  window.addEventListener('click', closeCtxMenu)
})

onUnmounted(() => {
  window.removeEventListener('mousemove', onPointerMove)
  window.removeEventListener('mouseup', onPointerUp)
  window.removeEventListener('click', closeCtxMenu)
})
</script>

<template>
  <aside class="sidebar">
    <!-- Compact PL/SQL Developer 14 Mini Toolbar -->
    <div class="sb-tb">
      <button class="sb-icon-btn" title="Refresh Connections" @click="handleRefresh">
        <svg viewBox="0 0 16 16" width="12" height="12">
          <path d="M13.2 8a5.2 5.2 0 1 1-1.4-3.5M13.2 2.5v2.8h-2.8" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
      <button class="sb-icon-btn" title="New Connection" @click="openNewConnModal(null)">
        <svg viewBox="0 0 16 16" width="12" height="12">
          <path d="M8 2.5v11M2.5 8h11" stroke="#8CC63E" stroke-width="1.8" stroke-linecap="round" />
        </svg>
      </button>
      <button class="sb-icon-btn" title="New Folder" @click="handleNewFolder">
        <svg viewBox="0 0 16 16" width="13" height="13">
          <path d="M1.8 4a1 1 0 0 1 1-1h3.3l1.2 1.4h5.9a1 1 0 0 1 1 1v7.1a1 1 0 0 1-1 1H2.8a1 1 0 0 1-1-1z" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round" />
          <path d="M8 7.2v3.6M6.2 9h3.6" stroke="#8CC63E" stroke-width="1.4" stroke-linecap="round" />
        </svg>
      </button>
      <button class="sb-icon-btn" title="Expand All Folders" @click="expandAllFolders">
        <svg viewBox="0 0 16 16" width="12" height="12">
          <path d="M4 5.5l4 3.5 4-3.5M4 9.5l4 3.5 4-3.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
      <button class="sb-icon-btn" title="Collapse All Folders" @click="collapseAllFolders">
        <svg viewBox="0 0 16 16" width="12" height="12">
          <path d="M4 7.5l4-3.5 4 3.5M4 11.5l4-3.5 4 3.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>

      <div class="sb-flt-wrap">
        <input v-model="filter" class="sb-flt-in" placeholder="Filter..." />
        <button v-if="filter" class="sb-flt-x" title="Clear filter" @click="filter = ''">×</button>
      </div>
    </div>

    <!-- Minimal PL/SQL Dev 14 Connection Tree -->
    <div class="sb-tree">
      <div
        v-for="fld in store.folders"
        :key="fld.id"
        class="fld-group"
        :data-drop-folder="String(fld.id)"
        :class="{ 'drop-hover': draggingConn && dropTarget === String(fld.id) }"
      >
        <div
          class="fld-row"
          @click="toggleFolder(fld.id)"
          @contextmenu.prevent.stop="openFolderContextMenu($event, fld)"
        >
          <span class="fld-chev">{{ collapsedFolders[fld.id] ? '▸' : '▾' }}</span>
          <svg viewBox="0 0 16 16" width="13" height="13" class="fld-ico">
            <path
              v-if="collapsedFolders[fld.id]"
              d="M1.5 3.8a1 1 0 0 1 1-1h3.5l1.3 1.4h6.2a1 1 0 0 1 1 1v7.2a1 1 0 0 1-1 1H2.5a1 1 0 0 1-1-1z"
              fill="#E2B75B"
              stroke="#B58B34"
              stroke-width="0.9"
            />
            <path
              v-else
              d="M1.5 4a1 1 0 0 1 1-1h3.5l1.2 1.3h5.8a1 1 0 0 1 1 1v1.2H3.4l-1.9 5.9V4zm1.9 2.5h11.3l-1.7 6.2H1.7z"
              fill="#E2B75B"
              stroke="#B58B34"
              stroke-width="0.9"
              stroke-linejoin="round"
            />
          </svg>
          <span class="fld-name">{{ fld.name }}</span>
          <span class="fld-cnt">({{ connectionsInFolder(fld.id).length }})</span>

          <div class="row-acts">
            <button title="New Connection in Folder" @mousedown.stop @click.stop="openNewConnModal(fld.id)">+</button>
            <button title="Rename Folder" @mousedown.stop @click.stop="handleRenameFolder(fld)">✎</button>
            <button class="act-del" title="Delete Folder" @mousedown.stop @click.stop="handleDeleteFolder(fld)">×</button>
          </div>
        </div>

        <div v-if="!collapsedFolders[fld.id]" class="fld-children">
          <div
            v-if="connectionsInFolder(fld.id).length === 0"
            class="fld-empty"
          >
            (empty — drop connection here)
          </div>

          <div
            v-for="c in connectionsInFolder(fld.id)"
            :key="c.id"
            class="conn-row"
            :class="{
              connected: isConnActiveOnTab(c),
              dragging: draggingConn?.id === c.id
            }"
            :title="`${c.username}@${c.tnsAlias || c.host} [${c.envTag}]`"
            @mousedown.left="onConnMouseDown($event, c)"
            @dblclick="handleConnectProfile(c)"
            @contextmenu.prevent.stop="openConnContextMenu($event, c)"
          >
            <svg viewBox="0 0 12 13" width="11" height="12" class="env-bars">
              <rect x="1" y="1" width="9" height="2.6" rx="0.9" :fill="envBarColor(c.envTag)" />
              <rect x="1" y="5" width="9" height="2.6" rx="0.9" :fill="envBarColor(c.envTag)" />
              <rect x="1" y="9" width="9" height="2.6" rx="0.9" :fill="envBarColor(c.envTag)" />
            </svg>
            <svg viewBox="0 0 14 14" width="12" height="12" class="key-ico">
              <circle
                cx="4.5"
                cy="4.8"
                r="2.6"
                fill="none"
                :stroke="isConnActiveOnTab(c) ? '#F0C946' : c.hasPassword ? '#D4AE40' : '#7F969C'"
                stroke-width="1.5"
              />
              <path
                d="M6.4 6.6L12 12.2M9.2 9.4l1.6-1.6M10.7 10.9l1.4-1.4"
                stroke-linecap="round"
                :stroke="isConnActiveOnTab(c) ? '#F0C946' : c.hasPassword ? '#D4AE40' : '#7F969C'"
                stroke-width="1.5"
              />
              <circle v-if="isConnActiveOnTab(c)" cx="11.2" cy="3.2" r="2.1" fill="#8CC63E" />
            </svg>
            <span class="conn-label">{{ c.name }}</span>

            <div class="row-acts">
              <button title="Edit Connection" @mousedown.stop @click.stop="store.openLogonModal(c)">✎</button>
              <button class="act-del" title="Delete Connection" @mousedown.stop @click.stop="handleDeleteProfile(c)">×</button>
            </div>
          </div>
        </div>
      </div>

      <!-- Root / Ungrouped Drop Zone -->
      <div
        class="root-drop-zone"
        data-drop-folder="root"
        :class="{ 'drop-hover': draggingConn && dropTarget === 'root' && draggingConn.folderId !== null }"
      >
        <div
          v-for="c in connectionsInFolder(null)"
          :key="c.id"
          class="conn-row root-row"
          :class="{
            connected: isConnActiveOnTab(c),
            dragging: draggingConn?.id === c.id
          }"
          :title="`${c.username}@${c.tnsAlias || c.host} [${c.envTag}]`"
          @mousedown.left="onConnMouseDown($event, c)"
          @dblclick="handleConnectProfile(c)"
          @contextmenu.prevent.stop="openConnContextMenu($event, c)"
        >
          <svg viewBox="0 0 12 13" width="11" height="12" class="env-bars">
            <rect x="1" y="1" width="9" height="2.6" rx="0.9" :fill="envBarColor(c.envTag)" />
            <rect x="1" y="5" width="9" height="2.6" rx="0.9" :fill="envBarColor(c.envTag)" />
            <rect x="1" y="9" width="9" height="2.6" rx="0.9" :fill="envBarColor(c.envTag)" />
          </svg>
          <svg viewBox="0 0 14 14" width="12" height="12" class="key-ico">
            <circle
              cx="4.5"
              cy="4.8"
              r="2.6"
              fill="none"
              :stroke="isConnActiveOnTab(c) ? '#F0C946' : c.hasPassword ? '#D4AE40' : '#7F969C'"
              stroke-width="1.5"
            />
            <path
              d="M6.4 6.6L12 12.2M9.2 9.4l1.6-1.6M10.7 10.9l1.4-1.4"
              stroke-linecap="round"
              :stroke="isConnActiveOnTab(c) ? '#F0C946' : c.hasPassword ? '#D4AE40' : '#7F969C'"
              stroke-width="1.5"
            />
            <circle v-if="isConnActiveOnTab(c)" cx="11.2" cy="3.2" r="2.1" fill="#8CC63E" />
          </svg>
          <span class="conn-label">{{ c.name }}</span>

          <div class="row-acts">
            <button title="Edit Connection" @mousedown.stop @click.stop="store.openLogonModal(c)">✎</button>
            <button class="act-del" title="Delete Connection" @mousedown.stop @click.stop="handleDeleteProfile(c)">×</button>
          </div>
        </div>

        <div v-if="filteredConnections.length === 0 && store.folders.length === 0" class="empty-note">
          No saved connections.<br />Click <b>+</b> or <b>Logon</b> to add one.
        </div>
      </div>
    </div>

    <!-- Drag Ghost Pill -->
    <div
      v-if="draggingConn"
      class="drag-ghost"
      :style="{ left: dragPos.x + 12 + 'px', top: dragPos.y + 10 + 'px' }"
    >
      <span>{{ draggingConn.name }}</span>
      <span v-if="dropTargetLabel" class="dg-arrow">→ {{ dropTargetLabel }}</span>
    </div>

    <!-- Right-Click Context Menu -->
    <div
      v-if="ctxMenu.open"
      class="sb-ctx"
      :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }"
      @click.stop
    >
      <template v-if="ctxMenu.kind === 'conn' && ctxMenu.conn">
        <div class="sc-item" @click="handleConnectProfile(ctxMenu.conn, false); closeCtxMenu()">Connect</div>
        <div class="sc-item" @click="handleConnectProfile(ctxMenu.conn, true); closeCtxMenu()">Connect in New Tab</div>
        <div class="sc-item" @click="store.openLogonModal(ctxMenu.conn); closeCtxMenu()">Edit...</div>
        <div
          class="sc-item sc-sub-wrap"
          @mouseenter="ctxMenu.moveSubOpen = true"
          @mouseleave="ctxMenu.moveSubOpen = false"
          @click="ctxMenu.moveSubOpen = !ctxMenu.moveSubOpen"
        >
          <span>Move to Folder</span>
          <span class="sc-arrow">▸</span>
          <div v-if="ctxMenu.moveSubOpen" class="sc-sub">
            <div
              class="sc-item"
              @click="store.moveConnectionToFolder(ctxMenu.conn!, null); closeCtxMenu()"
            >
              <span>{{ (ctxMenu.conn.folderId ?? null) === null ? '✓ ' : '   ' }}Root (Ungrouped)</span>
            </div>
            <div
              v-for="f in store.folders"
              :key="f.id"
              class="sc-item"
              @click="collapsedFolders[f.id] = false; store.moveConnectionToFolder(ctxMenu.conn!, f.id); closeCtxMenu()"
            >
              <span>{{ ctxMenu.conn.folderId === f.id ? '✓ ' : '   ' }}{{ f.name }}</span>
            </div>
          </div>
        </div>
        <div class="sc-sep"></div>
        <div class="sc-item sc-danger" @click="handleDeleteProfile(ctxMenu.conn); closeCtxMenu()">Delete...</div>
      </template>

      <template v-else-if="ctxMenu.kind === 'folder' && ctxMenu.folder">
        <div class="sc-item" @click="openNewConnModal(ctxMenu.folder.id); closeCtxMenu()">New Connection Here...</div>
        <div class="sc-item" @click="handleRenameFolder(ctxMenu.folder); closeCtxMenu()">Rename Folder...</div>
        <div class="sc-sep"></div>
        <div class="sc-item sc-danger" @click="handleDeleteFolder(ctxMenu.folder); closeCtxMenu()">Delete Folder...</div>
      </template>
    </div>
  </aside>
</template>

<style scoped>
.sidebar {
  width: 100%;
  height: 100%;
  background: var(--sb-bg);
  color: var(--sb-text);
  display: flex;
  flex-direction: column;
  user-select: none;
}
.sb-tb {
  height: 26px;
  padding: 0 5px;
  background: var(--sb-deep);
  border-bottom: 1px solid var(--sb-border);
  display: flex;
  align-items: center;
  gap: 2px;
  flex-wrap: nowrap;
}
.sb-icon-btn {
  height: 20px;
  width: 20px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 2px;
  background: transparent;
  color: var(--sb-text);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.sb-icon-btn:hover {
  background: var(--sb-hover);
  border-color: var(--sb-border);
}
.sb-flt-wrap {
  position: relative;
  flex: 1;
  min-width: 0;
  margin-left: 3px;
  display: flex;
  align-items: center;
}
.sb-flt-in {
  width: 100%;
  height: 19px;
  padding: 0 16px 0 5px;
  font-size: 11px;
  background: var(--sb-bg);
  color: var(--sb-text);
  border: 1px solid var(--sb-border);
  border-radius: 2px;
}
.sb-flt-in::placeholder {
  color: var(--sb-muted);
}
.sb-flt-x {
  position: absolute;
  right: 2px;
  height: 15px;
  width: 15px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--sb-muted);
  font-size: 11px;
}
.sb-flt-x:hover {
  color: #FFFFFF;
}
.sb-tree {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 3px 0;
  display: flex;
  flex-direction: column;
}
.fld-group {
  border-radius: 2px;
}
.fld-group.drop-hover {
  outline: 1px dashed var(--accent-lime);
  outline-offset: -1px;
  background: rgba(140, 198, 62, 0.14);
}
.root-drop-zone {
  flex: 1;
  min-height: 44px;
  padding-top: 2px;
}
.root-drop-zone.drop-hover {
  outline: 1px dashed var(--accent-lime);
  outline-offset: -2px;
  background: rgba(140, 198, 62, 0.1);
}
.fld-row {
  height: 21px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--sb-text);
  cursor: pointer;
}
.fld-row:hover {
  background: var(--sb-hover);
}
.fld-chev {
  width: 10px;
  font-size: 10px;
  color: var(--sb-muted);
  text-align: center;
  flex-shrink: 0;
}
.fld-ico {
  flex-shrink: 0;
}
.fld-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fld-cnt {
  font-size: 10px;
  font-weight: 400;
  color: var(--sb-muted);
  flex: 1;
}
.fld-children {
  margin-left: 11px;
  padding-left: 6px;
  border-left: 1px dotted var(--sb-border);
}
.fld-empty {
  padding: 2px 6px;
  font-size: 10.5px;
  font-style: italic;
  color: var(--sb-muted);
}
.conn-row {
  height: 20px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 5px 0 4px;
  font-size: 11.5px;
  cursor: pointer;
}
.conn-row.root-row {
  padding-left: 12px;
}
.conn-row:hover {
  background: var(--sb-hover);
}
.conn-row.connected {
  background: var(--sb-selected);
  color: #FFFFFF;
}
.conn-row.connected .conn-label {
  font-weight: 700;
}
.conn-row.dragging {
  opacity: 0.45;
}
.env-bars,
.key-ico {
  flex-shrink: 0;
}
.conn-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.row-acts {
  display: flex;
  align-items: center;
  gap: 1px;
  opacity: 0;
  flex-shrink: 0;
}
.fld-row:hover .row-acts,
.conn-row:hover .row-acts {
  opacity: 1;
}
.row-acts button {
  height: 16px;
  width: 16px;
  padding: 0;
  border: none;
  border-radius: 2px;
  background: transparent;
  color: var(--sb-muted);
  font-size: 11px;
  line-height: 1;
}
.row-acts button:hover {
  background: rgba(255, 255, 255, 0.14);
  color: #FFFFFF;
}
.row-acts button.act-del:hover {
  color: #F06C6C;
}
.empty-note {
  padding: 14px 10px;
  color: var(--sb-muted);
  text-align: center;
  line-height: 1.5;
  font-size: 11px;
}
.drag-ghost {
  position: fixed;
  z-index: 420;
  pointer-events: none;
  padding: 3px 8px;
  background: var(--sb-bg);
  color: #FFFFFF;
  border: 1px solid var(--accent-lime);
  border-radius: 2px;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.35);
  font-size: 11px;
  display: flex;
  align-items: center;
  gap: 6px;
}
.dg-arrow {
  color: var(--accent-lime);
  font-weight: 600;
}
.sb-ctx {
  position: fixed;
  z-index: 320;
  min-width: 185px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 2px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
  padding: 3px 0;
}
.sc-item {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 10px;
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
}
.sc-item:hover {
  background: var(--bg-selected);
}
.sc-danger {
  color: var(--danger);
}
.sc-arrow {
  font-size: 10px;
  color: var(--text-muted);
}
.sc-sep {
  border-top: 1px solid var(--border-color);
  margin: 3px 0;
}
.sc-sub {
  position: absolute;
  top: -3px;
  left: 100%;
  min-width: 160px;
  max-height: 220px;
  overflow-y: auto;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 2px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
  padding: 3px 0;
}
</style>
