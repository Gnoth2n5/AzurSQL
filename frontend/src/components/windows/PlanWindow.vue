<script setup lang="ts">
import { computed, ref } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useProgramStore } from '../../stores/programStore'
import { useTestStore } from '../../stores/testStore'
import type { PlanNode } from '../../api/azursql'
import MonacoSqlEditor from '../editor/MonacoSqlEditor.vue'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const prog = useProgramStore()
const testStore = useTestStore()

const st = computed(() => testStore.ensurePlanState(props.tabId))
const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)

const sqlCollapsed = ref(false)
const snapName = ref('')

const childCountMap = computed(() => {
  const map: Record<number, number> = {}
  const nodes = st.value.plan?.nodes ?? []
  for (const n of nodes) {
    if (n.parentId >= 0) {
      map[n.parentId] = (map[n.parentId] ?? 0) + 1
    }
  }
  return map
})

const visibleNodes = computed(() => {
  const nodes = st.value.plan?.nodes ?? []
  const hiddenAncestors = new Set<number>()
  const out: PlanNode[] = []
  for (const n of nodes) {
    if (hiddenAncestors.has(n.parentId)) {
      hiddenAncestors.add(n.id)
      continue
    }
    out.push(n)
    if (st.value.collapsedIds[n.id]) {
      hiddenAncestors.add(n.id)
    }
  }
  return out
})

function toggleCollapse(id: number) {
  st.value.collapsedIds[id] = !st.value.collapsedIds[id]
}

async function handleSaveSnapshot() {
  if (!st.value.plan) return
  const title = snapName.value.trim() || `Plan ${new Date().toLocaleTimeString()}`
  await testStore.savePlanSnapshot(props.tabId, title)
  snapName.value = ''
}

function fmtNum(v: number): string {
  if (!v) return ''
  return Math.round(v).toLocaleString()
}

const compareSnapshotObj = computed(() => st.value.snapshots.find((s) => s.id === st.value.compareSnapId) ?? null)
const costDelta = computed(() => {
  if (!st.value.plan || !compareSnapshotObj.value) return null
  return st.value.plan.totalCost - compareSnapshotObj.value.totalCost
})
</script>

