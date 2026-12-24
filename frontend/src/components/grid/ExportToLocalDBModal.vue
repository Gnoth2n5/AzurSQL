<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { azurApi, isWailsRuntime } from '../../api/azursql'
import { useToastStore } from '../../stores/toastStore'

const props = defineProps<{
  open: boolean
  defaultSheetName: string
  loadedRowCount: number
  hasMore: boolean
  saving: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (
    e: 'confirm',
    payload: {
      dbName: string
      tableName: string
      displayName: string
      mode: 'create' | 'append'
      streamAll: boolean
      openAfter: boolean
    }
  ): void
}>()

const toast = useToastStore()

const workbooks = ref<Array<{ name: string; sizeBytes: number; tableCount: number }>>([])
const tables = ref<Array<{ name: string; displayName: string; rowCount: number }>>([])
const selectedDb = ref('__new__')
const newDbName = ref('oracle_data')
const mode = ref<'create' | 'append'>('create')
const newSheetName = ref('')
const targetTable = ref('')
const streamAll = ref(false)
const openAfter = ref(true)
const loadingMeta = ref(false)
const sheetInputRef = ref<HTMLInputElement | null>(null)

const resolvedDbName = computed(() =>
  selectedDb.value === '__new__' ? newDbName.value.trim().replace(/\.db$/i, '') : selectedDb.value
)

watch(
  () => props.open,
  async (isOpen) => {
    if (!isOpen) return
    mode.value = 'create'
    streamAll.value = false
    openAfter.value = true
    const stamp = new Date().toISOString().slice(0, 10).replace(/-/g, '')
    newSheetName.value = `${props.defaultSheetName || 'QueryResult'}_${stamp}`
    tables.value = []
    targetTable.value = ''

    if (isWailsRuntime()) {
      loadingMeta.value = true
      try {
        workbooks.value = await azurApi.listLocalDBWorkbooks()
        const lastDb = localStorage.getItem('localdb:lastSaveDb') || ''
        if (lastDb && workbooks.value.some((w) => w.name === lastDb)) {
          selectedDb.value = lastDb
        } else if (workbooks.value.length > 0) {
          selectedDb.value = workbooks.value[0].name
        } else {
          selectedDb.value = '__new__'
          newDbName.value = 'oracle_data'
        }
        if (selectedDb.value !== '__new__') {
          await loadTablesFor(selectedDb.value)
        }
      } catch (e) {
        toast.error('Load Local DB workbooks failed: ' + (e instanceof Error ? e.message : String(e)))
      } finally {
        loadingMeta.value = false
      }
    }
    await nextTick()
    sheetInputRef.value?.focus()
    sheetInputRef.value?.select()
  }
)

async function loadTablesFor(dbName: string) {
  if (!dbName || dbName === '__new__') {
    tables.value = []
    targetTable.value = ''
    if (mode.value === 'append') mode.value = 'create'
    return
  }
  try {
    tables.value = await azurApi.listLocalDBTables(dbName)
    targetTable.value = tables.value[0]?.name || ''
  } catch {
    tables.value = []
    targetTable.value = ''
  }
}

watch(selectedDb, (nextDb) => {
  if (!props.open) return
  void loadTablesFor(nextDb)
})

function submit() {
  if (props.saving) return
  const dbName = resolvedDbName.value
  if (!dbName) {
    toast.warn('Please enter a workbook name.')
    return
  }
  if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(dbName)) {
    toast.warn("Workbook name must use letters, digits, '-' or '_'.")
    return
  }
  if (mode.value === 'append') {
    if (!targetTable.value) {
      toast.warn('Please select an existing sheet to append into.')
      return
    }
  } else if (!newSheetName.value.trim()) {
    toast.warn('Please enter a sheet name.')
    return
  }
  localStorage.setItem('localdb:lastSaveDb', dbName)
  emit('confirm', {
    dbName,
    tableName: mode.value === 'append' ? targetTable.value : '',
    displayName: mode.value === 'create' ? newSheetName.value.trim() : '',
    mode: mode.value,
    streamAll: streamAll.value,
    openAfter: openAfter.value
  })
}

function onKeydown(e: KeyboardEvent) {
  if (!props.open) return
  e.stopPropagation()
  if (e.key === 'Escape') {
    e.preventDefault()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeydown, true))
