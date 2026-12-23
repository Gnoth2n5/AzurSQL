<script setup lang="ts">
import { reactive, ref, watch, computed, nextTick } from 'vue'
import { azurApi, type ConnectionProfile, type TNSEntry } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useToastStore } from '../../stores/toastStore'
import appIcon from '../../assets/app-icon.png'
import AppIcon from '../shell/AppIcon.vue'

const store = useConnectionStore()
const toast = useToastStore()

const emptyProfile = (): ConnectionProfile => ({
  id: 0,
  folderId: null,
  name: '',
  envTag: 'DEV',
  connType: 'tns',
  tnsAlias: store.tnsEntries[0]?.alias ?? '',
  tnsDescriptor: '',
  host: '',
  port: 1521,
  serviceName: '',
  sid: '',
  username: '',
  password: '',
  savePassword: true,
  hasPassword: false,
  connectAs: 'NORMAL',
  lastUsedAt: ''
})

const form = reactive<ConnectionProfile>(emptyProfile())
const origTnsAlias = ref('')
const passwordInput = ref('')
const testing = ref(false)
const connecting = ref(false)
const statusMsg = ref('')
const statusOk = ref<boolean | null>(null)

// Searchable TNS Alias Combobox state
const tnsOpen = ref(false)
const tnsSearch = ref('')
const tnsActiveIdx = ref(0)
const tnsListRef = ref<HTMLElement | null>(null)
const tnsInputRef = ref<HTMLInputElement | null>(null)

watch(
  () => [store.logonOpen, store.editingProfile] as const,
  ([open, prof]) => {
    if (!open) return
    statusMsg.value = ''
    statusOk.value = null
    passwordInput.value = ''
    tnsOpen.value = false
    tnsSearch.value = ''
    tnsActiveIdx.value = 0
    if (prof) {
      Object.assign(form, prof)
      origTnsAlias.value = prof.tnsAlias || ''
    } else {
      Object.assign(form, emptyProfile())
      origTnsAlias.value = ''
    }
  },
  { immediate: true }
)

const filteredTnsEntries = computed<TNSEntry[]>(() => {
  const q = tnsSearch.value.trim().toLowerCase()
  if (!q) return store.tnsEntries
  const tokens = q.split(/\s+/).filter(Boolean)
  const ranked: Array<{ entry: TNSEntry; rank: number }> = []
  for (const entry of store.tnsEntries) {
    const aliasLo = entry.alias.toLowerCase()
    const hay = `${aliasLo} ${(entry.host || '').toLowerCase()} ${(entry.serviceName || '').toLowerCase()} ${(entry.sid || '').toLowerCase()}`
    if (!tokens.every((tok) => hay.includes(tok))) continue
    let rank = 3
    if (aliasLo === q) rank = 0
    else if (aliasLo.startsWith(q)) rank = 1
    else if (aliasLo.includes(q)) rank = 2
    ranked.push({ entry, rank })
  }
  ranked.sort((a, b) => a.rank - b.rank)
  return ranked.map((r) => r.entry)
})

watch(filteredTnsEntries, () => {
  tnsActiveIdx.value = 0
})

function scrollActiveTnsIntoView() {
  nextTick(() => {
    const el = tnsListRef.value?.querySelector(`[data-tns-idx="${tnsActiveIdx.value}"]`) as HTMLElement | null
    el?.scrollIntoView({ block: 'nearest' })
  })
}

function openTnsDropdown() {
  tnsOpen.value = true
  tnsSearch.value = ''
  const idx = store.tnsEntries.findIndex((e) => e.alias.toLowerCase() === form.tnsAlias.toLowerCase())
  tnsActiveIdx.value = idx >= 0 ? idx : 0
  scrollActiveTnsIntoView()
}

function onTnsInput(val: string) {
  tnsSearch.value = val
  tnsOpen.value = true
  tnsActiveIdx.value = 0
}

