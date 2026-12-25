<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useWorkspaceStore } from '../../stores/workspaceStore'
import { useToolsStore } from '../../stores/toolsStore'
import type { SearchHit } from '../../api/azursql'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const workspace = useWorkspaceStore()
const tools = useToolsStore()

const st = computed(() => tools.ensureSearchState(props.tabId))
const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)

const newPatternInput = ref('')
const presetNameInput = ref('')
const activeResTab = ref<'hits' | 'slow'>('hits')
const searchInputRef = ref<HTMLInputElement | null>(null)

function focusSearchInput() {
  if (connStore.activeTabId !== props.tabId) return
  void nextTick(() => {
    requestAnimationFrame(() => {
      if (connStore.activeTabId !== props.tabId) return
      if (document.querySelector('[role="dialog"]')) return
      searchInputRef.value?.focus()
    })
  })
}

onMounted(focusSearchInput)
watch(
  () => connStore.activeTabId,
  (activeId) => {
    if (activeId && activeId === props.tabId) focusSearchInput()
  }
)

function addCustomPattern() {
  const val = newPatternInput.value.trim().toUpperCase()
  if (!val) return
  if (!st.value.customPatterns.includes(val)) {
    st.value.customPatterns.push(val)
  }
  newPatternInput.value = ''
}

function removeCustomPattern(idx: number) {
  st.value.customPatterns.splice(idx, 1)
}

async function handleSavePreset() {
  const name = presetNameInput.value.trim()
  if (!name) return
  await tools.saveSearchPreset(props.tabId, name)
  presetNameInput.value = ''
}

function onSelectPreset(ev: Event) {
  const id = Number((ev.target as HTMLSelectElement).value)
  const p = tools.searchPresets.find((x) => x.id === id)
  if (p) tools.applySearchPreset(props.tabId, p)
}

function openHitInSqlTab(hit: SearchHit) {
  workspace.openSqlInNewTab(`Find: ${hit.tableName}.${hit.columnName}`, hit.sampleSql, true)
}

const pct = computed(() => {
  if (!st.value.total) return 0
  return Math.min(100, Math.round((st.value.scanned / st.value.total) * 100))
})
</script>

