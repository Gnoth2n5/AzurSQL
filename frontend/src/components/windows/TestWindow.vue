<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useBrowserStore } from '../../stores/browserStore'
import type { BindVariable } from '../../api/azursql'
import MonacoSqlEditor from '../editor/MonacoSqlEditor.vue'
import VirtualDataGrid from '../grid/VirtualDataGrid.vue'
import DbmsOutputPanel from './DbmsOutputPanel.vue'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const prog = useProgramStore()
const testStore = useTestStore()
const workspace = useWorkspaceStore()
const browser = useBrowserStore()
const editorRef = ref<InstanceType<typeof MonacoSqlEditor> | null>(null)

onMounted(() => {
  workspace.registerSnapshotProvider(props.tabId, () => {
    return (
      editorRef.value?.getEditorSnapshot() ?? {
        text: st.value.script,
        selectedText: '',
        cursorLine: 1,
        cursorCol: 1
      }
    )
  })
  workspace.registerEditorActions(props.tabId, {
    formatSql: () => editorRef.value?.formatSql(),
    toggleComment: () => editorRef.value?.toggleLineComment(),
    triggerSuggest: () => editorRef.value?.triggerSuggest(),
    pasteAsInList: (quoteStrings = true) => {
      void editorRef.value?.pasteAsInList(quoteStrings)
    }
  })
})

onUnmounted(() => {
  workspace.unregisterSnapshotProvider(props.tabId)
  workspace.unregisterEditorActions(props.tabId)
})

const st = computed(() => testStore.ensureTestState(props.tabId))
const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)

const containerRef = ref<HTMLElement | null>(null)
const topRatio = ref(46)

