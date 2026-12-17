<script setup lang="ts">
import { ref, computed } from 'vue'
import { azurApi, type ConnectionProfile } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'

const store = useConnectionStore()
const filter = ref('')
const tnsPathInput = ref('')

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
}

async function handleDeleteFolder(id: number) {
  await azurApi.deleteFolder(id)
  await store.refreshCatalog()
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
}

async function handleLoadTNS() {
  const p = tnsPathInput.value.trim() || store.tnsDiscovery.activeFile
  if (!p) return
  try {
    await store.reloadTNS(p)
  } catch (e) {
    store.lastBannerError = e instanceof Error ? e.message : String(e)
  }
}
</script>

<template>
  <aside class="sidebar">
    <div class="sb-hdr">
      <span>Connections</span>
      <div class="sb-actions">
        <button title="New Connection" @click="store.openLogonModal(null)">+</button>
        <button title="New Folder" @click="handleNewFolder">Fld</button>
      </div>
    </div>

    <div class="sb-filter">
      <input v-model="filter" placeholder="Filter connections..." />
    </div>

    <div class="sb-tree">
      <div v-for="fld in store.folders" :key="fld.id" class="fld-group">
        <div class="fld-row">
          <span class="fld-name">[{{ fld.name }}]</span>
          <button class="mini-btn" title="Delete folder" @click="handleDeleteFolder(fld.id)">×</button>
        </div>
        <div
          v-for="c in connectionsInFolder(fld.id)"
          :key="c.id"
          class="conn-row nested"
          @dblclick="handleConnectProfile(c)"
        >
          <span class="env-badge" :class="'env-' + c.envTag">{{ c.envTag }}</span>
          <span class="conn-label" :title="c.username + '@' + (c.tnsAlias || c.host)">
            {{ c.name }}
          </span>
          <button class="mini-btn" title="Edit" @click="store.openLogonModal(c)">E</button>
          <button class="mini-btn danger" title="Delete" @click="handleDeleteProfile(c.id)">×</button>
        </div>
      </div>

      <div
        v-for="c in connectionsInFolder(null)"
        :key="c.id"
        class="conn-row"
        @dblclick="handleConnectProfile(c)"
      >
        <span class="env-badge" :class="'env-' + c.envTag">{{ c.envTag }}</span>
        <span class="conn-label" :title="c.username + '@' + (c.tnsAlias || c.host)">
          {{ c.name }}
        </span>
        <button class="mini-btn" title="Edit" @click="store.openLogonModal(c)">E</button>
        <button class="mini-btn danger" title="Delete" @click="handleDeleteProfile(c.id)">×</button>
      </div>

      <div v-if="filteredConnections.length === 0" class="empty-note">
        No saved connections.<br />Click <b>+</b> or <b>Logon</b> to add one.
      </div>
    </div>

    <div class="sb-tns">
      <div class="tns-lbl">tnsnames.ora ({{ store.tnsEntries.length }} aliases)</div>
      <div class="tns-file mono" :title="store.tnsDiscovery.activeFile">
        {{ store.tnsDiscovery.activeFile || 'Not found automatically' }}
      </div>
      <div class="tns-override">
        <input v-model="tnsPathInput" placeholder="Custom tnsnames.ora path..." />
        <button @click="handleLoadTNS">Load</button>
      </div>
    </div>
  </aside>
</template>

<style scoped>
.sidebar {
  width: 245px;
  min-width: 200px;
  border-right: 1px solid var(--border-color);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
}
.sb-hdr {
  height: 26px;
  padding: 0 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}
.sb-actions {
  display: flex;
  gap: 3px;
}
.sb-actions button {
  height: 18px;
  padding: 0 5px;
  font-size: 10px;
}
.sb-filter {
  padding: 4px 6px;
  border-bottom: 1px solid var(--border-color);
}
.sb-filter input {
  width: 100%;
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
  padding: 2px 6px;
  font-weight: 600;
  color: var(--text-muted);
  background: var(--bg-subtle);
}
.conn-row {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 3px 6px;
  cursor: pointer;
}
.conn-row.nested {
  padding-left: 14px;
}
.conn-row:hover {
  background: var(--bg-selected);
}
.conn-label {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.mini-btn {
  height: 16px;
  padding: 0 4px;
  font-size: 10px;
  opacity: 0.7;
}
.empty-note {
  padding: 12px 10px;
  color: var(--text-muted);
  text-align: center;
  line-height: 1.5;
}
.sb-tns {
  border-top: 1px solid var(--border-color);
  padding: 5px 6px;
  background: var(--bg-chrome);
}
.tns-lbl {
  font-size: 10px;
  font-weight: 600;
  color: var(--text-muted);
}
.tns-file {
  font-size: 10px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  margin: 2px 0 4px;
}
.tns-override {
  display: flex;
  gap: 3px;
}
.tns-override input {
  flex: 1;
  min-width: 0;
}
</style>
