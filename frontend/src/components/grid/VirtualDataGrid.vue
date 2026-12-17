<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import {
  azurApi,
  type CellValue,
  type ColumnMeta,
  type QueryResultSet,
  type RowInsert,
  type RowUpdate
} from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import LobModal from './LobModal.vue'

const connStore = useConnectionStore()

const ROW_HEIGHT = 22

const props = defineProps<{
  tabId: string
  result: QueryResultSet
  running: boolean
}>()

const emit = defineEmits<{
  (e: 'fetchNext'): void
  (e: 'fetchAll'): void
  (e: 'refreshAfterPost', msg: string): void
}>()

const scrollRef = ref<HTMLElement | null>(null)
const scrollTop = ref(0)
const viewportH = ref(320)
const quickFilter = ref('')

// Resizable column widths
const colWidths = reactive<Record<number, number>>({})
watch(
  () => props.result.resultId,
  () => {
    scrollTop.value = 0
    if (scrollRef.value) scrollRef.value.scrollTop = 0
    for (const k of Object.keys(colWidths)) delete colWidths[Number(k)]
    props.result.columns.forEach((c, idx) => {
      colWidths[idx] = c.isRowId ? 140 : Math.min(240, Math.max(90, c.name.length * 9 + 24))
    })
    resetEditBuffers()
  },
  { immediate: true }
)