onUnmounted(() => window.removeEventListener('keydown', onKeydown, true))
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="ldb-exp-backdrop" @mousedown.self="emit('close')">
      <div
        v-draggable-modal
        class="ldb-exp-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Save to Local DB"
      >
        <div class="ldb-exp-hdr">
          <span class="ldb-exp-title">
            <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="var(--accent)" stroke-width="1.5">
              <rect x="2" y="2.5" width="12" height="11" rx="1.2" />
              <path d="M2 6h12M6.5 6v7.5" />
            </svg>
            <span>Save to Local DB</span>
          </span>
          <button class="ldb-exp-x" title="Close (Esc)" aria-label="Close" @click="emit('close')">
            <svg viewBox="0 0 12 12" width="11" height="11" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round">
              <path d="M2.5 2.5l7 7M9.5 2.5l-7 7" />
            </svg>
          </button>
        </div>

        <form class="ldb-exp-body" @submit.prevent="submit">
          <div class="ldb-field">
            <label>Workbook (.db)</label>
            <select v-model="selectedDb" :disabled="loadingMeta || saving">
              <option v-for="w in workbooks" :key="w.name" :value="w.name">
                {{ w.name }}.db ({{ w.tableCount }} sheet(s))
              </option>
              <option value="__new__">+ New Workbook...</option>
            </select>
          </div>

          <div v-if="selectedDb === '__new__'" class="ldb-field">
            <label>New Workbook Name</label>
            <input v-model="newDbName" class="mono" placeholder="e.g. oracle_data" :disabled="saving" />
          </div>

          <div class="ldb-field">
            <label>Destination</label>
            <div class="ldb-radios">
              <label class="ldb-radio">
                <input v-model="mode" type="radio" value="create" />
                <span>Create new sheet</span>
              </label>
              <label class="ldb-radio" :class="{ disabled: tables.length === 0 }">
                <input v-model="mode" type="radio" value="append" :disabled="tables.length === 0" />
                <span>Append to existing sheet</span>
              </label>
            </div>
          </div>

          <div v-if="mode === 'create'" class="ldb-field">
            <label>Sheet Name</label>
            <input
              ref="sheetInputRef"
              v-model="newSheetName"
              placeholder="e.g. QueryResult"
              :disabled="saving"
            />
          </div>

          <div v-else class="ldb-field">
            <label>Target Sheet</label>
            <select v-model="targetTable" :disabled="saving || tables.length === 0">
              <option v-for="t in tables" :key="t.name" :value="t.name">
                {{ t.displayName }} ({{ t.rowCount }} rows)
              </option>
            </select>
          </div>

          <div v-if="hasMore" class="ldb-field">
            <label>Rows</label>
            <div class="ldb-radios">
              <label class="ldb-radio">
                <input v-model="streamAll" type="radio" :value="false" />
                <span>Loaded only ({{ loadedRowCount }} rows)</span>
              </label>
              <label class="ldb-radio">
                <input v-model="streamAll" type="radio" :value="true" />
                <span>All rows from cursor</span>
              </label>
            </div>
          </div>

          <label class="ldb-check">
            <input v-model="openAfter" type="checkbox" />
            <span>Open in Local DB after saving</span>
          </label>

          <div class="ldb-exp-ftr">
            <button type="button" :disabled="saving" @click="emit('close')">Cancel</button>
            <button type="submit" class="primary" :disabled="saving">
              {{ saving ? 'Saving...' : 'Save to Local DB' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.ldb-exp-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: rgba(8, 14, 16, 0.56);
  display: flex;
  align-items: center;
  justify-content: center;
}
.ldb-exp-modal {
  width: 440px;
  max-width: 94vw;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.3);
}
.ldb-exp-hdr {
  height: 36px;
  padding: 0 12px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  border-radius: 5px 5px 0 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: move;
}
.ldb-exp-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 600;
  color: var(--text-primary);
}
.ldb-exp-x {
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--text-muted);
}
.ldb-exp-x:hover {
  background: var(--bg-subtle);
  color: var(--text-primary);
}
.ldb-exp-body {
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.ldb-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.ldb-field > label {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
}
.ldb-field input,
.ldb-field select {
  height: 26px;
  padding: 0 7px;
  border: 1px solid var(--border-color);
  border-radius: 3px;
  background: var(--bg-surface);
  color: var(--text-primary);
}
.ldb-radios {
  display: flex;
  gap: 14px;
  flex-wrap: wrap;
}
.ldb-radio {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  color: var(--text-primary);
}
.ldb-radio.disabled {
  opacity: 0.45;
  cursor: default;
}
.ldb-check {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  color: var(--text-primary);
}
.ldb-check input,
.ldb-radio input {
  width: auto;
  height: auto;
  accent-color: var(--accent);
}
.ldb-exp-ftr {
  margin-top: 4px;
  padding-top: 10px;
  border-top: 1px solid var(--border-color);
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}
</style>
