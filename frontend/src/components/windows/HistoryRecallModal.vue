<script setup lang="ts">
import { ref } from 'vue'
import { azurApi, type QueryHistoryEntry, type SqlSnippet } from '../../api/azursql'
import { useToolsStore } from '../../stores/toolsStore'
import { useDialogStore } from '../../stores/dialogStore'
import { useToastStore } from '../../stores/toastStore'

const tools = useToolsStore()
const dialog = useDialogStore()
const toast = useToastStore()
const mode = ref<'history' | 'snippets'>('history')
const selectedHistory = ref<QueryHistoryEntry | null>(null)
const selectedSnippet = ref<SqlSnippet | null>(null)

const snipForm = ref<SqlSnippet>({
  id: 0,
  name: '',
  category: 'General',
  shortcut: '',
  body: '',
  updatedAt: ''
})

function onSearchInput() {
  tools.refreshHistory()
}

function useHistoryItem(h: QueryHistoryEntry) {
  tools.insertSqlIntoActiveOrNewTab(h.sqlText, 'Recall SQL')
}

async function deleteHist(id: number) {
  await azurApi.deleteHistoryEntry(id)
  if (selectedHistory.value?.id === id) selectedHistory.value = null
  await tools.refreshHistory()
}

async function clearAllHistory() {
  const ok = await dialog.confirm({
    title: 'Clear History — AzurSQL',
    message: 'Clear all SQL Query History entries?',
    confirmLabel: 'Clear All',
    tone: 'danger'
  })
  if (!ok) return
  await azurApi.clearQueryHistory()
  selectedHistory.value = null
  await tools.refreshHistory()
  toast.info('Query history cleared.')
}

function editSnippet(s: SqlSnippet) {
  selectedSnippet.value = s
  snipForm.value = { ...s }
}

function newSnippet() {
  selectedSnippet.value = null
  snipForm.value = { id: 0, name: '', category: 'General', shortcut: '', body: '', updatedAt: '' }
}

async function saveSnippetForm() {
  if (!snipForm.value.name.trim() || !snipForm.value.body.trim()) return
  await azurApi.saveSnippet(snipForm.value)
  await tools.refreshSnippets()
  newSnippet()
}

async function removeSnippet(id: number) {
  await azurApi.deleteSnippet(id)
  await tools.refreshSnippets()
}
</script>

