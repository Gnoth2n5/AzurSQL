<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useProgramStore } from '../../stores/programStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useBrowserStore } from '../../stores/browserStore'
import type { CompileError } from '../../api/azursql'
import MonacoSqlEditor, { type EditorMarker } from '../editor/MonacoSqlEditor.vue'
import { extractPlsqlOutline, type PlsqlOutlineNode } from '../editor/plsqlOutline'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const prog = useProgramStore()
const workspace = useWorkspaceStore()
const browser = useBrowserStore()

onMounted(() => {
  workspace.registerSnapshotProvider(props.tabId, () => {
    return (
      editorRef.value?.getEditorSnapshot() ?? {
        text: activeSource.value,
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

const editorRef = ref<InstanceType<typeof MonacoSqlEditor> | null>(null)
const bodyWrapRef = ref<HTMLElement | null>(null)
const outlineFilter = ref('')
const bottomHeight = ref(150)

const st = computed(() => prog.ensureProgramState(props.tabId))
const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)
const connected = computed(() => tabObj.value?.session?.status === 'connected')
const profileKey = computed(() => prog.profileKeyForTab(props.tabId))

const activeSource = computed({
  get: () => (st.value.activeSection === 'body' && st.value.hasBody ? st.value.bodySource : st.value.specSource),
  set: (v: string) => {
    if (st.value.activeSection === 'body' && st.value.hasBody) {
      st.value.bodySource = v
    } else {
      st.value.specSource = v
    }
  }
})

const specErrCount = computed(() => st.value.errors.filter((e) => e.section === 'spec' && e.attribute !== 'WARNING').length)
const bodyErrCount = computed(() => st.value.errors.filter((e) => e.section === 'body' && e.attribute !== 'WARNING').length)

const activeMarkers = computed<EditorMarker[]>(() => {
  const sec = st.value.hasBody ? st.value.activeSection : 'spec'
  return st.value.errors
    .filter((e) => e.section === sec)
    .map((e) => ({
      line: e.line,
      col: e.position,
      endCol: e.position + 10,
      message: e.text,
      severity: e.attribute === 'WARNING' ? 'warning' : 'error'
    }))
})

const outlineNodes = computed<PlsqlOutlineNode[]>(() => {
  const nodes: PlsqlOutlineNode[] = []
  if (st.value.specSource.trim()) {
    nodes.push(...extractPlsqlOutline(st.value.specSource, 'spec'))
  }
  if (st.value.hasBody && st.value.bodySource.trim()) {
    nodes.push(...extractPlsqlOutline(st.value.bodySource, 'body'))
  }
  const q = outlineFilter.value.trim().toUpperCase()
  if (!q) return nodes
  return nodes.filter((n) => n.name.includes(q) || n.kind.includes(q))
})

function kindShort(k: PlsqlOutlineNode['kind']): string {
  switch (k) {
    case 'PACKAGE':
      return 'PKG'
    case 'PACKAGE BODY':
      return 'BDY'
    case 'PROCEDURE':
      return 'PRC'
    case 'FUNCTION':
      return 'FNC'
    case 'CURSOR':
      return 'CUR'
    case 'SUBTYPE':
      return 'SUB'
    case 'TRIGGER':
      return 'TRG'
    default:
      return k.slice(0, 3)
  }
}

async function jumpToOutline(n: PlsqlOutlineNode) {
  if (st.value.hasBody && st.value.activeSection !== n.section) {
    st.value.activeSection = n.section
    await nextTick()
  }
  editorRef.value?.revealLocation(n.line, n.col)
}

async function jumpToError(err: CompileError) {
  if (st.value.hasBody && st.value.activeSection !== err.section) {
    st.value.activeSection = err.section
    await nextTick()
  }
  editorRef.value?.revealLocation(err.line, err.position)
}

function addBodySection() {
  if (st.value.hasBody) return
  st.value.hasBody = true
  if (!st.value.bodySource.trim()) {
    const nm = st.value.objectName || 'pkg_new'
    st.value.bodySource = `CREATE OR REPLACE PACKAGE BODY ${nm.toLowerCase()} AS\nBEGIN\n  NULL;\nEND ${nm.toLowerCase()};\n`
    st.value.savedBodySource = ''
  }
  st.value.activeSection = 'body'
}

function onBottomDragStart(e: MouseEvent) {
  e.preventDefault()
  const rect = bodyWrapRef.value?.getBoundingClientRect()
  if (!rect) return
  const onMove = (mv: MouseEvent) => {
    const h = rect.bottom - mv.clientY
    bottomHeight.value = Math.min(rect.height - 120, Math.max(85, h))
  }
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}
</script>

<template>
  <div class="progwin">
    <div ref="bodyWrapRef" class="prog-main">
      <!-- Top Header Strip: Spec / Body Tabs + Status -->
      <div class="prog-header">
        <div class="sec-tabs">
          <button
            class="sec-tab"
            :class="{ active: !st.hasBody || st.activeSection === 'spec' }"
            @click="st.activeSection = 'spec'"
          >
            {{ st.hasBody ? 'Spec' : st.objectType || 'Source' }}
            <span v-if="prog.isSpecDirty(st)" class="dirty">*</span>
            <span v-if="specErrCount > 0" class="err-pill">{{ specErrCount }}</span>
          </button>

          <button
            v-if="st.hasBody"
            class="sec-tab"
            :class="{ active: st.activeSection === 'body' }"
            @click="st.activeSection = 'body'"
          >
            Body
            <span v-if="prog.isBodyDirty(st)" class="dirty">*</span>
            <span v-if="bodyErrCount > 0" class="err-pill">{{ bodyErrCount }}</span>
          </button>

          <button
            v-if="!st.hasBody && (st.objectType === 'PACKAGE' || st.objectType === 'TYPE')"
            class="sec-add"
            title="Create Package/Type Body tab"
            @click="addBodySection"
          >
            + Body
          </button>
        </div>

        <div class="prog-meta mono">
          <span v-if="st.owner || st.objectName">{{ st.owner ? st.owner + '.' : '' }}{{ st.objectName }}</span>
          <span
            v-if="st.specStatus || st.bodyStatus"
            class="status-pill"
            :class="
              (st.activeSection === 'body' ? st.bodyStatus : st.specStatus) === 'INVALID'
                ? 'st-inv'
                : 'st-val'
            "
          >
            {{ st.activeSection === 'body' ? st.bodyStatus || st.specStatus : st.specStatus }}
          </span>
          <span class="muted">{{ st.lastMessage }}</span>
        </div>

        <div class="prog-actions">
          <button
            v-if="st.hasBody"
            :disabled="st.compiling || !connected"
            title="Compile Spec & Body together"
            @click="prog.compileProgram(tabId, 'both')"
          >
            Compile Both
          </button>
          <button title="Save to File (Ctrl+S)" @click="prog.saveProgramFile(tabId, false)">Save</button>
          <button title="Save As..." @click="prog.saveProgramFile(tabId, true)">Save As</button>
          <button title="Compare with DB (Diff)" @click="prog.openDiffForProgram(tabId)">Diff</button>
          <button
            :class="{ primary: st.showOutline }"
            title="Toggle Code Outline"
            @click="st.showOutline = !st.showOutline"
          >
            Outline
          </button>
        </div>
      </div>

      <!-- Center: Optional Outline Tree + Monaco Editor -->
      <div class="editor-area">
        <aside v-if="st.showOutline" class="outline-pane">
          <div class="outline-hdr">
            <span>Code Outline</span>
            <input v-model="outlineFilter" placeholder="Filter..." />
          </div>
          <div class="outline-list">
            <div v-if="outlineNodes.length === 0" class="outline-empty">No declarations</div>
            <div
              v-for="(n, idx) in outlineNodes"
              :key="idx"
              class="outline-row mono"
              :title="`${n.kind} ${n.name}${n.signature}`"
              @click="jumpToOutline(n)"
            >
              <span class="k-tag" :class="'k-' + n.section">{{ kindShort(n.kind) }}</span>
              <span class="n-name">{{ n.name }}</span>
              <span class="n-line">:{{ n.line }}</span>
            </div>
          </div>
        </aside>

        <div class="monaco-wrap">
          <MonacoSqlEditor
            ref="editorRef"
            v-model="activeSource"
            :theme="connStore.settings.theme"
            :markers="activeMarkers"
            :tab-id="tabId"
            :profile-key="profileKey"
            :connected="connected"
            @cursor-change="(pos) => { st.cursorLine = pos.line; st.cursorCol = pos.col }"
            @execute="prog.compileProgram(tabId)"
            @save="prog.saveProgramFile(tabId, false)"
            @ctrl-click-identifier="(t) => browser.openObjectByIdentifier(tabId, t.owner, t.name)"
          />
        </div>
      </div>

      <div class="h-splitter" @mousedown="onBottomDragStart"></div>

      <!-- Bottom: ALL_ERRORS Compiler Diagnostics -->
      <div class="err-pane" :style="{ height: bottomHeight + 'px' }">
        <div class="err-hdr">
          <span>Compiler Errors / Warnings ({{ st.errors.length }})</span>
          <span v-if="st.elapsedMs > 0" class="muted mono">{{ st.elapsedMs }} ms</span>
        </div>
        <div class="err-table-wrap">
          <div v-if="st.errors.length === 0" class="err-empty">
            No compilation errors. Press F8 to compile.
          </div>
          <table v-else class="err-table mono">
            <thead>
              <tr>
                <th>Section</th>
                <th>Type</th>
                <th>Ln:Col</th>
                <th>Message</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(er, idx) in st.errors"
                :key="idx"
                :class="er.attribute === 'WARNING' ? 'row-warn' : 'row-err'"
                @click="jumpToError(er)"
              >
                <td>{{ er.section }}</td>
                <td>{{ er.attribute }}</td>
                <td>{{ er.line }}:{{ er.position }}</td>
                <td class="err-txt">{{ er.text }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.progwin {
  display: flex;
  height: 100%;
  width: 100%;
  min-height: 0;
}
.prog-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}
.prog-actions button {
  height: 20px;
  padding: 0 7px;
  font-size: 10px;
}
.prog-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.prog-header {
  height: 28px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 6px;
  gap: 8px;
  white-space: nowrap;
  overflow: hidden;
}
.sec-tabs {
  display: flex;
  align-items: center;
  gap: 2px;
}
.sec-tab {
  height: 22px;
  padding: 0 10px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-color);
  font-weight: 600;
  font-size: 11px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.sec-tab.active {
  background: var(--bg-surface);
  border-bottom-color: var(--bg-surface);
  color: var(--accent);
}
.sec-add {
  height: 20px;
  font-size: 10px;
  padding: 0 6px;
}
.dirty {
  color: var(--danger);
}
.err-pill {
  background: var(--danger);
  color: var(--accent-text);
  font-size: 10px;
  padding: 0 4px;
  border-radius: var(--radius-xs);
}
.prog-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  overflow: hidden;
  white-space: nowrap;
}
.status-pill {
  font-size: 10px;
  font-weight: 700;
  padding: 0 5px;
  border-radius: 2px;
}
.st-val {
  background: var(--success-bg);
  color: var(--success);
}
.st-inv {
  background: var(--danger-bg);
  color: var(--danger);
}
.muted {
  color: var(--text-muted);
  text-overflow: ellipsis;
  overflow: hidden;
}
.editor-area {
  flex: 1;
  min-height: 100px;
  display: flex;
  min-width: 0;
}
.outline-pane {
  width: 210px;
  border-right: 1px solid var(--border-color);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
}
.outline-hdr {
  padding: 4px 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-weight: 600;
  font-size: 11px;
}
.outline-list {
  flex: 1;
  overflow-y: auto;
  padding: 2px 0;
}
.outline-empty {
  padding: 10px;
  color: var(--text-muted);
  font-size: 11px;
  text-align: center;
}
.outline-row {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 2px 6px;
  font-size: 11px;
  cursor: pointer;
}
.outline-row:hover {
  background: var(--bg-selected);
}
.k-tag {
  font-size: 10px;
  font-weight: 700;
  padding: 0 3px;
  border-radius: var(--radius-xs);
  background: var(--bg-subtle);
  color: var(--accent);
}
.k-body {
  color: var(--success);
}
.n-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.n-line {
  font-size: 10px;
  color: var(--text-muted);
}
.monaco-wrap {
  flex: 1;
  min-width: 0;
  min-height: 0;
}
.h-splitter {
  height: 4px;
  cursor: row-resize;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  border-bottom: 1px solid var(--border-color);
}
.err-pane {
  display: flex;
  flex-direction: column;
  min-height: 70px;
  background: var(--bg-surface);
}
.err-hdr {
  height: 22px;
  padding: 0 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
  font-size: 11px;
}
.err-table-wrap {
  flex: 1;
  overflow: auto;
}
.err-empty {
  padding: 10px;
  color: var(--text-muted);
  font-size: 11px;
}
.err-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.err-table th,
.err-table td {
  text-align: left;
  padding: 2px 8px;
  border-bottom: 1px solid var(--border-color);
  vertical-align: top;
}
.err-table th {
  background: var(--bg-subtle);
  position: sticky;
  top: 0;
}
.err-table tbody tr {
  cursor: pointer;
}
.err-table tbody tr:hover {
  background: var(--bg-selected);
}
.row-err td:nth-child(2) {
  color: var(--danger);
  font-weight: 700;
}
.row-warn td:nth-child(2) {
  color: var(--env-qas-fg);
  font-weight: 700;
}
.err-txt {
  white-space: pre-wrap;
}
</style>
