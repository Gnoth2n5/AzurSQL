<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import { useBrowserStore } from '../../stores/browserStore'
import MonacoSqlEditor from '../editor/MonacoSqlEditor.vue'
import VirtualDataGrid from '../grid/VirtualDataGrid.vue'
import DbmsOutputPanel from './DbmsOutputPanel.vue'

const props = defineProps<{
  tabId: string
}>()

const workspace = useWorkspaceStore()
const prog = useProgramStore()
const testStore = useTestStore()
const connStore = useConnectionStore()
const browser = useBrowserStore()

const editorRef = ref<InstanceType<typeof MonacoSqlEditor> | null>(null)
const containerRef = ref<HTMLElement | null>(null)
const topRatio = ref(42)

const st = computed(() => workspace.ensureTabState(props.tabId))
const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)

function runExecute() {
  workspace.executeTab(props.tabId)
}

function runBreak() {
  workspace.cancelTab(props.tabId)
}

async function runExplain() {
  const snap = editorRef.value?.getEditorSnapshot()
  const sqlToExplain = snap?.selectedText.trim() || snap?.text || st.value.sqlText
  const resolved = await workspace.resolveSqlWithClipParams(sqlToExplain, { allowDmlConfirm: false })
  if (!resolved.ok) return
  if (resolved.expanded && resolved.notice) {
    // Notice is already informative; explain plan runs with expanded SQL
  }
  testStore.openExplainPlan(resolved.sql, props.tabId)
}

function onRefreshAfterPost(payload: { message: string; reload: boolean }) {
  st.value.errorText = ''
  if (payload.reload) {
    const stmt = activeResult.value?.statement?.trim()
    if (stmt) {
      workspace.executeTab(props.tabId, stmt)
    } else {
      workspace.executeTab(props.tabId)
    }
  }
}

onMounted(() => {
  workspace.registerSnapshotProvider(props.tabId, () => {
    return (
      editorRef.value?.getEditorSnapshot() ?? {
        text: st.value.sqlText,
        selectedText: '',
        cursorLine: st.value.cursorLine,
        cursorCol: st.value.cursorCol
      }
    )
  })
  workspace.registerEditorActions(props.tabId, {
    formatSql: () => editorRef.value?.formatSql(),
    toggleComment: () => editorRef.value?.toggleLineComment(),
    triggerSuggest: () => editorRef.value?.triggerSuggest(),
    pasteAsInList: (quoteStrings = true) => {
      void editorRef.value?.pasteAsInList(quoteStrings)
    },
    insertAtCursor: (text: string) => {
      editorRef.value?.insertAtCursor(text)
    }
  })
})

onUnmounted(() => {
  workspace.unregisterSnapshotProvider(props.tabId)
  workspace.unregisterEditorActions(props.tabId)
})

defineExpose({ runExecute, runBreak, runExplain })

