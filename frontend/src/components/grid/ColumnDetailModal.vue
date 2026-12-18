<script lang="ts">
export interface ColumnLoadedStats {
  totalRows: number
  nonNull: number
  nulls: number
  distinct: number
  numericCount: number
  sum: number
  avg: number
  min: number
  max: number
  minLen: number
  maxLen: number
  topValues: { value: string; count: number }[]
}
</script>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type ColumnHint,
  type ColumnMeta,
  type ConstraintDetail,
  type IndexDetail
} from '../../api/azursql'
import { useToastStore } from '../../stores/toastStore'

const props = defineProps<{
  open: boolean
  tabId: string
  column: ColumnMeta | null
  columnIndex: number
  totalColumns: number
  dictMeta: ColumnHint | null
  sourceOwner: string
  sourceTable: string
  currentCell: { text: string; isNull: boolean } | null
  stats: ColumnLoadedStats | null
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open-table-inspector'): void
}>()

const toast = useToastStore()

const loadingRefs = ref(false)
const refError = ref('')
const matchingConstraints = ref<ConstraintDetail[]>([])
const matchingIndexes = ref<IndexDetail[]>([])
let fetchSeq = 0

const resolvedOwner = computed(() =>
  (props.dictMeta?.owner || props.sourceOwner || '').trim().toUpperCase()
)
const resolvedTable = computed(() =>
  (props.dictMeta?.tableName || props.sourceTable || '').trim().toUpperCase()
)
const qualifiedSource = computed(() => {
  if (!resolvedTable.value) return ''
  return resolvedOwner.value ? `${resolvedOwner.value}.${resolvedTable.value}` : resolvedTable.value
})

const displayType = computed(() => {
  const dt = props.dictMeta?.dataType || props.column?.databaseType || ''
  return dt || 'UNKNOWN'
})

const typeBreakdown = computed(() => {
  const d = props.dictMeta
  if (!d) return ''
  const parts: string[] = []
  if (d.charLength && d.charLength > 0) {
    parts.push(`charLen=${d.charLength}${d.charUsed === 'C' ? ' CHAR' : d.charUsed === 'B' ? ' BYTE' : ''}`)
  }
  if (d.dataLength && d.dataLength > 0) {
    parts.push(`byteLen=${d.dataLength}`)
  }
  if (d.dataPrecision !== undefined && d.dataPrecision !== null) {
    parts.push(`precision=${d.dataPrecision}`)
  }
  if (d.dataScale !== undefined && d.dataScale !== null) {
    parts.push(`scale=${d.dataScale}`)
  }
  return parts.join(', ')
})

const isNullable = computed(() => {
  if (props.dictMeta !== null && props.dictMeta !== undefined) {
    return props.dictMeta.nullable
  }
  return props.column?.nullable ?? true
})

function hasColumnToken(colList: string, colNameUpper: string): boolean {
  if (!colList || !colNameUpper) return false
  return colList
    .split(',')
    .map((s) => s.trim().replace(/^"|"$/g, '').toUpperCase())
    .includes(colNameUpper)
}

async function loadColumnRefs() {
  matchingConstraints.value = []
  matchingIndexes.value = []
  refError.value = ''
  if (!props.open || !props.column || !resolvedTable.value || !isWailsRuntime()) {
    return
  }

  const mySeq = ++fetchSeq
  loadingRefs.value = true
  const colUpper = props.column.name.trim().toUpperCase()
  try {
    const [cons, idxs] = await Promise.all([
      azurApi.listTableConstraints(props.tabId, resolvedOwner.value, resolvedTable.value),
      azurApi.listTableIndexes(props.tabId, resolvedOwner.value, resolvedTable.value)
    ])
    if (mySeq !== fetchSeq) return
    matchingConstraints.value = cons.filter((c) => hasColumnToken(c.columns, colUpper))
    matchingIndexes.value = idxs.filter((ix) => hasColumnToken(ix.columns, colUpper))
  } catch (e) {
    if (mySeq !== fetchSeq) return
    const msg = e instanceof Error ? e.message : String(e)
    refError.value = msg
    azurApi.logClientEvent('WARN', 'GRID', 'Load column constraints/indexes failed', msg).catch(() => {})
  } finally {
    if (mySeq === fetchSeq) {
      loadingRefs.value = false
    }
  }
}

