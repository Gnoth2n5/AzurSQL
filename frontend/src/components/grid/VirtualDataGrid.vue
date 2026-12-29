<script lang="ts">
import type { ColumnMeta } from '../../api/azursql'

export interface SortSpec {
  colOrigIdx: number
  dir: 'asc' | 'desc'
}

const savedColOrders = new Map<string, number[]>()

function getColumnSignature(cols: ColumnMeta[]): string {
  return cols.map((c) => (c.hidden ? 'H:' : '') + c.name).join('\x00')
}

function defaultColOrder(cols: ColumnMeta[]): number[] {
  const out: number[] = []
  cols.forEach((c, idx) => {
    if (!c.hidden) out.push(idx)
  })
  return out
}

function isNumericColType(dbType?: string): boolean {
  return Boolean(dbType && /NUM|INT|DEC|FLOAT|DOUBLE|REAL/i.test(dbType))
}

function isPlainNumberString(s: string): boolean {
  return /^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/.test(s)
}

function compareNumericStrings(aRaw: string, bRaw: string): number {
  const aTrim = aRaw.trim()
  const bTrim = bRaw.trim()
  const decRe = /^([+-]?)(?:(\d+)(?:\.(\d*))?|\.(\d+))$/
  const ma = decRe.exec(aTrim)
  const mb = decRe.exec(bTrim)
  if (!ma || !mb) {
    const na = Number(aTrim)
    const nb = Number(bTrim)
    if (Number.isFinite(na) && Number.isFinite(nb)) {
      return na < nb ? -1 : na > nb ? 1 : 0
    }
    return aTrim < bTrim ? -1 : aTrim > bTrim ? 1 : 0
  }

  const parseDec = (m: RegExpExecArray) => {
    const neg = m[1] === '-'
    const intPart = (m[2] ?? '0').replace(/^0+/, '') || '0'
    const fracPart = (m[3] ?? m[4] ?? '').replace(/0+$/, '')
    const isZero = intPart === '0' && fracPart === ''
    return { neg: isZero ? false : neg, intPart, fracPart }
  }

  const pa = parseDec(ma)
  const pb = parseDec(mb)
  if (pa.neg !== pb.neg) return pa.neg ? -1 : 1

  let cmp = 0
  if (pa.intPart.length !== pb.intPart.length) {
    cmp = pa.intPart.length - pb.intPart.length
  } else if (pa.intPart !== pb.intPart) {
    cmp = pa.intPart < pb.intPart ? -1 : 1
  } else if (pa.fracPart !== pb.fracPart) {
    cmp = pa.fracPart < pb.fracPart ? -1 : 1
  }
  return pa.neg ? -cmp : cmp
}
</script>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, toRaw, watch } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type CellValue,
  type ColumnHint,
  type QueryResultSet,
  type RowInsert,
  type RowUpdate
} from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useProgramStore } from '../../stores/programStore'
import { useBrowserStore } from '../../stores/browserStore'
import { useToastStore } from '../../stores/toastStore'
import { useDialogStore } from '../../stores/dialogStore'
import {
  MAX_HTML_TABLE_ROWS,
  MAX_IMAGE_TABLE_COLS,
  MAX_IMAGE_TABLE_ROWS,
  writeExcelTableToClipboard,
  writeTableImageToClipboard
} from './copyTableFormats'
import LobModal from './LobModal.vue'
import ExportResultModal from './ExportResultModal.vue'
import ExportToLocalDBModal from './ExportToLocalDBModal.vue'

const connStore = useConnectionStore()
const prog = useProgramStore()
const browser = useBrowserStore()
const toast = useToastStore()
const dialog = useDialogStore()

const ROW_HEIGHT = 22
const RN_COL_WIDTH = 48

const props = defineProps<{
  tabId: string
  result: QueryResultSet
  running: boolean
}>()

const emit = defineEmits<{
  (e: 'fetchNext'): void
  (e: 'fetchAll'): void
  (e: 'refreshAfterPost', payload: { message: string; reload: boolean }): void
}>()

const gridWrapRef = ref<HTMLElement | null>(null)
const scrollRef = ref<HTMLElement | null>(null)
const scrollTop = ref(0)
const viewportH = ref(320)

// Dual Filters & Client-Side Column Sort
const quickFilter = ref('')
const colSearchQuery = ref('')
const filterColsOnly = ref(false)
const colDropOpen = ref(false)
const highlightedColOrigIdx = ref<number | null>(null)
const colMatchCursor = ref(0)
const sortSpecs = ref<SortSpec[]>([])
const sortCaseSensitive = ref(false)
let warnedPartialSortResultId = ''

// Excel-style Column AutoFilter
const NULL_FILTER_TOKEN = '\x00__AZUR_NULL__'
const MAX_FILTER_DISTINCT_RENDER = 300
const colFilters = reactive<Record<number, Set<string>>>({})
const colFilterPop = reactive<{
  open: boolean
  colOrigIdx: number
  x: number
  y: number
  search: string
}>({
  open: false,
  colOrigIdx: -1,
  x: 0,
  y: 0,
  search: ''
})
const colFilterDraft = reactive(new Set<string>())

function cellFilterToken(cell: { text: string; isNull: boolean } | undefined): string {
  return !cell || cell.isNull ? NULL_FILTER_TOKEN : cell.text
}

const activeColFilterEntries = computed(() =>
  Object.entries(colFilters).map(([k, set]) => {
    const colOrigIdx = Number(k)
    return {
      colOrigIdx,
      colName: props.result.columns[colOrigIdx]?.name ?? `COL_${colOrigIdx}`,
      count: set.size
    }
  })
)

// Resizable column widths (keyed by original column index)
const colWidths = reactive<Record<number, number>>({})

const currentTabSession = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId)?.session ?? null)
const isTabDirtyTx = computed(() => Boolean(currentTabSession.value?.dirtyTx))
const uncommittedTx = computed(() => connStore.getUncommittedTx(props.tabId))
const uncommittedInsertedSet = computed(() => new Set(uncommittedTx.value.insertedRowIds))
const uncommittedUpdatedSet = computed(() => new Set(uncommittedTx.value.updatedRowIds))

function getUncommittedKind(rowKey: number): 'insert' | 'update' | null {
  if (rowKey < 0 || !isTabDirtyTx.value || props.result.rowIdColIndex < 0) return null
  const rid = props.result.rows[rowKey]?.[props.result.rowIdColIndex]?.text?.trim()
  if (!rid) return null
  if (uncommittedInsertedSet.value.has(rid)) return 'insert'
  if (uncommittedUpdatedSet.value.has(rid)) return 'update'
  return null
}

const uncommittedSummary = computed(() => {
  const parts: string[] = []
  const ins = uncommittedTx.value.insertedRowIds.length
  const upd = uncommittedTx.value.updatedRowIds.length
  const del = uncommittedTx.value.deletedCount
  if (ins > 0) parts.push(`${ins} inserted`)
  if (upd > 0) parts.push(`${upd} updated`)
  if (del > 0) parts.push(`${del} deleted`)
  return parts.join(', ')
})

async function commitFromBanner() {
  await connStore.commitActiveTab()
}

async function rollbackFromBanner() {
  await connStore.rollbackActiveTab()
  emit('refreshAfterPost', { message: 'Transaction rolled back.', reload: true })
}

// Inline Editing State (ROWID backed)
interface PendingNewRow {
  id: number
  cells: Record<number, { text: string; isNull: boolean }> // origColIdx -> value
}
let nextNewRowId = 1
const editMode = ref(false)
const deletedRowIndices = reactive(new Set<number>()) // original row indices
const editedCells = reactive<Record<string, { text: string; isNull: boolean }>>({}) // `${origRowIdx}:${origColIdx}`
const newRows = ref<PendingNewRow[]>([])
const activeEditCell = ref<{ rowIdx: number; colIdx: number } | null>(null) // rowIdx >= 0 existing, < 0 pending new row
const activeEditInput = ref('')
const cellEditorRef = ref<HTMLInputElement | null>(null)
const editBusy = ref(false)
const exportMenuOpen = ref(false)
const exporting = ref(false)
const exportModal = reactive<{ open: boolean; format: 'xlsx' | 'csv' | 'sql' }>({
  open: false,
  format: 'xlsx'
})
const hasLocalDBPlugin = computed(() => connStore.plugins.some((p) => p.id === 'local-db'))
const exportFilenameContext = computed(() => {
  const tab = connStore.tabs.find((t) => t.tabId === props.tabId)
  const sess = tab?.session
  const table = (props.result.editable?.tableName || props.result.sourceTable || 'query_result').toLowerCase()
  const schema = props.result.editable?.owner || props.result.sourceOwner || sess?.actualUser || sess?.username || ''
  const tabTitle = (tab?.title || '').replace(/\.(sql|pck|prc|fnc|trg|tst)$/i, '')
  return {
    table,
    conn: sess?.profileName || '',
    env: sess?.envTag || '',
    schema,
    user: sess?.actualUser || sess?.username || '',
    db: sess?.actualDb || sess?.database || '',
    tab: tabTitle
  }
})
const localDbExportOpen = ref(false)
const localDbSaving = ref(false)

function newRowIdxFromKey(rowKey: number): number {
  return -(rowKey + 1)
}
function keyFromNewRowIdx(newIdx: number): number {
  return -(newIdx + 1)
}

// Selection State (operating in visible filteredIndices / visibleColumns coordinates)
type SelectionMode = 'none' | 'cells' | 'rows' | 'cols' | 'all'
const selectionMode = ref<SelectionMode>('none')
const selAnchor = ref<{ vr: number; vc: number } | null>(null)
const selFocus = ref<{ vr: number; vc: number } | null>(null)
const selectedRowVrs = reactive(new Set<number>())
const selectedColVcs = reactive(new Set<number>())
const isDragging = ref<'none' | 'cells' | 'rows'>('none')

// Column Totals banner
const totalsInfo = ref<{
  cells: number
  nonNull: number
  distinct: number
  numericCount: number
  sum: number
  avg: number
  min: number
  max: number
} | null>(null)

type CtxSubKey = '' | 'copy' | 'edit' | 'filter' | 'sort' | 'column' | 'select' | 'fetch' | 'export'

// Right-Click Context Menu State
const ctxMenu = reactive<{
  open: boolean
  x: number
  y: number
  openSub: CtxSubKey
  flipSubLeft: boolean
  targetVr: number
  targetVc: number
}>({
  open: false,
  x: 0,
  y: 0,
  openSub: '',
  flipSubLeft: false,
  targetVr: -1,
  targetVc: -1
})

let selAutoScrollRaf: number | null = null
let lastSelClientX = 0
let lastSelClientY = 0

function stopSelAutoScroll() {
  if (selAutoScrollRaf !== null) {
    cancelAnimationFrame(selAutoScrollRaf)
    selAutoScrollRaf = null
  }
}

function resetSelection() {
  selectionMode.value = 'none'
  selAnchor.value = null
  selFocus.value = null
  selectedRowVrs.clear()
  selectedColVcs.clear()
  isDragging.value = 'none'
  stopSelAutoScroll()
}

function resetEditBuffers() {
  editMode.value = false
  deletedRowIndices.clear()
  for (const k of Object.keys(editedCells)) delete editedCells[k]
  newRows.value = []
  activeEditCell.value = null
}

const colOrder = ref<number[]>([])
let lastColSig = ''

const isColOrderCustom = computed(() => {
  const def = defaultColOrder(props.result.columns)
  if (colOrder.value.length !== def.length) return false
  return colOrder.value.some((v, i) => v !== def[i])
})

function resetColumnOrder() {
  const def = defaultColOrder(props.result.columns)
  colOrder.value = def
  savedColOrders.delete(`${props.tabId}\x01${getColumnSignature(props.result.columns)}`)
  resetSelection()
  toast.info('Column order reset to query default.')
}

watch(
  () => props.result.resultId,
  () => {
    scrollTop.value = 0
    if (scrollRef.value) {
      scrollRef.value.scrollTop = 0
      scrollRef.value.scrollLeft = 0
    }
    quickFilter.value = ''
    colSearchQuery.value = ''
    filterColsOnly.value = false
    colDropOpen.value = false
    highlightedColOrigIdx.value = null
    colMatchCursor.value = 0
    totalsInfo.value = null
    ctxMenu.open = false
    exportMenuOpen.value = false
    exportModal.open = false
    localDbExportOpen.value = false
    sortSpecs.value = []
    for (const k of Object.keys(colFilters)) delete colFilters[Number(k)]
    colFilterPop.open = false
    colFilterPop.colOrigIdx = -1
    colFilterPop.search = ''

    const sig = getColumnSignature(props.result.columns)
    const defOrder = defaultColOrder(props.result.columns)
    const cacheKey = `${props.tabId}\x01${sig}`
    const cached = savedColOrders.get(cacheKey)
    const validSet = new Set(defOrder)
    if (cached && cached.length === defOrder.length && cached.every((i) => validSet.has(i))) {
      colOrder.value = [...cached]
    } else {
      colOrder.value = defOrder
    }

    if (sig !== lastColSig) {
      for (const k of Object.keys(colWidths)) delete colWidths[Number(k)]
      props.result.columns.forEach((c, idx) => {
        colWidths[idx] = c.isRowId ? 140 : Math.min(240, Math.max(96, c.name.length * 9 + 36))
      })
      lastColSig = sig
    }
    resetEditBuffers()
    if (props.result.editable?.isForUpdate && props.result.rowIdColIndex >= 0) {
      editMode.value = true
    }
    resetSelection()
  },
  { immediate: true }
)

// Visible columns & Column search matching
const matchedColOrigIndices = computed(() => {
  const q = colSearchQuery.value.trim().toLowerCase()
  if (!q) return []
  const out: number[] = []
  props.result.columns.forEach((col, idx) => {
    if (!col.hidden && col.name.toLowerCase().includes(q)) out.push(idx)
  })
  return out
})

const visibleColumns = computed(() => {
  const cols = props.result.columns
  const order = colOrder.value.length > 0 ? colOrder.value : defaultColOrder(cols)
  const all = order
    .map((origIdx) => ({ col: cols[origIdx], origIdx }))
    .filter((item) => Boolean(item.col) && !item.col.hidden)
  const q = colSearchQuery.value.trim().toLowerCase()
  if (!filterColsOnly.value || !q) return all
  return all.filter((item) => item.col.name.toLowerCase().includes(q))
})

const activeColMatchPos = computed(() => {
  if (matchedColOrigIndices.value.length === 0) return 0
  if (highlightedColOrigIdx.value !== null) {
    const idx = matchedColOrigIndices.value.indexOf(highlightedColOrigIdx.value)
    if (idx >= 0) return idx + 1
  }
  return 1
})

function jumpToColumn(origIdx: number) {
  const visIdx = visibleColumns.value.findIndex((v) => v.origIdx === origIdx)
  if (visIdx < 0) return
  let left = RN_COL_WIDTH
  for (let i = 0; i < visIdx; i++) {
    left += colWidths[visibleColumns.value[i].origIdx] ?? 120
  }
  if (scrollRef.value) {
    scrollRef.value.scrollLeft = Math.max(0, left - 48)
  }
  highlightedColOrigIdx.value = origIdx
  const matchPos = matchedColOrigIndices.value.indexOf(origIdx)
  if (matchPos >= 0) colMatchCursor.value = matchPos
}

function jumpNextColumn(prev = false) {
  const matches = matchedColOrigIndices.value
  if (matches.length === 0) {
    toast.info('No column name matches your search.')
    return
  }
  if (highlightedColOrigIdx.value === null) {
    colMatchCursor.value = prev ? matches.length - 1 : 0
  } else {
    const cur = matches.indexOf(highlightedColOrigIdx.value)
    const base = cur >= 0 ? cur : colMatchCursor.value
    colMatchCursor.value = (base + (prev ? matches.length - 1 : 1)) % matches.length
  }
  jumpToColumn(matches[colMatchCursor.value])
  colDropOpen.value = false
}

watch(colSearchQuery, (val) => {
  if (!val.trim()) {
    highlightedColOrigIdx.value = null
    colMatchCursor.value = 0
    colDropOpen.value = false
  } else {
    const matches = matchedColOrigIndices.value
    if (matches.length > 0 && (highlightedColOrigIdx.value === null || !matches.includes(highlightedColOrigIdx.value))) {
      colMatchCursor.value = 0
      highlightedColOrigIdx.value = matches[0]
    }
  }
  if (filterColsOnly.value) {
    resetSelection()
  }
})

watch(filterColsOnly, () => {
  resetSelection()
})

// Lazy Column Dictionary Enrichment (type precision, PK, default, comments)
const colDictMeta = reactive<Record<string, ColumnHint>>({})
const resolvedDictOwner = ref('')
const resolvedDictTable = ref('')
const colDictLoading = ref(false)
let dictLoadSeq = 0

async function loadColumnDictMeta(forceReload = false) {
  const mySeq = ++dictLoadSeq
  const resId = props.result.resultId
  const srcTable = props.result.sourceTable || resolvedDictTable.value
  const srcOwner = props.result.sourceOwner || props.result.editable?.owner || resolvedDictOwner.value || ''
  if (!forceReload) {
    for (const k of Object.keys(colDictMeta)) delete colDictMeta[k]
    resolvedDictOwner.value = ''
    resolvedDictTable.value = ''
  }
  if (!resId || !srcTable || !isWailsRuntime()) return
  const pk = prog.profileKeyForTab(props.tabId)
  if (forceReload) colDictLoading.value = true
  try {
    if (forceReload) {
      await azurApi.invalidateColumnCache(pk, srcOwner, srcTable)
      if (
        resolvedDictTable.value &&
        (resolvedDictOwner.value.toUpperCase() !== srcOwner.toUpperCase() ||
          resolvedDictTable.value.toUpperCase() !== srcTable.toUpperCase())
      ) {
        await azurApi.invalidateColumnCache(pk, resolvedDictOwner.value, resolvedDictTable.value)
      }
    }
    const cols = await azurApi.getTableColumns(props.tabId, pk, srcOwner, srcTable)
    if (mySeq !== dictLoadSeq) return
    if (forceReload) {
      for (const k of Object.keys(colDictMeta)) delete colDictMeta[k]
      resolvedDictOwner.value = ''
      resolvedDictTable.value = ''
    }
    for (const c of cols) {
      colDictMeta[c.name.toUpperCase()] = c
      if (!resolvedDictOwner.value && c.owner) resolvedDictOwner.value = c.owner
      if (!resolvedDictTable.value && c.tableName) resolvedDictTable.value = c.tableName
    }
    if (forceReload) {
      const label = srcOwner ? `${srcOwner}.${srcTable}` : srcTable
      if (cols.length > 0) toast.success(`Reloaded ${cols.length} column(s) for ${label}`)
      else toast.warn(`No column metadata found for ${label}`)
    }
  } catch (e) {
    if (mySeq !== dictLoadSeq) return
    const msg = e instanceof Error ? e.message : String(e)
    if (forceReload) {
      toast.error('Reload columns failed: ' + msg)
    }
    azurApi.logClientEvent('WARN', 'GRID', 'Load column dictionary failed', msg).catch(() => {})
  } finally {
    if (forceReload && mySeq === dictLoadSeq) colDictLoading.value = false
  }
}