<template>
  <div class="qsearch-wrap">
    <div class="qs-panel">
      <div class="qs-row">
        <label>
          Owner:
          <select v-model="st.owner" style="width: 120px">
            <option value="MY">Current User</option>
            <option v-for="o in st.owners" :key="o" :value="o">{{ o }}</option>
          </select>
        </label>

        <label class="grow">
          Search Value:
          <input
            ref="searchInputRef"
            v-model="st.searchValue"
            class="mono"
            placeholder="e.g. P136F"
            @keydown.enter="tools.runQuickSearch(tabId)"
          />
        </label>

        <label class="chk">
          <input v-model="st.exactMatch" type="checkbox" /> Exact (=)
        </label>

        <label>
          Table Filter:
          <input v-model="st.tableFilter" class="mono" style="width: 120px" placeholder="e.g. PPSFC%" />
        </label>

        <label>
          Workers:
          <select v-model.number="st.workers" style="width: 54px">
            <option v-for="w in [1, 2, 3, 4, 6, 8]" :key="w" :value="w">{{ w }}</option>
          </select>
        </label>

        <label>
          Max Rows:
          <input v-model.number="st.maxRows" type="number" style="width: 90px" />
        </label>

        <label>
          Slow (ms):
          <input v-model.number="st.slowThresholdMs" type="number" style="width: 68px" />
        </label>

        <button
          class="primary"
          :disabled="st.running || !st.searchValue.trim() || tabObj?.session?.status !== 'connected'"
          @click="tools.runQuickSearch(tabId)"
        >
          {{ st.running ? 'Searching...' : 'Search' }}
        </button>
        <button class="danger" :disabled="!st.running" @click="tools.stopQuickSearch(tabId)">Stop</button>
      </div>

      <div class="qs-row qs-skip-row">
        <span class="lbl">Skip Tables:</span>
        <label class="chk"><input v-model="st.skipLog" type="checkbox" /> Skip *_LOG</label>
        <label class="chk"><input v-model="st.skipTemp" type="checkbox" /> Skip *TEMP*</label>
        <label class="chk"><input v-model="st.skipHis" type="checkbox" /> Skip *_HIS</label>

        <span v-for="(pat, idx) in st.customPatterns" :key="pat" class="chip mono">
          {{ pat }}
          <button class="chip-x" @click="removeCustomPattern(idx)">×</button>
        </span>

        <input
          v-model="newPatternInput"
          class="mono"
          style="width: 120px"
          placeholder="+ pattern (e.g. *BAK*)"
          @keydown.enter="addCustomPattern"
        />
        <button @click="addCustomPattern">Add</button>

        <div class="spacer"></div>

        <select @change="onSelectPreset">
          <option :value="0">-- Load Skip Preset ({{ tools.searchPresets.length }}) --</option>
          <option v-for="p in tools.searchPresets" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
        <input v-model="presetNameInput" style="width: 115px" placeholder="Preset name..." />
        <button :disabled="!presetNameInput.trim()" @click="handleSavePreset">Save Preset</button>
      </div>

      <div class="qs-prog-bar">
        <div class="prog-track">
          <div class="prog-fill" :style="{ width: pct + '%' }"></div>
        </div>
        <span class="mono prog-txt">
          Scanned: {{ st.scanned }}/{{ st.total }} tables | Hits: {{ st.hits.length }} | Slow: {{ st.slowTables.length }}
          <template v-if="st.summary"> | {{ st.summary.elapsedMs }} ms {{ st.summary.canceled ? '(Canceled)' : '(Done)' }}</template>
        </span>
      </div>
    </div>

    <div v-if="st.errorText" class="err-bar mono">{{ st.errorText }}</div>

    <div class="res-tabs">
      <button class="res-tab" :class="{ active: activeResTab === 'hits' }" @click="activeResTab = 'hits'">
        Matched Columns ({{ st.hits.length }}) — Double-click row to Query
      </button>
      <button class="res-tab" :class="{ active: activeResTab === 'slow' }" @click="activeResTab = 'slow'">
        [SLOW] Tables ({{ st.slowTables.length }})
      </button>
    </div>

    <div class="qs-body">
      <table v-if="activeResTab === 'hits'" class="qs-table">
        <thead>
          <tr>
            <th style="width: 120px">Owner</th>
            <th style="width: 220px">Table</th>
            <th style="width: 190px">Column</th>
            <th style="width: 90px; text-align: right">Rows</th>
            <th style="width: 90px; text-align: right">Scan (ms)</th>
            <th>Generated Query (Double-Click to Open & Run)</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="st.hits.length === 0">
            <td colspan="6" class="empty-td">
              {{ st.running ? 'Scanning tables across parallel Oracle worker sessions...' : 'Enter a search value and press Search.' }}
            </td>
          </tr>
          <tr
            v-for="(h, i) in st.hits"
            :key="h.tableName + '.' + h.columnName + ':' + i"
            class="hit-row"
            @dblclick="openHitInSqlTab(h)"
          >
            <td class="mono">{{ h.owner }}</td>
            <td class="mono"><b>{{ h.tableName }}</b></td>
            <td class="mono">{{ h.columnName }}</td>
            <td class="mono num">{{ h.matchCount }}</td>
            <td class="mono num">{{ h.elapsedMs }}</td>
            <td class="mono sql-preview">{{ h.sampleSql }}</td>
          </tr>
        </tbody>
      </table>

      <table v-else class="qs-table">
        <thead>
          <tr>
            <th style="width: 120px">Owner</th>
            <th>Table</th>
            <th style="width: 120px; text-align: right">Estimated Rows</th>
            <th style="width: 110px; text-align: right">Elapsed (ms)</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="st.slowTables.length === 0">
            <td colspan="4" class="empty-td">No slow tables exceeded {{ st.slowThresholdMs }} ms.</td>
          </tr>
          <tr v-for="(s, i) in st.slowTables" :key="s.tableName + ':' + i" class="slow-row">
            <td class="mono">{{ s.owner }}</td>
            <td class="mono">{{ s.tableName }}</td>
            <td class="mono num">{{ s.numRows.toLocaleString() }}</td>
            <td class="mono num">{{ s.elapsedMs }} ms</td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.qsearch-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.qs-panel {
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  padding: 5px 8px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.qs-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-size: 11px;
}
.qs-row label {
  display: flex;
  align-items: center;
  gap: 4px;
}
.qs-row label.grow {
  flex: 1;
  min-width: 180px;
}
.qs-row label.grow input {
  flex: 1;
}
.chk input {
  height: 13px;
}
.lbl {
  font-weight: 600;
}
.chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 5px;
  background: var(--bg-selected);
  border: 1px solid var(--border-color);
  border-radius: 2px;
  font-size: 10px;
}
.chip-x {
  height: 14px;
  padding: 0 3px;
  border: none;
  background: transparent;
}
.spacer {
  flex: 1;
}
.qs-prog-bar {
  display: flex;
  align-items: center;
  gap: 10px;
}
.prog-track {
  width: 220px;
  height: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-color);
}
.prog-fill {
  height: 100%;
  background: var(--accent);
  transition: width 0.15s ease;
}
.prog-txt {
  font-size: 11px;
  color: var(--text-muted);
}
.err-bar {
  padding: 4px 8px;
  background: var(--env-prd-bg);
  color: var(--danger);
  border-bottom: 1px solid var(--border-color);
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
.qs-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--bg-surface);
}
.qs-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.qs-table th {
  position: sticky;
  top: 0;
  text-align: left;
  padding: 4px 6px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.qs-table td {
  padding: 3px 6px;
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.qs-table td.num {
  text-align: right;
}
.hit-row {
  cursor: pointer;
}
.hit-row:hover {
  background: var(--bg-selected);
}
.slow-row {
  background: var(--env-qas-bg);
}
.sql-preview {
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-muted);
}
.empty-td {
  text-align: center;
  padding: 16px;
  color: var(--text-muted);
}
</style>
