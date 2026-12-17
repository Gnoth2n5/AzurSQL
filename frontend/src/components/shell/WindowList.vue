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
  background: var(--sb-bg);
  color: var(--sb-text);
}
.wl-hdr {
  padding: 5px 8px;
  background: var(--sb-deep);
  border-bottom: 1px solid var(--sb-border);
  font-weight: 600;
  font-size: 11px;
  color: var(--sb-muted);
}
.wl-list {
  flex: 1;
  overflow-y: auto;
}
.wl-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 8px;
  border-bottom: 1px solid var(--sb-border);
  cursor: pointer;
}
.wl-row:hover {
  background: var(--sb-hover);
}
.wl-row.active {
  background: var(--sb-selected);
  color: #FFFFFF;
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}
.st-connected {
  background: var(--accent-lime);
}
.st-disconnected {
  background: var(--danger);
}
.st-reconnecting {
  background: var(--env-qas-fg);
}
.st-none {
  background: #8CA3A8;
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
  color: var(--sb-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.wl-row.active .wl-sub {
  color: #DCE9EE;
}
.dirty {
  color: #FF8A8A;
}
.wl-close {
  height: 18px;
  padding: 0 5px;
  border: none;
  background: transparent;
  color: var(--sb-muted);
}
.wl-close:hover {
  color: #FFFFFF;
  background: rgba(255, 255, 255, 0.1);
}
</style>
