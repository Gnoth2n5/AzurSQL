<script setup lang="ts">
import { ref } from 'vue'
import { useToolsStore } from '../../stores/toolsStore'
import type { WorkspaceRecord } from '../../api/azursql'

const tools = useToolsStore()
const wsName = ref('')
const busy = ref(false)

async function saveWs() {
  if (!wsName.value.trim()) return
  busy.value = true
  try {
    await tools.saveCurrentWorkspace(wsName.value.trim())
    wsName.value = ''
  } finally {
    busy.value = false
  }
}

function tabCountOf(w: WorkspaceRecord): number {
  try {
    const p = JSON.parse(w.layoutJson) as { tabs?: unknown[] }
    return p.tabs?.length ?? 0
  } catch {
    return 0
  }
}
</script>

<template>
  <div v-if="tools.workspaceModalOpen" class="modal-bg" @mousedown.self="tools.workspaceModalOpen = false">
    <div v-draggable-modal.resizable class="ws-modal" role="dialog" aria-modal="true" aria-label="Workspaces">
      <div class="modal-hdr">
        <span>Workspaces (Save / Load Desktop Tabs)</span>
        <button @click="tools.workspaceModalOpen = false">×</button>
      </div>
      <div class="ws-save-row">
        <input v-model="wsName" placeholder="Workspace name (e.g. QAS Troubleshooting)..." style="flex: 1" />
        <button class="primary" :disabled="!wsName.trim() || busy" @click="saveWs">Save Current Tabs</button>
      </div>
      <div class="ws-list">
        <div v-if="tools.workspaces.length === 0" class="empty-msg">No saved workspaces yet.</div>
        <div v-for="w in tools.workspaces" :key="w.id" class="ws-row">
          <div>
            <b>{{ w.name }}</b>
            <div class="muted mono" style="font-size: 10.5px">
              {{ tabCountOf(w) }} tab(s) | {{ w.updatedAt.slice(0, 19).replace('T', ' ') }}
            </div>
          </div>
          <div style="display: flex; gap: 4px">
            <button class="primary" @click="tools.loadSavedWorkspace(w)">Load</button>
            <button class="danger" @click="tools.deleteSavedWorkspace(w.id)">Delete</button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-bg {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: rgba(0, 0, 0, 0.42);
  display: flex;
  align-items: center;
  justify-content: center;
}
.ws-modal {
  width: 480px;
  max-height: 70vh;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
}
.modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-weight: 600;
}
.ws-save-row {
  display: flex;
  gap: 6px;
  padding: 8px;
  border-bottom: 1px solid var(--border-color);
  background: var(--bg-chrome);
}
.ws-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.ws-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  border-bottom: 1px solid var(--border-color);
}
.muted {
  color: var(--text-muted);
}
.empty-msg {
  padding: 16px;
  text-align: center;
  color: var(--text-muted);
}
</style>
