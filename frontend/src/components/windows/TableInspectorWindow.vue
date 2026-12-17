<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type ColumnDetail,
  type ConstraintDetail,
  type IndexDetail,
  type ObjectItem
} from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useBrowserStore } from '../../stores/browserStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useProgramStore } from '../../stores/programStore'
import { useToastStore } from '../../stores/toastStore'
import { useDialogStore } from '../../stores/dialogStore'
import MonacoSqlEditor from '../editor/MonacoSqlEditor.vue'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const browser = useBrowserStore()
const workspace = useWorkspaceStore()
const prog = useProgramStore()
const toast = useToastStore()
const dialog = useDialogStore()

type SubTab = 'columns' | 'indexes' | 'constraints' | 'triggers' | 'ddl'

interface EditableColumnRow {
  isNew: boolean
  origName: string
  origDataType: string
  origNullable: boolean
  origDataDefault: string
  origComments: string
  columnName: string
  dataType: string
  nullable: boolean
  isPk: boolean
  dataDefault: string
  comments: string
  dropped: boolean
}

const activeSubTab = ref<SubTab>('columns')
const loading = ref(false)
const applying = ref(false)
const errMsg = ref('')
const showSqlPreview = ref(false)

const origTableComment = ref('')
const tableComment = ref('')
const colRows = ref<EditableColumnRow[]>([])
const indexes = ref<IndexDetail[]>([])
const constraints = ref<ConstraintDetail[]>([])
const triggers = ref<ObjectItem[]>([])
const ddlText = ref('')

const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)
const connected = computed(() => tabObj.value?.session?.status === 'connected')
const target = computed(() => browser.tableInspectorMap[props.tabId] ?? null)
const isTableEditable = computed(() => target.value?.objectType === 'TABLE')

const qualifiedTarget = computed(() => {
  if (!target.value) return ''
  return target.value.owner ? `${target.value.owner}.${target.value.objectName}` : target.value.objectName
})

function quoteId(id: string): string {
  return `"${id.trim().replace(/"/g, '""')}"`
}

function qualifiedQuoted(): string {
  if (!target.value) return ''
  const o = target.value.owner.trim()
  const t = target.value.objectName.trim()
  return o ? `${quoteId(o)}.${quoteId(t)}` : quoteId(t)
}

function sqlLiteral(val: string): string {
  return `'${val.replace(/'/g, "''")}'`
}

function mapColumns(cols: ColumnDetail[]): EditableColumnRow[] {
  return cols.map((c) => ({
    isNew: false,
    origName: c.columnName,
    origDataType: c.dataType,
    origNullable: c.nullable,
    origDataDefault: c.dataDefault || '',
    origComments: c.comments || '',
    columnName: c.columnName,
    dataType: c.dataType,
    nullable: c.nullable,
    isPk: c.isPk,
    dataDefault: c.dataDefault || '',
    comments: c.comments || '',
    dropped: false
  }))
}

async function loadAll() {
  const tgt = target.value
  if (!tgt || !connected.value || !isWailsRuntime()) return
  loading.value = true
  errMsg.value = ''
  try {
    const [cols, idxList, conList, trgList, tblCmt, ddl] = await Promise.all([
      azurApi.listTableColumns(props.tabId, tgt.owner, tgt.objectName),
      azurApi.listTableIndexes(props.tabId, tgt.owner, tgt.objectName),
      azurApi.listTableConstraints(props.tabId, tgt.owner, tgt.objectName),
      azurApi.listTableTriggers(props.tabId, tgt.owner, tgt.objectName),
      azurApi.getTableComment(props.tabId, tgt.owner, tgt.objectName).catch(() => ''),
      azurApi.getObjectDDL(props.tabId, tgt.owner, tgt.objectType, tgt.objectName).catch((e) => `-- ${String(e)}`)
    ])
    colRows.value = mapColumns(cols)
    indexes.value = idxList
    constraints.value = conList
    triggers.value = trgList
    origTableComment.value = tblCmt || ''
    tableComment.value = tblCmt || ''
    ddlText.value = ddl
  } catch (e) {
    errMsg.value = e instanceof Error ? e.message : String(e)
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.tabId, connected.value, target.value?.owner, target.value?.objectName] as const,
  ([, isConn, own, obj]) => {
    if (isConn && own && obj) {
      loadAll()
    }
  },
  { immediate: true }
)