function onResizeStart(colIdx: number, e: MouseEvent) {
  e.preventDefault()
  const startX = e.clientX
  const startW = colWidths[colIdx] ?? 120
  const onMove = (mv: MouseEvent) => {
    colWidths[colIdx] = Math.max(50, startW + (mv.clientX - startX))
  }
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

// Inline Editing State (ROWID backed)
const editMode = ref(false)
const deletedRowIndices = reactive(new Set<number>())
const editedCells = reactive<Record<string, { text: string; isNull: boolean }>>({}) // key: `${rowIdx}:${colIdx}`
const newRows = ref<{ values: Record<string, string>; nulls: Record<string, boolean> }[]>([])
const activeEditCell = ref<{ rowIdx: number; colIdx: number } | null>(null)
const activeEditInput = ref('')
const editBusy = ref(false)
const exportMsg = ref('')

function resetEditBuffers() {
  editMode.value = false
  deletedRowIndices.clear()
  for (const k of Object.keys(editedCells)) delete editedCells[k]
  newRows.value = []
  activeEditCell.value = null
}

const canEdit = computed(() => Boolean(props.result.editable) && props.result.rowIdColIndex >= 0)
const pendingChangeCount = computed(
  () => Object.keys(editedCells).length + deletedRowIndices.size + newRows.value.length
)

function toggleEditLock() {
  if (!canEdit.value) return
  editMode.value = !editMode.value
  activeEditCell.value = null
}

function addNewRow() {
  if (!editMode.value) return
  const vals: Record<string, string> = {}
  const nulls: Record<string, boolean> = {}
  for (const col of props.result.columns) {
    if (!col.isRowId) {
      vals[col.name] = ''
      nulls[col.name] = true
    }
  }
  newRows.value.push({ values: vals, nulls })
}

// Selection for Copy
const selAnchor = ref<{ r: number; c: number } | null>(null)
const selFocus = ref<{ r: number; c: number } | null>(null)

function selectCell(r: number, c: number, shift: boolean) {
  if (shift && selAnchor.value) {
    selFocus.value = { r, c }
  } else {
    selAnchor.value = { r, c }
    selFocus.value = { r, c }
  }
}

function isCellSelected(r: number, c: number): boolean {
  if (!selAnchor.value || !selFocus.value) return false
  const r1 = Math.min(selAnchor.value.r, selFocus.value.r)
  const r2 = Math.max(selAnchor.value.r, selFocus.value.r)
  const c1 = Math.min(selAnchor.value.c, selFocus.value.c)
  const c2 = Math.max(selAnchor.value.c, selFocus.value.c)
  return r >= r1 && r <= r2 && c >= c1 && c <= c2
}

// Filtered view mapping to original row indices
const filteredIndices = computed(() => {
  const q = quickFilter.value.trim().toLowerCase()
  const rows = props.result.rows
  const indices: number[] = []
  for (let i = 0; i < rows.length; i++) {
    if (!q) {
      indices.push(i)
      continue
    }
    const row = rows[i]
    if (row.some((c) => !c.isNull && c.text.toLowerCase().includes(q))) {
      indices.push(i)
    }
  }
  return indices
})

const totalVirtualHeight = computed(() => filteredIndices.value.length * ROW_HEIGHT)
const visibleRange = computed(() => {
  const overscan = 10
  const start = Math.max(0, Math.floor(scrollTop.value / ROW_HEIGHT) - overscan)
  const count = Math.ceil(viewportH.value / ROW_HEIGHT) + overscan * 2
  const end = Math.min(filteredIndices.value.length, start + count)
  return { start, end }
})

const visibleSlice = computed(() => {
  const { start, end } = visibleRange.value
  return filteredIndices.value.slice(start, end).map((origIdx, i) => ({
    origIdx,
    visIdx: start + i,
    row: props.result.rows[origIdx]
  }))
})

function onScroll() {
  if (!scrollRef.value) return
  scrollTop.value = scrollRef.value.scrollTop
  viewportH.value = scrollRef.value.clientHeight || 320
}

function getCellDisplay(origRowIdx: number, colIdx: number): { text: string; isNull: boolean; modified: boolean } {
  const key = `${origRowIdx}:${colIdx}`
  if (editedCells[key]) {
    return { text: editedCells[key].text, isNull: editedCells[key].isNull, modified: true }
  }
  const c = props.result.rows[origRowIdx]?.[colIdx]
  if (!c) return { text: '', isNull: true, modified: false }
  return { text: c.text, isNull: c.isNull, modified: false }
}

function formatDisplayCell(rawText: string, col: ColumnMeta | undefined): string {
  if (!rawText || !col || col.isRowId || col.isLob || col.isBinary) return rawText
  const dbType = (col.databaseType || '').toUpperCase()
  if (dbType.includes('DATE') || dbType.includes('TIME')) {
    const fmt = connStore.settings.dateFormat
    const m = /^(\d{4})-(\d{2})-(\d{2})(?:\s+(\d{2}:\d{2}:\d{2}))?/.exec(rawText)
    if (m) {
      if (fmt === 'YYYY-MM-DD') return `${m[1]}-${m[2]}-${m[3]}`
      if (fmt === 'DD/MM/YYYY HH24:MI:SS') return m[4] ? `${m[3]}/${m[2]}/${m[1]} ${m[4]}` : `${m[3]}/${m[2]}/${m[1]}`
    }
  }
  if (connStore.settings.numberFormat === 'grouped' && (dbType.includes('NUM') || dbType.includes('INT') || dbType.includes('DEC') || dbType.includes('FLOAT'))) {
    const m = /^(-?\d+)(\.\d+)?$/.exec(rawText.trim())
    if (m) {
      return m[1].replace(/\B(?=(\d{3})+(?!\d))/g, ',') + (m[2] ?? '')
    }
  }
  return rawText
}

// LOB Modal
const lobState = reactive<{ open: boolean; rowIdx: number; colIdx: number; colName: string; cell: CellValue | null }>({
  open: false,
  rowIdx: -1,
  colIdx: -1,
  colName: '',
  cell: null
})

function handleCellDblClick(origRowIdx: number, colIdx: number) {
  const col = props.result.columns[colIdx]
  const cell = props.result.rows[origRowIdx]?.[colIdx]
  if (!col || !cell) return

  if (cell.isLob || cell.isBinary || cell.text.length > 100 || col.isRowId) {
    lobState.rowIdx = origRowIdx
    lobState.colIdx = colIdx
    lobState.colName = col.name
    lobState.cell = cell
    lobState.open = true
    return
  }

  if (editMode.value && !col.isRowId) {
    activeEditCell.value = { rowIdx: origRowIdx, colIdx }
    const disp = getCellDisplay(origRowIdx, colIdx)
    activeEditInput.value = disp.isNull ? '' : disp.text
  } else {
    lobState.rowIdx = origRowIdx
    lobState.colIdx = colIdx
    lobState.colName = col.name
    lobState.cell = cell
    lobState.open = true
  }
}

function commitCellInput(setNull = false) {
  if (!activeEditCell.value) return
  const { rowIdx, colIdx } = activeEditCell.value
  editedCells[`${rowIdx}:${colIdx}`] = {
    text: setNull ? '' : activeEditInput.value,
    isNull: setNull
  }
  activeEditCell.value = null
}

function onLobSave(newText: string, isNull: boolean) {
  if (lobState.rowIdx >= 0 && lobState.colIdx >= 0 && editMode.value && !props.result.columns[lobState.colIdx]?.isRowId) {
    editedCells[`${lobState.rowIdx}:${lobState.colIdx}`] = { text: isNull ? '' : newText, isNull }
  }
  lobState.open = false
}

function toggleDeleteSelectedRow() {
  if (!editMode.value || !selAnchor.value) return
  const r = selAnchor.value.r
  if (deletedRowIndices.has(r)) deletedRowIndices.delete(r)
  else deletedRowIndices.add(r)
}

async function postInlineEdits() {
  if (!props.result.editable || pendingChangeCount.value === 0 || editBusy.value) return
  editBusy.value = true
  exportMsg.value = ''
  try {
    const ridIdx = props.result.rowIdColIndex
    const deletes: string[] = []
    for (const rIdx of deletedRowIndices) {
      const rid = props.result.rows[rIdx]?.[ridIdx]?.text
      if (rid) deletes.push(rid)
    }

    const updByRow: Record<string, RowUpdate> = {}
    for (const [key, patch] of Object.entries(editedCells)) {
      const [rStr, cStr] = key.split(':')
      const rIdx = Number(rStr)
      const cIdx = Number(cStr)
      if (deletedRowIndices.has(rIdx)) continue
      const rid = props.result.rows[rIdx]?.[ridIdx]?.text
      const colName = props.result.columns[cIdx]?.name
      if (!rid || !colName) continue
      if (!updByRow[rid]) {
        updByRow[rid] = { rowId: rid, values: {}, nulls: {} }
      }
      if (patch.isNull) updByRow[rid].nulls[colName] = true
      else updByRow[rid].values[colName] = patch.text
    }

    const inserts: RowInsert[] = newRows.value.map((nr) => ({
      values: { ...nr.values },
      nulls: { ...nr.nulls }
    }))

    const res = await azurApi.applyInlineEdits(props.tabId, {
      owner: props.result.editable.owner,
      tableName: props.result.editable.tableName,
      updates: Object.values(updByRow),
      inserts,
      deletes
    })
    resetEditBuffers()
    emit('refreshAfterPost', res.message)
  } catch (e) {
    exportMsg.value = 'Post failed: ' + (e instanceof Error ? e.message : String(e))
  } finally {
    editBusy.value = false
  }
}

function copySelection(withHeaders: boolean) {
  const cols = props.result.columns
  if (cols.length === 0) return
  let r1 = 0
  let r2 = filteredIndices.value.length - 1
  let c1 = 0
  let c2 = cols.length - 1

  if (selAnchor.value && selFocus.value) {
    const ar = filteredIndices.value.indexOf(selAnchor.value.r)
    const fr = filteredIndices.value.indexOf(selFocus.value.r)
    if (ar >= 0 && fr >= 0) {
      r1 = Math.min(ar, fr)
      r2 = Math.max(ar, fr)
    }
    c1 = Math.min(selAnchor.value.c, selFocus.value.c)
    c2 = Math.max(selAnchor.value.c, selFocus.value.c)
  }

  const lines: string[] = []
  if (withHeaders) {
    const hdrs: string[] = []
    for (let c = c1; c <= c2; c++) hdrs.push(cols[c].name)
    lines.push(hdrs.join('\t'))
  }
  for (let vi = r1; vi <= r2; vi++) {
    const origIdx = filteredIndices.value[vi]
    const rowVals: string[] = []
    for (let c = c1; c <= c2; c++) {
      const d = getCellDisplay(origIdx, c)
      rowVals.push(d.isNull ? '' : d.text)
    }
    lines.push(rowVals.join('\t'))
  }
  navigator.clipboard?.writeText(lines.join('\n'))
  exportMsg.value = `Copied ${r2 - r1 + 1} row(s) to clipboard.`
}

function onGridKeyDown(e: KeyboardEvent) {
  if (e.ctrlKey && e.key.toLowerCase() === 'c' && !activeEditCell.value) {
    e.preventDefault()
    copySelection(false)
  }
}

async function handleExport(format: 'xlsx' | 'csv' | 'sql') {
  exportMsg.value = ''
  try {
    const tbl = props.result.editable?.tableName || 'query_result'
    const filePath = await azurApi.chooseExportPath(tbl.toLowerCase(), format)
    if (!filePath) return
    const streamAll = props.result.hasMore
      ? window.confirm('More rows exist in cursor. Export ALL rows from cursor? (Cancel = export only loaded rows)')
      : false
    const sum = await azurApi.exportResult({
      filePath,
      format,
      tableName: props.result.editable
        ? (props.result.editable.owner ? `${props.result.editable.owner}.${props.result.editable.tableName}` : props.result.editable.tableName)
        : 'EXPORT_TABLE',
      resultId: props.result.resultId,
      streamAll,
      columns: props.result.columns,
      rows: props.result.rows
    })
    exportMsg.value = `Exported ${sum.rowCount} rows -> ${sum.filePath}`
  } catch (e) {
    exportMsg.value = 'Export error: ' + (e instanceof Error ? e.message : String(e))
  }
}
</script>

<template>
  <div class="grid-wrap" tabindex="0" @keydown="onGridKeyDown">
    <!-- Grid Toolbar -->
    <div class="grid-tb">
      <button :disabled="!result.hasMore || running" @click="emit('fetchNext')">Next 100</button>
      <button :disabled="!result.hasMore || running" @click="emit('fetchAll')">Fetch All</button>
      <span class="tb-stat mono">{{ result.rows.length }}{{ result.hasMore ? '+' : '' }} rows ({{ result.elapsedMs }} ms)</span>

      <div class="tb-sep"></div>

      <input v-model="quickFilter" class="filter-in" placeholder="Filter grid..." />

      <button @click="copySelection(false)" title="Copy Tab-delimited (Ctrl+C)">Copy</button>
      <button @click="copySelection(true)" title="Copy selection with column headers">Copy+Hdr</button>

      <div class="tb-sep"></div>

      <button
        v-if="canEdit"
        :class="{ primary: editMode }"
        @click="toggleEditLock"
        title="Unlock inline ROWID editing"
      >
        {{ editMode ? 'Editing (ROWID)' : 'Edit Lock' }}
      </button>
      <template v-if="editMode">
        <button @click="addNewRow">+ Row</button>
        <button class="danger" :disabled="!selAnchor" @click="toggleDeleteSelectedRow">- Row</button>
        <button class="primary" :disabled="pendingChangeCount === 0 || editBusy" @click="postInlineEdits">
          Post ({{ pendingChangeCount }})
        </button>
      </template>

      <div class="spacer"></div>

      <button @click="handleExport('xlsx')">XLSX</button>
      <button @click="handleExport('csv')">CSV</button>
      <button @click="handleExport('sql')">SQL</button>
    </div>

    <div v-if="exportMsg" class="grid-msg">{{ exportMsg }}</div>

    <!-- New Pending Inserts Bar (shown when + Row clicked) -->
    <div v-if="editMode && newRows.length > 0" class="inserts-box">
      <div class="ins-hdr">Pending New Rows ({{ newRows.length }}):</div>
      <div v-for="(nr, idx) in newRows" :key="idx" class="ins-row">
        <span class="mono">#{{ idx + 1 }}</span>
        <div v-for="col in result.columns.filter((c) => !c.isRowId)" :key="col.name" class="ins-cell">
          <label>{{ col.name }}</label>
          <input
            v-model="nr.values[col.name]"
            placeholder="NULL"
            @input="nr.nulls[col.name] = nr.values[col.name] === ''"
          />
        </div>
        <button class="danger" @click="newRows.splice(idx, 1)">×</button>
      </div>
    </div>

    <!-- Virtual Scrollable Grid -->
    <div ref="scrollRef" class="grid-scroll" @scroll="onScroll">
      <table class="data-tbl mono">
        <thead>
          <tr>
            <th class="rn-col">#</th>
            <th
              v-for="(col, cIdx) in result.columns"
              :key="cIdx"
              :style="{ width: (colWidths[cIdx] ?? 120) + 'px', minWidth: (colWidths[cIdx] ?? 120) + 'px' }"
              :title="col.name + ' (' + col.databaseType + ')'"
            >
              <span class="th-text">{{ col.name }}</span>
              <span class="col-resizer" @mousedown="onResizeStart(cIdx, $event)"></span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="visibleRange.start > 0" :style="{ height: visibleRange.start * ROW_HEIGHT + 'px' }">
            <td :colspan="result.columns.length + 1" class="spacer-td"></td>
          </tr>

          <tr
            v-for="item in visibleSlice"
            :key="item.origIdx"
            :class="{ 'row-deleted': deletedRowIndices.has(item.origIdx) }"
            :style="{ height: ROW_HEIGHT + 'px' }"
          >
            <td class="rn-col">{{ item.origIdx + 1 }}</td>
            <td
              v-for="(col, cIdx) in result.columns"
              :key="cIdx"
              :class="{
                selected: isCellSelected(item.origIdx, cIdx),
                modified: getCellDisplay(item.origIdx, cIdx).modified,
                'cell-null': getCellDisplay(item.origIdx, cIdx).isNull
              }"
              :style="{ maxWidth: (colWidths[cIdx] ?? 120) + 'px' }"
              @mousedown="selectCell(item.origIdx, cIdx, $event.shiftKey)"
              @dblclick="handleCellDblClick(item.origIdx, cIdx)"
            >
              <template v-if="activeEditCell?.rowIdx === item.origIdx && activeEditCell?.colIdx === cIdx">
                <input
                  v-model="activeEditInput"
                  class="cell-editor mono"
                  autofocus
                  @keydown.enter.prevent="commitCellInput(false)"
                  @keydown.esc.prevent="activeEditCell = null"
                  @blur="commitCellInput(false)"
                />
              </template>
              <template v-else>
                <span v-if="getCellDisplay(item.origIdx, cIdx).isNull" class="null-tag">{NULL}</span>
                <span v-else>{{ getCellDisplay(item.origIdx, cIdx).modified ? getCellDisplay(item.origIdx, cIdx).text : formatDisplayCell(getCellDisplay(item.origIdx, cIdx).text, col) }}</span>
              </template>
            </td>
          </tr>

          <tr
            v-if="totalVirtualHeight - visibleRange.end * ROW_HEIGHT > 0"
            :style="{ height: totalVirtualHeight - visibleRange.end * ROW_HEIGHT + 'px' }"
          >
            <td :colspan="result.columns.length + 1" class="spacer-td"></td>
          </tr>
        </tbody>
      </table>
    </div>

    <LobModal
      :open="lobState.open"
      :column-name="lobState.colName"
      :cell="lobState.cell"
      :editable="editMode && !result.columns[lobState.colIdx]?.isRowId"
      @close="lobState.open = false"
      @save="onLobSave"
    />
  </div>
