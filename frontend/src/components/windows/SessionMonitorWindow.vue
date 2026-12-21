<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import { useToolsStore } from '../../stores/toolsStore'

const props = defineProps<{
  tabId: string
}>()

const connStore = useConnectionStore()
const tools = useToolsStore()

const st = computed(() => tools.ensureMonitorState(props.tabId))
const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)

const killConfirmModal = ref(false)
const killImmediate = ref(true)
const killConfirmCheck = ref(false)
const killBusy = ref(false)

let autoTimer: ReturnType<typeof setInterval> | null = null

watch(
  () => st.value.autoRefreshSec,
  (sec) => {
    if (autoTimer) {
      clearInterval(autoTimer)
      autoTimer = null
    }
    if (sec > 0) {
      autoTimer = setInterval(() => {
        if (tabObj.value?.session?.status === 'connected') {
          tools.refreshMonitor(props.tabId)
        }
      }, sec * 1000)
    }
  },
  { immediate: true }
)

function onMonKeyDown(e: KeyboardEvent) {
  if (killConfirmModal.value && !killBusy.value && e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    killConfirmModal.value = false
  }
}

onMounted(() => window.addEventListener('keydown', onMonKeyDown, true))

onUnmounted(() => {
  window.removeEventListener('keydown', onMonKeyDown, true)
  if (autoTimer) clearInterval(autoTimer)
})

function openKillConfirm() {
  if (!st.value.selectedSession) return
  killConfirmCheck.value = false
  killImmediate.value = true
  killConfirmModal.value = true
}

async function confirmKillSession() {
  if (!st.value.selectedSession || !killConfirmCheck.value) return
  killBusy.value = true
  try {
    await tools.killOracleSession(props.tabId, st.value.selectedSession.sid, st.value.selectedSession.serial, killImmediate.value)
    killConfirmModal.value = false
  } catch (e) {
    st.value.errorText = e instanceof Error ? e.message : String(e)
  } finally {
    killBusy.value = false
  }
}
</script>