function addNewColumn() {
  if (!isTableEditable.value) return
  colRows.value.push({
    isNew: true,
    origName: '',
    origDataType: '',
    origNullable: true,
    origDataDefault: '',
    origComments: '',
    columnName: `NEW_COL_${colRows.value.length + 1}`,
    dataType: 'VARCHAR2(100)',
    nullable: true,
    isPk: false,
    dataDefault: '',
    comments: '',
    dropped: false
  })
}

function removeOrToggleDrop(row: EditableColumnRow, idx: number) {
  if (row.isNew) {
    colRows.value.splice(idx, 1)
  } else {
    row.dropped = !row.dropped
  }
}

const pendingDDLStatements = computed<string[]>(() => {
  if (!target.value || !isTableEditable.value) return []
  const tbl = qualifiedQuoted()
  const stmts: string[] = []

  if (tableComment.value.trim() !== origTableComment.value.trim()) {
    stmts.push(`COMMENT ON TABLE ${tbl} IS ${sqlLiteral(tableComment.value.trim())}`)
  }

  for (const r of colRows.value) {
    const colName = r.columnName.trim().toUpperCase()
    if (!colName) continue

    if (r.isNew) {
      if (!r.dataType.trim()) continue
      let clause = `${quoteId(colName)} ${r.dataType.trim()}`
      if (r.dataDefault.trim()) clause += ` DEFAULT ${r.dataDefault.trim()}`
      if (!r.nullable) clause += ' NOT NULL'
      stmts.push(`ALTER TABLE ${tbl} ADD (${clause})`)
      if (r.comments.trim()) {
        stmts.push(`COMMENT ON COLUMN ${tbl}.${quoteId(colName)} IS ${sqlLiteral(r.comments.trim())}`)
      }
      continue
    }

    if (r.dropped) {
      stmts.push(`ALTER TABLE ${tbl} DROP COLUMN ${quoteId(r.origName)}`)
      continue
    }

    if (colName !== r.origName) {
      stmts.push(`ALTER TABLE ${tbl} RENAME COLUMN ${quoteId(r.origName)} TO ${quoteId(colName)}`)
    }

    const typeChanged = r.dataType.trim().toUpperCase() !== r.origDataType.trim().toUpperCase()
    const defChanged = r.dataDefault.trim() !== r.origDataDefault.trim()
    const nullChanged = r.nullable !== r.origNullable
    if (typeChanged || defChanged || nullChanged) {
      const parts: string[] = [quoteId(colName), r.dataType.trim() || r.origDataType]
      if (defChanged) {
        parts.push(r.dataDefault.trim() ? `DEFAULT ${r.dataDefault.trim()}` : 'DEFAULT NULL')
      }
      if (nullChanged) {
        parts.push(r.nullable ? 'NULL' : 'NOT NULL')
      }
      stmts.push(`ALTER TABLE ${tbl} MODIFY (${parts.join(' ')})`)
    }

    if (r.comments.trim() !== r.origComments.trim()) {
      stmts.push(`COMMENT ON COLUMN ${tbl}.${quoteId(colName)} IS ${sqlLiteral(r.comments.trim())}`)
    }
  }
  return stmts
})

const previewDDLText = computed(() => {
  if (pendingDDLStatements.value.length === 0) return '-- No pending structural or comment changes.'
  return pendingDDLStatements.value.map((s) => s + ';').join('\n')
})

function discardChanges() {
  loadAll()
  showSqlPreview.value = false
}