<template>
  <div class="planwin">
    <div class="plan-toolbar">
      <button
        class="primary"
        :disabled="st.running || tabObj?.session?.status !== 'connected'"
        @click="testStore.runExplainPlan(tabId)"
      >
        {{ st.running ? 'Explaining...' : 'Explain (F5)' }}
      </button>
      <button @click="sqlCollapsed = !sqlCollapsed">{{ sqlCollapsed ? 'Show SQL' : 'Hide SQL' }}</button>

      <div class="sep"></div>

      <button :class="{ primary: st.viewMode === 'tree' }" @click="st.viewMode = 'tree'">Tree Table</button>
      <button :class="{ primary: st.viewMode === 'text' }" @click="st.viewMode = 'text'">DBMS_XPLAN Text</button>
      <button :class="{ primary: st.viewMode === 'compare' }" @click="st.viewMode = 'compare'">Compare Snapshots</button>

      <div class="sep"></div>

      <input v-model="snapName" placeholder="Snapshot label..." style="width: 130px" />
      <button :disabled="!st.plan" @click="handleSaveSnapshot">Save Snapshot</button>

      <select
        :value="st.compareSnapId"
        @change="(e) => testStore.selectCompareSnapshot(tabId, Number((e.target as HTMLSelectElement).value))"
      >
        <option :value="0">-- Compare vs Snapshot ({{ st.snapshots.length }}) --</option>
        <option v-for="s in st.snapshots" :key="s.id" :value="s.id">
          {{ s.name }} (Cost={{ Math.round(s.totalCost) }})
        </option>
      </select>
      <button
        v-if="st.compareSnapId > 0"
        class="danger"
        title="Delete selected snapshot"
        @click="testStore.deletePlanSnapshot(tabId, st.compareSnapId)"
      >
        Del Snap
      </button>

      <span v-if="st.plan" class="stat mono">
        Cost: <b>{{ fmtNum(st.plan.totalCost) || '0' }}</b> | {{ st.plan.elapsedMs }} ms
      </span>
    </div>

    <div v-if="!sqlCollapsed" class="sql-box">
      <MonacoSqlEditor
        v-model="st.sqlText"
        :theme="connStore.settings.theme"
        :tab-id="tabId"
        :profile-key="prog.profileKeyForTab(tabId)"
        :connected="tabObj?.session?.status === 'connected'"
        @execute="testStore.runExplainPlan(tabId)"
      />
    </div>

    <div v-if="st.errorText" class="err-bar mono">{{ st.errorText }}</div>

    <div v-if="st.plan && st.plan.warnings.length > 0" class="warn-bar">
      <strong>Full Table Scan Alert ({{ st.plan.warnings.length }}):</strong>
      <span v-for="(w, i) in st.plan.warnings" :key="i" class="warn-chip mono">{{ w }}</span>
    </div>

    <div class="plan-body">
      <!-- Tree Table -->
      <table v-if="st.viewMode === 'tree'" class="plan-table">
        <thead>
          <tr>
            <th style="width: 38px">ID</th>
            <th style="min-width: 240px">Operation</th>
            <th style="width: 120px">Options</th>
            <th style="width: 150px">Object Name</th>
            <th style="width: 72px; text-align: right">Cost</th>
            <th style="width: 78px; text-align: right">Rows</th>
            <th style="width: 78px; text-align: right">Bytes</th>
            <th style="width: 82px; text-align: right">CPU Cost</th>
            <th style="min-width: 190px">Access / Filter Predicates</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!st.plan || visibleNodes.length === 0">
            <td colspan="9" class="empty-td">
              {{ st.plan?.usedFallback ? 'PLAN_TABLE unavailable; switch to DBMS_XPLAN Text view.' : 'Press Explain (F5) to inspect query execution plan.' }}
            </td>
          </tr>
          <tr
            v-for="n in visibleNodes"
            :key="n.id"
            :class="{
              'fts-warn': n.fullTableScan && n.warningLevel === 'warn',
              'fts-high': n.fullTableScan && n.warningLevel === 'high'
            }"
          >
            <td class="mono">{{ n.id }}</td>
            <td class="mono op-cell">
              <span :style="{ paddingLeft: n.depth * 14 + 'px' }"></span>
              <button
                v-if="(childCountMap[n.id] ?? 0) > 0"
                class="caret-btn"
                @click="toggleCollapse(n.id)"
              >
                {{ st.collapsedIds[n.id] ? '+' : '-' }}
              </button>
              <span v-else class="caret-gap"></span>
              <span>{{ n.operation }}</span>
              <span v-if="n.fullTableScan" class="fts-badge">{{ n.warningLevel === 'high' ? 'HIGH FULL SCAN' : 'FULL SCAN' }}</span>
            </td>
            <td class="mono">{{ n.options }}</td>
            <td class="mono">{{ n.objectOwner ? n.objectOwner + '.' + n.objectName : n.objectName }}</td>
            <td class="mono num">{{ fmtNum(n.cost) }}</td>
            <td class="mono num">{{ fmtNum(n.cardinality) }}</td>
            <td class="mono num">{{ fmtNum(n.bytes) }}</td>
            <td class="mono num">{{ fmtNum(n.cpuCost) }}</td>
            <td class="mono pred-cell" :title="[n.accessPredicates, n.filterPredicates].filter(Boolean).join(' | ')">
              <span v-if="n.accessPredicates" class="pred-acc">A: {{ n.accessPredicates }}</span>
              <span v-if="n.filterPredicates" class="pred-flt">F: {{ n.filterPredicates }}</span>
            </td>
          </tr>
        </tbody>
      </table>

      <!-- DBMS_XPLAN Text -->
      <pre v-else-if="st.viewMode === 'text'" class="xplan-raw mono">{{ st.plan?.rawText || 'No DBMS_XPLAN output available.' }}</pre>

      <!-- Snapshot Comparison -->
      <div v-else class="cmp-wrap">
        <div v-if="!compareSnapshotObj" class="empty-td">
          Select a saved snapshot from the dropdown above to compare cost and plan steps side by side.
        </div>
        <template v-else>
          <div class="cmp-summary mono">
            <span>Current Cost: <b>{{ fmtNum(st.plan?.totalCost ?? 0) || 0 }}</b></span>
            <span>Snapshot "{{ compareSnapshotObj.name }}" Cost: <b>{{ fmtNum(compareSnapshotObj.totalCost) || 0 }}</b></span>
            <span v-if="costDelta !== null" :class="{ better: costDelta < 0, worse: costDelta > 0 }">
              Delta: {{ costDelta > 0 ? '+' : '' }}{{ Math.round(costDelta) }}
            </span>
          </div>
          <div class="cmp-cols">
            <div class="cmp-pane">
              <div class="cmp-hdr">Current Plan ({{ st.plan?.nodes.length ?? 0 }} steps)</div>
              <div v-for="n in st.plan?.nodes ?? []" :key="'cur-' + n.id" class="cmp-row mono">
                <span :style="{ paddingLeft: n.depth * 12 + 'px' }">{{ n.id }}: {{ n.operation }} {{ n.options }} {{ n.objectName }}</span>
                <span class="cost-tag">Cost={{ fmtNum(n.cost) || 0 }}</span>
              </div>
            </div>
            <div class="cmp-pane">
              <div class="cmp-hdr">Snapshot: {{ compareSnapshotObj.name }} ({{ st.compareNodes.length }} steps)</div>
              <div v-for="n in st.compareNodes" :key="'old-' + n.id" class="cmp-row mono">
                <span :style="{ paddingLeft: n.depth * 12 + 'px' }">{{ n.id }}: {{ n.operation }} {{ n.options }} {{ n.objectName }}</span>
                <span class="cost-tag">Cost={{ fmtNum(n.cost) || 0 }}</span>
              </div>
            </div>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.planwin {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.plan-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  padding: 4px 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.sep {
  width: 1px;
  height: 16px;
  background: var(--border-color);
}
.stat {
  margin-left: auto;
  font-size: 11px;
}
.sql-box {
  height: 120px;
  border-bottom: 1px solid var(--border-color);
}
.err-bar {
  padding: 4px 8px;
  background: var(--env-prd-bg);
  color: var(--danger);
  border-bottom: 1px solid var(--border-color);
}
.warn-bar {
  padding: 3px 8px;
  background: var(--env-qas-bg);
  color: var(--env-qas-fg);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 11px;
}
.warn-chip {
  padding: 0 4px;
  border: 1px solid currentColor;
  border-radius: 2px;
  font-size: 10px;
}
.plan-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--bg-surface);
}
.plan-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.plan-table th {
  position: sticky;
  top: 0;
  background: var(--bg-subtle);
  text-align: left;
  padding: 4px 6px;
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.plan-table td {
  padding: 3px 6px;
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.plan-table td.num {
  text-align: right;
}
.fts-warn {
  background: var(--env-qas-bg);
}
.fts-high {
  background: var(--env-prd-bg);
}
.op-cell {
  display: flex;
  align-items: center;
  gap: 4px;
}
.caret-btn {
  width: 15px;
  height: 15px;
  padding: 0;
  font-size: 10px;
  line-height: 13px;
}
.caret-gap {
  width: 15px;
  display: inline-block;
}
.fts-badge {
  margin-left: 6px;
  font-size: 10px;
  font-weight: 700;
  padding: 0 4px;
  border-radius: var(--radius-xs);
  background: var(--danger);
  color: var(--accent-text);
}
.pred-cell {
  max-width: 320px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pred-acc {
  color: var(--accent);
  margin-right: 6px;
}
.pred-flt {
  color: var(--text-muted);
}
.xplan-raw {
  margin: 0;
  padding: 8px;
  font-size: 12px;
  white-space: pre;
}
.cmp-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.cmp-summary {
  display: flex;
  gap: 16px;
  padding: 6px 8px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
}
.better {
  color: var(--env-dev-fg);
  font-weight: 700;
}
.worse {
  color: var(--danger);
  font-weight: 700;
}
.cmp-cols {
  flex: 1;
  display: grid;
  grid-template-columns: 1fr 1fr;
  min-height: 0;
}
.cmp-pane {
  overflow: auto;
  border-right: 1px solid var(--border-color);
}
.cmp-hdr {
  padding: 4px 8px;
  font-weight: 600;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.cmp-row {
  display: flex;
  justify-content: space-between;
  padding: 3px 8px;
  border-bottom: 1px dashed var(--border-color);
  font-size: 11px;
}
.cost-tag {
  color: var(--text-muted);
}
.empty-td {
  text-align: center;
  padding: 18px;
  color: var(--text-muted);
}
</style>