function onSplitDragStart(e: MouseEvent) {
  e.preventDefault()
  const rect = containerRef.value?.getBoundingClientRect()
  if (!rect) return
  const onMove = (mv: MouseEvent) => {
    const pct = ((mv.clientY - rect.top) / rect.height) * 100
    topRatio.value = Math.min(80, Math.max(15, pct))
  }
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

const activeResult = computed(() => {
  if (st.value.activeResultIdx < 0) return null
  return st.value.results[st.value.activeResultIdx] ?? null
})
</script>

<template>
  <div class="sqlwin">
    <!-- Full-Width Resizable Vertical Split: Editor (Top) / Results (Bottom) -->
    <div ref="containerRef" class="split-col">
      <div class="top-pane" :style="{ height: topRatio + '%' }">
        <MonacoSqlEditor
          ref="editorRef"
          v-model="st.sqlText"
          :theme="connStore.settings.theme"
          :tab-id="tabId"
          :profile-key="prog.profileKeyForTab(tabId)"
          :connected="tabObj?.session?.status === 'connected'"
          @cursor-change="(pos) => { st.cursorLine = pos.line; st.cursorCol = pos.col }"
          @execute="runExecute"
          @break="runBreak"
          @explain="runExplain"
          @ctrl-click-identifier="(t) => browser.openObjectByIdentifier(tabId, t.owner, t.name)"
        />
      </div>

      <div class="h-splitter" @mousedown="onSplitDragStart"></div>

      <div class="bottom-pane">
        <!-- Sub-tabs for Result sets & Output -->
        <div class="res-tabs">
          <button
            v-for="(res, idx) in st.results"
            :key="res.resultId"
            class="res-tab"
            :class="{ active: st.activeResultIdx === idx, 'has-err': Boolean(res.error) && !res.cancelled, 'has-warn': Boolean(res.cancelled) }"
            @click="st.activeResultIdx = idx"
          >
            Result {{ idx + 1 }}
            <span v-if="res.columns && res.columns.length">({{ res.rows?.length ?? 0 }}{{ res.hasMore ? '+' : '' }})</span>
          </button>
          <button
            class="res-tab"
            :class="{ active: st.activeResultIdx === -1 }"
            @click="st.activeResultIdx = -1"
          >
            Output / Statistics
          </button>
          <button
            class="res-tab"
            :class="{ active: st.activeResultIdx === -2 }"
            @click="st.activeResultIdx = -2"
          >
            DBMS_OUTPUT ({{ st.dbmsOutput.length }})
          </button>
          <div class="spacer"></div>
          <button
            class="tab-pill"
            :class="{ active: st.autoSelect }"
            title="Auto-select statement at cursor on F8"
            @click="st.autoSelect = !st.autoSelect"
          >
            Auto-Select
          </button>
          <button
            class="tab-pill"
            :class="{ active: st.enableDbmsOutput }"
            title="Capture DBMS_OUTPUT on Execute"
            @click="st.enableDbmsOutput = !st.enableDbmsOutput"
          >
            DBMS_OUT
          </button>
          <span v-if="st.running" class="run-ind mono">
            Running... {{ st.progressCount > 0 ? st.progressCount + ' rows' : '' }}
          </span>
        </div>

        <!-- Active Grid or Output -->
        <div class="res-body">
          <template v-if="activeResult && activeResult.columns && activeResult.columns.length > 0 && !activeResult.error">
            <VirtualDataGrid
              :tab-id="tabId"
              :result="activeResult"
              :running="st.running"
              @fetch-next="workspace.fetchNext(tabId, st.activeResultIdx, connStore.settings.defaultPageSize || 100)"
              @fetch-all="workspace.fetchAll(tabId, st.activeResultIdx)"
              @refresh-after-post="onRefreshAfterPost"
            />
          </template>
          <template v-else-if="activeResult && activeResult.error">
            <pre class="out-log mono" :class="activeResult.cancelled ? 'warn' : 'err'">{{ activeResult.error }}</pre>
          </template>
          <template v-else-if="st.activeResultIdx === -2">
            <DbmsOutputPanel
              :lines="st.dbmsOutput"
              :enabled="st.enableDbmsOutput"
              @toggle-enabled="st.enableDbmsOutput = !st.enableDbmsOutput"
              @clear="st.dbmsOutput = []"
            />
          </template>
          <template v-else>
            <div class="out-wrap mono">
              <div v-if="st.errorText" class="out-line err">{{ st.errorText }}</div>
              <div v-for="res in st.results" :key="res.resultId" class="out-line" :class="{ err: Boolean(res.error) && !res.cancelled, warn: Boolean(res.cancelled) }">
                [{{ res.elapsedMs }} ms] {{ res.error || res.message || 'Done' }} — {{ res.statement.slice(0, 120) }}
              </div>
              <div v-if="st.results.length === 0 && !st.errorText" class="out-empty">
                Ready. Place cursor on a statement and press F8 to execute.
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sqlwin {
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
  min-height: 90px;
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
.res-tab.has-warn {
  color: var(--warning);
}
.run-ind {
  font-size: 11px;
  color: var(--accent);
  padding-bottom: 3px;
}
.spacer {
  flex: 1;
}
.res-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--bg-surface);
}
.out-wrap {
  padding: 8px;
  font-size: 12px;
}
.out-line {
  padding: 2px 0;
  border-bottom: 1px dashed var(--border-color);
}
.out-line.err,
.out-log.err {
  color: var(--danger);
  white-space: pre-wrap;
  padding: 8px;
  margin: 0;
}
.out-line.warn,
.out-log.warn {
  color: var(--warning);
  white-space: pre-wrap;
  padding: 8px;
  margin: 0;
}
.out-empty {
  color: var(--text-muted);
}
</style>