async function applyDDLChanges() {
  const stmts = pendingDDLStatements.value
  if (stmts.length === 0 || applying.value) return
  const isPrd = tabObj.value?.session?.envTag === 'PRD'
  const ok = await dialog.confirm({
    title: isPrd ? 'Confirm DDL on PRD' : 'Apply Table Changes',
    message: `Execute ${stmts.length} DDL statement(s) on ${qualifiedTarget.value}?${isPrd ? '\n\nWARNING: Target is PRD and DDL commits automatically.' : ''}`,
    confirmLabel: `Execute (${stmts.length})`,
    tone: isPrd ? 'danger' : 'warn'
  })
  if (!ok) return

  applying.value = true
  try {
    await azurApi.executeDDLStatements(props.tabId, stmts)
    toast.success(`Applied ${stmts.length} DDL statement(s) to ${qualifiedTarget.value}.`)
    showSqlPreview.value = false
    await loadAll()
    prog.refreshAssistCache(props.tabId).catch(() => {})
  } catch (e) {
    toast.error(e instanceof Error ? e.message : String(e))
  } finally {
    applying.value = false
  }
}

function queryData() {
  if (!target.value) return
  workspace.openSqlInNewTab(
    target.value.objectName,
    `SELECT t.*, t.rowid\n  FROM ${qualifiedTarget.value} t\n WHERE ROWNUM <= 200;`,
    true
  )
}

function editData() {
  if (!target.value) return
  workspace.openSqlInNewTab(
    `Edit: ${target.value.objectName}`,
    `SELECT t.*\n  FROM ${qualifiedTarget.value} t\n FOR UPDATE;`,
    true
  )
}

