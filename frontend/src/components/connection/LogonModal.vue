<script setup lang="ts">
import { reactive, ref, watch, computed } from 'vue'
import { azurApi, type ConnectionProfile } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useToastStore } from '../../stores/toastStore'
import appIcon from '../../assets/app-icon.png'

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

watch(
  () => [store.logonOpen, store.editingProfile] as const,
  ([open, prof]) => {
    if (!open) return
    statusMsg.value = ''
    statusOk.value = null
    passwordInput.value = ''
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
              <label>Database (TNS Alias — {{ store.tnsEntries.length }} found)</label>
              <div class="tns-btns">
                <button type="button" class="mini-tns-btn" title="Auto-detect tnsnames.ora from Oracle/PATH" @click="handleAutoDetectTNS">Auto-Detect</button>
                <button type="button" class="mini-tns-btn" title="Select tnsnames.ora file..." @click="handleBrowseTNS">Browse...</button>
              </div>
            </div>
            <select v-model="form.tnsAlias">
              <option value="" disabled>
                {{ store.tnsEntries.length ? 'Select TNS alias...' : 'No tnsnames.ora detected — click Browse...' }}
              </option>
              <option v-for="e in store.tnsEntries" :key="e.alias" :value="e.alias">
                {{ e.alias }} ({{ e.host }}:{{ e.port }} / {{ e.serviceName || e.sid }})
              </option>
            </select>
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
.spacer {
  flex: 1;
}
</style>