watch(
  () => [props.result.resultId, props.result.sourceOwner, props.result.sourceTable] as const,
  () => {
    void loadColumnDictMeta(false)
  },
  { immediate: true }
)

const activeRowDisplay = computed(() => {
  const total = displayRowKeys.value.length
  if (total === 0) return '0 rows'
  const vr = selFocus.value?.vr ?? selAnchor.value?.vr
  const cur = vr !== undefined && vr >= 0 ? vr + 1 : 1
  return `${cur} of ${total}${props.result.hasMore ? '+' : ''}`
})

const activeColumnInfo = computed(() => {
  if (visibleColumns.value.length === 0) return null
  const vc = selFocus.value?.vc ?? selAnchor.value?.vc ?? 0
  const item = visibleColumns.value[Math.min(Math.max(0, vc), visibleColumns.value.length - 1)]
  if (!item) return null
  const col = item.col
  const dict = colDictMeta[col.name.toUpperCase()]
  const parts: string[] = [col.name.toLowerCase()]
  const dt = (dict?.dataType || col.databaseType || '').toLowerCase()
  if (dt) parts.push(dt)
  const nullable = dict !== undefined ? dict.nullable : col.nullable
  parts.push(nullable ? 'nullable' : 'mandatory')
  if (dict?.dataDefault) parts.push(`default = ${dict.dataDefault}`)
  if (dict?.comments) parts.push(dict.comments)
  return parts.join(', ')
})

function openColumnDetailModal() {
  if (!activeColumnInfo.value) return
  dialog.alert({ title: 'Information', message: activeColumnInfo.value })
}

function openSourceTableInspector() {
  const tbl = resolvedDictTable.value || props.result.sourceTable || props.result.editable?.tableName
  if (!tbl) return
  let owner = resolvedDictOwner.value || props.result.sourceOwner || props.result.editable?.owner || ''
  if (!owner) {
    const tabObj = connStore.tabs.find((t) => t.tabId === props.tabId)
    owner = tabObj?.session?.username || ''
  }
  browser.openTableInspector(owner, 'TABLE', tbl, props.tabId)
}