async function copyDDL() {
  try {
    await navigator.clipboard.writeText(ddlText.value)
    toast.success('DDL copied to clipboard.')
  } catch (e) {
    toast.error('Copy DDL failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function openDDLInSql() {
  if (!target.value) return
  workspace.openSqlInNewTab(`DDL: ${target.value.objectName}`, ddlText.value + '\n', false)
}
</script>

<template>
  <div class="tbl-win">
    <!-- Compact Object Header Bar -->
    <div class="tbl-hdr">
      <span class="obj-badge" :class="isTableEditable ? 'b-tbl' : 'b-vw'">{{ target?.objectType || 'TABLE' }}</span>
      <span class="obj-title mono">{{ qualifiedTarget }}</span>
      <span v-if="loading" class="muted">Loading...</span>
      <span v-if="errMsg" class="err-txt">{{ errMsg }}</span>
      <div class="spacer"></div>
      <button @click="queryData">Query Data</button>
      <button v-if="isTableEditable" @click="editData">Edit Data</button>
      <button :disabled="loading" @click="loadAll">Refresh</button>
    </div>

    <!-- Sub-Tabs -->
    <div class="sub-tabs">
      <button :class="{ active: activeSubTab === 'columns' }" @click="activeSubTab = 'columns'">
        Columns ({{ colRows.length }})
      </button>
      <button :class="{ active: activeSubTab === 'indexes' }" @click="activeSubTab = 'indexes'">
        Indexes ({{ indexes.length }})
      </button>
      <button :class="{ active: activeSubTab === 'constraints' }" @click="activeSubTab = 'constraints'">
        Constraints ({{ constraints.length }})
      </button>
      <button :class="{ active: activeSubTab === 'triggers' }" @click="activeSubTab = 'triggers'">
        Triggers ({{ triggers.length }})
      </button>
      <button :class="{ active: activeSubTab === 'ddl' }" @click="activeSubTab = 'ddl'">DDL</button>
    </div>

    <!-- Body -->
    <div class="tbl-body">
      <!-- 1. Columns & Table Alteration -->
      <template v-if="activeSubTab === 'columns'">
        <div v-if="isTableEditable" class="col-toolbar">
          <button @click="addNewColumn">+ Add Column</button>
          <button
            :class="{ primary: showSqlPreview }"
            :disabled="pendingDDLStatements.length === 0 && !showSqlPreview"
            @click="showSqlPreview = !showSqlPreview"
          >
            View SQL ({{ pendingDDLStatements.length }})
          </button>
          <button
            class="primary"
            :disabled="pendingDDLStatements.length === 0 || applying"
            @click="applyDDLChanges"
          >
            {{ applying ? 'Applying...' : `Apply (${pendingDDLStatements.length})` }}
          </button>
          <button v-if="pendingDDLStatements.length > 0" @click="discardChanges">Discard</button>

          <div class="cmt-box">
            <label>Table Comment:</label>
            <input v-model="tableComment" placeholder="Optional table comment..." />
          </div>
        </div>

        <pre v-if="showSqlPreview && isTableEditable" class="sql-preview mono">{{ previewDDLText }}</pre>

        <div class="grid-scroll">
          <table class="meta-tbl mono">
            <thead>
              <tr>
                <th style="width: 34px">#</th>
                <th style="width: 170px">Column Name</th>
                <th style="width: 155px">Data Type</th>
                <th style="width: 62px">Null</th>
                <th style="width: 44px">PK</th>
                <th style="width: 130px">Default</th>
                <th>Comments</th>
                <th v-if="isTableEditable" style="width: 58px">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(row, idx) in colRows"
                :key="idx"
                :class="{ 'row-new': row.isNew, 'row-drop': row.dropped }"
              >
                <td class="num">{{ idx + 1 }}</td>
                <td>
                  <input v-if="isTableEditable && !row.dropped" v-model="row.columnName" class="cell-in mono" />
                  <span v-else>{{ row.columnName }}</span>
                </td>
                <td>
                  <input v-if="isTableEditable && !row.dropped" v-model="row.dataType" class="cell-in mono" />
                  <span v-else>{{ row.dataType }}</span>
                </td>
                <td class="ctr">
                  <input v-model="row.nullable" type="checkbox" :disabled="!isTableEditable || row.dropped" />
                </td>
                <td class="ctr"><span v-if="row.isPk" class="pk-badge">PK</span></td>
                <td>
                  <input
                    v-if="isTableEditable && !row.dropped"
                    v-model="row.dataDefault"
                    class="cell-in mono"
                    placeholder=""
                  />
                  <span v-else>{{ row.dataDefault }}</span>
                </td>
                <td>
                  <input
                    v-if="isTableEditable && !row.dropped"
                    v-model="row.comments"
                    class="cell-in"
                    placeholder="Comment..."
                  />
                  <span v-else>{{ row.comments }}</span>
                </td>
                <td v-if="isTableEditable" class="ctr">
                  <button class="mini-btn" @click="removeOrToggleDrop(row, idx)">
                    {{ row.isNew ? 'Remove' : row.dropped ? 'Undo' : 'Drop' }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 2. Indexes -->
      <template v-else-if="activeSubTab === 'indexes'">
        <div class="grid-scroll">
          <table class="meta-tbl mono">
            <thead>
              <tr>
                <th>Index Name</th>
                <th style="width: 110px">Uniqueness</th>
                <th>Columns</th>
                <th style="width: 90px">Status</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="ix in indexes" :key="ix.indexName">
                <td>{{ ix.indexName }}</td>
                <td>{{ ix.uniqueness }}</td>
                <td>{{ ix.columns }}</td>
                <td>{{ ix.status }}</td>
              </tr>
              <tr v-if="indexes.length === 0">
                <td colspan="4" class="empty-td">No indexes found.</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 3. Constraints -->
      <template v-else-if="activeSubTab === 'constraints'">
        <div class="grid-scroll">
          <table class="meta-tbl mono">
            <thead>
              <tr>
                <th>Constraint Name</th>
                <th style="width: 60px">Type</th>
                <th>Columns</th>
                <th>Search Condition</th>
                <th style="width: 90px">Status</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="cn in constraints" :key="cn.constraintName">
                <td>{{ cn.constraintName }}</td>
                <td class="ctr">{{ cn.constraintType }}</td>
                <td>{{ cn.columns }}</td>
                <td>{{ cn.searchCond }}</td>
                <td>{{ cn.status }}</td>
              </tr>
              <tr v-if="constraints.length === 0">
                <td colspan="5" class="empty-td">No constraints found.</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 4. Triggers -->
      <template v-else-if="activeSubTab === 'triggers'">
        <div class="grid-scroll">
          <table class="meta-tbl mono">
            <thead>
              <tr>
                <th style="width: 130px">Owner</th>
                <th>Trigger Name</th>
                <th style="width: 90px">Status</th>
                <th style="width: 110px">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="tr in triggers" :key="tr.owner + '.' + tr.objectName">
                <td>{{ tr.owner }}</td>
                <td>{{ tr.objectName }}</td>
                <td>{{ tr.status }}</td>
                <td>
                  <button class="mini-btn" @click="prog.openDbObject(tr.owner, 'TRIGGER', tr.objectName)">
                    Open Source
                  </button>
                </td>
              </tr>
              <tr v-if="triggers.length === 0">
                <td colspan="4" class="empty-td">No triggers attached to this table.</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 5. DDL -->
      <template v-else>
        <div class="ddl-bar">
          <button @click="copyDDL">Copy DDL</button>
          <button @click="openDDLInSql">Open in SQL Window</button>
        </div>
        <div class="ddl-ed">
          <MonacoSqlEditor v-model="ddlText" :theme="connStore.settings.theme" :read-only="true" :tab-id="tabId" />
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.tbl-win {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: var(--bg-surface);
}
.tbl-hdr {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.obj-badge {
  font-size: 10px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 2px;
}
.b-tbl {
  background: var(--accent);
  color: #ffffff;
}
.b-vw {
  background: var(--env-qas-bg);
  color: var(--env-qas-fg);
  border: 1px solid var(--env-qas-fg);
}
.obj-title {
  font-weight: 700;
  font-size: 12.5px;
}
.muted {
  color: var(--text-muted);
  font-size: 11px;
}
.err-txt {
  color: var(--danger);
  font-size: 11px;
}
.spacer {
  flex: 1;
}
.sub-tabs {
  display: flex;
  gap: 2px;
  padding: 4px 8px 0;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.sub-tabs button {
  height: 22px;
  padding: 0 10px;
  background: var(--bg-subtle);
  border-bottom: none;
  border-radius: 2px 2px 0 0;
  font-size: 11px;
}
.sub-tabs button.active {
  background: var(--bg-surface);
  font-weight: 700;
  border-top: 2px solid var(--accent);
}
.tbl-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.col-toolbar,
.ddl-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 8px;
  background: var(--bg-subbar);
  border-bottom: 1px solid var(--border-color);
  flex-wrap: wrap;
}
.cmt-box {
  flex: 1;
  min-width: 220px;
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
}
.cmt-box input {
  flex: 1;
}
.sql-preview {
  margin: 0;
  padding: 6px 10px;
  max-height: 120px;
  overflow: auto;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-size: 11px;
  color: var(--text-primary);
}
.grid-scroll {
  flex: 1;
  overflow: auto;
}
.meta-tbl {
  width: 100%;
  border-collapse: collapse;
  font-size: 11.5px;
}
.meta-tbl th,
.meta-tbl td {
  border: 1px solid var(--border-color);
  padding: 2px 5px;
  text-align: left;
}
.meta-tbl th {
  position: sticky;
  top: 0;
  background: var(--bg-chrome);
  font-weight: 600;
  z-index: 2;
}
.meta-tbl td.num,
.meta-tbl td.ctr {
  text-align: center;
}
.cell-in {
  width: 100%;
  height: 20px;
  border: 1px solid transparent;
  background: transparent;
  padding: 0 3px;
  font-size: 11.5px;
}
.cell-in:focus {
  border-color: var(--accent);
  background: var(--bg-surface);
}
.pk-badge {
  font-size: 10px;
  font-weight: 700;
  color: var(--env-qas-fg);
}
.row-new td {
  background: var(--env-dev-bg);
}
.row-drop td {
  background: var(--env-prd-bg);
  text-decoration: line-through;
  opacity: 0.7;
}
.mini-btn {
  height: 19px;
  padding: 0 6px;
  font-size: 10.5px;
}
.empty-td {
  text-align: center !important;
  color: var(--text-muted);
  padding: 16px !important;
}
.ddl-ed {
  flex: 1;
  min-height: 0;
}
</style>