<template>
  <div v-if="tools.historyModalOpen" class="modal-bg" @mousedown.self="tools.historyModalOpen = false">
    <div v-draggable-modal.resizable class="hist-modal" role="dialog" aria-modal="true" aria-label="Query History and Snippets">
      <div class="modal-hdr">
        <span>Recall Statement (Ctrl+E) — FTS5 Query History & SQL Snippets</span>
        <div class="tab-btns">
          <button :class="{ primary: mode === 'history' }" @click="mode = 'history'">Query History ({{ tools.historyItems.length }})</button>
          <button :class="{ primary: mode === 'snippets' }" @click="mode = 'snippets'">SQL Snippets ({{ tools.snippets.length }})</button>
        </div>
        <button @click="tools.historyModalOpen = false">×</button>
      </div>

      <!-- History FTS5 Tab -->
      <div v-if="mode === 'history'" class="modal-body">
        <div class="search-bar">
          <input
            v-model="tools.historyQuery"
            class="grow mono"
            placeholder="Full-text search SQL, table name, connection, ORA error..."
            autofocus
            @input="onSearchInput"
          />
          <button @click="tools.refreshHistory()">Search</button>
          <button class="danger" @click="clearAllHistory">Clear All</button>
        </div>

        <div class="split-list">
          <div class="list-pane">
            <div
              v-for="h in tools.historyItems"
              :key="h.id"
              class="list-row"
              :class="{ selected: selectedHistory?.id === h.id }"
              @click="selectedHistory = h"
              @dblclick="useHistoryItem(h)"
            >
              <div class="row-top mono">
                <span :class="h.status === 'OK' ? 'st-ok' : 'st-err'">[{{ h.status }}]</span>
                <span>{{ h.profileName || h.databaseName || 'SQL' }}</span>
                <span class="muted">{{ h.elapsedMs }}ms</span>
                <span class="muted right">{{ h.executedAt.slice(0, 19).replace('T', ' ') }}</span>
              </div>
              <div class="row-sql mono">{{ h.sqlText }}</div>
            </div>
            <div v-if="tools.historyItems.length === 0" class="empty-msg">No matching statements in history.</div>
          </div>

          <div class="preview-pane">
            <div class="prev-hdr">
              <span>Statement Preview</span>
              <div v-if="selectedHistory" style="display: flex; gap: 4px">
                <button class="primary" @click="useHistoryItem(selectedHistory)">Insert into Editor</button>
                <button class="danger" @click="deleteHist(selectedHistory.id)">Delete</button>
              </div>
            </div>
            <pre class="prev-sql mono">{{ selectedHistory?.sqlText || 'Select a history entry to preview (double-click to insert).' }}</pre>
            <div v-if="selectedHistory?.errorMsg" class="prev-err mono">{{ selectedHistory.errorMsg }}</div>
          </div>
        </div>
      </div>

      <!-- Snippets CRUD Tab -->
      <div v-else class="modal-body">
        <div class="split-list">
          <div class="list-pane">
            <div class="snip-bar">
              <button class="primary" @click="newSnippet">+ New Snippet</button>
            </div>
            <div
              v-for="s in tools.snippets"
              :key="s.id"
              class="list-row"
              :class="{ selected: selectedSnippet?.id === s.id }"
              @click="editSnippet(s)"
              @dblclick="tools.insertSqlIntoActiveOrNewTab(s.body, s.name)"
            >
              <div class="row-top">
                <b>{{ s.name }}</b>
                <span class="tag">{{ s.category }}</span>
                <span v-if="s.shortcut" class="mono muted right">{{ s.shortcut }}</span>
              </div>
              <div class="row-sql mono">{{ s.body }}</div>
            </div>
          </div>

          <div class="preview-pane snip-editor">
            <div class="form-row">
              <input v-model="snipForm.name" placeholder="Snippet name" style="flex: 2" />
              <input v-model="snipForm.category" placeholder="Category" style="flex: 1" />
              <input v-model="snipForm.shortcut" placeholder="Shortcut" style="width: 75px" />
            </div>
            <textarea v-model="snipForm.body" class="snip-body mono" placeholder="SQL / PLSQL template body..."></textarea>
            <div class="form-actions">
              <button class="primary" @click="saveSnippetForm">Save Snippet</button>
              <button
                v-if="snipForm.body.trim()"
                @click="tools.insertSqlIntoActiveOrNewTab(snipForm.body, snipForm.name || 'Snippet')"
              >
                Insert into Editor
              </button>
              <button v-if="snipForm.id > 0" class="danger" @click="removeSnippet(snipForm.id)">Delete</button>
            </div>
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
.hist-modal {
  width: 820px;
  max-width: 94vw;
  height: 540px;
  max-height: 88vh;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
}
.modal-hdr {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-weight: 600;
}
.tab-btns {
  margin-left: auto;
  display: flex;
  gap: 4px;
}
.modal-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.search-bar {
  display: flex;
  gap: 6px;
  padding: 6px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.grow {
  flex: 1;
}
.split-list {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 1.1fr 1fr;
}
.list-pane {
  overflow-y: auto;
  border-right: 1px solid var(--border-color);
}
.snip-bar {
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.list-row {
  padding: 5px 8px;
  border-bottom: 1px solid var(--border-color);
  cursor: pointer;
}
.list-row:hover {
  background: var(--bg-subtle);
}
.list-row.selected {
  background: var(--bg-selected);
}
.row-top {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 10.5px;
}
.right {
  margin-left: auto;
}
.st-ok {
  color: var(--env-dev-fg);
  font-weight: 700;
}
.st-err {
  color: var(--danger);
  font-weight: 700;
}
.tag {
  font-size: 10px;
  padding: 0 4px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-color);
}
.muted {
  color: var(--text-muted);
}
.row-sql {
  font-size: 11px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  margin-top: 2px;
}
.preview-pane {
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.prev-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-size: 11px;
  font-weight: 600;
}
.prev-sql {
  flex: 1;
  margin: 0;
  padding: 8px;
  overflow: auto;
  font-size: 12px;
  white-space: pre-wrap;
}
.prev-err {
  padding: 6px 8px;
  background: var(--env-prd-bg);
  color: var(--danger);
  border-top: 1px solid var(--border-color);
  font-size: 11px;
}
.snip-editor {
  padding: 8px;
  gap: 6px;
}
.form-row {
  display: flex;
  gap: 5px;
}
.snip-body {
  flex: 1;
  resize: none;
  font-size: 12px;
  padding: 6px;
  border: 1px solid var(--border-color);
  background: var(--bg-surface);
  color: var(--text-primary);
}
.form-actions {
  display: flex;
  gap: 6px;
}
.empty-msg {
  padding: 16px;
  text-align: center;
  color: var(--text-muted);
}
</style>