function onResizeStart(origColIdx: number, e: MouseEvent) {
  e.preventDefault()
  const startX = e.clientX
  const startW = colWidths[origColIdx] ?? 120
  const onMove = (mv: MouseEvent) => {
    colWidths[origColIdx] = Math.max(50, startW + (mv.clientX - startX))
  }
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

function getSortInfo(origIdx: number): { dir: 'asc' | 'desc'; priority: number } | null {
  const idx = sortSpecs.value.findIndex((s) => s.colOrigIdx === origIdx)
  if (idx < 0) return null
  return { dir: sortSpecs.value[idx].dir, priority: idx + 1 }
}

function afterSortChanged() {
  resetSelection()
  scrollTop.value = 0
  if (scrollRef.value) scrollRef.value.scrollTop = 0
  if (sortSpecs.value.length > 0 && props.result.hasMore && warnedPartialSortResultId !== props.result.resultId) {
    warnedPartialSortResultId = props.result.resultId
    toast.info(`Sorted ${props.result.rows.length} loaded rows (Fetch All to sort entire result set).`)
  }
}

function toggleColumnSort(origIdx: number, e?: MouseEvent) {
  focusGrid()
  ctxMenu.open = false
  exportMenuOpen.value = false
  colDropOpen.value = false

  if (e?.shiftKey) {
    const next = [...sortSpecs.value]
    const existing = next.findIndex((s) => s.colOrigIdx === origIdx)
    if (existing < 0) {
      next.push({ colOrigIdx: origIdx, dir: 'asc' })
    } else if (next[existing].dir === 'asc') {
      next[existing] = { colOrigIdx: origIdx, dir: 'desc' }
    } else {
      next.splice(existing, 1)
    }
    sortSpecs.value = next
  } else {
    if (sortSpecs.value.length === 1 && sortSpecs.value[0].colOrigIdx === origIdx) {
      sortSpecs.value = sortSpecs.value[0].dir === 'asc' ? [{ colOrigIdx: origIdx, dir: 'desc' }] : []
    } else {
      sortSpecs.value = [{ colOrigIdx: origIdx, dir: 'asc' }]
    }
  }
  afterSortChanged()
}

function setColumnSort(origIdx: number, dir: 'asc' | 'desc') {
  focusGrid()
  ctxMenu.open = false
  exportMenuOpen.value = false
  colDropOpen.value = false
  sortSpecs.value = [{ colOrigIdx: origIdx, dir }]
  afterSortChanged()
}

function clearSort() {
  if (sortSpecs.value.length === 0) return
  sortSpecs.value = []
  resetSelection()
  scrollTop.value = 0
  if (scrollRef.value) scrollRef.value.scrollTop = 0
}

// Filtered & sorted rows mapping to original row indices
const filteredIndices = computed(() => {
  const q = quickFilter.value.trim().toLowerCase()
  const activeFilters = Object.entries(colFilters).map(([k, set]) => [Number(k), set] as const)
  const rows = props.result.rows
  const indices: number[] = []
  for (let i = 0; i < rows.length; i++) {
    if (activeFilters.length > 0) {
      let ok = true
      for (const [colIdx, allowed] of activeFilters) {
        if (!allowed.has(cellFilterToken(getCellDisplay(i, colIdx)))) {
          ok = false
          break
        }
      }
      if (!ok) continue
    }
    if (!q) {
      indices.push(i)
      continue
    }
    const row = rows[i]
    if (row.some((c) => !c.isNull && c.text.toLowerCase().includes(q))) {
      indices.push(i)
    }
  }
  if (sortSpecs.value.length > 0 && indices.length > 1) {
    const specs = sortSpecs.value.map((s) => ({
      ...s,
      isNumCol: isNumericColType(props.result.columns[s.colOrigIdx]?.databaseType)
    }))
    const collator = new Intl.Collator(undefined, {
      sensitivity: sortCaseSensitive.value ? 'variant' : 'base'
    })
    indices.sort((aIdx, bIdx) => {
      for (const spec of specs) {
        const a = getCellDisplay(aIdx, spec.colOrigIdx)
        const b = getCellDisplay(bIdx, spec.colOrigIdx)
        if (a.isNull && b.isNull) continue
        if (a.isNull) return 1
        if (b.isNull) return -1

        const aTrim = a.text.trim()
        const bTrim = b.text.trim()
        let cmp = 0
        if (
          (spec.isNumCol || (isPlainNumberString(aTrim) && isPlainNumberString(bTrim))) &&
          isPlainNumberString(aTrim) &&
          isPlainNumberString(bTrim)
        ) {
          cmp = compareNumericStrings(aTrim, bTrim)
        } else {
          cmp = collator.compare(a.text, b.text)
        }
        if (cmp !== 0) return spec.dir === 'asc' ? cmp : -cmp
      }
      return aIdx - bIdx
    })
  }
  return indices
})

const displayRowKeys = computed<number[]>(() => {
  const base = filteredIndices.value
  if (newRows.value.length === 0) return base
  const out = base.slice()
  for (let i = 0; i < newRows.value.length; i++) {
    out.push(keyFromNewRowIdx(i))
  }
  return out
})

watch(quickFilter, () => {
  resetSelection()
})

interface DistinctFilterItem {
  token: string
  label: string
  isNull: boolean
  count: number
}

function getColumnDistinctItems(colOrigIdx: number): DistinctFilterItem[] {
  const counts = new Map<string, { label: string; isNull: boolean; count: number }>()
  const len = props.result.rows.length
  for (let i = 0; i < len; i++) {
    const cell = getCellDisplay(i, colOrigIdx)
    const token = cellFilterToken(cell)
    const prev = counts.get(token)
    if (prev) {
      prev.count++
    } else {
      counts.set(token, {
        label: cell.isNull ? '{NULL}' : cell.text,
        isNull: cell.isNull,
        count: 1
      })
    }
  }
  const items: DistinctFilterItem[] = []
  counts.forEach((v, token) => {
    items.push({ token, ...v })
  })
  const isNumCol = isNumericColType(props.result.columns[colOrigIdx]?.databaseType)
  items.sort((a, b) => {
    if (a.isNull && b.isNull) return 0
    if (a.isNull) return -1
    if (b.isNull) return 1
    if (isNumCol && isPlainNumberString(a.label) && isPlainNumberString(b.label)) {
      return compareNumericStrings(a.label, b.label)
    }
    return a.label.localeCompare(b.label, undefined, { sensitivity: 'base' })
  })
  return items
}

const colFilterAllItems = computed<DistinctFilterItem[]>(() => {
  if (!colFilterPop.open || colFilterPop.colOrigIdx < 0) return []
  return getColumnDistinctItems(colFilterPop.colOrigIdx)
})

const colFilterVisibleState = computed(() => {
  const q = colFilterPop.search.trim().toLowerCase()
  const all = colFilterAllItems.value
  const matched = q ? all.filter((item) => item.label.toLowerCase().includes(q)) : all
  return {
    items: matched.slice(0, MAX_FILTER_DISTINCT_RENDER),
    allMatched: matched,
    totalMatched: matched.length,
    truncated: matched.length > MAX_FILTER_DISTINCT_RENDER
  }
})

function openColFilterPopup(colOrigIdx: number, ev: MouseEvent | { clientX: number; clientY: number }) {
  ctxMenu.open = false
  exportMenuOpen.value = false
  colDropOpen.value = false

  let rawX = 0
  let rawY = 0
  if (ev instanceof MouseEvent && ev.currentTarget instanceof HTMLElement) {
    const rect = ev.currentTarget.getBoundingClientRect()
    rawX = rect.left
    rawY = rect.bottom + 3
  } else {
    rawX = ev.clientX
    rawY = ev.clientY
  }
  const popW = 264
  const popH = 352
  const x = Math.max(8, Math.min(rawX, window.innerWidth - popW - 8))
  const y = Math.max(8, Math.min(rawY, window.innerHeight - popH - 8))

  colFilterDraft.clear()
  const existing = colFilters[colOrigIdx]
  if (existing) {
    existing.forEach((tok) => colFilterDraft.add(tok))
  } else {
    for (const item of getColumnDistinctItems(colOrigIdx)) {
      colFilterDraft.add(item.token)
    }
  }

  colFilterPop.colOrigIdx = colOrigIdx
  colFilterPop.x = x
  colFilterPop.y = y
  colFilterPop.search = ''
  colFilterPop.open = true
}

function toggleFilterDraftToken(token: string) {
  if (colFilterDraft.has(token)) {
    colFilterDraft.delete(token)
  } else {
    colFilterDraft.add(token)
  }
}

function selectAllFilterDraft() {
  for (const item of colFilterVisibleState.value.allMatched) {
    colFilterDraft.add(item.token)
  }
}

function clearAllFilterDraft() {
  for (const item of colFilterVisibleState.value.allMatched) {
    colFilterDraft.delete(item.token)
  }
}

function applyColFilter() {
  const colIdx = colFilterPop.colOrigIdx
  if (colIdx < 0) return
  const allCount = colFilterAllItems.value.length
  if (colFilterDraft.size >= allCount) {
    delete colFilters[colIdx]
  } else {
    colFilters[colIdx] = new Set(colFilterDraft)
  }
  colFilterPop.open = false
  resetSelection()
  scrollTop.value = 0
  if (scrollRef.value) scrollRef.value.scrollTop = 0
}

function clearSingleColFilter(colOrigIdx: number) {
  delete colFilters[colOrigIdx]
  if (colFilterPop.open && colFilterPop.colOrigIdx === colOrigIdx) {
    colFilterPop.open = false
  }
  resetSelection()
  scrollTop.value = 0
  if (scrollRef.value) scrollRef.value.scrollTop = 0
}

function clearAllColFilters() {
  for (const k of Object.keys(colFilters)) delete colFilters[Number(k)]
  colFilterPop.open = false
  resetSelection()
  scrollTop.value = 0
  if (scrollRef.value) scrollRef.value.scrollTop = 0
}

function filterByCellValue(vr: number, vc: number, exclude = false) {
  const rowKey = displayRowKeys.value[vr]
  const colItem = visibleColumns.value[vc]
  if (rowKey === undefined || !colItem) return
  const cell = getCellDisplay(rowKey, colItem.origIdx)
  const token = cellFilterToken(cell)
  const shortLabel = cell.isNull
    ? '{NULL}'
    : cell.text.length > 32
      ? cell.text.slice(0, 32) + '...'
      : cell.text

  if (!exclude) {
    colFilters[colItem.origIdx] = new Set([token])
    toast.info(`Filter: ${colItem.col.name} = ${shortLabel}`)
  } else {
    const base = colFilters[colItem.origIdx]
      ? new Set(colFilters[colItem.origIdx])
      : new Set(getColumnDistinctItems(colItem.origIdx).map((x) => x.token))
    base.delete(token)
    colFilters[colItem.origIdx] = base
    toast.info(`Exclude: ${colItem.col.name} != ${shortLabel}`)
  }
  resetSelection()
  scrollTop.value = 0
  if (scrollRef.value) scrollRef.value.scrollTop = 0
}

const totalVirtualHeight = computed(() => displayRowKeys.value.length * ROW_HEIGHT)
const visibleRange = computed(() => {
  const overscan = 10
  const start = Math.max(0, Math.floor(scrollTop.value / ROW_HEIGHT) - overscan)
  const count = Math.ceil(viewportH.value / ROW_HEIGHT) + overscan * 2
  const end = Math.min(displayRowKeys.value.length, start + count)
  return { start, end }
})

const visibleSlice = computed(() => {
  const { start, end } = visibleRange.value
  return displayRowKeys.value.slice(start, end).map((rowKey, i) => ({
    rowKey,
    visIdx: start + i,
    row: rowKey >= 0 ? props.result.rows[rowKey] : null,
    newRowId: rowKey < 0 ? newRows.value[newRowIdxFromKey(rowKey)]?.id : undefined
  }))
})

function onScroll() {
  if (!scrollRef.value) return
  scrollTop.value = scrollRef.value.scrollTop
  viewportH.value = scrollRef.value.clientHeight || 320
  if (ctxMenu.open) ctxMenu.open = false
}

// Selection Helpers
function focusGrid() {
  gridWrapRef.value?.focus({ preventScroll: true })
}

function selectAll() {
  if (displayRowKeys.value.length === 0 || visibleColumns.value.length === 0) return
  selectionMode.value = 'all'
  selectedRowVrs.clear()
  selectedColVcs.clear()
  selAnchor.value = { vr: 0, vc: 0 }
  selFocus.value = { vr: displayRowKeys.value.length - 1, vc: visibleColumns.value.length - 1 }
}

function selectSingleRow(vr: number) {
  selectionMode.value = 'rows'
  selectedRowVrs.clear()
  selectedRowVrs.add(vr)
  selectedColVcs.clear()
  selAnchor.value = { vr, vc: 0 }
  selFocus.value = { vr, vc: Math.max(0, visibleColumns.value.length - 1) }
}

function onRowNumMouseDown(vr: number, e: MouseEvent) {
  focusGrid()
  ctxMenu.open = false
  colDropOpen.value = false
  if (e.shiftKey && selAnchor.value) {
    selectionMode.value = 'rows'
    selectedRowVrs.clear()
    const lo = Math.min(selAnchor.value.vr, vr)
    const hi = Math.max(selAnchor.value.vr, vr)
    for (let r = lo; r <= hi; r++) selectedRowVrs.add(r)
    selFocus.value = { vr, vc: Math.max(0, visibleColumns.value.length - 1) }
  } else if (e.ctrlKey || e.metaKey) {
    if (selectionMode.value !== 'rows') {
      const prevVr = selAnchor.value?.vr
      selectionMode.value = 'rows'
      selectedRowVrs.clear()
      if (prevVr !== undefined) selectedRowVrs.add(prevVr)
    }
    if (selectedRowVrs.has(vr)) {
      selectedRowVrs.delete(vr)
    } else {
      selectedRowVrs.add(vr)
    }
    selAnchor.value = { vr, vc: 0 }
    selFocus.value = { vr, vc: Math.max(0, visibleColumns.value.length - 1) }
  } else {
    selectSingleRow(vr)
    isDragging.value = 'rows'
    startSelAutoScroll(e.clientX, e.clientY)
  }
}

function onRowNumMouseEnter(vr: number) {
  if (isDragging.value !== 'rows' || !selAnchor.value) return
  selectionMode.value = 'rows'
  selectedRowVrs.clear()
  const lo = Math.min(selAnchor.value.vr, vr)
  const hi = Math.max(selAnchor.value.vr, vr)
  for (let r = lo; r <= hi; r++) selectedRowVrs.add(r)
  selFocus.value = { vr, vc: Math.max(0, visibleColumns.value.length - 1) }
}

function updateDragSelectionFromPoint(clientX: number, clientY: number) {
  if (isDragging.value === 'none' || !selAnchor.value || !scrollRef.value) return
  const maxVr = displayRowKeys.value.length - 1
  const maxVc = visibleColumns.value.length - 1
  if (maxVr < 0 || maxVc < 0) return

  const sr = scrollRef.value
  const rect = sr.getBoundingClientRect()
  const theadH = sr.querySelector('thead')?.getBoundingClientRect().height ?? 24
  const vr = Math.min(maxVr, Math.max(0, Math.floor((clientY - rect.top - theadH + sr.scrollTop) / ROW_HEIGHT)))

  if (isDragging.value === 'rows') {
    selectionMode.value = 'rows'
    selectedRowVrs.clear()
    const lo = Math.min(selAnchor.value.vr, vr)
    const hi = Math.max(selAnchor.value.vr, vr)
    for (let r = lo; r <= hi; r++) selectedRowVrs.add(r)
    selFocus.value = { vr, vc: maxVc }
    return
  }

  const contentX = clientX - rect.left + sr.scrollLeft - RN_COL_WIDTH
  let vc = 0
  let acc = 0
  if (contentX > 0) {
    vc = maxVc
    for (let i = 0; i <= maxVc; i++) {
      acc += colWidths[visibleColumns.value[i].origIdx] ?? 120
      if (contentX < acc) {
        vc = i
        break
      }
    }
  }
  selectionMode.value = 'cells'
  selFocus.value = { vr, vc }
}

function tickSelAutoScroll() {
  if (isDragging.value === 'none') {
    selAutoScrollRaf = null
    return
  }
  const sr = scrollRef.value
  if (sr) {
    const rect = sr.getBoundingClientRect()
    const theadH = sr.querySelector('thead')?.getBoundingClientRect().height ?? 24
    const topEdge = rect.top + theadH + 28
    const botEdge = rect.bottom - 28
    let scrolled = false

    if (lastSelClientY < topEdge && sr.scrollTop > 0) {
      const step = Math.min(32, Math.max(4, Math.ceil((topEdge - lastSelClientY) / 3)))
      sr.scrollTop = Math.max(0, sr.scrollTop - step)
      scrolled = true
    } else if (lastSelClientY > botEdge && sr.scrollTop < sr.scrollHeight - sr.clientHeight) {
      const step = Math.min(32, Math.max(4, Math.ceil((lastSelClientY - botEdge) / 3)))
      sr.scrollTop = Math.min(sr.scrollHeight - sr.clientHeight, sr.scrollTop + step)
      scrolled = true
    }

    if (isDragging.value === 'cells') {
      const leftEdge = rect.left + RN_COL_WIDTH + 36
      const rightEdge = rect.right - 36
      if (lastSelClientX < leftEdge && sr.scrollLeft > 0) {
        const step = Math.min(32, Math.max(4, Math.ceil((leftEdge - lastSelClientX) / 3)))
        sr.scrollLeft = Math.max(0, sr.scrollLeft - step)
        scrolled = true
      } else if (lastSelClientX > rightEdge && sr.scrollLeft < sr.scrollWidth - sr.clientWidth) {
        const step = Math.min(32, Math.max(4, Math.ceil((lastSelClientX - rightEdge) / 3)))
        sr.scrollLeft = Math.min(sr.scrollWidth - sr.clientWidth, sr.scrollLeft + step)
        scrolled = true
      }
    }

    if (scrolled) {
      scrollTop.value = sr.scrollTop
      updateDragSelectionFromPoint(lastSelClientX, lastSelClientY)
    }
  }
  selAutoScrollRaf = requestAnimationFrame(tickSelAutoScroll)
}

function startSelAutoScroll(clientX: number, clientY: number) {
  lastSelClientX = clientX
  lastSelClientY = clientY
  if (selAutoScrollRaf === null) {
    selAutoScrollRaf = requestAnimationFrame(tickSelAutoScroll)
  }
}

// Pointer-based Column Header Reorder Drag (WebView2-safe, supports multi-column drag)
let colDragCandidate: {
  origIndices: number[]
  clickedVc: number
  collapseOnClick: boolean
  startX: number
  startY: number
} | null = null
const draggingColOrigIndices = ref<number[]>([])
const draggingColSet = computed(() => new Set(draggingColOrigIndices.value))
const isColDragging = computed(() => draggingColOrigIndices.value.length > 0)
const colDragPos = reactive({ x: 0, y: 0 })
const colDropTarget = ref<{ targetOrigIdx: number; side: 'left' | 'right' } | null>(null)
let colAutoScrollRaf: number | null = null
let lastDragClientX = 0
let lastDragClientY = 0

function stopColAutoScroll() {
  if (colAutoScrollRaf !== null) {
    cancelAnimationFrame(colAutoScrollRaf)
    colAutoScrollRaf = null
  }
}

function updateColDropTarget(clientX: number, clientY: number) {
  if (!isColDragging.value) return
  const sr = scrollRef.value
  let probeY = clientY
  if (sr) {
    const srRect = sr.getBoundingClientRect()
    const headerY = srRect.top + 11
    if (Math.abs(clientY - headerY) <= 48 && clientX >= srRect.left && clientX <= srRect.right) {
      probeY = headerY
    }
  }
  const el = document.elementFromPoint(clientX, probeY)
  const th = el?.closest('th[data-col-orig]') as HTMLElement | null
  if (th) {
    const targetOrigIdx = Number(th.dataset.colOrig)
    if (!draggingColSet.value.has(targetOrigIdx)) {
      const rect = th.getBoundingClientRect()
      const side: 'left' | 'right' = clientX < rect.left + rect.width / 2 ? 'left' : 'right'
      colDropTarget.value = { targetOrigIdx, side }
      return
    }
  }
  colDropTarget.value = null
}

function tickColAutoScroll() {
  if (!isColDragging.value) {
    colAutoScrollRaf = null
    return
  }
  const sr = scrollRef.value
  if (sr) {
    const rect = sr.getBoundingClientRect()
    const edge = 44
    if (lastDragClientX < rect.left + edge && sr.scrollLeft > 0) {
      sr.scrollLeft -= Math.max(4, Math.ceil((rect.left + edge - lastDragClientX) / 4))
      updateColDropTarget(lastDragClientX, lastDragClientY)
    } else if (lastDragClientX > rect.right - edge && sr.scrollLeft < sr.scrollWidth - sr.clientWidth) {
      sr.scrollLeft += Math.max(4, Math.ceil((lastDragClientX - (rect.right - edge)) / 4))
      updateColDropTarget(lastDragClientX, lastDragClientY)
    }
  }
  colAutoScrollRaf = requestAnimationFrame(tickColAutoScroll)
}

function onColHeaderMouseDown(vc: number, e: MouseEvent) {
  focusGrid()
  ctxMenu.open = false
  colDropOpen.value = false
  if (e.shiftKey && selAnchor.value) {
    colDragCandidate = null
    selectionMode.value = 'cols'
    selectedColVcs.clear()
    const lo = Math.min(selAnchor.value.vc, vc)
    const hi = Math.max(selAnchor.value.vc, vc)
    for (let c = lo; c <= hi; c++) selectedColVcs.add(c)
    selFocus.value = { vr: Math.max(0, displayRowKeys.value.length - 1), vc }
  } else if (e.ctrlKey || e.metaKey) {
    colDragCandidate = null
    if (selectionMode.value !== 'cols') {
      const prevVc = selAnchor.value?.vc
      selectionMode.value = 'cols'
      selectedColVcs.clear()
      if (prevVc !== undefined) selectedColVcs.add(prevVc)
    }
    if (selectedColVcs.has(vc)) selectedColVcs.delete(vc)
    else selectedColVcs.add(vc)
    selAnchor.value = { vr: 0, vc }
    selFocus.value = { vr: Math.max(0, displayRowKeys.value.length - 1), vc }
  } else {
    const alreadyMultiSelected =
      selectionMode.value === 'cols' && selectedColVcs.has(vc) && selectedColVcs.size > 1
    if (alreadyMultiSelected) {
      const origIndices = Array.from(selectedColVcs)
        .sort((a, b) => a - b)
        .map((c) => visibleColumns.value[c]?.origIdx)
        .filter((i): i is number => i !== undefined)
      colDragCandidate = {
        origIndices,
        clickedVc: vc,
        collapseOnClick: true,
        startX: e.clientX,
        startY: e.clientY
      }
    } else {
      selectionMode.value = 'cols'
      selectedColVcs.clear()
      selectedColVcs.add(vc)
      selectedRowVrs.clear()
      selAnchor.value = { vr: 0, vc }
      selFocus.value = { vr: Math.max(0, displayRowKeys.value.length - 1), vc }
      const colItem = visibleColumns.value[vc]
      if (colItem) {
        colDragCandidate = {
          origIndices: [colItem.origIdx],
          clickedVc: vc,
          collapseOnClick: false,
          startX: e.clientX,
          startY: e.clientY
        }
      }
    }
  }
}

function onCellMouseDown(vr: number, vc: number, e: MouseEvent) {
  focusGrid()
  ctxMenu.open = false
  colDropOpen.value = false
  if (e.shiftKey && selAnchor.value) {
    selectionMode.value = 'cells'
    selectedRowVrs.clear()
    selectedColVcs.clear()
    selFocus.value = { vr, vc }
  } else {
    selectionMode.value = 'cells'
    selectedRowVrs.clear()
    selectedColVcs.clear()
    selAnchor.value = { vr, vc }
    selFocus.value = { vr, vc }
    isDragging.value = 'cells'
    startSelAutoScroll(e.clientX, e.clientY)
  }
}

function onCellMouseEnter(vr: number, vc: number) {
  if (isDragging.value !== 'cells' || !selAnchor.value) return
  selectionMode.value = 'cells'
  selFocus.value = { vr, vc }
}

function isCellSelected(vr: number, vc: number): boolean {
  if (selectionMode.value === 'none') return false
  if (selectionMode.value === 'all') return true
  if (selectionMode.value === 'rows') return selectedRowVrs.has(vr)
  if (selectionMode.value === 'cols') return selectedColVcs.has(vc)
  if (!selAnchor.value || !selFocus.value) return false
  const r1 = Math.min(selAnchor.value.vr, selFocus.value.vr)
  const r2 = Math.max(selAnchor.value.vr, selFocus.value.vr)
  const c1 = Math.min(selAnchor.value.vc, selFocus.value.vc)
  const c2 = Math.max(selAnchor.value.vc, selFocus.value.vc)
  return vr >= r1 && vr <= r2 && vc >= c1 && vc <= c2
}

function isRowHighlighted(vr: number): boolean {
  if (selectionMode.value === 'all') return true
  if (selectionMode.value === 'rows') return selectedRowVrs.has(vr)
  return selAnchor.value?.vr === vr
}

const hasSelection = computed(() => {
  if (selectionMode.value === 'none') return false
  if (selectionMode.value === 'rows') return selectedRowVrs.size > 0
  if (selectionMode.value === 'cols') return selectedColVcs.size > 0
  return Boolean(selAnchor.value)
})

function getSelectedMatrix(): { vrs: number[]; vcs: number[] } {
  const maxR = displayRowKeys.value.length
  const maxC = visibleColumns.value.length
  const allRows = Array.from({ length: maxR }, (_, i) => i)
  const allCols = Array.from({ length: maxC }, (_, i) => i)

  if (selectionMode.value === 'none' || selectionMode.value === 'all') {
    return { vrs: allRows, vcs: allCols }
  }
  if (selectionMode.value === 'rows') {
    const vrs = Array.from(selectedRowVrs).filter((r) => r >= 0 && r < maxR).sort((a, b) => a - b)
    return { vrs: vrs.length ? vrs : allRows, vcs: allCols }
  }
  if (selectionMode.value === 'cols') {
    const vcs = Array.from(selectedColVcs).filter((c) => c >= 0 && c < maxC).sort((a, b) => a - b)
    return { vrs: allRows, vcs: vcs.length ? vcs : allCols }
  }
  if (!selAnchor.value || !selFocus.value) {
    return { vrs: allRows, vcs: allCols }
  }
  const r1 = Math.max(0, Math.min(selAnchor.value.vr, selFocus.value.vr))
  const r2 = Math.min(maxR - 1, Math.max(selAnchor.value.vr, selFocus.value.vr))
  const c1 = Math.max(0, Math.min(selAnchor.value.vc, selFocus.value.vc))
  const c2 = Math.min(maxC - 1, Math.max(selAnchor.value.vc, selFocus.value.vc))
  const vrs: number[] = []
  for (let r = r1; r <= r2; r++) vrs.push(r)
  const vcs: number[] = []
  for (let c = c1; c <= c2; c++) vcs.push(c)
  return { vrs, vcs }
}

const selectionSummaryText = computed(() => {
  if (selectionMode.value === 'none') return ''
  if (selectionMode.value === 'all') return `All (${displayRowKeys.value.length} rows)`
  if (selectionMode.value === 'rows') return `${selectedRowVrs.size} row(s)`
  if (selectionMode.value === 'cols') return `${selectedColVcs.size} col(s)`
  if (selAnchor.value && selFocus.value) {
    const rows = Math.abs(selFocus.value.vr - selAnchor.value.vr) + 1
    const cols = Math.abs(selFocus.value.vc - selAnchor.value.vc) + 1
    if (rows * cols > 1) return `${rows}×${cols} cells`
  }
  return ''
})

// Cell display & formatting
function getCellDisplay(rowKey: number, origColIdx: number): { text: string; isNull: boolean; modified: boolean } {
  if (rowKey < 0) {
    const nr = newRows.value[newRowIdxFromKey(rowKey)]
    const cell = nr?.cells[origColIdx]
    if (!cell) return { text: '', isNull: false, modified: false }
    return { text: cell.text, isNull: cell.isNull, modified: true }
  }
  const key = `${rowKey}:${origColIdx}`
  if (editedCells[key]) {
    return { text: editedCells[key].text, isNull: editedCells[key].isNull, modified: true }
  }
  const c = props.result.rows[rowKey]?.[origColIdx]
  if (!c) return { text: '', isNull: true, modified: false }
  return { text: c.text, isNull: c.isNull, modified: false }
}

function formatDisplayCell(rawText: string, col: ColumnMeta | undefined): string {
  if (!rawText || !col || col.isRowId || col.isLob || col.isBinary) return rawText
  const dbType = (col.databaseType || '').toUpperCase()
  if (connStore.settings.numberFormat === 'grouped' && (dbType.includes('NUM') || dbType.includes('INT') || dbType.includes('DEC') || dbType.includes('FLOAT'))) {
    const m = /^(-?\d+)(\.\d+)?$/.exec(rawText.trim())
    if (m) {
      return m[1].replace(/\B(?=(\d{3})+(?!\d))/g, ',') + (m[2] ?? '')
    }
  }
  return rawText
}

// Inline Editing (ROWID)
const canEdit = computed(() => Boolean(props.result.editable) && props.result.rowIdColIndex >= 0)

function isValueUnchanged(orig: CellValue | undefined, text: string, isNull: boolean): boolean {
  if (!orig) return false
  if (isNull) return orig.isNull
  if (orig.isNull) return text === ''
  return text === orig.text
}

const pendingChangeCount = computed(() => {
  let count = Object.keys(editedCells).length
  if (activeEditCell.value && activeEditCell.value.rowIdx >= 0) {
    const { rowIdx, colIdx } = activeEditCell.value
    const key = `${rowIdx}:${colIdx}`
    const orig = props.result.rows[rowIdx]?.[colIdx]
    const unchanged = isValueUnchanged(orig, activeEditInput.value, false)
    const alreadyTracked = Boolean(editedCells[key])
    if (!alreadyTracked && !unchanged) count += 1
    else if (alreadyTracked && unchanged) count = Math.max(0, count - 1)
  }
  return count + deletedRowIndices.size + newRows.value.length
})

function toggleEditLock() {
  if (!canEdit.value) {
    toast.warn('Include ROWID or FOR UPDATE in SELECT to edit inline.')
    return
  }
  editMode.value = !editMode.value
  activeEditCell.value = null
  toast.info(editMode.value ? 'Inline ROWID editing unlocked.' : 'Edit Lock enabled (read-only).')
}

function firstEditableVc(): number {
  const idx = visibleColumns.value.findIndex((c) => !c.col.isRowId && !c.col.isBinary)
  return idx >= 0 ? idx : 0
}

function scrollToBottomAndSelect(vr: number, vc: number) {
  selectionMode.value = 'cells'
  selectedRowVrs.clear()
  selectedColVcs.clear()
  selAnchor.value = { vr, vc }
  selFocus.value = { vr, vc }
  nextTick(() => {
    if (scrollRef.value) {
      scrollRef.value.scrollTop = scrollRef.value.scrollHeight
      scrollTop.value = scrollRef.value.scrollTop
    }
    focusGrid()
  })
}

function addNewRow() {
  if (!editMode.value) return
  if (activeEditCell.value) commitCellInput(false)
  newRows.value.push({ id: nextNewRowId++, cells: {} })
  const newVr = displayRowKeys.value.length - 1
  scrollToBottomAndSelect(newVr, firstEditableVc())
}

function duplicateSelectedRows() {
  if (!editMode.value || !hasSelection.value) return
  if (activeEditCell.value) commitCellInput(false)
  const { vrs } = getSelectedMatrix()
  let added = 0
  for (const vr of vrs) {
    const srcKey = displayRowKeys.value[vr]
    if (srcKey === undefined) continue
    const cells: Record<number, { text: string; isNull: boolean }> = {}
    if (srcKey < 0) {
      const srcNr = newRows.value[newRowIdxFromKey(srcKey)]
      if (srcNr) {
        for (const [colIdxStr, cell] of Object.entries(srcNr.cells)) {
          cells[Number(colIdxStr)] = { text: cell.text, isNull: cell.isNull }
        }
      }
    } else {
      props.result.columns.forEach((col, origColIdx) => {
        if (col.isRowId || col.hidden || col.isBinary) return
        const d = getCellDisplay(srcKey, origColIdx)
        if (!d.isNull) {
          cells[origColIdx] = { text: d.text, isNull: false }
        }
      })
    }
    newRows.value.push({ id: nextNewRowId++, cells })
    added++
  }
  if (added > 0) {
    const firstNewVr = displayRowKeys.value.length - added
    scrollToBottomAndSelect(firstNewVr, firstEditableVc())
    toast.success(`Duplicated ${added} row(s) as pending insert.`)
  }
}

function toggleDeleteSelectedRows() {
  if (!editMode.value || !hasSelection.value) return
  if (activeEditCell.value) commitCellInput(false)
  const { vrs } = getSelectedMatrix()
  const newIndices: number[] = []
  const existingRows: number[] = []
  for (const vr of vrs) {
    const rk = displayRowKeys.value[vr]
    if (rk === undefined) continue
    if (rk < 0) newIndices.push(newRowIdxFromKey(rk))
    else existingRows.push(rk)
  }
  if (newIndices.length > 0) {
    newIndices.sort((a, b) => b - a)
    for (const ni of newIndices) {
      if (ni >= 0 && ni < newRows.value.length) {
        newRows.value.splice(ni, 1)
      }
    }
    if (activeEditCell.value && activeEditCell.value.rowIdx < 0) {
      activeEditCell.value = null
    }
    resetSelection()
  }
  if (existingRows.length > 0) {
    const allDeleted = existingRows.every((r) => deletedRowIndices.has(r))
    for (const r of existingRows) {
      if (allDeleted) deletedRowIndices.delete(r)
      else deletedRowIndices.add(r)
    }
  }
}

function discardPendingEdits() {
  if (pendingChangeCount.value === 0) return
  activeEditCell.value = null
  deletedRowIndices.clear()
  for (const k of Object.keys(editedCells)) delete editedCells[k]
  newRows.value = []
  resetSelection()
  toast.info('Pending inline edits discarded.')
}

// LOB / Cell Viewer Modal
const lobState = reactive<{ open: boolean; rowIdx: number; colIdx: number; colName: string; cell: CellValue | null }>({
  open: false,
  rowIdx: -1,
  colIdx: -1,
  colName: '',
  cell: null
})

function openLobForCell(rowKey: number, origColIdx: number) {
  const col = props.result.columns[origColIdx]
  if (!col) return
  if (rowKey < 0) {
    const disp = getCellDisplay(rowKey, origColIdx)
    lobState.rowIdx = rowKey
    lobState.colIdx = origColIdx
    lobState.colName = col.name
    lobState.cell = { text: disp.text, isNull: disp.isNull, isLob: col.isLob, isBinary: col.isBinary }
    lobState.open = true
    return
  }
  const cell = props.result.rows[rowKey]?.[origColIdx]
  if (!cell) return
  lobState.rowIdx = rowKey
  lobState.colIdx = origColIdx
  lobState.colName = col.name
  lobState.cell = cell
  lobState.open = true
}

function openInlineEditor(rowKey: number, origColIdx: number, initialText?: string) {
  const col = props.result.columns[origColIdx]
  if (!col || col.isRowId || col.isBinary) return
  activeEditCell.value = { rowIdx: rowKey, colIdx: origColIdx }
  if (initialText !== undefined) {
    activeEditInput.value = initialText
    nextTick(() => {
      const el = cellEditorRef.value
      if (!el) return
      el.focus()
      const len = el.value.length
      el.setSelectionRange(len, len)
    })
  } else {
    const disp = getCellDisplay(rowKey, origColIdx)
    activeEditInput.value = disp.isNull ? '' : disp.text
    nextTick(() => {
      cellEditorRef.value?.focus()
      cellEditorRef.value?.select()
    })
  }
}

function handleCellDblClick(rowKey: number, origColIdx: number) {
  const col = props.result.columns[origColIdx]
  if (!col) return
  if (rowKey < 0) {
    if (editMode.value && !col.isRowId && !col.isBinary) {
      openInlineEditor(rowKey, origColIdx)
    }
    return
  }
  const cell = props.result.rows[rowKey]?.[origColIdx]
  if (!cell) return

  if (cell.isLob || cell.isBinary || cell.text.includes('\n') || cell.text.length > 250 || col.isRowId) {
    openLobForCell(rowKey, origColIdx)
    return
  }

  if (editMode.value && !col.isRowId) {
    openInlineEditor(rowKey, origColIdx)
  } else {
    openLobForCell(rowKey, origColIdx)
  }
}

function commitCellInput(setNull = false) {
  if (!activeEditCell.value) return
  const { rowIdx, colIdx } = activeEditCell.value
  const text = setNull ? '' : activeEditInput.value
  if (rowIdx < 0) {
    const nr = newRows.value[newRowIdxFromKey(rowIdx)]
    if (nr) {
      if (setNull) {
        nr.cells[colIdx] = { text: '', isNull: true }
      } else if (text === '') {
        delete nr.cells[colIdx]
      } else {
        nr.cells[colIdx] = { text, isNull: false }
      }
    }
    activeEditCell.value = null
    return
  }
  const key = `${rowIdx}:${colIdx}`
  const orig = props.result.rows[rowIdx]?.[colIdx]
  if (isValueUnchanged(orig, text, setNull)) {
    delete editedCells[key]
  } else {
    editedCells[key] = { text, isNull: setNull }
  }
  activeEditCell.value = null
}

function onCellEditorTab(prev: boolean) {
  if (!activeEditCell.value) return
  const { rowIdx, colIdx } = activeEditCell.value
  commitCellInput(false)
  const vr = displayRowKeys.value.indexOf(rowIdx)
  const vc = visibleColumns.value.findIndex((item) => item.origIdx === colIdx)
  if (vr < 0 || vc < 0) return
  const nextVc = vc + (prev ? -1 : 1)
  if (nextVc < 0 || nextVc >= visibleColumns.value.length) return
  const nextCol = visibleColumns.value[nextVc]
  selectionMode.value = 'cells'
  selAnchor.value = { vr, vc: nextVc }
  selFocus.value = { vr, vc: nextVc }
  if (!nextCol.col.isRowId && !nextCol.col.isBinary) {
    openInlineEditor(rowIdx, nextCol.origIdx)
  }
}

function onLobSave(newText: string, isNull: boolean) {
  if (lobState.colIdx >= 0 && editMode.value && !props.result.columns[lobState.colIdx]?.isRowId) {
    if (lobState.rowIdx < 0) {
      const nr = newRows.value[newRowIdxFromKey(lobState.rowIdx)]
      if (nr) {
        nr.cells[lobState.colIdx] = { text: isNull ? '' : newText, isNull }
      }
    } else {
      editedCells[`${lobState.rowIdx}:${lobState.colIdx}`] = { text: isNull ? '' : newText, isNull }
    }
  }
  lobState.open = false
}

async function postInlineEdits() {
  if (activeEditCell.value) commitCellInput(false)
  if (!props.result.editable || pendingChangeCount.value === 0 || editBusy.value) return
  editBusy.value = true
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

    const inserts: RowInsert[] = []
    for (let i = 0; i < newRows.value.length; i++) {
      const nr = newRows.value[i]
      const values: Record<string, string> = {}
      const nulls: Record<string, boolean> = {}
      for (const [colIdxStr, cell] of Object.entries(nr.cells)) {
        const col = props.result.columns[Number(colIdxStr)]
        if (!col || col.isRowId || col.hidden) continue
        if (cell.isNull) nulls[col.name] = true
        else values[col.name] = cell.text
      }
      if (Object.keys(values).length === 0 && Object.keys(nulls).length === 0) {
        toast.warn(`New row #${i + 1} is empty — enter at least one column or delete it with '-'.`)
        editBusy.value = false
        return
      }
      inserts.push({ values, nulls })
    }

    const columnTypes: Record<string, string> = {}
    for (const col of props.result.columns) {
      if (!col.isRowId && !col.hidden && col.databaseType) {
        columnTypes[col.name] = col.databaseType
      }
    }

    const res = await azurApi.applyInlineEdits(props.tabId, {
      owner: props.result.editable.owner,
      tableName: props.result.editable.tableName,
      columnTypes,
      updates: Object.values(updByRow),
      inserts,
      deletes
    })

    const tabObj = connStore.tabs.find((t) => t.tabId === props.tabId)
    if (tabObj?.session) {
      tabObj.session.dirtyTx = res.dirtyTx
    }
    connStore.recordUncommittedEdits(props.tabId, {
      insertedRowIds: res.insertedRowIds,
      updatedRowIds: res.updatedRowIds,
      deletedRowIds: deletes,
      deletedCount: res.deleted
    })

    // Patch committed updates directly onto displayed rows so edits don't visually revert
    for (const [key, patch] of Object.entries(editedCells)) {
      const [rStr, cStr] = key.split(':')
      const rIdx = Number(rStr)
      const cIdx = Number(cStr)
      if (deletedRowIndices.has(rIdx)) continue
      const row = props.result.rows[rIdx]
      if (row && row[cIdx]) {
        row[cIdx] = {
          ...row[cIdx],
          text: patch.isNull ? '' : patch.text,
          isNull: patch.isNull
        }
      }
    }

    // Remove deleted rows descending so indices stay valid
    if (deletedRowIndices.size > 0) {
      const sortedDeletes = Array.from(deletedRowIndices).sort((a, b) => b - a)
      for (const rIdx of sortedDeletes) {
        if (rIdx >= 0 && rIdx < props.result.rows.length) {
          props.result.rows.splice(rIdx, 1)
        }
      }
      resetSelection()
    }

    const hadInserts = inserts.length > 0
    deletedRowIndices.clear()
    for (const k of Object.keys(editedCells)) delete editedCells[k]
    newRows.value = []
    activeEditCell.value = null

    if (connStore.settings.commitOnPost) {
      const committedInfo = await azurApi.commitTab(props.tabId)
      connStore.updateTabSession(committedInfo)
      toast.success('Changes posted & committed.')
    } else {
      toast.success(res.message || 'Changes posted to Oracle (press F10 to Commit).')
    }
    emit('refreshAfterPost', { message: res.message, reload: hadInserts })
  } catch (e) {
    toast.error('Post failed: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    editBusy.value = false
  }
}

// Clipboard & Export Actions
async function copyText(txt: string, feedback: string) {
  try {
    await navigator.clipboard.writeText(txt)
    toast.success(feedback)
  } catch (e) {
    toast.error('Clipboard copy failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function copySelection(withHeaders: boolean) {
  if (visibleColumns.value.length === 0 || displayRowKeys.value.length === 0) return
  const { vrs, vcs } = getSelectedMatrix()
  const lines: string[] = []
  if (withHeaders) {
    lines.push(vcs.map((vc) => visibleColumns.value[vc].col.name).join('\t'))
  }
  for (const vr of vrs) {
    const rowKey = displayRowKeys.value[vr]
    lines.push(
      vcs
        .map((vc) => {
          const d = getCellDisplay(rowKey, visibleColumns.value[vc].origIdx)
          return d.isNull ? '' : d.text
        })
        .join('\t')
    )
  }
  copyText(lines.join('\n'), `Copied ${vrs.length} row(s)${withHeaders ? ' with header' : ''}.`)
}

function buildSelectedTableCopyInput() {
  if (visibleColumns.value.length === 0 || displayRowKeys.value.length === 0) return null
  const { vrs, vcs } = getSelectedMatrix()
  if (vrs.length === 0 || vcs.length === 0) return null
  const headers = vcs.map((vc) => visibleColumns.value[vc].col.name)
  const numericCols = vcs.map((vc) => /NUM|INT|DEC|FLOAT|DOUBLE/i.test(visibleColumns.value[vc].col.databaseType || ''))
  const rows = vrs.map((vr) => {
    const rowKey = displayRowKeys.value[vr]
    return vcs.map((vc) => {
      const d = getCellDisplay(rowKey, visibleColumns.value[vc].origIdx)
      return d.isNull ? '' : d.text
    })
  })
  return { headers, rows, numericCols }
}

async function copyAsExcelTable() {
  const input = buildSelectedTableCopyInput()
  if (!input) return
  if (input.rows.length > MAX_HTML_TABLE_ROWS) {
    toast.warn(`Select at most ${MAX_HTML_TABLE_ROWS} rows for Copy as Excel Table (selected ${input.rows.length}).`)
    return
  }
  try {
    await writeExcelTableToClipboard(input)
    toast.success(`Copied ${input.rows.length} row(s) as Excel table.`)
  } catch (e) {
    toast.error('Clipboard copy failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function copyAsTableImage() {
  const input = buildSelectedTableCopyInput()
  if (!input) return
  if (input.rows.length > MAX_IMAGE_TABLE_ROWS || input.headers.length > MAX_IMAGE_TABLE_COLS) {
    toast.warn(
      `Table image supports up to ${MAX_IMAGE_TABLE_ROWS} rows and ${MAX_IMAGE_TABLE_COLS} columns (selected ${input.rows.length} × ${input.headers.length}).`
    )
    return
  }
  try {
    await writeTableImageToClipboard(input)
    toast.success(`Copied ${input.rows.length} row(s) as table image.`)
  } catch (e) {
    toast.error('Image copy failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function copyHeadersOnly() {
  if (visibleColumns.value.length === 0) return
  const { vcs } = getSelectedMatrix()
  const hdrs = vcs.map((vc) => visibleColumns.value[vc].col.name)
  copyText(hdrs.join('\t'), `Copied ${hdrs.length} column header(s).`)
}

function copyAsExpressionList() {
  if (visibleColumns.value.length === 0 || displayRowKeys.value.length === 0) return
  const { vrs, vcs } = getSelectedMatrix()
  const seen = new Set<string>()
  const vals: string[] = []
  for (const vr of vrs) {
    const rowKey = displayRowKeys.value[vr]
    for (const vc of vcs) {
      const col = visibleColumns.value[vc].col
      const d = getCellDisplay(rowKey, visibleColumns.value[vc].origIdx)
      if (d.isNull) continue
      const isNumCol = /NUM|INT|DEC|FLOAT|DOUBLE/i.test(col.databaseType || '')
      const literal =
        isNumCol && /^-?\d+(\.\d+)?$/.test(d.text.trim())
          ? d.text.trim()
          : `'${d.text.replace(/'/g, "''")}'`
      if (!seen.has(literal)) {
        seen.add(literal)
        vals.push(literal)
      }
    }
  }
  if (vals.length === 0) {
    toast.warn('No non-null values in selection.')
    return
  }
  copyText(`(${vals.join(', ')})`, `Copied ${vals.length} expression item(s).`)
}

function copyAsSqlInserts() {
  if (visibleColumns.value.length === 0 || displayRowKeys.value.length === 0) return
  const { vrs, vcs } = getSelectedMatrix()
  const insertCols = vcs.filter((vc) => !visibleColumns.value[vc].col.isRowId)
  if (insertCols.length === 0) {
    toast.warn('No insertable columns selected.')
    return
  }
  const tbl = props.result.editable
    ? props.result.editable.owner
      ? `${props.result.editable.owner}.${props.result.editable.tableName}`
      : props.result.editable.tableName
    : 'EXPORT_TABLE'
  const colNames = insertCols.map((vc) => visibleColumns.value[vc].col.name).join(', ')
  const lines: string[] = []
  for (const vr of vrs) {
    const rowKey = displayRowKeys.value[vr]
    const vals = insertCols.map((vc) => {
      const col = visibleColumns.value[vc].col
      const d = getCellDisplay(rowKey, visibleColumns.value[vc].origIdx)
      if (d.isNull) return 'NULL'
      const isNumCol = /NUM|INT|DEC|FLOAT|DOUBLE/i.test(col.databaseType || '')
      if (isNumCol && /^-?\d+(\.\d+)?$/.test(d.text.trim())) return d.text.trim()
      return `'${d.text.replace(/'/g, "''")}'`
    })
    lines.push(`INSERT INTO ${tbl} (${colNames}) VALUES (${vals.join(', ')});`)
  }
  copyText(lines.join('\n'), `Copied ${lines.length} INSERT statement(s).`)
}

function setCellValueByRowKey(rowKey: number, origColIdx: number, val: string, isNull: boolean) {
  if (rowKey < 0) {
    const nr = newRows.value[newRowIdxFromKey(rowKey)]
    if (!nr) return
    if (isNull) {
      delete nr.cells[origColIdx]
    } else {
      nr.cells[origColIdx] = { text: val, isNull: false }
    }
    return
  }
  editedCells[`${rowKey}:${origColIdx}`] = { text: isNull ? '' : val, isNull }
}

function applyTabularPaste(startVr: number, startVc: number, rawClip: string) {
  if (!rawClip) return
  const lines = rawClip.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n')
  if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop()
  if (lines.length === 0) return

  // Auto-skip header row when gridCopyWithHeader is enabled and clipboard line 0 matches column names
  if (lines.length >= 2) {
    const hdr = lines[0].split('\t')
    if (
      hdr.length >= 2 &&
      hdr.every((h, idx) => visibleColumns.value[startVc + idx]?.col.name.toUpperCase() === h.trim().toUpperCase())
    ) {
      lines.shift()
    }
  }

  const grid = lines.map((line) => line.split('\t'))
  let updated = 0
  let addedRows = 0

  // Single scalar value without tabs/newlines fills multi-cell or column selection if active
  if (
    grid.length === 1 &&
    grid[0].length === 1 &&
    (selectionMode.value === 'cells' || selectionMode.value === 'cols')
  ) {
    const val = grid[0][0]
    const isNull = val === '' || val === '{NULL}'
    const { vrs, editableVcs } = getEditableSelection()
    if (vrs.length > 1 && !checkBulkRowLimit(vrs.length, 'Bulk paste')) return
    for (const vr of vrs) {
      const rowKey = displayRowKeys.value[vr]
      if (rowKey === undefined) continue
      for (const vc of editableVcs) {
        const colItem = visibleColumns.value[vc]
        if (!colItem) continue
        setCellValueByRowKey(rowKey, colItem.origIdx, isNull ? '' : val, isNull)
        updated++
      }
    }
  } else {
    if (grid.length > BULK_EDIT_MAX_ROWS && !checkBulkRowLimit(grid.length, 'Bulk paste')) return
    // 1-to-1 per-column paste; auto-appends pending new rows if clipboard spans past the bottom
    for (let rOff = 0; rOff < grid.length; rOff++) {
      const vr = startVr + rOff
      while (vr >= displayRowKeys.value.length) {
        newRows.value.push({ id: nextNewRowId++, cells: {} })
        addedRows++
      }
      const rowKey = displayRowKeys.value[vr]
      const cells = grid[rOff]
      for (let cOff = 0; cOff < cells.length; cOff++) {
        const vc = startVc + cOff
        if (vc >= visibleColumns.value.length) break
        const colItem = visibleColumns.value[vc]
        if (colItem.col.isRowId || colItem.col.isBinary) continue
        const val = cells[cOff]
        const isNull = val === '' || val === '{NULL}'
        setCellValueByRowKey(rowKey, colItem.origIdx, isNull ? '' : val, isNull)
        updated++
      }
    }
  }

  toast.success(
    `Pasted ${updated} cell(s)${addedRows > 0 ? ` (+${addedRows} new row${addedRows > 1 ? 's' : ''})` : ''}.`
  )
}

const BULK_EDIT_MAX_ROWS = 100

function checkBulkRowLimit(vrsLen: number, actionLabel: string): boolean {
  if (vrsLen > BULK_EDIT_MAX_ROWS) {
    toast.warn(
      `${actionLabel} is limited to ${BULK_EDIT_MAX_ROWS} rows (selected ${vrsLen}). Write a SQL UPDATE statement for large updates.`
    )
    return false
  }
  if (
    (selectionMode.value === 'cols' || selectionMode.value === 'all') &&
    props.result.hasMore &&
    !quickFilter.value.trim() &&
    activeColFilterEntries.value.length === 0 &&
    vrsLen >= BULK_EDIT_MAX_ROWS
  ) {
    toast.warn(
      `${actionLabel} is blocked: query has more than ${BULK_EDIT_MAX_ROWS} rows (${vrsLen}+). Write a SQL UPDATE statement for large updates.`
    )
    return false
  }
  return true
}

function getEditableSelection(): { vrs: number[]; editableVcs: number[] } {
  const { vrs, vcs } = getSelectedMatrix()
  const editableVcs = vcs.filter((vc) => {
    const colItem = visibleColumns.value[vc]
    return Boolean(colItem && !colItem.col.isRowId && !colItem.col.hidden && !colItem.col.isBinary)
  })
  return { vrs, editableVcs }
}

async function fillSelectedWithValue() {
  if (!editMode.value || !hasSelection.value) return
  if (activeEditCell.value) commitCellInput(false)
  const { vrs, editableVcs } = getEditableSelection()
  if (vrs.length === 0 || editableVcs.length === 0) {
    toast.warn('No editable cells selected.')
    return
  }
  if (!checkBulkRowLimit(vrs.length, 'Bulk fill')) return

  const firstCol = visibleColumns.value[editableVcs[0]]
  const colLabel =
    editableVcs.length === 1 ? (firstCol?.col.name ?? 'column') : `${editableVcs.length} columns`
  const firstKey = displayRowKeys.value[vrs[0]]
  const firstCell =
    firstKey !== undefined && firstCol ? getCellDisplay(firstKey, firstCol.origIdx) : null
  const defaultValue = firstCell && !firstCell.isNull ? firstCell.text : ''

  const notes: string[] = []
  if (quickFilter.value.trim() || activeColFilterEntries.value.length > 0) notes.push('filtered view')
  if (props.result.hasMore) notes.push(`only ${vrs.length} loaded rows; more unfetched rows exist`)
  const message = `Set value for ${colLabel} across ${vrs.length} row(s)${notes.length ? ` (${notes.join('; ')})` : ''}:`

  const val = await dialog.prompt({
    title: 'Fill Selected Cells',
    message,
    defaultValue,
    placeholder: 'Enter value...',
    confirmLabel: 'Fill'
  })
  if (val === null) return

  let updated = 0
  for (const vr of vrs) {
    const rowKey = displayRowKeys.value[vr]
    if (rowKey === undefined) continue
    for (const vc of editableVcs) {
      const colItem = visibleColumns.value[vc]
      if (!colItem) continue
      setCellValueByRowKey(rowKey, colItem.origIdx, val, false)
      updated++
    }
  }
  toast.success(`Updated ${updated} cell(s) across ${vrs.length} row(s) (pending Post).`)
}

function fillDownSelected() {
  if (!editMode.value || !hasSelection.value) return
  if (activeEditCell.value) commitCellInput(false)
  const { vrs, editableVcs } = getEditableSelection()
  if (editableVcs.length === 0) return
  if (vrs.length < 2) {
    toast.info('Select at least 2 rows to Fill Down (Ctrl+D).')
    return
  }
  if (!checkBulkRowLimit(vrs.length, 'Fill Down')) return

  const srcRowKey = displayRowKeys.value[vrs[0]]
  if (srcRowKey === undefined) return
  let updated = 0
  for (const vc of editableVcs) {
    const colItem = visibleColumns.value[vc]
    if (!colItem) continue
    const src = getCellDisplay(srcRowKey, colItem.origIdx)
    for (let i = 1; i < vrs.length; i++) {
      const rowKey = displayRowKeys.value[vrs[i]]
      if (rowKey === undefined) continue
      setCellValueByRowKey(rowKey, colItem.origIdx, src.isNull ? '' : src.text, src.isNull)
      updated++
    }
  }
  toast.success(`Filled down ${updated} cell(s) across ${vrs.length - 1} row(s) (pending Post).`)
}

function setSelectedToNull() {
  if (!editMode.value || !hasSelection.value) return
  if (activeEditCell.value) commitCellInput(false)
  const { vrs, editableVcs } = getEditableSelection()
  if (vrs.length === 0 || editableVcs.length === 0) return
  if (!checkBulkRowLimit(vrs.length, 'Set NULL')) return

  let updated = 0
  for (const vr of vrs) {
    const rowKey = displayRowKeys.value[vr]
    if (rowKey === undefined) continue
    for (const vc of editableVcs) {
      const colItem = visibleColumns.value[vc]
      if (!colItem) continue
      setCellValueByRowKey(rowKey, colItem.origIdx, '', true)
      updated++
    }
  }
  toast.success(`Set ${updated} cell(s) to NULL across ${vrs.length} row(s) (pending Post).`)
}

async function pasteFromClipboard() {
  if (!editMode.value) {
    toast.warn('Unlock Edit Mode first to paste into the grid.')
    return
  }
  let startVr = selAnchor.value?.vr ?? -1
  let startVc = selAnchor.value?.vc ?? 0
  if (selectionMode.value === 'rows') {
    startVr = selectedRowVrs.size > 0 ? Math.min(...selectedRowVrs) : startVr
    startVc = 0
  } else if (selectionMode.value === 'cols') {
    startVr = 0
    startVc = selectedColVcs.size > 0 ? Math.min(...selectedColVcs) : startVc
  }
  if (startVr < 0) return
  try {
    const clip = await navigator.clipboard.readText()
    applyTabularPaste(startVr, startVc, clip)
  } catch (e) {
    toast.error('Paste failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function onCellEditorPaste(e: ClipboardEvent) {
  const clip = e.clipboardData?.getData('text/plain') ?? ''
  if (!clip.includes('\t') && !clip.includes('\n') && !clip.includes('\r')) return
  if (!activeEditCell.value) return
  e.preventDefault()
  const vr = displayRowKeys.value.indexOf(activeEditCell.value.rowIdx)
  const vc = visibleColumns.value.findIndex((c) => c.origIdx === activeEditCell.value!.colIdx)
  activeEditCell.value = null
  if (vr >= 0 && vc >= 0) {
    applyTabularPaste(vr, vc, clip)
  }
}

function computeColumnTotals() {
  if (visibleColumns.value.length === 0 || displayRowKeys.value.length === 0) return
  const { vrs, vcs } = getSelectedMatrix()
  let cells = 0
  let nonNull = 0
  const distinctSet = new Set<string>()
  let numericCount = 0
  let sum = 0
  let min = Infinity
  let max = -Infinity

  for (const vr of vrs) {
    const rowKey = displayRowKeys.value[vr]
    for (const vc of vcs) {
      cells++
      const d = getCellDisplay(rowKey, visibleColumns.value[vc].origIdx)
      if (d.isNull) continue
      nonNull++
      distinctSet.add(d.text)
      const num = Number(d.text.trim().replace(/,/g, ''))
      if (d.text.trim() !== '' && Number.isFinite(num)) {
        numericCount++
        sum += num
        if (num < min) min = num
        if (num > max) max = num
      }
    }
  }
  totalsInfo.value = {
    cells,
    nonNull,
    distinct: distinctSet.size,
    numericCount,
    sum,
    avg: numericCount > 0 ? sum / numericCount : 0,
    min: numericCount > 0 ? min : 0,
    max: numericCount > 0 ? max : 0
  }
  toast.info(
    numericCount > 0
      ? `Totals: Sum=${sum.toLocaleString()}, Avg=${(sum / numericCount).toFixed(2)}, Count=${nonNull}`
      : `Selection stats: ${nonNull}/${cells} non-null, ${distinctSet.size} distinct`
  )
}

function handleExport(format: 'xlsx' | 'csv' | 'sql') {
  if (exporting.value) return
  exportModal.format = format
  exportModal.open = true
}

async function executeExport(payload: {
  filePath: string
  dir: string
  format: 'xlsx' | 'csv' | 'sql'
  streamAll: boolean
  openAfter: boolean
}) {
  if (exporting.value) return
  exportModal.open = false
  exporting.value = true
  toast.info(`Exporting ${payload.format.toUpperCase()}...`)
  try {
    await new Promise<void>((resolve) => requestAnimationFrame(() => window.setTimeout(resolve, 0)))
    const rawCols = toRaw(props.result.columns).map((c) => ({ ...toRaw(c) }))
    const rawRows = toRaw(props.result.rows).map((row) =>
      toRaw(row).map((cell) => {
        const c = toRaw(cell)
        return {
          text: c.isNull ? '' : c.text,
          isNull: Boolean(c.isNull),
          isLob: false,
          isBinary: false
        }
      })
    )
    const sum = await azurApi.exportResult({
      filePath: payload.filePath,
      format: payload.format,
      tableName: props.result.editable
        ? (props.result.editable.owner ? `${props.result.editable.owner}.${props.result.editable.tableName}` : props.result.editable.tableName)
        : 'EXPORT_TABLE',
      resultId: props.result.resultId,
      streamAll: payload.streamAll,
      columns: rawCols,
      rows: rawRows
    })
    toast.success(`Exported ${sum.rowCount} rows -> ${sum.filePath}`)
    if (payload.openAfter) {
      void azurApi.openLocalFile(sum.filePath).catch(() => {})
    }
  } catch (e) {
    toast.error('Export error: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    exporting.value = false
  }
}

function openLocalDBExport() {
  if (!hasLocalDBPlugin.value || props.result.columns.length === 0) return
  exportMenuOpen.value = false
  ctxMenu.open = false
  localDbExportOpen.value = true
}

async function executeLocalDBExport(payload: {
  dbName: string
  tableName: string
  displayName: string
  mode: 'create' | 'append'
  streamAll: boolean
  openAfter: boolean
}) {
  if (localDbSaving.value) return
  localDbSaving.value = true
  toast.info('Saving rows to Local DB...')
  try {
    await new Promise<void>((resolve) => requestAnimationFrame(() => window.setTimeout(resolve, 0)))
    const rawCols = toRaw(props.result.columns).map((c) => ({ ...toRaw(c) }))
    const rawRows = toRaw(props.result.rows).map((row) =>
      toRaw(row).map((cell) => {
        const c = toRaw(cell)
        return {
          text: c.isNull ? '' : c.text,
          isNull: Boolean(c.isNull),
          isLob: false,
          isBinary: false
        }
      })
    )
    const res = await azurApi.exportQueryToLocalDB({
      dbName: payload.dbName,
      tableName: payload.tableName,
      displayName: payload.displayName,
      mode: payload.mode,
      resultId: props.result.resultId,
      streamAll: payload.streamAll,
      columns: rawCols,
      rows: rawRows
    })
    localDbExportOpen.value = false
    toast.success(`Saved ${res.rowsImported} rows to ${res.dbName}.db → ${res.displayName}`)
    if (payload.openAfter) {
      await connStore.openPluginTabWithAction('local-db', {
        type: 'azur:localdb-open',
        db: res.dbName,
        table: res.tableName
      })
    }
  } catch (e) {
    toast.error('Save to Local DB failed: ' + (e instanceof Error ? e.message : String(e)))
  } finally {
    localDbSaving.value = false
  }
}

// Right-Click Context Menu
function openContextMenu(e: MouseEvent, vr: number, vc: number, source: 'cell' | 'row' | 'col') {
  focusGrid()
  exportMenuOpen.value = false
  colDropOpen.value = false

  if (source === 'row' && vr >= 0) {
    if (selectionMode.value !== 'rows' || !selectedRowVrs.has(vr)) {
      selectSingleRow(vr)
    }
  } else if (source === 'col' && vc >= 0) {
    if (selectionMode.value !== 'cols' || !selectedColVcs.has(vc)) {
      selectionMode.value = 'cols'
      selectedColVcs.clear()
      selectedColVcs.add(vc)
      selectedRowVrs.clear()
      selAnchor.value = { vr: 0, vc }
      selFocus.value = { vr: Math.max(0, displayRowKeys.value.length - 1), vc }
    }
  } else if (source === 'cell' && vr >= 0 && vc >= 0) {
    if (!isCellSelected(vr, vc)) {
      selectionMode.value = 'cells'
      selectedRowVrs.clear()
      selectedColVcs.clear()
      selAnchor.value = { vr, vc }
      selFocus.value = { vr, vc }
    }
  }

  const menuW = 216
  const menuH = editMode.value ? 330 : 300
  const x = Math.min(e.clientX, Math.max(4, window.innerWidth - menuW - 6))
  const y = Math.min(e.clientY, Math.max(4, window.innerHeight - menuH - 6))
  ctxMenu.x = x
  ctxMenu.y = y
  ctxMenu.openSub = ''
  ctxMenu.flipSubLeft = x + menuW + 195 > window.innerWidth
  ctxMenu.targetVr = vr >= 0 ? vr : selAnchor.value?.vr ?? 0
  ctxMenu.targetVc = vc >= 0 ? vc : selAnchor.value?.vc ?? 0
  ctxMenu.open = true
}

function closeAllMenus() {
  ctxMenu.open = false
  ctxMenu.openSub = ''
  exportMenuOpen.value = false
  colDropOpen.value = false
  colFilterPop.open = false
}

function onWindowMouseMove(e: MouseEvent) {
  if (isDragging.value !== 'none') {
    lastSelClientX = e.clientX
    lastSelClientY = e.clientY
    updateDragSelectionFromPoint(e.clientX, e.clientY)
  }
  if (colDragCandidate && !isColDragging.value) {
    if (Math.hypot(e.clientX - colDragCandidate.startX, e.clientY - colDragCandidate.startY) >= 6) {
      draggingColOrigIndices.value = colDragCandidate.origIndices
      colDragPos.x = e.clientX
      colDragPos.y = e.clientY
      lastDragClientX = e.clientX
      lastDragClientY = e.clientY
      updateColDropTarget(e.clientX, e.clientY)
      if (colAutoScrollRaf === null) {
        colAutoScrollRaf = requestAnimationFrame(tickColAutoScroll)
      }
    }
  }
  if (isColDragging.value) {
    colDragPos.x = e.clientX
    colDragPos.y = e.clientY
    lastDragClientX = e.clientX
    lastDragClientY = e.clientY
    updateColDropTarget(e.clientX, e.clientY)
  }
}

function onWindowMouseUp() {
  isDragging.value = 'none'
  stopSelAutoScroll()
  stopColAutoScroll()

  const candidate = colDragCandidate
  const fromOrigs = draggingColOrigIndices.value
  const drop = colDropTarget.value
  colDragCandidate = null
  draggingColOrigIndices.value = []
  colDropTarget.value = null

  if (fromOrigs.length === 0) {
    if (candidate?.collapseOnClick) {
      selectionMode.value = 'cols'
      selectedColVcs.clear()
      selectedColVcs.add(candidate.clickedVc)
      selectedRowVrs.clear()
      selAnchor.value = { vr: 0, vc: candidate.clickedVc }
      selFocus.value = { vr: Math.max(0, displayRowKeys.value.length - 1), vc: candidate.clickedVc }
    }
    return
  }
  if (!drop) return
  const draggedSet = new Set(fromOrigs)
  const nextOrder = colOrder.value.filter((i) => !draggedSet.has(i))
  const targetIdx = nextOrder.indexOf(drop.targetOrigIdx)
  if (targetIdx < 0) return
  nextOrder.splice(drop.side === 'left' ? targetIdx : targetIdx + 1, 0, ...fromOrigs)
  if (nextOrder.every((v, i) => v === colOrder.value[i])) return

  colOrder.value = nextOrder
  const cacheKey = `${props.tabId}\x01${getColumnSignature(props.result.columns)}`
  savedColOrders.delete(cacheKey)
  savedColOrders.set(cacheKey, [...nextOrder])
  if (savedColOrders.size > 60) {
    const oldest = savedColOrders.keys().next().value
    if (oldest !== undefined) savedColOrders.delete(oldest)
  }

  const movedVcs = fromOrigs
    .map((o) => visibleColumns.value.findIndex((item) => item.origIdx === o))
    .filter((v) => v >= 0)
    .sort((a, b) => a - b)
  if (movedVcs.length > 0) {
    selectionMode.value = 'cols'
    selectedColVcs.clear()
    for (const v of movedVcs) selectedColVcs.add(v)
    selectedRowVrs.clear()
    selAnchor.value = { vr: 0, vc: movedVcs[0] }
    selFocus.value = {
      vr: Math.max(0, displayRowKeys.value.length - 1),
      vc: movedVcs[movedVcs.length - 1]
    }
  }
}

onMounted(() => {
  window.addEventListener('mousemove', onWindowMouseMove)
  window.addEventListener('mouseup', onWindowMouseUp)
  window.addEventListener('click', closeAllMenus)
})

onUnmounted(() => {
  stopSelAutoScroll()
  stopColAutoScroll()
  window.removeEventListener('mousemove', onWindowMouseMove)
  window.removeEventListener('mouseup', onWindowMouseUp)
  window.removeEventListener('click', closeAllMenus)
})

function onGridKeyDown(e: KeyboardEvent) {
  if (activeEditCell.value) return
  const tag = (e.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return

  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c') {
    e.preventDefault()
    copySelection(e.shiftKey || connStore.settings.gridCopyWithHeader)
  } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
    e.preventDefault()
    selectAll()
  } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v') {
    if (editMode.value) {
      e.preventDefault()
      pasteFromClipboard()
    }
  } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'd') {
    if (editMode.value && hasSelection.value) {
      e.preventDefault()
      fillDownSelected()
    }
  } else if (e.altKey && e.key === 'PageDown') {
    if (props.result.hasMore && !props.running) {
      e.preventDefault()
      emit('fetchNext')
    }
  } else if (e.altKey && e.key === 'End') {
    if (props.result.hasMore && !props.running) {
      e.preventDefault()
      emit('fetchAll')
    }
  } else if (e.key === 'Escape') {
    closeAllMenus()
    totalsInfo.value = null
  } else if (editMode.value && (e.key === 'F2' || e.key === 'Enter')) {
    if (selAnchor.value) {
      const rowKey = displayRowKeys.value[selAnchor.value.vr]
      const colItem = visibleColumns.value[selAnchor.value.vc]
      if (rowKey !== undefined && colItem && !colItem.col.isRowId && !colItem.col.isBinary) {
        e.preventDefault()
        openInlineEditor(rowKey, colItem.origIdx)
      }
    }
  } else if (editMode.value && (e.key === 'Delete' || e.key === 'Backspace')) {
    if (hasSelection.value) {
      e.preventDefault()
      const { vrs, vcs } = getSelectedMatrix()
      if (vrs.length > 1 && !checkBulkRowLimit(vrs.length, 'Bulk clear')) return
      for (const vr of vrs) {
        const rowKey = displayRowKeys.value[vr]
        if (rowKey === undefined) continue
        for (const vc of vcs) {
          const colItem = visibleColumns.value[vc]
          if (!colItem || colItem.col.isRowId || colItem.col.hidden || colItem.col.isBinary) continue
          if (rowKey < 0) {
            const nr = newRows.value[newRowIdxFromKey(rowKey)]
            if (nr) {
              if (e.key === 'Delete') {
                delete nr.cells[colItem.origIdx]
              } else {
                nr.cells[colItem.origIdx] = { text: '', isNull: true }
              }
            }
          } else {
            editedCells[`${rowKey}:${colItem.origIdx}`] = { text: '', isNull: true }
          }
        }
      }
    }
  } else if (['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(e.key)) {
    if (displayRowKeys.value.length === 0 || visibleColumns.value.length === 0) return
    e.preventDefault()
    const base = selFocus.value ?? selAnchor.value ?? { vr: 0, vc: 0 }
    let vr = base.vr
    let vc = base.vc
    if (e.key === 'ArrowUp') vr = Math.max(0, vr - 1)
    if (e.key === 'ArrowDown') vr = Math.min(displayRowKeys.value.length - 1, vr + 1)
    if (e.key === 'ArrowLeft') vc = Math.max(0, vc - 1)
    if (e.key === 'ArrowRight') vc = Math.min(visibleColumns.value.length - 1, vc + 1)
    selectionMode.value = 'cells'
    selectedRowVrs.clear()
    selectedColVcs.clear()
    if (!e.shiftKey || !selAnchor.value) {
      selAnchor.value = { vr, vc }
    }
    selFocus.value = { vr, vc }
  } else if (editMode.value && selAnchor.value && !e.ctrlKey && !e.metaKey && !e.altKey && e.key.length === 1) {
    const rowKey = displayRowKeys.value[selAnchor.value.vr]
    const colItem = visibleColumns.value[selAnchor.value.vc]
    if (rowKey !== undefined && colItem && !colItem.col.isRowId && !colItem.col.isBinary) {
      e.preventDefault()
      openInlineEditor(rowKey, colItem.origIdx, e.key)
    }
  }
}
</script>

<template>
  <div ref="gridWrapRef" class="grid-wrap" tabindex="0" @keydown="onGridKeyDown">
    <!-- PL/SQL Developer 14 Icon Grid Toolbar -->
    <div class="grid-tb">
      <!-- Edit Lock & ROWID DML Group -->
      <button
        class="tb-icon-btn"
        :class="{ active: editMode }"
        :disabled="!canEdit"
        :title="
          !canEdit
            ? 'Read-only: Include ROWID or FOR UPDATE in SELECT to edit inline'
            : editMode
              ? 'Lock Grid (Finish Inline Editing)'
              : 'Unlock Grid (Inline ROWID Edit Mode)'
        "
        @click="toggleEditLock"
      >
        <svg v-if="editMode" viewBox="0 0 16 16" width="14" height="14">
          <path d="M5 7V5.2a3 3 0 0 1 5.8-1" fill="none" stroke="var(--env-dev-fg)" stroke-width="1.5" stroke-linecap="round" />
          <rect x="3" y="7" width="10" height="7" rx="1.5" fill="var(--env-dev-bg)" stroke="var(--env-dev-fg)" stroke-width="1.3" />
          <circle cx="8" cy="10.5" r="1" fill="var(--env-dev-fg)" />
        </svg>
        <svg v-else viewBox="0 0 16 16" width="14" height="14">
          <path d="M5 7V5.2a3 3 0 0 1 6 0V7" fill="none" stroke="currentColor" stroke-width="1.4" />
          <rect x="3" y="7" width="10" height="7" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.3" />
          <circle cx="8" cy="10.5" r="1" fill="currentColor" />
        </svg>
      </button>

      <span v-if="editMode" class="edit-mode-badge" title="Inline Edit Mode Active (Double-click / F2 to edit, then Post and F10 Commit)">EDIT</span>

      <template v-if="editMode">
        <button class="tb-icon-btn" title="Insert New Row" @mousedown.prevent @click="addNewRow">
          <svg viewBox="0 0 16 16" width="14" height="14">
            <path d="M8 3v10M3 8h10" stroke="var(--env-dev-fg)" stroke-width="1.8" stroke-linecap="round" />
          </svg>
        </button>
        <button
          class="tb-icon-btn"
          :disabled="!hasSelection"
          title="Duplicate Selected Row(s)"
          @mousedown.prevent
          @click="duplicateSelectedRows"
        >
          <svg viewBox="0 0 16 16" width="14" height="14">
            <rect x="2.5" y="4.5" width="7.5" height="9" rx="1" fill="none" stroke="currentColor" stroke-width="1.2" />
            <path d="M5.5 4.5V3a1 1 0 0 1 1-1H13a1 1 0 0 1 1 1v7.5a1 1 0 0 1-1 1h-1.5" fill="none" stroke="var(--env-dev-fg)" stroke-width="1.3" />
            <path d="M6.25 7.2v3.6M4.45 9h3.6" stroke="var(--env-dev-fg)" stroke-width="1.3" stroke-linecap="round" />
          </svg>
        </button>
        <button
          class="tb-icon-btn"
          :disabled="!hasSelection"
          title="Delete Selected Row(s) / Remove Pending Insert"
          @mousedown.prevent
          @click="toggleDeleteSelectedRows"
        >
          <svg viewBox="0 0 16 16" width="14" height="14">
            <path d="M3 8h10" stroke="var(--danger)" stroke-width="1.8" stroke-linecap="round" />
          </svg>
        </button>
        <button
          class="tb-icon-btn"
          :disabled="pendingChangeCount === 0 || editBusy"
          title="Discard Pending Edits"
          @mousedown.prevent
          @click="discardPendingEdits"
        >
          <svg viewBox="0 0 16 16" width="14" height="14">
            <path d="M5 5.5H2.5V3M2.8 5.5A5.5 5.5 0 1 1 3.2 11" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <button
          class="tb-icon-btn post-btn"
          :class="{ pending: pendingChangeCount > 0 }"
          :disabled="pendingChangeCount === 0 || editBusy"
          title="Post Changes to Oracle (then F10 to Commit)"
          @mousedown.prevent
          @click="postInlineEdits"
        >
          <svg viewBox="0 0 16 16" width="14" height="14">
            <path d="M3 8.5l3.5 3.5L13 4.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <span v-if="pendingChangeCount > 0" class="post-badge">{{ pendingChangeCount }}</span>
        </button>
      </template>

      <div class="tb-sep"></div>

      <!-- Fetch Next / Last Page (Green PL/SQL Dev Arrows) -->
      <button
        class="tb-icon-btn"
        :disabled="!result.hasMore || running"
        title="Fetch Next 100 Rows (Alt+PgDn)"
        @click="emit('fetchNext')"
      >
        <svg viewBox="0 0 16 16" width="14" height="14">
          <path
            d="M8 2.5v8.5M4.5 8L8 12l3.5-4"
            fill="none"
            :stroke="!result.hasMore || running ? 'currentColor' : 'var(--env-dev-fg)'"
            stroke-width="1.7"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
      <button
        class="tb-icon-btn"
        :disabled="!result.hasMore || running"
        title="Fetch Last Page / All Rows (Alt+End)"
        @click="emit('fetchAll')"
      >
        <svg viewBox="0 0 16 16" width="14" height="14">
          <path
            d="M4.5 3.5L8 7l3.5-3.5M4.5 7.5L8 11l3.5-3.5M3.5 13h9"
            fill="none"
            :stroke="!result.hasMore || running ? 'currentColor' : 'var(--env-dev-fg)'"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>

      <div class="tb-sep"></div>

      <!-- Copy / Copy+Header / Export -->
      <button class="tb-icon-btn" title="Copy Selection (Ctrl+C)" @click="copySelection(connStore.settings.gridCopyWithHeader)">
        <svg viewBox="0 0 16 16" width="14" height="14">
          <rect x="5" y="4.5" width="8" height="9" rx="1" fill="none" stroke="currentColor" stroke-width="1.3" />
          <path d="M3.5 11H3a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v.5" fill="none" stroke="currentColor" stroke-width="1.3" />
        </svg>
      </button>
      <button class="tb-icon-btn" title="Copy Selection with Headers (Ctrl+Shift+C)" @click="copySelection(true)">
        <svg viewBox="0 0 16 16" width="14" height="14">
          <rect x="4" y="3.5" width="9.5" height="10" rx="1" fill="none" stroke="currentColor" stroke-width="1.3" />
          <path d="M4 6.5h9.5" stroke="var(--accent)" stroke-width="2" />
          <path d="M2.5 11V2.5a1 1 0 0 1 1-1h6" fill="none" stroke="currentColor" stroke-width="1.2" />
        </svg>
      </button>

      <div class="exp-wrap" @click.stop>
        <button
          class="tb-icon-btn tb-drop-btn"
          :disabled="exporting"
          :title="exporting ? 'Exporting...' : 'Export Results (Excel .xlsx / CSV / SQL INSERT)'"
          @click="exportMenuOpen = !exportMenuOpen; ctxMenu.open = false; colDropOpen = false"
        >
          <svg viewBox="0 0 16 16" width="14" height="14">
            <path d="M2.5 10.5v2.5h11v-2.5M8 2.5v7.5M5 7l3 3 3-3" fill="none" stroke="var(--accent)" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <span class="mini-chev">▾</span>
        </button>
        <div v-if="exportMenuOpen" class="exp-menu">
          <div class="exp-item" @click="exportMenuOpen = false; handleExport('xlsx')">Excel (.xlsx)</div>
          <div class="exp-item" @click="exportMenuOpen = false; handleExport('csv')">CSV (.csv)</div>
          <div class="exp-item" @click="exportMenuOpen = false; handleExport('sql')">SQL INSERT (.sql)</div>
          <template v-if="hasLocalDBPlugin">
            <div class="exp-sep"></div>
            <div class="exp-item" @click="openLocalDBExport()">Save to Local DB...</div>
          </template>
        </div>
      </div>

      <div class="tb-sep"></div>

      <!-- 1. Row Data Filter -->
      <div class="tb-search-box" title="Filter loaded rows containing text">
        <svg viewBox="0 0 16 16" width="12" height="12" class="srch-ico">
          <circle cx="7" cy="7" r="4.5" fill="none" stroke="currentColor" stroke-width="1.4" />
          <path d="M10.4 10.4L13.8 13.8" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
        </svg>
        <input v-model="quickFilter" class="filter-in" placeholder="Filter rows..." />
        <button v-if="quickFilter" class="clr-x" title="Clear row filter" @click="quickFilter = ''">×</button>
      </div>

      <!-- 2. Column Search + Filter Toggle -->
      <div class="tb-search-box col-search-box" @click.stop>
        <svg viewBox="0 0 16 16" width="12" height="12" class="srch-ico">
          <rect x="2" y="2.5" width="12" height="11" rx="1" fill="none" stroke="currentColor" stroke-width="1.3" />
          <path d="M6 2.5v11M10 2.5v11M2 6h12" stroke="currentColor" stroke-width="1.2" />
        </svg>
        <input
          v-model="colSearchQuery"
          class="filter-in col-in"
          placeholder="Find column..."
          title="Type column name — Enter: Jump Next, Shift+Enter: Jump Prev"
          @focus="colDropOpen = true"
          @keydown.enter.prevent="jumpNextColumn($event.shiftKey)"
          @keydown.esc="colDropOpen = false"
        />
        <span v-if="colSearchQuery.trim()" class="col-cnt mono">
          {{ matchedColOrigIndices.length > 0 ? `${activeColMatchPos}/${matchedColOrigIndices.length}` : '0' }}
        </span>
        <button v-if="colSearchQuery" class="clr-x" title="Clear column search" @click="colSearchQuery = ''">×</button>
        <button
          class="tb-icon-btn mini-funnel"
          :class="{ active: filterColsOnly }"
          title="Filter visible columns to match only"
          @click="filterColsOnly = !filterColsOnly"
        >
          <svg viewBox="0 0 16 16" width="12" height="12">
            <path d="M2 3h12L9.5 8.5v4.3l-3 1.2V8.5z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" />
          </svg>
        </button>

        <div v-if="colDropOpen && colSearchQuery.trim()" class="col-drop">
          <div v-if="matchedColOrigIndices.length === 0" class="col-drop-empty">No matching columns</div>
          <div
            v-for="origIdx in matchedColOrigIndices"
            :key="origIdx"
            class="col-drop-item"
            :class="{ active: highlightedColOrigIdx === origIdx }"
            @click="jumpToColumn(origIdx); colDropOpen = false"
          >
            <span class="cd-name mono">{{ result.columns[origIdx].name }}</span>
            <span class="cd-type">{{ result.columns[origIdx].databaseType }}</span>
          </div>
        </div>
      </div>

      <div class="spacer"></div>

      <button
        v-for="f in activeColFilterEntries"
        :key="'cf-' + f.colOrigIdx"
        type="button"
        class="filter-chip mono"
        :title="'Clear filter on ' + f.colName"
        @click="clearSingleColFilter(f.colOrigIdx)"
      >
        {{ f.colName }} ({{ f.count }}) ×
      </button>
      <button
        v-if="activeColFilterEntries.length > 1"
        type="button"
        class="filter-chip clear-all mono"
        title="Clear all column filters"
        @click="clearAllColFilters"
      >
        Clear Filters ×
      </button>

      <button
        v-if="sortSpecs.length > 0"
        type="button"
        class="sort-chip mono"
        title="Clear active column sort"
        @click="clearSort"
      >
        <template v-if="sortSpecs.length === 1">
          Sort: {{ result.columns[sortSpecs[0].colOrigIdx]?.name }} {{ sortSpecs[0].dir === 'asc' ? '▲' : '▼' }} ×
        </template>
        <template v-else>
          Sort: {{ sortSpecs.length }} cols ×
        </template>
      </button>

      <span class="tb-stat mono">
        <template v-if="quickFilter.trim() || activeColFilterEntries.length > 0">{{ filteredIndices.length }}/{{ result.rows.length }}</template>
        <template v-else>{{ result.rows.length }}</template>{{ result.hasMore ? '+' : '' }} rows<template v-if="newRows.length > 0"> (+{{ newRows.length }} new)</template> ({{ result.elapsedMs }} ms)
        <template v-if="filterColsOnly && colSearchQuery.trim()"> • {{ visibleColumns.length }}/{{ result.columns.length }} cols</template>
        <template v-if="selectionSummaryText"> • {{ selectionSummaryText }}</template>
      </span>
    </div>

    <!-- Uncommitted Transaction Warning Banner -->
    <div v-if="isTabDirtyTx" class="uncommitted-bar mono">
      <span class="uncom-warn-ico">⚠</span>
      <span class="uncom-msg">
        Uncommitted transaction<template v-if="uncommittedSummary"> ({{ uncommittedSummary }})</template> — visible only in this session until Commit.
      </span>
      <div class="spacer"></div>
      <button type="button" class="uncom-btn commit" title="Commit Transaction (F10)" @click="commitFromBanner">
        Commit (F10)
      </button>
      <button type="button" class="uncom-btn rollback" title="Rollback Transaction (Shift+F10)" @click="rollbackFromBanner">
        Rollback (Shift+F10)
      </button>
    </div>

    <!-- Column Totals Summary Bar -->
    <div v-if="totalsInfo" class="totals-bar mono">
      <span><strong>Totals</strong> ({{ totalsInfo.cells }} cells, {{ totalsInfo.nonNull }} non-null, {{ totalsInfo.distinct }} distinct)</span>
      <template v-if="totalsInfo.numericCount > 0">
        <span>| Sum: <strong>{{ totalsInfo.sum.toLocaleString() }}</strong></span>
        <span>| Avg: <strong>{{ totalsInfo.avg.toFixed(2) }}</strong></span>
        <span>| Min: <strong>{{ totalsInfo.min.toLocaleString() }}</strong></span>
        <span>| Max: <strong>{{ totalsInfo.max.toLocaleString() }}</strong></span>
      </template>
      <div class="spacer"></div>
      <button class="clr-x" title="Close Totals" @click="totalsInfo = null">×</button>
    </div>

    <!-- Virtual Scrollable Grid -->
    <div ref="scrollRef" class="grid-scroll" @scroll="onScroll">
      <table class="data-tbl mono">
        <thead>
          <tr>
            <th
              class="rn-col rn-all"
              title="Select All (Ctrl+A)"
              @mousedown.left.prevent="selectAll()"
            >
              #
            </th>
            <th
              v-for="(vcItem, vcIdx) in visibleColumns"
              :key="vcItem.origIdx"
              :data-col-orig="String(vcItem.origIdx)"
              :class="{
                'col-matched': highlightedColOrigIdx === vcItem.origIdx,
                'col-sorted': Boolean(getSortInfo(vcItem.origIdx)),
                'col-selected': selectionMode === 'cols' && selectedColVcs.has(vcIdx),
                'col-dragging': draggingColSet.has(vcItem.origIdx),
                'col-drop-left': isColDragging && colDropTarget?.targetOrigIdx === vcItem.origIdx && colDropTarget.side === 'left',
                'col-drop-right': isColDragging && colDropTarget?.targetOrigIdx === vcItem.origIdx && colDropTarget.side === 'right'
              }"
              :style="{
                width: (colWidths[vcItem.origIdx] ?? 120) + 'px',
                minWidth: (colWidths[vcItem.origIdx] ?? 120) + 'px'
              }"
              :title="vcItem.col.name + ' (' + vcItem.col.databaseType + ') — Shift/Ctrl+Click to multi-select, drag to reorder'"
              @mousedown.left="onColHeaderMouseDown(vcIdx, $event)"
              @contextmenu.prevent.stop="openContextMenu($event, -1, vcIdx, 'col')"
            >
              <span class="th-text">{{ vcItem.col.name }}</span>
              <button
                type="button"
                class="col-filter-btn"
                :class="{ active: Boolean(colFilters[vcItem.origIdx]) }"
                :title="
                  colFilters[vcItem.origIdx]
                    ? `Filtered (${colFilters[vcItem.origIdx].size} selected) — Click to edit filter`
                    : 'Filter column values'
                "
                @mousedown.stop.prevent
                @click.stop="openColFilterPopup(vcItem.origIdx, $event)"
              >
                <svg viewBox="0 0 12 12" width="9" height="9">
                  <path
                    d="M1.5 2h9L7 6.3v3.3l-2 .9V6.3z"
                    :fill="colFilters[vcItem.origIdx] ? 'currentColor' : 'none'"
                    stroke="currentColor"
                    stroke-width="1.2"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              <button
                type="button"
                class="col-sort-btn"
                :class="{
                  active: Boolean(getSortInfo(vcItem.origIdx)),
                  asc: getSortInfo(vcItem.origIdx)?.dir === 'asc',
                  desc: getSortInfo(vcItem.origIdx)?.dir === 'desc',
                  multi: sortSpecs.length > 1 && Boolean(getSortInfo(vcItem.origIdx))
                }"
                :title="
                  !getSortInfo(vcItem.origIdx)
                    ? 'Sort ascending (Shift+Click for multi-column sort)'
                    : getSortInfo(vcItem.origIdx)?.dir === 'asc'
                      ? 'Sorted ascending — Click for descending (Shift+Click for multi-sort)'
                      : 'Sorted descending — Click to clear sort'
                "
                @mousedown.stop.prevent
                @click.stop="toggleColumnSort(vcItem.origIdx, $event)"
              >
                <svg v-if="getSortInfo(vcItem.origIdx)?.dir === 'asc'" viewBox="0 0 10 10" width="9" height="9">
                  <path d="M5 2L8.5 7.5H1.5Z" fill="currentColor" />
                </svg>
                <svg v-else-if="getSortInfo(vcItem.origIdx)?.dir === 'desc'" viewBox="0 0 10 10" width="9" height="9">
                  <path d="M5 8L8.5 2.5H1.5Z" fill="currentColor" />
                </svg>
                <svg v-else viewBox="0 0 10 10" width="9" height="9">
                  <path d="M5 1.2L7.8 4.4H2.2ZM5 8.8L7.8 5.6H2.2Z" fill="currentColor" />
                </svg>
                <span v-if="sortSpecs.length > 1 && getSortInfo(vcItem.origIdx)" class="sort-ord">{{ getSortInfo(vcItem.origIdx)?.priority }}</span>
              </button>
              <span class="col-resizer" @mousedown.stop="onResizeStart(vcItem.origIdx, $event)"></span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="visibleRange.start > 0" :style="{ height: visibleRange.start * ROW_HEIGHT + 'px' }">
            <td :colspan="visibleColumns.length + 1" class="spacer-td"></td>
          </tr>

          <tr
            v-for="(item, vIdx) in visibleSlice"
            :key="item.rowKey >= 0 ? 'r-' + item.rowKey : 'n-' + item.newRowId"
            :class="{
              'row-new': item.rowKey < 0,
              'row-uncommitted-ins': getUncommittedKind(item.rowKey) === 'insert',
              'row-uncommitted-upd': getUncommittedKind(item.rowKey) === 'update',
              'row-deleted': item.rowKey >= 0 && deletedRowIndices.has(item.rowKey),
              'row-even': connStore.settings.gridZebraRows && vIdx % 2 === 1 && item.rowKey >= 0,
              'row-active': isRowHighlighted(item.visIdx)
            }"
            :style="{ height: ROW_HEIGHT + 'px' }"
          >
            <td
              class="rn-col"
              :title="
                item.rowKey < 0
                  ? 'Pending new row — Click to select whole row (Ctrl+V pastes across all columns)'
                  : getUncommittedKind(item.rowKey) === 'insert'
                    ? 'Uncommitted INSERT — Visible only in this session (F10 Commit / Shift+F10 Rollback)'
                    : getUncommittedKind(item.rowKey) === 'update'
                      ? 'Uncommitted UPDATE — Visible only in this session (F10 Commit / Shift+F10 Rollback)'
                      : 'Click to select full row (Shift/Ctrl/Drag)'
              "
              @mousedown.left.prevent="onRowNumMouseDown(item.visIdx, $event)"
              @mouseenter="onRowNumMouseEnter(item.visIdx)"
              @contextmenu.prevent.stop="openContextMenu($event, item.visIdx, 0, 'row')"
            >
              <span v-if="selAnchor?.vr === item.visIdx || (selectionMode === 'rows' && selectedRowVrs.has(item.visIdx))" class="row-ptr">▸</span><span v-if="getUncommittedKind(item.rowKey)" class="uncom-dot">●</span>{{ item.rowKey < 0 ? '+' : item.visIdx + 1 }}
            </td>
            <td
              v-for="(vcItem, vcIdx) in visibleColumns"
              :key="vcItem.origIdx"
              :class="{
                selected: isCellSelected(item.visIdx, vcIdx),
                'row-full-sel': selectionMode === 'rows' && selectedRowVrs.has(item.visIdx),
                modified: getCellDisplay(item.rowKey, vcItem.origIdx).modified,
                'cell-null': getCellDisplay(item.rowKey, vcItem.origIdx).isNull
              }"
              :style="{ maxWidth: (colWidths[vcItem.origIdx] ?? 120) + 'px' }"
              @mousedown.left="onCellMouseDown(item.visIdx, vcIdx, $event)"
              @mouseenter="onCellMouseEnter(item.visIdx, vcIdx)"
              @dblclick="handleCellDblClick(item.rowKey, vcItem.origIdx)"
              @contextmenu.prevent.stop="openContextMenu($event, item.visIdx, vcIdx, 'cell')"
            >
              <template v-if="activeEditCell?.rowIdx === item.rowKey && activeEditCell?.colIdx === vcItem.origIdx">
                <input
                  :ref="(el) => { cellEditorRef = el as HTMLInputElement | null }"
                  v-model="activeEditInput"
                  class="cell-editor mono"
                  autofocus
                  @mousedown.stop
                  @paste="onCellEditorPaste"
                  @keydown.enter.prevent="commitCellInput(false)"
                  @keydown.tab.prevent="onCellEditorTab($event.shiftKey)"
                  @keydown.esc.prevent="activeEditCell = null"
                  @blur="commitCellInput(false)"
                />
              </template>
              <template v-else>
                <span v-if="getCellDisplay(item.rowKey, vcItem.origIdx).isNull" class="null-tag">{{
                  connStore.settings.gridShowNullLabel ? '{NULL}' : ''
                }}</span>
                <span v-else>{{
                  getCellDisplay(item.rowKey, vcItem.origIdx).modified
                    ? getCellDisplay(item.rowKey, vcItem.origIdx).text
                    : formatDisplayCell(getCellDisplay(item.rowKey, vcItem.origIdx).text, vcItem.col)
                }}</span>
              </template>
            </td>
          </tr>

          <tr
            v-if="totalVirtualHeight - visibleRange.end * ROW_HEIGHT > 0"
            :style="{ height: totalVirtualHeight - visibleRange.end * ROW_HEIGHT + 'px' }"
          >
            <td :colspan="visibleColumns.length + 1" class="spacer-td"></td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- PL/SQL Developer Style Column Info Status Bar -->
    <div
      class="grid-col-bar mono"
      @dblclick="openColumnDetailModal"
    >
      <span class="gcb-pos">{{ activeRowDisplay }}</span>
      <span class="gcb-sep">|</span>
      <span
        class="gcb-info"
        :title="(activeColumnInfo ? activeColumnInfo + '\n\nDouble-click for details' : '')"
      >
        {{ activeColumnInfo || 'Select a cell or column to inspect metadata' }}
      </span>
      <button
        v-if="result.sourceTable || resolvedDictTable"
        class="gcb-reload-btn"
        :disabled="colDictLoading"
        title="Reload column metadata from Oracle"
        @click.stop="loadColumnDictMeta(true)"
        @dblclick.stop
      >
        <svg width="11" height="11" viewBox="0 0 16 16" fill="none">
          <path d="M13 8a5 5 0 11-1.35-3.42" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
          <path d="M13 2.5v3h-3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
      <button
        v-if="result.sourceTable || resolvedDictTable"
        class="gcb-tbl-link"
        title="Open Table Inspector (Columns / Indexes / DDL)"
        @click.stop="openSourceTableInspector"
        @dblclick.stop
      >
        {{ (resolvedDictOwner || result.sourceOwner) ? (resolvedDictOwner || result.sourceOwner) + '.' : '' }}{{ resolvedDictTable || result.sourceTable }} ↗
      </button>
    </div>

    <!-- PL/SQL Developer 14 Right-Click Context Menu -->
    <Teleport to="body">
      <div
        v-if="ctxMenu.open"
        class="ctx-menu"
        :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }"
        @click.stop
        @mouseleave="ctxMenu.openSub = ''"
      >
      <div class="ctx-item" @mouseenter="ctxMenu.openSub = ''" @click="copySelection(false); ctxMenu.open = false">
        <span>Copy</span>
        <span class="ctx-sc">Ctrl+C</span>
      </div>

      <div
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'copy'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'copy' ? '' : 'copy'"
      >
        <span>Copy Special</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'copy'" class="ctx-sub" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div class="ctx-item" @click="copySelection(true); ctxMenu.open = false">
            <span>Copy with Header</span>
            <span class="ctx-sc">Ctrl+Shift+C</span>
          </div>
          <div class="ctx-item" @click="copyHeadersOnly(); ctxMenu.open = false">
            <span>Copy Header</span>
          </div>
          <div class="ctx-item" @click="copyAsExpressionList(); ctxMenu.open = false">
            <span>Copy as Expression List</span>
          </div>
          <div class="ctx-item" @click="copyAsSqlInserts(); ctxMenu.open = false">
            <span>Copy as SQL INSERT</span>
          </div>
          <div class="ctx-sep"></div>
          <div class="ctx-item" @click="copyAsExcelTable(); ctxMenu.open = false">
            <span>Copy as Excel Table</span>
          </div>
          <div class="ctx-item" @click="copyAsTableImage(); ctxMenu.open = false">
            <span>Copy as Table Image</span>
          </div>
        </div>
      </div>

      <div
        v-if="editMode"
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'edit'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'edit' ? '' : 'edit'"
      >
        <span>Edit</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'edit'" class="ctx-sub" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div class="ctx-item" @click="pasteFromClipboard(); ctxMenu.open = false">
            <span>Paste</span>
            <span class="ctx-sc">Ctrl+V</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !hasSelection }"
            @click="hasSelection && fillSelectedWithValue(); ctxMenu.open = false"
          >
            <span>Fill Selected Value...</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !hasSelection }"
            @click="hasSelection && fillDownSelected(); ctxMenu.open = false"
          >
            <span>Fill Down</span>
            <span class="ctx-sc">Ctrl+D</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !hasSelection }"
            @click="hasSelection && setSelectedToNull(); ctxMenu.open = false"
          >
            <span>Set Selected to NULL</span>
          </div>
          <div class="ctx-sep"></div>
          <div class="ctx-item" @click="addNewRow(); ctxMenu.open = false">
            <span>Insert New Row</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !hasSelection }"
            @click="hasSelection && duplicateSelectedRows(); ctxMenu.open = false"
          >
            <span>Duplicate Row</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: pendingChangeCount === 0 }"
            @click="pendingChangeCount > 0 && discardPendingEdits(); ctxMenu.open = false"
          >
            <span>Discard Pending Changes</span>
          </div>
        </div>
      </div>

      <div class="ctx-sep"></div>

      <div
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'filter'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'filter' ? '' : 'filter'"
      >
        <span>Filter</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'filter'" class="ctx-sub" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div
            class="ctx-item"
            :class="{ disabled: ctxMenu.targetVr < 0 || visibleColumns[ctxMenu.targetVc] === undefined }"
            @click="ctxMenu.targetVr >= 0 && visibleColumns[ctxMenu.targetVc] && filterByCellValue(ctxMenu.targetVr, ctxMenu.targetVc, false); ctxMenu.open = false"
          >
            <span>Filter by This Value</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: ctxMenu.targetVr < 0 || visibleColumns[ctxMenu.targetVc] === undefined }"
            @click="ctxMenu.targetVr >= 0 && visibleColumns[ctxMenu.targetVc] && filterByCellValue(ctxMenu.targetVr, ctxMenu.targetVc, true); ctxMenu.open = false"
          >
            <span>Exclude This Value</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: visibleColumns[ctxMenu.targetVc] === undefined }"
            @click="
              visibleColumns[ctxMenu.targetVc] &&
                openColFilterPopup(visibleColumns[ctxMenu.targetVc].origIdx, { clientX: ctxMenu.x, clientY: ctxMenu.y });
              ctxMenu.open = false
            "
          >
            <span>Filter Column...</span>
          </div>
          <div v-if="activeColFilterEntries.length > 0" class="ctx-sep"></div>
          <div
            v-if="visibleColumns[ctxMenu.targetVc] && colFilters[visibleColumns[ctxMenu.targetVc].origIdx]"
            class="ctx-item"
            @click="clearSingleColFilter(visibleColumns[ctxMenu.targetVc].origIdx); ctxMenu.open = false"
          >
            <span>Clear Column Filter</span>
          </div>
          <div
            v-if="activeColFilterEntries.length > 0"
            class="ctx-item"
            @click="clearAllColFilters(); ctxMenu.open = false"
          >
            <span>Clear All Column Filters</span>
          </div>
        </div>
      </div>

      <div
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'sort'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'sort' ? '' : 'sort'"
      >
        <span>Sort</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'sort'" class="ctx-sub" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div
            class="ctx-item"
            :class="{ disabled: visibleColumns[ctxMenu.targetVc] === undefined }"
            @click="visibleColumns[ctxMenu.targetVc] && setColumnSort(visibleColumns[ctxMenu.targetVc].origIdx, 'asc')"
          >
            <span>Sort Ascending</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: visibleColumns[ctxMenu.targetVc] === undefined }"
            @click="visibleColumns[ctxMenu.targetVc] && setColumnSort(visibleColumns[ctxMenu.targetVc].origIdx, 'desc')"
          >
            <span>Sort Descending</span>
          </div>
          <div class="ctx-item" @click="sortCaseSensitive = !sortCaseSensitive; ctxMenu.open = false">
            <span>Sort Case Sensitive</span>
            <span v-if="sortCaseSensitive" class="ctx-sc">✓</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: sortSpecs.length === 0 }"
            @click="sortSpecs.length > 0 && clearSort(); ctxMenu.open = false"
          >
            <span>Clear Sort</span>
          </div>
        </div>
      </div>

      <div class="ctx-sep"></div>

      <div
        class="ctx-item"
        @mouseenter="ctxMenu.openSub = ''"
        @click="
          openLobForCell(
            displayRowKeys[ctxMenu.targetVr] ?? 0,
            visibleColumns[ctxMenu.targetVc]?.origIdx ?? 0
          );
          ctxMenu.open = false
        "
      >
        <span>View Cell / LOB...</span>
      </div>

      <div
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'column'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'column' ? '' : 'column'"
      >
        <span>Column</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'column'" class="ctx-sub" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div class="ctx-item" @click="computeColumnTotals(); ctxMenu.open = false">
            <span>Column Totals</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !activeColumnInfo }"
            @click="activeColumnInfo && openColumnDetailModal(); ctxMenu.open = false"
          >
            <span>Column Information...</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !(result.sourceTable || resolvedDictTable) || colDictLoading }"
            @click="(result.sourceTable || resolvedDictTable) && !colDictLoading && loadColumnDictMeta(true); ctxMenu.open = false"
          >
            <span>Reload Column Metadata</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !isColOrderCustom }"
            @click="isColOrderCustom && resetColumnOrder(); ctxMenu.open = false"
          >
            <span>Reset Column Order</span>
          </div>
        </div>
      </div>

      <div
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'select'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'select' ? '' : 'select'"
      >
        <span>Select</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'select'" class="ctx-sub" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div class="ctx-item" @click="selectAll(); ctxMenu.open = false">
            <span>Select All</span>
            <span class="ctx-sc">Ctrl+A</span>
          </div>
          <div class="ctx-item" @click="selectSingleRow(ctxMenu.targetVr); ctxMenu.open = false">
            <span>Select Row</span>
          </div>
        </div>
      </div>

      <div class="ctx-sep"></div>

      <div
        class="ctx-item ctx-sub-wrap"
        :class="{ disabled: !result.hasMore || running }"
        @mouseenter="ctxMenu.openSub = 'fetch'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'fetch' ? '' : 'fetch'"
      >
        <span>Fetch Rows</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'fetch'" class="ctx-sub up" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div
            class="ctx-item"
            :class="{ disabled: !result.hasMore || running }"
            @click="result.hasMore && !running && emit('fetchNext'); ctxMenu.open = false"
          >
            <span>Fetch Next Page</span>
            <span class="ctx-sc">Alt+PgDn</span>
          </div>
          <div
            class="ctx-item"
            :class="{ disabled: !result.hasMore || running }"
            @click="result.hasMore && !running && emit('fetchAll'); ctxMenu.open = false"
          >
            <span>Fetch Last Page (All)</span>
            <span class="ctx-sc">Alt+End</span>
          </div>
        </div>
      </div>

      <div
        class="ctx-item ctx-sub-wrap"
        @mouseenter="ctxMenu.openSub = 'export'"
        @click="ctxMenu.openSub = ctxMenu.openSub === 'export' ? '' : 'export'"
      >
        <span>Export Results</span>
        <span class="ctx-sc">▸</span>
        <div v-if="ctxMenu.openSub === 'export'" class="ctx-sub up" :class="{ left: ctxMenu.flipSubLeft }" @click.stop>
          <div class="ctx-item" @click="ctxMenu.open = false; handleExport('xlsx')">Excel (.xlsx)</div>
          <div class="ctx-item" @click="ctxMenu.open = false; handleExport('csv')">CSV (.csv)</div>
          <div class="ctx-item" @click="ctxMenu.open = false; handleExport('sql')">SQL INSERT (.sql)</div>
          <template v-if="hasLocalDBPlugin">
            <div class="ctx-sep"></div>
            <div class="ctx-item" @click="openLocalDBExport()">Save to Local DB...</div>
          </template>
        </div>
      </div>
      </div>
    </Teleport>

    <!-- Excel-style Column AutoFilter Popup -->
    <div
      v-if="colFilterPop.open"
      class="col-filter-pop"
      :style="{ left: colFilterPop.x + 'px', top: colFilterPop.y + 'px' }"
      @click.stop
      @mousedown.stop
      @keydown.esc.stop="colFilterPop.open = false"
    >
      <div class="cfp-hdr">
        <span class="cfp-title mono">{{ result.columns[colFilterPop.colOrigIdx]?.name }}</span>
        <button type="button" class="clr-x" title="Close" @click="colFilterPop.open = false">×</button>
      </div>
      <div class="cfp-search-wrap">
        <input
          v-model="colFilterPop.search"
          class="cfp-search"
          placeholder="Search values..."
          autofocus
        />
      </div>
      <div class="cfp-actions">
        <button type="button" class="cfp-link" @click="selectAllFilterDraft">Select All</button>
        <button type="button" class="cfp-link" @click="clearAllFilterDraft">Clear</button>
        <span class="spacer"></span>
        <span class="cfp-count mono">{{ colFilterDraft.size }}/{{ colFilterAllItems.length }}</span>
      </div>
      <div class="cfp-list">
        <div v-if="colFilterVisibleState.items.length === 0" class="cfp-empty">No matching values</div>
        <label
          v-for="item in colFilterVisibleState.items"
          :key="item.token"
          class="cfp-item"
        >
          <input
            type="checkbox"
            :checked="colFilterDraft.has(item.token)"
            @change="toggleFilterDraftToken(item.token)"
          />
          <span class="cfp-val mono" :class="{ 'cfp-null': item.isNull }" :title="item.label">{{ item.label }}</span>
          <span class="cfp-num mono">({{ item.count }})</span>
        </label>
      </div>
      <div v-if="result.hasMore" class="cfp-note">
        Showing distinct values from {{ result.rows.length }} loaded rows — Fetch All for full set.
      </div>
      <div v-if="colFilterVisibleState.truncated" class="cfp-note">
        Showing first {{ MAX_FILTER_DISTINCT_RENDER }} of {{ colFilterVisibleState.totalMatched }} values — narrow with search.
      </div>
      <div class="cfp-ftr">
        <button type="button" class="cfp-btn" @click="clearSingleColFilter(colFilterPop.colOrigIdx)">
          Clear Filter
        </button>
        <button type="button" class="cfp-btn primary" @click="applyColFilter">
          Apply
        </button>
      </div>
    </div>

    <!-- Column Drag Ghost Pill -->
    <div
      v-if="isColDragging"
      class="col-drag-ghost mono"
      :style="{ left: colDragPos.x + 12 + 'px', top: colDragPos.y + 10 + 'px' }"
    >
      {{ result.columns[draggingColOrigIndices[0]]?.name }}<template v-if="draggingColOrigIndices.length > 1"> (+{{ draggingColOrigIndices.length - 1 }})</template>
    </div>

    <LobModal
      :open="lobState.open"
      :column-name="lobState.colName"
      :cell="lobState.cell"
      :editable="editMode && !result.columns[lobState.colIdx]?.isRowId"
      @close="lobState.open = false"
      @save="onLobSave"
    />

    <ExportResultModal
      :open="exportModal.open"
      :initial-format="exportModal.format"
      :default-base-name="(result.editable?.tableName || result.sourceTable || 'query_result').toLowerCase()"
      :filename-context="exportFilenameContext"
      :loaded-row-count="result.rows.length"
      :has-more="result.hasMore"
      :exporting="exporting"
      @close="exportModal.open = false"
      @confirm="executeExport"
    />
    <ExportToLocalDBModal
      v-if="hasLocalDBPlugin"
      :open="localDbExportOpen"
      :default-sheet-name="(result.editable?.tableName || result.sourceTable || 'query_result').toLowerCase()"
      :loaded-row-count="result.rows.length"
      :has-more="result.hasMore"
      :saving="localDbSaving"
      @close="localDbExportOpen = false"
      @confirm="executeLocalDBExport"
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
  padding: 2px 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 3px;
  flex-wrap: wrap;
}
.tb-icon-btn {
  height: 22px;
  min-width: 24px;
  padding: 0 5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 2px;
  color: var(--text-primary);
}
.tb-icon-btn:hover:not(:disabled) {
  background: var(--bg-subtle);
  border-color: var(--border-color);
}
.tb-icon-btn.active {
  background: var(--bg-selected);
  border-color: var(--accent);
  color: var(--accent);
}
.tb-icon-btn:disabled {
  opacity: 0.35;
}
.tb-drop-btn {
  padding: 0 4px;
  gap: 1px;
}
.mini-chev {
  font-size: 10px;
  color: var(--text-muted);
}
.post-btn.pending {
  background: var(--success-bg);
  border-color: var(--success);
  color: var(--success);
}
.post-badge {
  font-size: 10px;
  font-weight: 700;
}
.edit-mode-badge {
  padding: 1px 5px;
  font-size: 10px;
  font-weight: 700;
  border-radius: var(--radius-xs);
  background: var(--success-bg);
  color: var(--success);
  border: 1px solid var(--success);
  letter-spacing: 0.4px;
}
.tb-stat {
  font-size: 11px;
  color: var(--text-muted);
  margin-left: 6px;
  white-space: nowrap;
}
.tb-sep {
  width: 1px;
  height: 16px;
  background: var(--border-color);
  margin: 0 2px;
}
.tb-search-box {
  position: relative;
  display: inline-flex;
  align-items: center;
  height: 22px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 2px;
  padding: 0 4px;
  gap: 3px;
}
.tb-search-box:focus-within {
  border-color: var(--accent);
}
.srch-ico {
  color: var(--text-muted);
  flex-shrink: 0;
}
.filter-in {
  width: 105px;
  height: 18px;
  border: none !important;
  background: transparent !important;
  outline: none;
  padding: 0 2px;
  font-size: 11px;
}
.col-in {
  width: 100px;
}
.col-cnt {
  font-size: 10px;
  color: var(--accent);
  font-weight: 600;
  padding: 0 2px;
}
.clr-x {
  border: none;
  background: transparent;
  height: 16px;
  width: 16px;
  padding: 0;
  color: var(--text-muted);
  font-size: 12px;
}
.clr-x:hover {
  color: var(--text-primary);
}
.mini-funnel {
  height: 18px;
  min-width: 18px;
  padding: 0 2px;
}
.col-drop {
  position: absolute;
  top: 23px;
  left: 0;
  z-index: var(--z-dropdown);
  min-width: 220px;
  max-height: 240px;
  overflow-y: auto;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 4px 14px rgba(0, 0, 0, 0.22);
  padding: 2px 0;
}
.col-drop-empty {
  padding: 6px 10px;
  font-size: 11px;
  color: var(--text-muted);
}
.col-drop-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 4px 8px;
  font-size: 11px;
  cursor: pointer;
}
.col-drop-item:hover,
.col-drop-item.active {
  background: var(--bg-selected);
}
.cd-name {
  font-weight: 600;
}
.cd-type {
  font-size: 10.5px;
  color: var(--text-muted);
}
.spacer {
  flex: 1;
}
.uncommitted-bar {
  padding: 3px 8px;
  font-size: 11px;
  background: var(--env-qas-bg);
  border-bottom: 1px solid var(--env-qas-fg);
  color: var(--text-primary);
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.uncom-warn-ico {
  color: var(--env-qas-fg);
  font-weight: 700;
}
.uncom-msg {
  font-size: 11px;
}
.uncom-btn {
  height: 19px;
  padding: 0 7px;
  font-size: 10.5px;
  font-weight: 600;
  border-radius: 2px;
  cursor: pointer;
}
.uncom-btn.commit {
  background: var(--env-dev-bg);
  color: var(--env-dev-fg);
  border: 1px solid var(--env-dev-fg);
}
.uncom-btn.rollback {
  background: var(--env-prd-bg);
  color: var(--env-prd-fg);
  border: 1px solid var(--env-prd-fg);
}
.uncom-btn:hover {
  opacity: 0.88;
}
.totals-bar {
  padding: 3px 8px;
  font-size: 11px;
  background: var(--bg-selected);
  border-bottom: 1px solid var(--accent);
  color: var(--text-primary);
  display: flex;
  align-items: center;
  gap: 8px;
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
  cursor: pointer;
}
.data-tbl thead th.col-matched {
  background: var(--bg-selected);
  border-bottom: 2px solid var(--accent);
  color: var(--accent);
}
.data-tbl thead th.col-selected {
  background: var(--accent-btn);
  color: var(--accent-text);
}
.data-tbl thead th.col-dragging {
  opacity: 0.45;
  cursor: grabbing;
}
.data-tbl thead th.col-drop-left {
  box-shadow: inset 3px 0 0 0 var(--accent-lime);
}
.data-tbl thead th.col-drop-right {
  box-shadow: inset -3px 0 0 0 var(--accent-lime);
}
.th-text {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding-right: 38px;
}
.col-filter-btn {
  position: absolute;
  right: 22px;
  top: 50%;
  transform: translateY(-50%);
  width: 15px;
  height: 15px;
  padding: 0;
  border-radius: 2px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-muted);
  opacity: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.data-tbl thead th:hover .col-filter-btn {
  opacity: 0.85;
  border-color: var(--border-color);
  background: var(--bg-surface);
}
.col-filter-btn.active {
  opacity: 1;
  color: var(--accent);
  background: var(--bg-selected);
  border-color: var(--accent);
}
.data-tbl thead th.col-selected .col-filter-btn {
  color: var(--accent-text);
}
.data-tbl thead th.col-selected .col-filter-btn.active {
  background: rgba(255, 255, 255, 0.22);
  border-color: rgba(255, 255, 255, 0.55);
  color: var(--accent-text);
}
.col-sort-btn {
  position: absolute;
  right: 5px;
  top: 50%;
  transform: translateY(-50%);
  width: 15px;
  height: 15px;
  padding: 0;
  border-radius: 2px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-muted);
  opacity: 0.42;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 1px;
  cursor: pointer;
}
.data-tbl thead th:hover .col-sort-btn {
  opacity: 0.85;
  border-color: var(--border-color);
  background: var(--bg-surface);
}
.col-sort-btn.active {
  opacity: 1;
  color: var(--accent);
  background: var(--bg-selected);
  border-color: var(--accent);
}
.col-sort-btn.active.multi {
  width: auto;
  min-width: 15px;
  padding: 0 2px;
}
.data-tbl thead th.col-selected .col-sort-btn {
  color: var(--accent-text);
  opacity: 0.9;
}
.data-tbl thead th.col-selected .col-sort-btn.active {
  background: rgba(255, 255, 255, 0.22);
  border-color: rgba(255, 255, 255, 0.55);
  color: var(--accent-text);
}
.sort-ord {
  font-size: 10px;
  font-weight: 700;
  line-height: 1;
}
.sort-chip {
  height: 20px;
  padding: 0 6px;
  font-size: 10.5px;
  border-radius: 2px;
  background: var(--bg-selected);
  color: var(--accent);
  border: 1px solid var(--accent);
  cursor: pointer;
  white-space: nowrap;
}
.sort-chip:hover {
  opacity: 0.88;
}
.filter-chip {
  height: 20px;
  padding: 0 6px;
  font-size: 10.5px;
  border-radius: 2px;
  background: var(--bg-selected);
  color: var(--accent);
  border: 1px solid var(--accent);
  cursor: pointer;
  white-space: nowrap;
}
.filter-chip.clear-all {
  background: var(--bg-surface);
  color: var(--text-muted);
  border-color: var(--border-color);
}
.filter-chip:hover {
  opacity: 0.88;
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
  user-select: none;
}
.rn-col {
  width: 48px;
  min-width: 48px;
  text-align: right !important;
  color: var(--text-muted);
  background: var(--bg-chrome);
  cursor: pointer;
}
.rn-all {
  text-align: center !important;
}
.row-ptr {
  color: var(--accent);
  margin-right: 2px;
}
.data-tbl tbody tr.row-even td:not(.rn-col):not(.selected):not(.modified) {
  background: var(--bg-subbar);
}
.data-tbl tbody tr.row-active .rn-col {
  background: var(--bg-selected);
  color: var(--text-primary);
  font-weight: 700;
}
.data-tbl td.selected {
  background: var(--bg-selected);
  box-shadow: inset 0 0 0 1px var(--accent);
}
.data-tbl td.row-full-sel.selected {
  background: var(--accent-btn);
  color: var(--accent-text);
  box-shadow: none;
}
.data-tbl td.row-full-sel.selected .null-tag {
  color: rgba(255, 255, 255, 0.78);
}
.exp-wrap {
  position: relative;
}
.exp-menu {
  position: absolute;
  top: 24px;
  left: 0;
  z-index: var(--z-dropdown);
  min-width: 145px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.2);
  padding: 2px 0;
}
.exp-item {
  padding: 5px 10px;
  font-size: 11px;
  cursor: pointer;
}
.exp-item:hover {
  background: var(--bg-selected);
}
.ctx-menu {
  position: fixed;
  z-index: var(--z-context);
  min-width: 196px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.25);
  padding: 3px 0;
}
.ctx-item {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 5px 12px;
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
}
.ctx-item:hover:not(.disabled) {
  background: var(--bg-selected);
}
.ctx-item.disabled {
  opacity: 0.4;
  cursor: default;
}
.ctx-sc {
  font-size: 10.5px;
  color: var(--text-muted);
}
.ctx-sep,
.exp-sep {
  border-top: 1px solid var(--border-color);
  margin: 3px 0;
}
.ctx-sub {
  position: absolute;
  top: -3px;
  left: 100%;
  min-width: 185px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 3px;
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.25);
  padding: 3px 0;
}
.ctx-sub.left {
  left: auto;
  right: 100%;
}
.ctx-sub.up {
  top: auto;
  bottom: -3px;
}
.data-tbl td.modified {
  background: var(--warning-bg);
}
.row-new td:not(.rn-col):not(.selected):not(.modified) {
  background: var(--success-bg);
}
.row-new td.rn-col {
  color: var(--success);
  font-weight: 700;
}
.row-uncommitted-ins td.rn-col,
.row-uncommitted-upd td.rn-col {
  box-shadow: inset 3px 0 0 0 var(--warning);
}
.row-uncommitted-ins td:not(.rn-col):not(.selected):not(.modified),
.row-uncommitted-upd td:not(.rn-col):not(.selected):not(.modified) {
  background: var(--warning-bg);
  background: color-mix(in srgb, var(--warning-bg) 55%, transparent);
}
.uncom-dot {
  color: var(--warning);
  font-size: 10px;
  margin-right: 2px;
}
.row-deleted td {
  text-decoration: line-through;
  background: var(--danger-bg);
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
.grid-col-bar {
  height: 23px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 8px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  font-size: 11px;
  color: var(--text-primary);
}
.gcb-pos {
  flex-shrink: 0;
  color: var(--text-muted);
}
.gcb-sep {
  color: var(--border-color);
}
.gcb-info {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
}
.gcb-reload-btn {
  flex-shrink: 0;
  width: 20px;
  height: 19px;
  padding: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-surface);
  color: var(--accent);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-xs);
}
.gcb-reload-btn:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--bg-selected);
}
.gcb-reload-btn:disabled {
  opacity: 0.5;
}
.gcb-tbl-link {
  flex-shrink: 0;
  height: 19px;
  padding: 0 6px;
  font-size: 10px;
  background: var(--bg-surface);
  color: var(--accent);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-xs);
}
.gcb-tbl-link:hover {
  border-color: var(--accent);
  background: var(--bg-selected);
}
.col-drag-ghost {
  position: fixed;
  z-index: var(--z-drag);
  pointer-events: none;
  padding: 2px 8px;
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  border: 1px solid var(--accent-lime);
  border-radius: var(--radius-xs);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.3);
  font-size: 11px;
  font-weight: 600;
}
.col-filter-pop {
  position: fixed;
  z-index: var(--z-dropdown);
  width: 264px;
  max-height: 360px;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 4px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.28);
  color: var(--text-primary);
  font-size: 11.5px;
}
.cfp-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  border-radius: 3px 3px 0 0;
}
.cfp-title {
  font-size: 11.5px;
  font-weight: 700;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cfp-search-wrap {
  padding: 6px 8px 4px;
}
.cfp-search {
  width: 100%;
  height: 24px;
  padding: 0 6px;
  font-size: 11.5px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-surface);
  color: var(--text-primary);
  outline: none;
  box-sizing: border-box;
}
.cfp-search:focus {
  border-color: var(--accent);
}
.cfp-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 8px 4px;
  font-size: 11px;
}
.cfp-link {
  border: none;
  background: transparent;
  padding: 0;
  color: var(--accent);
  font-size: 11px;
  cursor: pointer;
}
.cfp-link:hover {
  text-decoration: underline;
}
.cfp-count {
  color: var(--text-muted);
  font-size: 10.5px;
}
.cfp-list {
  flex: 1;
  max-height: 220px;
  overflow-y: auto;
  border-top: 1px solid var(--border-color);
  border-bottom: 1px solid var(--border-color);
  padding: 2px 0;
}
.cfp-empty {
  padding: 12px 8px;
  text-align: center;
  color: var(--text-muted);
  font-size: 11px;
}
.cfp-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  cursor: pointer;
  user-select: none;
}
.cfp-item:hover {
  background: var(--bg-selected);
}
.cfp-item input[type='checkbox'] {
  flex-shrink: 0;
  margin: 0;
}
.cfp-val {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
}
.cfp-null {
  color: var(--text-muted);
  font-style: italic;
}
.cfp-num {
  flex-shrink: 0;
  color: var(--text-muted);
  font-size: 10.5px;
}
.cfp-note {
  padding: 4px 8px;
  font-size: 10.5px;
  color: var(--env-qas-fg);
  background: var(--env-qas-bg);
  border-bottom: 1px solid var(--border-color);
}
.cfp-ftr {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  padding: 6px 8px;
  background: var(--bg-chrome);
  border-radius: 0 0 3px 3px;
}
.cfp-btn {
  height: 23px;
  padding: 0 10px;
  font-size: 11px;
  border-radius: 3px;
  border: 1px solid var(--border-color);
  background: var(--bg-surface);
  color: var(--text-primary);
  cursor: pointer;
}
.cfp-btn:hover {
  background: var(--bg-subtle);
}
.cfp-btn.primary {
  background: var(--accent-btn);
  color: var(--accent-text);
  border-color: var(--accent-btn);
}
.cfp-btn.primary:hover {
  background: var(--accent-btn-hover);
  border-color: var(--accent-btn-hover);
  opacity: 1;
}
</style>
