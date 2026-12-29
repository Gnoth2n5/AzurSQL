<script setup lang="ts">
import { computed } from 'vue'
import { useImportStore } from '../../stores/importStore'
import { useConnectionStore } from '../../stores/connectionStore'
import type { ImportColumnMap } from '../../api/azursql'
import AppIcon from '../shell/AppIcon.vue'

const store = useImportStore()
const connStore = useConnectionStore()

const activeSession = computed(() => connStore.activeTab?.session ?? null)
const includedCount = computed(() => store.columns.filter((c) => c.include).length)

function isColIncluded(colIdx: number): boolean {
  if (!store.columns.length) return true
  const hit = store.columns.find((c) => c.sourceIndex === colIdx)
  return hit ? hit.include : false
}

function toggleAllCols(include: boolean) {
  for (const c of store.columns) {
    c.include = include
  }
}

function firstSample(colIdx: number): string {
  const row0 = store.preview?.rows[0]
  if (!row0) return '—'
  const v = row0[colIdx] ?? ''
  return v.length > 26 ? v.slice(0, 25) + '…' : v || '(empty)'
}

function onColTypeChange(col: ImportColumnMap, raw: string) {
  col.dataType = raw as ImportColumnMap['dataType']
}
</script>

<template>
  <div v-if="store.open" class="imp-backdrop" @mousedown.self="store.close()">
    <div v-draggable-modal.resizable class="imp-modal" role="dialog" aria-modal="true" :aria-label="store.title">
      <!-- Header -->
      <div class="modal-hdr">
        <div class="imp-title-wrap">
          <span class="imp-title">{{ store.title }}</span>
          <span v-if="activeSession" class="imp-pill mono">
            <span class="env-badge" :class="'env-' + activeSession.envTag">{{ activeSession.envTag }}</span>
            {{ activeSession.username }}@{{ activeSession.database }}
          </span>
        </div>
        <button class="imp-close" :disabled="store.importing" @click="store.close()">×</button>
      </div>

      <!-- 2-Tab Wizard Bar (PL/SQL Dev / DBeaver style) -->
      <div class="imp-tabs">
        <button :class="{ active: store.activeStepTab === 'source' }" @click="store.activeStepTab = 'source'">
          1. Source &amp; Preview (10 rows)
        </button>
        <button :class="{ active: store.activeStepTab === 'target' }" @click="store.activeStepTab = 'target'">
          2. Target &amp; Column Mapping ({{ includedCount }}/{{ store.columns.length }})
        </button>
      </div>

      <!-- Body -->
      <div class="imp-body">
        <div v-if="store.errorText" class="imp-error mono">{{ store.errorText }}</div>

        <div
          v-if="store.lastResult"
          class="imp-result-banner"
          :class="{
            'is-committed': store.lastResult.committed,
            'is-rolled-back': store.lastResult.rolledBack
          }"
        >
          <div class="imp-result-info">
            <span class="imp-result-title">
              {{ store.lastResult.rolledBack ? 'Import Rolled Back' : 'Import Completed' }}
            </span>
            <span class="mono imp-result-meta">
              {{ store.lastResult.target }} · {{ store.lastResult.rows }} row(s) · {{ store.lastResult.batches }} batch(es) · {{ store.lastResult.elapsedMs }} ms
            </span>
            <span
              class="imp-tx-badge"
              :class="{
                'tx-committed': store.lastResult.committed,
                'tx-rollback': store.lastResult.rolledBack
              }"
            >
              {{
                store.lastResult.committed
                  ? 'Committed'
                  : store.lastResult.rolledBack
                    ? 'Rolled Back'
                    : 'Uncommitted'
              }}
            </span>
          </div>
          <div class="imp-inline">
            <button @click="store.queryImportedTable()">Query Table</button>
            <template v-if="!store.lastResult.committed && !store.lastResult.rolledBack">
              <button class="primary" @click="store.commitAfterResult()">Commit Now</button>
              <button class="danger-btn" @click="store.rollbackAfterResult()">Rollback</button>
            </template>
          </div>
        </div>

        <!-- TAB 1: SOURCE & PREVIEW -->
        <template v-if="store.activeStepTab === 'source'">
          <div class="imp-row">
            <label class="imp-field flex-1">
              <span>Source File (.xlsx, .xlsm, .csv, .tsv, .txt)</span>
              <div class="imp-inline">
                <input v-model="store.filePath" class="mono flex-1" placeholder="Select an Excel or CSV file..." />
                <button @click="store.browseFile()">Browse...</button>
                <button :disabled="store.loadingPreview || !store.filePath" @click="store.refreshPreview(false)">
                  <AppIcon v-if="!store.loadingPreview" name="refresh" :size="12" />
                  {{ store.loadingPreview ? 'Loading...' : 'Preview' }}
                </button>
              </div>
            </label>
          </div>

          <div class="imp-row imp-opts">
            <label v-if="store.preview?.sheets?.length" class="imp-field" style="width: 190px;">
              <span>Excel Sheet</span>
              <select v-model="store.sheetName" @change="store.refreshPreview(true)">
                <option v-for="sh in store.preview.sheets" :key="sh" :value="sh">{{ sh }}</option>
              </select>
            </label>
            <label v-else class="imp-field" style="width: 150px;">
              <span>Delimiter</span>
              <select v-model="store.delimiter" @change="store.refreshPreview(true)">
                <option value=",">Comma (,)</option>
                <option value=";">Semicolon (;)</option>
                <option value="\t">Tab (\t)</option>
                <option value="|">Pipe (|)</option>
              </select>
            </label>

            <label class="imp-field" style="width: 90px;">
              <span>From Row</span>
              <input v-model.number="store.startRow" type="number" min="0" placeholder="1" />
            </label>
            <label class="imp-field" style="width: 90px;">
              <span>To Row</span>
              <input v-model.number="store.endRow" type="number" min="0" placeholder="All" />
            </label>

            <label class="imp-check">
              <input v-model="store.hasHeader" type="checkbox" @change="store.refreshPreview(true)" />
              <span>Name in header</span>
            </label>
            <label class="imp-check">
              <input v-model="store.skipEmptyLines" type="checkbox" @change="store.refreshPreview(false)" />
              <span>Skip empty lines</span>
            </label>
            <label class="imp-check">
              <input v-model="store.trimValues" type="checkbox" />
              <span>Trim values</span>
            </label>
          </div>

          <div class="imp-section-hdr">
            <span>Result Preview</span>
            <span v-if="store.preview" class="mono muted-txt">
              Showing {{ store.preview.rows.length }} of {{ store.preview.totalRows }} row(s)
            </span>
          </div>

          <div class="imp-grid-wrap">
            <table v-if="store.preview?.rows.length" class="imp-table">
              <thead>
                <tr>
                  <th class="col-num">#</th>
                  <th v-for="(h, hi) in store.preview.headers" :key="hi" :class="{ excluded: !isColIncluded(hi) }">
                    {{ h }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(r, ri) in store.preview.rows" :key="ri">
                  <td class="col-num mono">{{ ri + 1 }}</td>
                  <td v-for="(cell, ci) in r" :key="ci" class="mono" :class="{ excluded: !isColIncluded(ci) }">
                    {{ cell }}
                  </td>
                </tr>
              </tbody>
            </table>
            <div v-else class="imp-empty">
              Click <strong>Browse...</strong> to choose an Excel or CSV file and inspect its first 10 rows.
            </div>
          </div>
        </template>

        <!-- TAB 2: TARGET & COLUMN MAPPING -->
        <template v-else>
          <div class="imp-row">
            <label v-if="store.mode === 'pipeline_step'" class="imp-field" style="width: 220px;">
              <span>Target Mode</span>
              <select v-model="store.targetMode">
                <option value="table">Insert into Oracle Table</option>
                <option value="param">Extract 1st Selected Column → Param</option>
              </select>
            </label>

            <label v-if="store.targetMode === 'param'" class="imp-field flex-1">
              <span>Target Pipeline Parameter Key</span>
              <input v-model="store.targetParam" class="mono" placeholder="IMPORT_KEYS" />
            </label>

            <template v-else>
              <label class="imp-field" style="width: 150px;">
                <span>Owner</span>
                <input v-model="store.targetOwner" class="mono" placeholder="SCHEMA" />
              </label>
              <label class="imp-field flex-1">
                <span>Table</span>
                <input v-model="store.targetTable" class="mono" placeholder="TARGET_TABLE" />
              </label>
              <button
                class="imp-load-btn"
                :disabled="store.loadingTableCols || !store.targetTable || !activeSession"
                @click="store.loadOracleTableColumns()"
              >
                {{ store.loadingTableCols ? 'Loading...' : 'Load Columns' }}
              </button>
            </template>
          </div>

          <div v-if="store.targetMode === 'table'" class="imp-opts-panel">
            <div v-if="store.mode === 'standalone'" class="imp-opt-group">
              <div class="imp-opt-label">Before Import</div>
              <div class="imp-opt-controls">
                <label class="imp-check">
                  <input v-model="store.beforeImportMode" type="radio" value="keep" />
                  <span>Keep existing</span>
                </label>
                <label class="imp-check">
                  <input v-model="store.beforeImportMode" type="radio" value="delete" />
                  <span>Delete records</span>
                </label>
                <label class="imp-check imp-danger-opt">
                  <input v-model="store.beforeImportMode" type="radio" value="truncate" />
                  <span>Truncate table</span>
                </label>
              </div>
            </div>

            <div class="imp-opt-group">
              <div class="imp-opt-label">Duplicates</div>
              <div class="imp-opt-controls">
                <label class="imp-check">
                  <input v-model="store.duplicateMode" type="radio" value="normal" />
                  <span>Normal</span>
                </label>
                <label class="imp-check">
                  <input v-model="store.duplicateMode" type="radio" value="overwrite" />
                  <span>Overwrite</span>
                </label>
                <label class="imp-check">
                  <input v-model="store.duplicateMode" type="radio" value="ignore" />
                  <span>Ignore</span>
                </label>
              </div>
            </div>

            <div class="imp-opt-group">
              <div class="imp-opt-label">Execution</div>
              <div class="imp-opt-controls">
                <label class="imp-inline-field">
                  <span>Batch Size</span>
                  <input v-model.number="store.batchSize" type="number" min="1" max="2000" style="width: 68px;" />
                </label>
                <label v-if="store.mode === 'standalone'" class="imp-check">
                  <input v-model="store.commitAfterImport" type="checkbox" />
                  <span>Commit after import</span>
                </label>
              </div>
            </div>
          </div>

          <div class="imp-section-hdr">
            <span>Fields / Column Mapping ({{ includedCount }}/{{ store.columns.length }})</span>
            <div class="imp-inline">
              <button v-if="store.tableColumns.length" @click="store.autoMatchColumns()">Auto-Match</button>
              <button @click="toggleAllCols(true)">Select All</button>
              <button @click="toggleAllCols(false)">Select None</button>
            </div>
          </div>

          <div class="imp-grid-wrap">
            <table v-if="store.columns.length" class="imp-table">
              <thead>
                <tr>
                  <th style="width: 40px;">Use</th>
                  <th v-if="store.duplicateMode !== 'normal'" style="width: 40px;" title="Match key column for Overwrite/Ignore duplicates">Key</th>
                  <th>Source Field</th>
                  <th>Sample (Row 1)</th>
                  <th>Target Column</th>
                  <th style="width: 100px;">Field Type</th>
                  <th style="width: 185px;">SQL Expr (use #)</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="col in store.columns" :key="col.sourceIndex" :class="{ 'row-off': !col.include }">
                  <td><input v-model="col.include" type="checkbox" /></td>
                  <td v-if="store.duplicateMode !== 'normal'">
                    <input v-model="col.isKey" type="checkbox" :disabled="!col.include" title="Key column for MERGE ON (...)" />
                  </td>
                  <td class="mono">{{ col.sourceName }}</td>
                  <td class="mono muted-txt">{{ firstSample(col.sourceIndex) }}</td>
                  <td>
                    <select v-if="store.tableColumns.length" v-model="col.targetColumn" class="mono cell-ctrl">
                      <option value="">(skip)</option>
                      <option v-for="tc in store.tableColumns" :key="tc.columnName" :value="tc.columnName">
                        {{ tc.columnName }} ({{ tc.dataType }})
                      </option>
                    </select>
                    <input v-else v-model="col.targetColumn" class="mono cell-ctrl" />
                  </td>
                  <td>
                    <select :value="col.dataType" class="cell-ctrl" @change="onColTypeChange(col, ($event.target as HTMLSelectElement).value)">
                      <option value="VARCHAR2">VARCHAR2</option>
                      <option value="NUMBER">NUMBER</option>
                      <option value="DATE">DATE</option>
                    </select>
                  </td>
                  <td>
                    <input v-model="col.sqlExpr" class="mono cell-ctrl" placeholder="e.g. TO_DATE(#, 'DD/MM/YYYY')" />
                  </td>
                </tr>
              </tbody>
            </table>
            <div v-else class="imp-empty">
              Go to tab <strong>1. Source &amp; Preview</strong> and choose a file first.
            </div>
          </div>
        </template>
      </div>

      <!-- Footer -->
      <div class="imp-footer">
        <span class="mono muted-txt imp-status">{{ store.statusText || 'Ready' }}</span>
        <div class="imp-inline">
          <button :disabled="store.importing" @click="store.close()">
            {{ store.mode === 'pipeline_step' ? 'Cancel' : 'Close' }}
          </button>
          <template v-if="store.mode === 'pipeline_step'">
            <button class="primary" :disabled="!store.filePath" @click="store.applyToPipelineStep()">
              Apply to Step
            </button>
          </template>
          <template v-else>
            <button v-if="store.importing" class="danger-btn" @click="store.cancelImport()">
              <AppIcon name="stop" :size="11" /> Cancel Import
            </button>
            <template v-else>
              <button :disabled="!store.filePath || !store.targetTable" @click="store.importToScript()">
                Import to SQL Script
              </button>
              <button
                class="primary"
                :disabled="!store.filePath || !store.targetTable || !activeSession"
                @click="store.executeImportNow()"
              >
                <AppIcon name="play" :size="11" /> Import Now
              </button>
            </template>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.imp-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal, 300);
  background: rgba(0, 0, 0, 0.38);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 18px;
}
.imp-modal {
  width: 860px;
  max-width: 100%;
  max-height: 86vh;
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.32);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--text-primary);
}
.modal-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 12px;
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  border-bottom: 1px solid var(--sb-border);
}
.imp-title-wrap {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.imp-title {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.imp-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--sb-muted);
}
.imp-close {
  border: none;
  background: transparent;
  color: var(--sb-text);
  font-size: 16px;
  width: 24px;
  height: 24px;
  padding: 0;
}
.imp-tabs {
  display: flex;
  background: var(--bg-subbar);
  border-bottom: 1px solid var(--border-color);
  padding: 0 8px;
  gap: 2px;
}
.imp-tabs button {
  border: none;
  border-radius: 0;
  background: transparent;
  color: var(--text-muted);
  height: 32px;
  padding: 0 12px;
  border-bottom: 2px solid transparent;
}
.imp-tabs button.active {
  color: var(--text-primary);
  font-weight: 600;
  border-bottom-color: var(--accent);
}
.imp-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  background: var(--bg-surface);
}
.imp-error {
  padding: 8px 10px;
  border-radius: 4px;
  border: 1px solid var(--danger);
  background: var(--env-prd-bg);
  color: var(--danger);
  font-size: 11px;
  white-space: pre-wrap;
}
.imp-row {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 8px;
}
.imp-opts {
  padding: 8px 10px;
  border: 1px solid var(--border-color);
  border-radius: 4px;
  background: var(--bg-subbar);
}
.imp-modal :deep(input[type='radio']),
.imp-modal :deep(input[type='checkbox']),
.imp-modal input[type='radio'],
.imp-modal input[type='checkbox'] {
  accent-color: var(--accent);
}
.imp-result-banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 11px;
  border-radius: 4px;
  border: 1px solid var(--env-qas-fg);
  background: var(--env-qas-bg);
}
.imp-result-banner.is-committed {
  border-color: var(--env-dev-fg);
  background: var(--env-dev-bg);
}
.imp-result-banner.is-rolled-back {
  border-color: var(--env-prd-fg);
  background: var(--env-prd-bg);
}
.imp-result-info {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.imp-result-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}
.imp-result-meta {
  font-size: 11px;
  color: var(--text-primary);
}
.imp-tx-badge {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid var(--env-qas-fg);
  color: var(--env-qas-fg);
  background: var(--bg-surface);
}
.imp-tx-badge.tx-committed {
  border-color: var(--env-dev-fg);
  color: var(--env-dev-fg);
}
.imp-tx-badge.tx-rollback {
  border-color: var(--env-prd-fg);
  color: var(--env-prd-fg);
}
.imp-opts-panel {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  padding: 9px 11px;
  border: 1px solid var(--border-color);
  border-radius: 4px;
  background: var(--bg-subbar);
}
.imp-opt-group {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-right: 12px;
  border-right: 1px solid var(--border-color);
}
.imp-opt-group:last-child {
  padding-right: 0;
  border-right: none;
}
.imp-opt-label {
  font-size: 10px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--text-muted);
}
.imp-opt-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  min-height: 26px;
}
.imp-inline-field {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--text-muted);
}
.imp-inline-field input {
  height: 24px;
  padding: 1px 6px;
  border-radius: 4px;
}
.imp-danger-opt span {
  color: var(--danger);
}
.danger-btn {
  color: var(--danger);
  border-color: var(--danger);
}
.imp-field {
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-size: 11px;
  color: var(--text-muted);
}
.imp-field input,
.imp-field select {
  height: 26px;
  padding: 2px 7px;
  border-radius: 4px;
}
.imp-inline {
  display: flex;
  align-items: center;
  gap: 6px;
}
.flex-1 {
  flex: 1;
  min-width: 0;
}
.imp-check {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  height: 26px;
  cursor: pointer;
}
.imp-load-btn {
  height: 26px;
  border-radius: 4px;
}
.imp-section-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 600;
}
.imp-grid-wrap {
  flex: 1;
  min-height: 190px;
  max-height: 310px;
  overflow: auto;
  border: 1px solid var(--border-color);
  border-radius: 4px;
  background: var(--bg-surface);
}
.imp-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.imp-table th {
  position: sticky;
  top: 0;
  text-align: left;
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  white-space: nowrap;
}
.imp-table td {
  padding: 4px 8px;
  border-bottom: 1px solid var(--border-color);
  white-space: nowrap;
}
.col-num {
  width: 34px;
  color: var(--text-muted);
}
.excluded {
  opacity: 0.4;
  text-decoration: line-through;
}
.row-off {
  opacity: 0.52;
}
.cell-ctrl {
  width: 100%;
  height: 22px;
  padding: 1px 4px;
  border-radius: 3px;
  font-size: 11px;
}
.imp-empty {
  padding: 28px 16px;
  text-align: center;
  font-size: 12px;
  color: var(--text-muted);
}
.imp-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 14px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
.imp-status {
  font-size: 11px;
}
.muted-txt {
  color: var(--text-muted);
}
</style>