<template>
  <div class="mon-wrap">
    <div class="mon-toolbar">
      <button
        class="primary"
        :disabled="st.loading || tabObj?.session?.status !== 'connected'"
        @click="tools.refreshMonitor(tabId)"
      >
        {{ st.loading ? 'Refreshing...' : 'Refresh' }}
      </button>

      <label>
        User:
        <input v-model="st.userFilter" style="width: 110px" placeholder="Filter user" @keydown.enter="tools.refreshMonitor(tabId)" />
      </label>
      <label>
        Machine:
        <input v-model="st.machineFilter" style="width: 120px" placeholder="Filter host" @keydown.enter="tools.refreshMonitor(tabId)" />
      </label>
      <label>
        Status:
        <select v-model="st.statusFilter" @change="tools.refreshMonitor(tabId)">
          <option value="ALL">ALL</option>
          <option value="ACTIVE">ACTIVE</option>
          <option value="INACTIVE">INACTIVE</option>
          <option value="KILLED">KILLED</option>
        </select>
      </label>
      <label>
        Auto-Refresh:
        <select v-model.number="st.autoRefreshSec">
          <option :value="0">Off</option>
          <option :value="5">5s</option>
          <option :value="10">10s</option>
        </select>
      </label>

      <div class="spacer"></div>

      <button
        class="danger"
        :disabled="!st.selectedSession || tabObj?.session?.status !== 'connected'"
        @click="openKillConfirm"
      >
        Kill Session...
      </button>
    </div>

    <div v-if="st.errorText" class="err-bar mono">{{ st.errorText }}</div>

    <div class="res-tabs">
      <button
        class="res-tab"
        :class="{ active: st.activeSubTab === 'sessions' }"
        @click="st.activeSubTab = 'sessions'"
      >
        Sessions ({{ st.sessionsRes.sessions.length }})
      </button>
      <button
        class="res-tab"
        :class="{ active: st.activeSubTab === 'locks' }"
        @click="st.activeSubTab = 'locks'"
      >
        Locked Objects ({{ st.locksRes.locks.length }})
      </button>
    </div>

    <!-- Graceful Permission Notice -->
    <div
      v-if="(st.activeSubTab === 'sessions' && st.sessionsRes.permissionDenied) || (st.activeSubTab === 'locks' && st.locksRes.permissionDenied)"
      class="perm-banner"
    >
      <strong>Restricted Privilege Notice:</strong>
      <span>{{ st.activeSubTab === 'sessions' ? st.sessionsRes.permissionMessage : st.locksRes.permissionMessage }}</span>
    </div>

    <div class="mon-split">
      <div class="mon-grid-wrap">
        <table v-if="st.activeSubTab === 'sessions'" class="mon-table">
          <thead>
            <tr>
              <th>SID</th>
              <th>Serial#</th>
              <th>Username</th>
              <th>Status</th>
              <th>Blocking SID</th>
              <th>Wait Event</th>
              <th>Wait (s)</th>
              <th>Machine</th>
              <th>Program</th>
              <th>SQL ID</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="st.sessionsRes.sessions.length === 0">
              <td colspan="10" class="empty-td">No sessions returned (connect a tab and click Refresh).</td>
            </tr>
            <tr
              v-for="row in st.sessionsRes.sessions"
              :key="row.sid + ':' + row.serial"
              :class="{
                selected: st.selectedSession?.sid === row.sid && st.selectedSession?.serial === row.serial,
                'row-blocking': row.blockingSession !== null
              }"
              @click="st.selectedSession = row"
            >
              <td class="mono">{{ row.sid }}</td>
              <td class="mono">{{ row.serial }}</td>
              <td class="mono"><b>{{ row.username || '-' }}</b></td>
              <td class="mono">{{ row.status }}</td>
              <td class="mono">{{ row.blockingSession ?? '' }}</td>
              <td class="mono">{{ row.event }}</td>
              <td class="mono" style="text-align: right">{{ row.secondsInWait }}</td>
              <td class="mono">{{ row.machine }}</td>
              <td class="mono">{{ row.program }}</td>
              <td class="mono">{{ row.sqlId }}</td>
            </tr>
          </tbody>
        </table>

        <table v-else class="mon-table">
          <thead>
            <tr>
              <th>SID</th>
              <th>Serial#</th>
              <th>Username</th>
              <th>Object Owner</th>
              <th>Object Name</th>
              <th>Type</th>
              <th>Lock Mode</th>
              <th>Machine</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="st.locksRes.locks.length === 0">
              <td colspan="8" class="empty-td">No active object locks found.</td>
            </tr>
            <tr v-for="(l, i) in st.locksRes.locks" :key="l.sid + ':' + l.objectName + ':' + i">
              <td class="mono">{{ l.sid }}</td>
              <td class="mono">{{ l.serial }}</td>
              <td class="mono">{{ l.username }}</td>
              <td class="mono">{{ l.objectOwner }}</td>
              <td class="mono"><b>{{ l.objectName }}</b></td>
              <td class="mono">{{ l.objectType }}</td>
              <td class="mono">{{ l.lockedMode }}</td>
              <td class="mono">{{ l.machine }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Selected Session Detail Inspector -->
      <div v-if="st.activeSubTab === 'sessions' && st.selectedSession" class="mon-detail">
        <div class="det-hdr mono">
          SID {{ st.selectedSession.sid }}, Serial# {{ st.selectedSession.serial }} — {{ st.selectedSession.username }}@{{ st.selectedSession.machine }}
          (Logon: {{ st.selectedSession.logonTime }}) | Event: {{ st.selectedSession.event }}
          <span v-if="st.selectedSession.blockingSession !== null" class="blk-warn">
            [BLOCKED BY SID {{ st.selectedSession.blockingSession }}]
          </span>
        </div>
        <pre class="det-sql mono">{{ st.selectedSession.sqlText || '(No active SQL_TEXT)' }}</pre>
      </div>
    </div>

    <!-- 2-Step Kill Confirmation Modal -->
    <div v-if="killConfirmModal && st.selectedSession" class="modal-bg" @mousedown.self="killConfirmModal = false">
      <div v-draggable-modal class="modal-box" role="dialog" aria-modal="true" aria-label="Confirm Oracle Session Termination">
        <div class="modal-hdr">Confirm Oracle Session Termination</div>
        <div class="modal-body">
          <p class="warn-txt">
            You are about to terminate Oracle session:
            <b class="mono">SID={{ st.selectedSession.sid }}, SERIAL#={{ st.selectedSession.serial }}</b>
            ({{ st.selectedSession.username }} @ {{ st.selectedSession.machine }}).
          </p>
          <pre class="det-sql mono">{{ st.selectedSession.sqlText || '(Idle / No SQL)' }}</pre>
          <label class="chk"><input v-model="killImmediate" type="checkbox" /> Use IMMEDIATE</label>
          <label class="chk" style="margin-top: 6px; color: var(--danger); font-weight: 600">
            <input v-model="killConfirmCheck" type="checkbox" />
            I confirm terminating this Oracle session (Step 2)
          </label>
        </div>
        <div class="modal-ftr">
          <button @click="killConfirmModal = false">Cancel</button>
          <button class="danger" :disabled="!killConfirmCheck || killBusy" @click="confirmKillSession">
            {{ killBusy ? 'Killing...' : 'Execute KILL SESSION' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.mon-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.mon-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 4px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-size: 11px;
}
.mon-toolbar label {
  display: flex;
  align-items: center;
  gap: 4px;
}
.spacer {
  flex: 1;
}
.err-bar {
  padding: 4px 8px;
  background: var(--env-prd-bg);
  color: var(--danger);
  border-bottom: 1px solid var(--border-color);
}
.perm-banner {
  padding: 8px 10px;
  background: var(--env-qas-bg);
  color: var(--env-qas-fg);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  gap: 6px;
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
.mon-split {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.mon-grid-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
  background: var(--bg-surface);
}
.mon-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.mon-table th {
  position: sticky;
  top: 0;
  text-align: left;
  padding: 4px 6px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
}
.mon-table td {
  padding: 3px 6px;
  border-bottom: 1px solid var(--border-color);
  border-right: 1px solid var(--border-color);
  cursor: pointer;
}
.mon-table tr.selected {
  background: var(--bg-selected);
}
.mon-table tr.row-blocking {
  background: var(--env-prd-bg);
}
.mon-detail {
  height: 120px;
  border-top: 2px solid var(--border-color);
  display: flex;
  flex-direction: column;
  background: var(--bg-surface);
}
.det-hdr {
  padding: 3px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-size: 11px;
}
.blk-warn {
  color: var(--danger);
  font-weight: 700;
  margin-left: 8px;
}
.det-sql {
  flex: 1;
  margin: 0;
  padding: 6px 8px;
  overflow: auto;
  font-size: 11px;
  white-space: pre-wrap;
}
.empty-td {
  text-align: center;
  padding: 16px;
  color: var(--text-muted);
}
.modal-bg {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: rgba(0, 0, 0, 0.4);
  display: flex;
  align-items: center;
  justify-content: center;
}
.modal-box {
  width: 480px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
}
.modal-hdr {
  padding: 6px 10px;
  font-weight: 700;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
}
.modal-body {
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.warn-txt {
  margin: 0;
}
.chk {
  display: flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
}
.chk input {
  height: 13px;
}
.modal-ftr {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
  padding: 6px 10px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
</style>
