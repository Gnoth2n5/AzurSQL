<script setup lang="ts">
import { useConnectionStore } from '../../stores/connectionStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'

const connStore = useConnectionStore()
const workspace = useWorkspaceStore()

function close(tabId: string) {
  workspace.removeTabState(tabId)
  connStore.closeTab(tabId)
}
</script>

<template>
  <div class="wl-wrap">
    <div class="wl-hdr">Open Windows ({{ connStore.tabs.length }})</div>
    <div class="wl-list">
      <div
        v-for="t in connStore.tabs"
        :key="t.tabId"
        class="wl-row"
        :class="{ active: t.tabId === connStore.activeTabId }"
        @click="connStore.activeTabId = t.tabId"
      >
        <span class="dot" :class="t.session ? 'st-' + t.session.status : 'st-none'"></span>
        <div class="wl-info">
          <div class="wl-title">{{ t.title }}<span v-if="t.session?.dirtyTx" class="dirty"> *</span></div>
          <div class="wl-sub mono">
            {{ t.session ? `${t.session.username}@${t.session.database}` : 'Disconnected' }}
          </div>
        </div>
        <button class="wl-close" @click.stop="close(t.tabId)">×</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wl-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.wl-hdr {
  padding: 4px 6px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  font-weight: 600;
  font-size: 11px;
}
.wl-list {
  flex: 1;
  overflow-y: auto;
}
.wl-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 6px;
  border-bottom: 1px solid var(--border-color);
  cursor: pointer;
}
.wl-row:hover {
  background: var(--bg-subtle);
}
.wl-row.active {
  background: var(--bg-selected);
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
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
.wl-info {
  flex: 1;
  min-width: 0;
}
.wl-title {
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.wl-sub {
  font-size: 10px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.dirty {
  color: var(--danger);
}
.wl-close {
  height: 16px;
  padding: 0 4px;
  border: none;
  background: transparent;
}
</style>
