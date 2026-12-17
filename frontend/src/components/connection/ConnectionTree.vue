<script setup lang="ts">
import { ref, computed } from 'vue'
import { azurApi, type ConnectionProfile } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useToastStore } from '../../stores/toastStore'

const store = useConnectionStore()
const toast = useToastStore()
const filter = ref('')
const collapsedFolders = ref<Record<number, boolean>>({})

function toggleFolder(id: number) {
  collapsedFolders.value[id] = !collapsedFolders.value[id]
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

async function handleNewFolder() {
  const name = window.prompt('New folder name:')
  if (!name?.trim()) return
  await azurApi.saveFolder({ id: 0, name: name.trim(), sortOrder: store.folders.length })
  await store.refreshCatalog()
  toast.success(`Folder "${name.trim()}" created.`)
}

async function handleDeleteFolder(id: number) {
  await azurApi.deleteFolder(id)
  await store.refreshCatalog()
  toast.info('Folder deleted.')
}

async function handleConnectProfile(p: ConnectionProfile) {
  if (!p.hasPassword) {
    store.openLogonModal(p, store.activeTabId)
    return
  }
  try {
    await store.connectWithProfile(p, '', store.activeTabId)
  } catch (e) {
    store.lastBannerError = e instanceof Error ? e.message : String(e)
  }
}

async function handleDeleteProfile(id: number) {
  await azurApi.deleteConnection(id)
  await store.refreshCatalog()
  toast.info('Connection profile deleted.')
}
</script>

<template>
  <aside class="sidebar">
    <div class="sb-hdr">
      <span>Connections</span>
      <div class="sb-actions">
        <button class="sb-icon-btn" title="New Connection" @click="store.openLogonModal(null)">
          <svg viewBox="0 0 16 16" width="13" height="13">
            <path d="M8 2.5v11M2.5 8h11" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
          </svg>
        </button>
        <button class="sb-icon-btn" title="New Folder" @click="handleNewFolder">
          <svg viewBox="0 0 16 16" width="14" height="14">
            <path d="M1.8 4a1 1 0 0 1 1-1h3.4l1.2 1.5h5.8a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H2.8a1 1 0 0 1-1-1z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" />
            <path d="M8 7.3v3.8M6.1 9.2h3.8" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
          </svg>
        </button>
      </div>
    </div>

    <div class="sb-filter">
      <input v-model="filter" placeholder="Filter connections..." />
    </div>

    <div class="sb-tree">
      <div v-for="fld in store.folders" :key="fld.id" class="fld-group">
        <div class="fld-row" @click="toggleFolder(fld.id)">
          <span class="fld-name">{{ collapsedFolders[fld.id] ? '▸' : '▾' }} {{ fld.name }}</span>
          <button class="mini-btn" title="Delete folder" @click.stop="handleDeleteFolder(fld.id)">×</button>
        </div>
        <template v-if="!collapsedFolders[fld.id]">
          <div
            v-for="c in connectionsInFolder(fld.id)"
            :key="c.id"
            class="conn-row nested"
            :class="{ connected: store.activeTab?.session?.profileId === c.id && store.activeTab?.session?.status === 'connected' }"
            @dblclick="handleConnectProfile(c)"
          >
            <span class="env-badge" :class="'env-' + c.envTag">{{ c.envTag }}</span>
            <span class="conn-label" :title="c.username + '@' + (c.tnsAlias || c.host)">
              {{ c.name }}
            </span>
            <button class="mini-btn" title="Edit" @click.stop="store.openLogonModal(c)">E</button>
            <button class="mini-btn danger" title="Delete" @click.stop="handleDeleteProfile(c.id)">×</button>
          </div>
        </template>
      </div>

      <div
        v-for="c in connectionsInFolder(null)"
        :key="c.id"
        class="conn-row"
        :class="{ connected: store.activeTab?.session?.profileId === c.id && store.activeTab?.session?.status === 'connected' }"
        @dblclick="handleConnectProfile(c)"
      >
        <span class="env-badge" :class="'env-' + c.envTag">{{ c.envTag }}</span>
        <span class="conn-label" :title="c.username + '@' + (c.tnsAlias || c.host)">
          {{ c.name }}
        </span>
        <button class="mini-btn" title="Edit" @click.stop="store.openLogonModal(c)">E</button>
        <button class="mini-btn danger" title="Delete" @click.stop="handleDeleteProfile(c.id)">×</button>
      </div>

      <div v-if="filteredConnections.length === 0" class="empty-note">
        No saved connections.<br />Click <b>+</b> or <b>Logon</b> to add one.
      </div>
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
}
.sb-hdr {
  height: 28px;
  padding: 0 8px;
  background: var(--sb-deep);
  border-bottom: 1px solid var(--sb-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}
.sb-actions {
  display: flex;
  align-items: center;
  gap: 3px;
}
.sb-icon-btn {
  height: 20px;
  width: 22px;
  padding: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--sb-bg);
  color: var(--sb-text);
  border-color: var(--sb-border);
}
.sb-icon-btn:hover {
  background: var(--sb-hover);
  border-color: var(--accent-lime);
}
.sb-filter {
  padding: 5px 6px;
  border-bottom: 1px solid var(--sb-border);
}
.sb-filter input {
  width: 100%;
  background: var(--sb-deep);
  color: var(--sb-text);
  border-color: var(--sb-border);
}
.sb-tree {
  flex: 1;
  overflow-y: auto;
  padding: 4px 0;
}
.fld-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 8px;
  font-weight: 600;
  color: var(--sb-muted);
  background: var(--sb-deep);
  cursor: pointer;
}
.fld-row:hover {
  color: var(--sb-text);
}
.conn-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  cursor: pointer;
}
.conn-row.nested {
  padding-left: 16px;
}
.conn-row:hover {
  background: var(--sb-hover);
}
.conn-row.connected {
  background: var(--sb-selected);
  color: #FFFFFF;
}
.conn-label {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.mini-btn {
  height: 18px;
  padding: 0 5px;
  font-size: 10px;
  background: transparent;
  color: var(--sb-muted);
  border-color: var(--sb-border);
  opacity: 0.75;
}
.conn-row:hover .mini-btn,
.fld-row:hover .mini-btn {
  opacity: 1;
}
.mini-btn:hover {
  background: var(--sb-hover);
  color: #FFFFFF;
}
.empty-note {
  padding: 14px 10px;
  color: var(--sb-muted);
  text-align: center;
  line-height: 1.5;
}
</style>