watch(
  () => [props.open, props.column?.name, resolvedOwner.value, resolvedTable.value] as const,
  ([isOpen]) => {
    if (isOpen) {
      loadColumnRefs()
    } else {
      fetchSeq++
      loadingRefs.value = false
    }
  },
  { immediate: true }
)

function onKeyDown(e: KeyboardEvent) {
  if (props.open && e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown, true))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown, true))

async function copyTextValue(val: string, label: string) {
  if (!val) return
  try {
    await navigator.clipboard.writeText(val)
    toast.success(`${label} copied.`)
  } catch (e) {
    toast.error('Copy failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function copyAllMetadata() {
  if (!props.column) return
  const lines: string[] = []
  lines.push(`Column: ${props.column.name}`)
  if (qualifiedSource.value) lines.push(`Table: ${qualifiedSource.value}`)
  lines.push(
    `Position: ${props.dictMeta?.columnId ? `Table #${props.dictMeta.columnId} / ` : ''}Grid #${props.columnIndex + 1} of ${props.totalColumns}`
  )
  lines.push(`Data Type: ${displayType.value}${typeBreakdown.value ? ` (${typeBreakdown.value})` : ''}`)
  lines.push(`Nullable: ${isNullable.value ? 'NULL (Nullable)' : 'NOT NULL (Mandatory)'}`)
  const attrs: string[] = []
  if (props.dictMeta?.isPk) attrs.push('PK')
  if (props.dictMeta?.isFk) attrs.push('FK')
  if (props.dictMeta?.isUnique) attrs.push('UNIQUE')
  if (props.dictMeta?.isIndexed) attrs.push('INDEXED')
  if (props.column.isLob) attrs.push('LOB')
  if (props.column.isRowId) attrs.push('ROWID')
  if (attrs.length > 0) lines.push(`Attributes: ${attrs.join(', ')}`)
  if (props.dictMeta?.dataDefault) lines.push(`Default: ${props.dictMeta.dataDefault}`)
  if (props.dictMeta?.comments) lines.push(`Comment: ${props.dictMeta.comments}`)
  if (matchingConstraints.value.length > 0) {
    lines.push(
      `Constraints: ${matchingConstraints.value.map((c) => `${c.constraintName}(${c.constraintType})`).join(', ')}`
    )
  }
  if (matchingIndexes.value.length > 0) {
    lines.push(`Indexes: ${matchingIndexes.value.map((i) => `${i.indexName}(${i.uniqueness})`).join(', ')}`)
  }
  copyTextValue(lines.join('\n'), 'Column metadata')
}
</script>

<template>
  <div v-if="open && column" class="modal-backdrop" @mousedown.self="emit('close')">
    <div v-draggable-modal class="modal-box mono-root">
      <div class="modal-hdr">
        <span>Column Details — <span class="mono">{{ column.name }}</span></span>
        <button class="hdr-close" title="Close (Esc)" @click="emit('close')">×</button>
      </div>

      <div class="modal-body">
        <!-- 1. Column Metadata -->
        <div class="sec">
          <div class="sec-title">Column Metadata</div>
          <div class="kv-grid">
            <div class="kv-k">Name</div>
            <div class="kv-v row-flex">
              <span class="mono strong">{{ column.name }}</span>
              <button class="mini-btn" @click="copyTextValue(column.name, 'Column name')">Copy</button>
            </div>

            <div class="kv-k">Source Table</div>
            <div class="kv-v">
              <button
                v-if="qualifiedSource"
                class="link-btn mono"
                title="Open Table Inspector"
                @click="emit('open-table-inspector')"
              >
                {{ qualifiedSource }} ↗
              </button>
              <span v-else class="muted">Expression / Multi-table query (no single dictionary source)</span>
            </div>

            <div class="kv-k">Position</div>
            <div class="kv-v mono">
              <template v-if="dictMeta?.columnId">Table #{{ dictMeta.columnId }} • </template>
              Grid #{{ columnIndex + 1 }} of {{ totalColumns }}
            </div>

            <div class="kv-k">Data Type</div>
            <div class="kv-v mono">
              <span class="strong">{{ displayType }}</span>
              <span v-if="typeBreakdown" class="muted"> ({{ typeBreakdown }})</span>
            </div>

            <div class="kv-k">Nullability</div>
            <div class="kv-v">
              <span class="badge" :class="isNullable ? 'b-null' : 'b-mand'">
                {{ isNullable ? 'NULL (Nullable)' : 'NOT NULL (Mandatory)' }}
              </span>
            </div>

            <div class="kv-k">Attributes</div>
            <div class="kv-v badges-wrap">
              <span v-if="dictMeta?.isPk" class="badge b-pk">PK</span>
              <span v-if="dictMeta?.isFk" class="badge b-fk">FK</span>
              <span v-if="dictMeta?.isUnique" class="badge b-uk">UNIQUE</span>
              <span v-if="dictMeta?.isIndexed" class="badge b-idx">INDEXED</span>
              <span v-if="column.isLob" class="badge b-lob">{{ column.isBinary ? 'BLOB / BINARY' : 'LOB' }}</span>
              <span v-if="column.isRowId" class="badge b-rid">ROWID</span>
              <span
                v-if="!dictMeta?.isPk && !dictMeta?.isFk && !dictMeta?.isUnique && !dictMeta?.isIndexed && !column.isLob && !column.isRowId"
                class="muted"
              >
                None
              </span>
            </div>

            <div class="kv-k">Default Value</div>
            <div class="kv-v">
              <pre v-if="dictMeta?.dataDefault" class="code-box mono">{{ dictMeta.dataDefault }}</pre>
              <span v-else class="muted">—</span>
            </div>

            <div class="kv-k">Comment</div>
            <div class="kv-v">
              <div v-if="dictMeta?.comments" class="cmt-wrap">
                <pre class="code-box">{{ dictMeta.comments }}</pre>
                <button class="mini-btn" @click="copyTextValue(dictMeta.comments || '', 'Comment')">Copy Comment</button>
              </div>
              <span v-else class="muted">—</span>
            </div>
          </div>
        </div>

        <!-- 2. Constraints & Indexes on Column -->
        <div class="sec">
          <div class="sec-title">
            Constraints &amp; Indexes on Column
            <span v-if="loadingRefs" class="muted"> (Loading...)</span>
          </div>

          <div v-if="!qualifiedSource" class="empty-msg">
            Constraints &amp; indexes are available for single-table queries.
          </div>
          <div v-else-if="refError" class="err-msg">{{ refError }}</div>
          <template v-else>
            <div class="sub-lbl">Constraints ({{ matchingConstraints.length }})</div>
            <table v-if="matchingConstraints.length > 0" class="ref-tbl mono">
              <thead>
                <tr>
                  <th>Name</th>
                  <th style="width: 44px">Type</th>
                  <th>Columns</th>
                  <th>Condition</th>
                  <th style="width: 76px">Status</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in matchingConstraints" :key="c.constraintName">
                  <td>{{ c.constraintName }}</td>
                  <td class="ctr">{{ c.constraintType }}</td>
                  <td>{{ c.columns }}</td>
                  <td>{{ c.searchCond || '—' }}</td>
                  <td>{{ c.status }}</td>
                </tr>
              </tbody>
            </table>
            <div v-else-if="!loadingRefs" class="empty-msg">No constraints reference this column.</div>

            <div class="sub-lbl" style="margin-top: 8px">Indexes ({{ matchingIndexes.length }})</div>
            <table v-if="matchingIndexes.length > 0" class="ref-tbl mono">
              <thead>
                <tr>
                  <th>Index Name</th>
                  <th style="width: 96px">Uniqueness</th>
                  <th>Columns</th>
                  <th style="width: 76px">Status</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="ix in matchingIndexes" :key="ix.indexName">
                  <td>{{ ix.indexName }}</td>
                  <td>{{ ix.uniqueness }}</td>
                  <td>{{ ix.columns }}</td>
                  <td>{{ ix.status }}</td>
                </tr>
              </tbody>
            </table>
            <div v-else-if="!loadingRefs" class="empty-msg">No indexes include this column.</div>
          </template>
        </div>

        <!-- 3. Loaded Grid Statistics & Active Cell -->
        <div class="sec">
          <div class="sec-title">Loaded Grid Statistics &amp; Active Cell</div>
          <div v-if="stats && stats.totalRows > 0" class="stats-wrap">
            <div class="stats-pills mono">
              <span>Rows: <strong>{{ stats.totalRows }}</strong></span>
              <span>Non-Null: <strong>{{ stats.nonNull }}</strong></span>
              <span>Null: <strong>{{ stats.nulls }}</strong></span>
              <span>Distinct: <strong>{{ stats.distinct }}</strong></span>
              <template v-if="stats.numericCount > 0">
                <span>Min: <strong>{{ stats.min.toLocaleString() }}</strong></span>
                <span>Max: <strong>{{ stats.max.toLocaleString() }}</strong></span>
                <span>Sum: <strong>{{ stats.sum.toLocaleString() }}</strong></span>
                <span>Avg: <strong>{{ stats.avg.toFixed(2) }}</strong></span>
              </template>
              <template v-else-if="stats.nonNull > 0">
                <span>Min Len: <strong>{{ stats.minLen }}</strong></span>
                <span>Max Len: <strong>{{ stats.maxLen }}</strong></span>
              </template>
            </div>

            <div v-if="stats.topValues.length > 0" class="top-vals">
              <div class="sub-lbl">Top Values (Loaded Rows)</div>
              <div class="top-list mono">
                <div v-for="(tv, i) in stats.topValues" :key="i" class="top-row">
                  <span class="tv-val" :title="tv.value">{{ tv.value === '' ? '(empty string)' : tv.value }}</span>
                  <span class="tv-cnt">{{ tv.count }}</span>
                </div>
              </div>
            </div>
          </div>
          <div v-else class="empty-msg">No loaded rows to summarize.</div>

          <div v-if="currentCell" class="active-cell-box">
            <div class="sub-lbl">Active Cell Value</div>
            <div v-if="currentCell.isNull" class="muted mono">{NULL}</div>
            <pre v-else class="code-box mono">{{ currentCell.text === '' ? '(empty string)' : currentCell.text }}</pre>
          </div>
        </div>
      </div>

      <div class="modal-ftr">
        <button @click="copyAllMetadata">Copy Metadata</button>
        <button v-if="qualifiedSource" @click="emit('open-table-inspector')">Open Table Inspector ↗</button>
        <div class="spacer"></div>
        <button class="primary" @click="emit('close')">Close</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.38);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 80;
}
.modal-box {
  width: 680px;
  max-width: calc(100vw - 32px);
  max-height: calc(100vh - 48px);
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.3);
  display: flex;
  flex-direction: column;
  color: var(--text-primary);
}
.modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  background: var(--sb-bg);
  color: #ffffff;
  border-bottom: 1px solid var(--sb-border);
  font-weight: 600;
  font-size: 12px;
}
.hdr-close {
  background: transparent;
  border: none;
  color: var(--sb-text);
  font-size: 15px;
  line-height: 1;
  padding: 0 4px;
  cursor: pointer;
}
.hdr-close:hover {
  color: #ffffff;
}
.modal-body {
  flex: 1;
  overflow: auto;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sec {
  border: 1px solid var(--border-color);
  background: var(--bg-subbar);
  padding: 8px 10px;
}
.sec-title {
  font-size: 11.5px;
  font-weight: 700;
  color: var(--accent);
  margin-bottom: 7px;
  padding-bottom: 4px;
  border-bottom: 1px solid var(--border-color);
}
.kv-grid {
  display: grid;
  grid-template-columns: 116px 1fr;
  gap: 5px 10px;
  align-items: start;
  font-size: 11.5px;
}
.kv-k {
  color: var(--text-muted);
  font-weight: 600;
  padding-top: 1px;
}
.kv-v {
  min-width: 0;
  word-break: break-word;
}
.row-flex {
  display: flex;
  align-items: center;
  gap: 8px;
}
.strong {
  font-weight: 700;
}
.muted {
  color: var(--text-muted);
}
.link-btn {
  padding: 1px 6px;
  height: 20px;
  font-size: 11px;
  background: var(--bg-surface);
  color: var(--accent);
  border: 1px solid var(--border-color);
  border-radius: 2px;
}
.link-btn:hover {
  border-color: var(--accent);
  background: var(--bg-selected);
}
.mini-btn {
  height: 18px;
  padding: 0 6px;
  font-size: 10.5px;
}
.badges-wrap {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.badge {
  display: inline-block;
  padding: 1px 6px;
  font-size: 10px;
  font-weight: 700;
  border-radius: 2px;
  border: 1px solid transparent;
}
.b-mand {
  background: var(--env-prd-bg);
  color: var(--env-prd-fg);
  border-color: var(--env-prd-fg);
}
.b-null {
  background: var(--bg-subtle);
  color: var(--text-muted);
  border-color: var(--border-color);
}
.b-pk {
  background: var(--env-qas-bg);
  color: var(--env-qas-fg);
  border-color: var(--env-qas-fg);
}
.b-fk,
.b-uk {
  background: var(--bg-selected);
  color: var(--accent);
  border-color: var(--accent);
}
.b-idx {
  background: var(--env-dev-bg);
  color: var(--env-dev-fg);
  border-color: var(--env-dev-fg);
}
.b-lob,
.b-rid {
  background: var(--bg-subtle);
  color: var(--text-primary);
  border-color: var(--border-color);
}
.cmt-wrap {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
}
.code-box {
  margin: 0;
  width: 100%;
  max-height: 96px;
  overflow: auto;
  padding: 4px 6px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  font-size: 11px;
  white-space: pre-wrap;
  word-break: break-word;
}
.sub-lbl {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
  margin-bottom: 4px;
}
.ref-tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
  background: var(--bg-surface);
}
.ref-tbl th,
.ref-tbl td {
  border: 1px solid var(--border-color);
  padding: 2px 6px;
  text-align: left;
}
.ref-tbl th {
  background: var(--bg-chrome);
  font-weight: 600;
}
.ref-tbl td.ctr {
  text-align: center;
}
.empty-msg {
  font-size: 11px;
  color: var(--text-muted);
}
.err-msg {
  font-size: 11px;
  color: var(--danger);
}
.stats-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 12px;
  font-size: 11px;
  padding: 4px 6px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
}
.top-vals {
  margin-top: 8px;
}
.top-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  padding: 4px 6px;
  font-size: 11px;
}
.top-row {
  display: flex;
  justify-content: space-between;
  gap: 10px;
}
.tv-val {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tv-cnt {
  flex-shrink: 0;
  color: var(--accent);
  font-weight: 600;
}
.active-cell-box {
  margin-top: 8px;
}
.modal-ftr {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
.spacer {
  flex: 1;
}
</style>