function selectTnsEntry(entry: TNSEntry) {
  form.tnsAlias = entry.alias
  tnsSearch.value = ''
  tnsOpen.value = false
}

function closeTnsDropdown() {
  const q = tnsSearch.value.trim().toLowerCase()
  if (q) {
    const exact = store.tnsEntries.find((e) => e.alias.toLowerCase() === q)
    if (exact) form.tnsAlias = exact.alias
  }
  tnsOpen.value = false
  tnsSearch.value = ''
}

function toggleTnsDropdown() {
  if (tnsOpen.value) {
    tnsOpen.value = false
    tnsSearch.value = ''
  } else {
    tnsInputRef.value?.focus()
    openTnsDropdown()
  }
}

function onTnsKeyDown(e: KeyboardEvent) {
  const list = filteredTnsEntries.value
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (!tnsOpen.value) {
      openTnsDropdown()
      return
    }
    if (list.length > 0) {
      tnsActiveIdx.value = (tnsActiveIdx.value + 1) % list.length
      scrollActiveTnsIntoView()
    }
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (!tnsOpen.value) {
      openTnsDropdown()
      return
    }
    if (list.length > 0) {
      tnsActiveIdx.value = (tnsActiveIdx.value - 1 + list.length) % list.length
      scrollActiveTnsIntoView()
    }
  } else if (e.key === 'Enter') {
    if (tnsOpen.value && list[tnsActiveIdx.value]) {
      e.preventDefault()
      selectTnsEntry(list[tnsActiveIdx.value])
    }
  } else if (e.key === 'Escape') {
    if (tnsOpen.value) {
      e.preventDefault()
      e.stopPropagation()
      tnsOpen.value = false
      tnsSearch.value = ''
    }
  }
}

const selectedTnsMeta = computed(() =>
  store.tnsEntries.find((e) => e.alias.toLowerCase() === form.tnsAlias.toLowerCase())
)

async function handleBrowseTNS() {
  try {
    const d = await store.browseTNSFile()
    if (d && d.entries.length > 0 && !d.entries.some((x) => x.alias.toLowerCase() === form.tnsAlias.toLowerCase())) {
      form.tnsAlias = d.entries[0].alias
    }
  } catch (e) {
    statusOk.value = false
    statusMsg.value = e instanceof Error ? e.message : String(e)
  }
}

async function handleAutoDetectTNS() {
  try {
    const d = await store.autoDetectTNS()
    if (d && d.entries.length > 0 && !d.entries.some((x) => x.alias.toLowerCase() === form.tnsAlias.toLowerCase())) {
      form.tnsAlias = d.entries[0].alias
    }
  } catch (e) {
    statusOk.value = false
    statusMsg.value = e instanceof Error ? e.message : String(e)
  }
}

function buildPayload(): ConnectionProfile {
  return {
    ...form,
    name: form.name.trim() || `${form.username}@${form.connType === 'tns' ? form.tnsAlias : form.host}`,
    tnsDescriptor:
      form.connType === 'tns'
        ? (selectedTnsMeta.value?.rawDescriptor ?? (form.tnsAlias === origTnsAlias.value ? form.tnsDescriptor : ''))
        : '',
    password: passwordInput.value
  }
}

async function handleTest() {
  testing.value = true
  statusMsg.value = 'Testing Oracle Thin connection...'
  statusOk.value = null
  try {
    const res = await azurApi.testConnection(buildPayload(), passwordInput.value)
    statusOk.value = res.ok
    statusMsg.value = res.message
    if (res.ok) toast.success(res.message)
    else toast.error(res.message)
  } catch (e) {
    statusOk.value = false
    statusMsg.value = e instanceof Error ? e.message : String(e)
    toast.error(statusMsg.value)
  } finally {
    testing.value = false
  }
}

async function handleSaveOnly() {
  try {
    await azurApi.saveConnection(buildPayload())
    await store.refreshCatalog()
    store.logonOpen = false
    toast.success('Connection profile saved.')
  } catch (e) {
    statusOk.value = false
    statusMsg.value = e instanceof Error ? e.message : String(e)
    toast.error(statusMsg.value)
  }
}