</template>

<style scoped>
.grid-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  outline: none;
}
.grid-tb {
  padding: 3px 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}
.tb-stat {
  font-size: 11px;
  color: var(--text-muted);
  margin: 0 4px;
}
.tb-sep {
  width: 1px;
  height: 16px;
  background: var(--border-color);
  margin: 0 2px;
}
.filter-in {
  width: 120px;
}
.spacer {
  flex: 1;
}
.grid-msg {
  padding: 2px 8px;
  font-size: 11px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  color: var(--accent);
}
.inserts-box {
  padding: 4px 6px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  max-height: 110px;
  overflow: auto;
}
.ins-hdr {
  font-size: 11px;
  font-weight: 600;
  margin-bottom: 3px;
}
.ins-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 3px;
}
.ins-cell {
  display: flex;
  flex-direction: column;
}
.ins-cell label {
  font-size: 10px;
  color: var(--text-muted);
}
.ins-cell input {
  width: 110px;
  height: 20px;
}
.grid-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--bg-surface);
}
.data-tbl {
  border-collapse: collapse;
  table-layout: fixed;
  width: max-content;
  font-size: var(--grid-font-size, 12px);
}
.data-tbl thead th {
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--bg-chrome);
  border-right: 1px solid var(--border-color);
  border-bottom: 1px solid var(--border-color);
  padding: 2px 6px;
  text-align: left;
  font-weight: 600;
  height: 22px;
  user-select: none;
}
.th-text {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding-right: 6px;
}
.col-resizer {
  position: absolute;
  right: 0;
  top: 0;
  bottom: 0;
  width: 5px;
  cursor: col-resize;
}
.data-tbl tbody td {
  border-right: 1px solid var(--border-color);
  border-bottom: 1px solid var(--border-color);
  padding: 1px 6px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  height: 22px;
}
.rn-col {
  width: 42px;
  min-width: 42px;
  text-align: right !important;
  color: var(--text-muted);
  background: var(--bg-chrome);
}
.data-tbl td.selected {
  background: var(--bg-selected);
}
.data-tbl td.modified {
  background: var(--env-qas-bg);
}
.row-deleted td {
  text-decoration: line-through;
  background: var(--env-prd-bg);
  opacity: 0.7;
}
.null-tag {
  color: var(--text-muted);
  font-style: italic;
  font-size: 11px;
}
.spacer-td {
  border: none !important;
  padding: 0 !important;
}
.cell-editor {
  width: 100%;
  height: 18px;
  border: 1px solid var(--accent);
  padding: 0 3px;
}
</style>