function onSplitDragStart(e: MouseEvent) {
  e.preventDefault()
  const rect = containerRef.value?.getBoundingClientRect()
  if (!rect) return
  const onMove = (mv: MouseEvent) => {
    const pct = ((mv.clientY - rect.top) / rect.height) * 100
    topRatio.value = Math.min(80, Math.max(18, pct))
  }
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

function addVariable() {
  const n = st.value.binds.length + 1
  st.value.binds.push({
    name: `p_var_${n}`,
    type: 'String',
    direction: 'IN',
    value: '',
    isNull: false
  })
}

function removeVariable(idx: number) {
  st.value.binds.splice(idx, 1)
}

function openCursorTab(name: string) {
  st.value.activeBottomTab = `cursor:${name}`
}

function cursorResultFor(b: BindVariable) {
  return st.value.cursors[b.name] || st.value.cursors[b.name.toLowerCase()] || st.value.cursors[b.name.toUpperCase()] || null
}

const cursorEntries = computed(() => Object.entries(st.value.cursors))

const activeCursorResult = computed(() => {
  if (!st.value.activeBottomTab.startsWith('cursor:')) return null
  const name = st.value.activeBottomTab.slice('cursor:'.length)
  return st.value.cursors[name] ?? null
})
</script>

<template>
  <div class="testwin">
    <div ref="containerRef" class="split-col">
      <div class="top-pane" :style="{ height: topRatio + '%' }">
        <MonacoSqlEditor
          ref="editorRef"
          v-model="st.script"
          :theme="connStore.settings.theme"
          :tab-id="tabId"
          :profile-key="prog.profileKeyForTab(tabId)"
          :connected="tabObj?.session?.status === 'connected'"
          @cursor-change="(pos) => { st.cursorLine = pos.line; st.cursorCol = pos.col }"
          @execute="testStore.executeTestTab(tabId)"
          @break="testStore.cancelTestTab(tabId)"
          @ctrl-click-identifier="(t) => browser.openObjectByIdentifier(tabId, t.owner, t.name)"
        />
      </div>

      <div class="h-splitter" @mousedown="onSplitDragStart"></div>

      <div class="bottom-pane">
        <div class="res-tabs">
          <button
            class="res-tab"
            :class="{ active: st.activeBottomTab === 'variables' }"
            @click="st.activeBottomTab = 'variables'"
          >
            Variables ({{ st.binds.length }})
          </button>
          <button
            v-for="[cName, cRes] in cursorEntries"
            :key="cName"
            class="res-tab"
            :class="{ active: st.activeBottomTab === 'cursor:' + cName, 'has-err': Boolean(cRes.error) }"
            @click="openCursorTab(cName)"
          >
            :{{ cName }} ({{ cRes.rows?.length ?? 0 }})
          </button>
          <button
            class="res-tab"
            :class="{ active: st.activeBottomTab === 'output' }"
            @click="st.activeBottomTab = 'output'"
          >
            DBMS_OUTPUT ({{ st.dbmsOutput.length }})
          </button>
          <div class="spacer"></div>
          <button
            class="tab-pill"
            :class="{ active: st.enableDbmsOutput }"
            title="Capture DBMS_OUTPUT on Execute"
            @click="st.enableDbmsOutput = !st.enableDbmsOutput"
          >
            DBMS_OUT
          </button>
          <span v-if="st.running" class="run-ind mono">Running test...</span>
          <span v-else-if="st.message" class="msg-ind mono">{{ st.message }}</span>
        </div>

        <div v-if="st.errorText" class="err-strip mono">{{ st.errorText }}</div>

        <div class="res-body">
          <!-- Variables Bind Grid -->
          <div v-if="st.activeBottomTab === 'variables'" class="bind-wrap">
            <div class="bind-actions">
              <button @click="testStore.scanBinds(tabId)">Scan Script Binds</button>
              <button @click="addVariable">+ Add Variable</button>
              <span class="hint muted">Bind variables are persisted per script automatically after execution.</span>
            </div>
            <table class="bind-table">
              <thead>
                <tr>
                  <th style="width: 170px">Variable</th>
                  <th style="width: 95px">Type</th>
                  <th style="width: 85px">Direction</th>
                  <th style="width: 44px">NULL</th>
                  <th>Value / Result</th>
                  <th style="width: 34px"></th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="st.binds.length === 0">
                  <td colspan="6" class="empty-td">No bind variables found. Add `:name` in your PL/SQL block or click Scan.</td>
                </tr>
                <tr v-for="(b, idx) in st.binds" :key="b.name + ':' + idx">
                  <td>
                    <input v-model="b.name" class="cell-in mono" />
                  </td>
                  <td>
                    <select v-model="b.type" class="cell-in">
                      <option value="String">String</option>
                      <option value="Integer">Integer</option>
                      <option value="Float">Float</option>
                      <option value="Date">Date</option>
                      <option value="CLOB">CLOB</option>
                      <option value="Cursor">Cursor</option>
                    </select>
                  </td>
                  <td>
                    <select v-model="b.direction" class="cell-in">
                      <option value="IN">IN</option>
                      <option value="OUT">OUT</option>
                      <option value="IN OUT">IN OUT</option>
                    </select>
                  </td>
                  <td style="text-align: center">
                    <input v-model="b.isNull" type="checkbox" :disabled="b.type === 'Cursor'" />
                  </td>
                  <td>
                    <div class="val-cell">
                      <input
                        v-model="b.value"
                        class="cell-in mono"
                        :disabled="b.isNull || b.type === 'Cursor'"
                        :placeholder="b.type === 'Cursor' ? '<Cursor>' : b.isNull ? '<NULL>' : ''"
                      />
                      <button
                        v-if="b.type === 'Cursor' && cursorResultFor(b)"
                        class="cur-btn"
                        title="Open SYS_REFCURSOR Grid"
                        @click="openCursorTab(b.name)"
                      >
                        (...)
                      </button>
                    </div>
                  </td>
                  <td style="text-align: center">
                    <button class="del-btn" title="Remove variable" @click="removeVariable(idx)">×</button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- SYS_REFCURSOR Virtual Grid -->
          <template v-else-if="activeCursorResult">
            <pre v-if="activeCursorResult.error" class="err-strip mono">{{ activeCursorResult.error }}</pre>
            <VirtualDataGrid
              v-else
              :tab-id="tabId"
              :result="activeCursorResult"
              :running="st.running"
            />
          </template>

          <!-- DBMS_OUTPUT -->
          <DbmsOutputPanel
            v-else-if="st.activeBottomTab === 'output'"
            :lines="st.dbmsOutput"
            :enabled="st.enableDbmsOutput"
            @toggle-enabled="st.enableDbmsOutput = !st.enableDbmsOutput"
            @clear="st.dbmsOutput = []"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.testwin {
  display: flex;
  height: 100%;
  min-height: 0;
}
.tab-pill {
  height: 19px;
  padding: 0 7px;
  margin-bottom: 3px;
  font-size: 10px;
  color: var(--text-muted);
  background: var(--bg-surface);
}
.tab-pill.active {
  background: var(--bg-selected);
  border-color: var(--accent);
  color: var(--accent);
  font-weight: 600;
}
.split-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.top-pane {
  min-height: 80px;
  overflow: hidden;
}
.h-splitter {
  height: 5px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  border-bottom: 1px solid var(--border-color);
  cursor: row-resize;
}
.bottom-pane {
  flex: 1;
  min-height: 100px;
  display: flex;
  flex-direction: column;
}
.res-tabs {
  height: 26px;
  display: flex;
  align-items: flex-end;
  gap: 2px;
  padding: 3px 6px 0;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  overflow-x: auto;
  overflow-y: hidden;
}
.res-tab {
  height: 22px;
  padding: 0 9px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-color);
  border-bottom: none;
  border-radius: 3px 3px 0 0;
  font-size: 11px;
}
.res-tab.active {
  background: var(--bg-surface);
  font-weight: 600;
  border-top: 2px solid var(--accent);
}
.res-tab.has-err {
  color: var(--danger);
}
.spacer {
  flex: 1;
}
.run-ind {
  font-size: 11px;
  color: var(--accent);
  padding-bottom: 3px;
}
.msg-ind {
  font-size: 10px;
  color: var(--text-muted);
  padding-bottom: 3px;
}
.err-strip {
  padding: 4px 8px;
  background: var(--env-prd-bg);
  color: var(--danger);
  border-bottom: 1px solid var(--border-color);
  white-space: pre-wrap;
  margin: 0;
}
.res-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--bg-surface);
}
.bind-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.bind-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.hint {
  font-size: 10px;
  margin-left: auto;
}
.muted {
  color: var(--text-muted);
}
.bind-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.bind-table th {
  text-align: left;
  padding: 3px 6px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.bind-table td {
  padding: 2px 4px;
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.cell-in {
  width: 100%;
  height: 20px;
  font-size: 11px;
}
.val-cell {
  display: flex;
  gap: 3px;
}
.cur-btn {
  height: 20px;
  padding: 0 6px;
  font-weight: 700;
  color: var(--accent);
}
.del-btn {
  height: 20px;
  padding: 0 5px;
}
.empty-td {
  text-align: center;
  padding: 12px;
  color: var(--text-muted);
}
</style>