async function handleConnect() {
  connecting.value = true
  statusMsg.value = 'Connecting...'
  statusOk.value = null
  try {
    let payload = buildPayload()
    payload = await azurApi.saveConnection(payload)
    await store.connectWithProfile(payload, passwordInput.value, store.targetTabForConnect)
    store.logonOpen = false
  } catch (e) {
    statusOk.value = false
    statusMsg.value = e instanceof Error ? e.message : String(e)
  } finally {
    connecting.value = false
  }
}
</script>

<template>
  <div v-if="store.logonOpen" class="modal-backdrop" @mousedown.self="store.logonOpen = false">
    <div v-draggable-modal class="modal-box" role="dialog" aria-modal="true" aria-label="Oracle Logon">
      <div class="modal-hdr">
        <span class="hdr-title"><img :src="appIcon" alt="" class="hdr-icon" />{{ form.id ? 'Edit & Connect Oracle Session' : 'Oracle Logon (AzurSQL)' }}</span>
        <button @click="store.logonOpen = false">×</button>
      </div>

      <div class="modal-body">
        <div class="form-row">
          <label>Profile Name</label>
          <input v-model="form.name" placeholder="e.g. LMS QAS (auto if blank)" />
        </div>
        <div class="form-row two-col">
          <div>
            <label>Folder</label>
            <select v-model="form.folderId">
              <option :value="null">(Root)</option>
              <option v-for="f in store.folders" :key="f.id" :value="f.id">{{ f.name }}</option>
            </select>
          </div>
          <div>
            <label>Environment</label>
            <select v-model="form.envTag">
              <option value="DEV">DEV (Green)</option>
              <option value="QAS">QAS (Amber)</option>
              <option value="PRD">PRD (Red)</option>
            </select>
          </div>
        </div>

        <hr class="sep" />

        <div class="form-row two-col">
          <div>
            <label>Username</label>
            <input v-model="form.username" placeholder="SCHEMA_USER" />
          </div>
          <div>
            <label>Password</label>
            <input
              v-model="passwordInput"
              type="password"
              :placeholder="form.hasPassword ? '(saved encrypted - leave blank to keep)' : 'Password'"
            />
          </div>
        </div>

        <div class="form-row two-col">
          <div>
            <label>Connection Type</label>
            <select v-model="form.connType">
              <option value="tns">TNS (tnsnames.ora)</option>
              <option value="direct">Direct (Host/Port)</option>
            </select>
          </div>
          <div>
            <label>Connect As</label>
            <select v-model="form.connectAs">
              <option value="NORMAL">Normal</option>
              <option value="SYSDBA">SYSDBA</option>
              <option value="SYSOPER">SYSOPER</option>
            </select>
          </div>
        </div>

        <template v-if="form.connType === 'tns'">
          <div class="form-row">
            <div class="tns-hdr-row">
              <label>
                Database (TNS Alias — {{ tnsOpen && tnsSearch.trim() ? filteredTnsEntries.length + '/' + store.tnsEntries.length : store.tnsEntries.length + ' found' }})
              </label>
              <div class="tns-btns">
                <button type="button" class="mini-tns-btn" title="Auto-detect tnsnames.ora from Oracle/PATH" @click="handleAutoDetectTNS">Auto-Detect</button>
                <button type="button" class="mini-tns-btn" title="Select tnsnames.ora file..." @click="handleBrowseTNS">Browse...</button>
              </div>
            </div>
            <div class="tns-combo">
              <div class="tns-input-wrap">
                <input
                  ref="tnsInputRef"
                  type="text"
                  class="tns-input mono"
                  autocomplete="off"
                  spellcheck="false"
                  :value="tnsOpen ? tnsSearch : form.tnsAlias"
                  :placeholder="
                    tnsOpen
                      ? (form.tnsAlias ? 'Current: ' + form.tnsAlias + ' — type to filter...' : 'Search TNS alias, host, or service...')
                      : (store.tnsEntries.length ? 'Select or search TNS alias...' : 'No tnsnames.ora detected — click Browse...')
                  "
                  @focus="openTnsDropdown()"
                  @click="!tnsOpen && openTnsDropdown()"
                  @input="onTnsInput(($event.target as HTMLInputElement).value)"
                  @keydown="onTnsKeyDown"
                  @blur="closeTnsDropdown()"
                />
                <button
                  v-if="tnsOpen && tnsSearch"
                  type="button"
                  class="tns-clear-btn"
                  title="Clear search"
                  @mousedown.prevent="tnsSearch = ''; tnsInputRef?.focus()"
                >
                  ×
                </button>
                <button
                  type="button"
                  class="tns-chev-btn"
                  title="Toggle TNS list"
                  @mousedown.prevent="toggleTnsDropdown()"
                >
                  <AppIcon :name="tnsOpen ? 'chevron-up' : 'chevron-down'" :size="12" />
                </button>
              </div>
              <div v-if="tnsOpen" ref="tnsListRef" class="tns-dropdown" role="listbox">
                <div
                  v-for="(e, idx) in filteredTnsEntries"
                  :key="e.alias"
                  :data-tns-idx="idx"
                  role="option"
                  :aria-selected="e.alias.toLowerCase() === form.tnsAlias.toLowerCase()"
                  class="tns-opt"
                  :class="{
                    active: idx === tnsActiveIdx,
                    selected: e.alias.toLowerCase() === form.tnsAlias.toLowerCase()
                  }"
                  @mousedown.prevent="selectTnsEntry(e)"
                  @mouseenter="tnsActiveIdx = idx"
                >
                  <span class="tns-opt-alias mono">{{ e.alias }}</span>
                  <span class="tns-opt-meta mono">{{ e.host }}:{{ e.port }} / {{ e.serviceName || e.sid }}</span>
                </div>
                <div v-if="filteredTnsEntries.length === 0" class="tns-opt-empty">
                  No matching TNS alias
                </div>
              </div>
            </div>
          </div>
          <div v-if="selectedTnsMeta" class="tns-preview mono">
            {{ selectedTnsMeta.host }}:{{ selectedTnsMeta.port }} — {{ selectedTnsMeta.serviceName ? 'SERVICE=' + selectedTnsMeta.serviceName : 'SID=' + selectedTnsMeta.sid }}
          </div>
          <div class="tns-src mono" :title="store.tnsDiscovery.activeFile">
            Source: {{ store.tnsDiscovery.activeFile || 'Auto-detect found none (click Browse...)' }}
          </div>
        </template>

        <template v-else>
          <div class="form-row two-col">
            <div>
              <label>Host</label>
              <input v-model="form.host" placeholder="10.x.x.x" />
            </div>
            <div>
              <label>Port</label>
              <input v-model.number="form.port" type="number" />
            </div>
          </div>
          <div class="form-row two-col">
            <div>
              <label>Service Name</label>
              <input v-model="form.serviceName" placeholder="ORCL" />
            </div>
            <div>
              <label>SID (legacy)</label>
              <input v-model="form.sid" placeholder="Optional if Service set" />
            </div>
          </div>
        </template>

        <div class="form-row chk-row">
          <label class="chk">
            <input v-model="form.savePassword" type="checkbox" />
            Save password locally (encrypted via Windows DPAPI)
          </label>
        </div>

        <div v-if="statusMsg" class="status-msg" :class="{ ok: statusOk === true, err: statusOk === false }">
          {{ statusMsg }}
        </div>
      </div>

      <div class="modal-ftr">
        <button :disabled="testing || connecting" @click="handleTest">
          {{ testing ? 'Testing...' : 'Test Connection' }}
        </button>
        <div class="spacer"></div>
        <button :disabled="connecting" @click="handleSaveOnly">Save Only</button>
        <button class="primary" :disabled="connecting" @click="handleConnect">
          {{ connecting ? 'Connecting...' : 'Connect' }}
        </button>
        <button @click="store.logonOpen = false">Cancel</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.35);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: var(--z-modal);
}
.modal-box {
  width: 440px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  box-shadow: 0 6px 24px rgba(0, 0, 0, 0.25);
}
.modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-weight: 600;
}
.hdr-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.hdr-icon {
  width: 16px;
  height: 16px;
  border-radius: 3px;
  flex-shrink: 0;
  display: block;
}
.modal-hdr button {
  height: 18px;
  padding: 0 5px;
}
.modal-body {
  padding: 10px 12px;
}
.form-row {
  margin-bottom: 7px;
}
.form-row label {
  display: block;
  font-size: 11px;
  color: var(--text-muted);
  margin-bottom: 2px;
}
.form-row input,
.form-row select {
  width: 100%;
}
.two-col {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.sep {
  border: 0;
  border-top: 1px solid var(--border-color);
  margin: 8px 0;
}
.tns-preview {
  font-size: 10.5px;
  color: var(--text-muted);
  background: var(--bg-subtle);
  padding: 3px 6px;
  margin-bottom: 6px;
  border: 1px solid var(--border-color);
}
.chk-row .chk {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--text-primary);
  cursor: pointer;
}
.chk-row input[type='checkbox'] {
  width: auto;
  height: auto;
}
.status-msg {
  padding: 5px 7px;
  font-size: 11px;
  border: 1px solid var(--border-color);
  background: var(--bg-subtle);
  word-break: break-word;
}
.status-msg.ok {
  border-color: var(--env-dev-fg);
  color: var(--env-dev-fg);
  background: var(--env-dev-bg);
}
.status-msg.err {
  border-color: var(--danger);
  color: var(--danger);
  background: var(--env-prd-bg);
}
.modal-ftr {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
.tns-hdr-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.tns-btns {
  display: flex;
  gap: 4px;
}
.mini-tns-btn {
  height: 19px;
  padding: 0 6px;
  font-size: 10px;
}
.tns-src {
  font-size: 10.5px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tns-combo {
  position: relative;
}
.tns-input-wrap {
  position: relative;
  display: flex;
  align-items: center;
}
.tns-input {
  width: 100%;
  padding-right: 40px;
}
.tns-clear-btn,
.tns-chev-btn {
  position: absolute;
  top: 50%;
  transform: translateY(-50%);
  border: none;
  background: transparent;
  color: var(--text-muted);
  height: 18px;
  min-width: 18px;
  padding: 0 3px;
  cursor: pointer;
}
.tns-clear-btn {
  right: 20px;
  font-size: 13px;
}
.tns-chev-btn {
  right: 2px;
  font-size: 11px;
}
.tns-clear-btn:hover,
.tns-chev-btn:hover {
  color: var(--text-primary);
}
.tns-dropdown {
  position: absolute;
  left: 0;
  right: 0;
  top: calc(100% + 2px);
  max-height: 220px;
  overflow-y: auto;
  background: var(--bg-surface);
  border: 1px solid var(--accent);
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
  z-index: 30;
}
.tns-opt {
  display: flex;
  flex-direction: column;
  padding: 4px 8px;
  cursor: pointer;
  border-bottom: 1px solid var(--bg-subtle);
}
.tns-opt:last-child {
  border-bottom: none;
}
.tns-opt.active {
  background: var(--bg-selected);
}
.tns-opt.selected .tns-opt-alias {
  color: var(--accent);
}
.tns-opt-alias {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-primary);
  line-height: 1.3;
}
.tns-opt-meta {
  font-size: 10px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tns-opt-empty {
  padding: 8px 10px;
  font-size: 11px;
  color: var(--text-muted);
  text-align: center;
}
.spacer {
  flex: 1;
}
</style>
