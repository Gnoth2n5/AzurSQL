<script setup lang="ts">
import { computed } from 'vue'
import { useProgramStore } from '../../stores/programStore'
import { useBrowserStore } from '../../stores/browserStore'
import AppIcon from '../shell/AppIcon.vue'

const prog = useProgramStore()
const browser = useBrowserStore()

const selectedCount = computed(() => {
  return prog.invalidItems.filter((it) => prog.invalidSelectedKeys[prog.invalidKey(it)]).length
})

function toggleAll(checked: boolean) {
  const next: Record<string, boolean> = {}
  for (const it of prog.invalidItems) {
    next[prog.invalidKey(it)] = checked
  }
  prog.invalidSelectedKeys = next
}

async function editInvalid(owner: string, objType: string, objName: string) {
  prog.invalidModalOpen = false
  await prog.openDbObject(owner, objType, objName)
}
</script>

<template>
  <div v-if="prog.invalidModalOpen" class="modal-backdrop" @mousedown.self="!prog.invalidCompiling && (prog.invalidModalOpen = false)">
    <div v-draggable-modal.resizable class="inv-modal" role="dialog" aria-modal="true" aria-label="Compile Invalid Objects">
      <header class="inv-hdr">
        <span>Compile Invalid Objects</span>
        <button @click="prog.invalidModalOpen = false">×</button>
      </header>

      <div class="inv-bar">
        <label>Owner:</label>
        <select v-model="prog.invalidOwnerScope" @change="prog.loadInvalidObjects">
          <option value="MY">My Objects (USER_OBJECTS)</option>
          <option value="ALL">All Accessible (ALL_OBJECTS)</option>
          <option v-for="o in browser.owners" :key="o" :value="o">{{ o }}</option>
        </select>

        <button :disabled="prog.invalidLoading || prog.invalidCompiling" @click="prog.loadInvalidObjects">
          <AppIcon name="refresh" :size="12" /> Scan
        </button>

        <div class="spacer"></div>

        <button
          class="primary"
          :disabled="prog.invalidCompiling || selectedCount === 0"
          @click="prog.runInvalidCompile(true)"
        >
          Compile Selected ({{ selectedCount }})
        </button>
        <button
          :disabled="prog.invalidCompiling || prog.invalidItems.length === 0"
          @click="prog.runInvalidCompile(false)"
        >
          Compile All
        </button>
        <button
          v-if="prog.invalidCompiling"
          class="danger"
          @click="prog.cancelInvalidCompile"
        >
          Stop
        </button>
      </div>

      <div v-if="prog.invalidCompiling || prog.invalidProgress.total > 0" class="inv-prog mono">
        Progress: {{ prog.invalidProgress.index }} / {{ prog.invalidProgress.total }}
        <span v-if="prog.invalidProgress.current"> — {{ prog.invalidProgress.current }}</span>
      </div>

      <div v-if="prog.invalidError" class="inv-err">{{ prog.invalidError }}</div>

      <div class="inv-table-wrap">
        <div v-if="prog.invalidLoading" class="inv-empty">Scanning invalid objects...</div>
        <div v-else-if="prog.invalidItems.length === 0" class="inv-empty">
          No invalid objects found in scope "{{ prog.invalidOwnerScope }}".
        </div>
        <table v-else class="inv-table mono">
          <thead>
            <tr>
              <th>
                <input
                  type="checkbox"
                  :checked="selectedCount === prog.invalidItems.length && prog.invalidItems.length > 0"
                  @change="toggleAll(($event.target as HTMLInputElement).checked)"
                />
              </th>
              <th>Owner</th>
              <th>Object Name</th>
              <th>Type</th>
              <th>Status</th>
              <th>Outcome</th>
              <th>Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="it in prog.invalidItems" :key="prog.invalidKey(it)">
              <td>
                <input v-model="prog.invalidSelectedKeys[prog.invalidKey(it)]" type="checkbox" />
              </td>
              <td>{{ it.owner }}</td>
              <td>{{ it.objectName }}</td>
              <td>{{ it.objectType }}</td>
              <td
                :class="
                  (prog.invalidOutcomes[prog.invalidKey(it)]?.status || it.status) === 'VALID'
                    ? 'st-valid'
                    : 'st-invalid'
                "
              >
                {{ prog.invalidOutcomes[prog.invalidKey(it)]?.status || it.status }}
              </td>
              <td class="msg-cell">
                {{ prog.invalidOutcomes[prog.invalidKey(it)]?.message || '' }}
              </td>
              <td>
                <button @click="editInvalid(it.owner, it.objectType, it.objectName)">Edit</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.45);
  z-index: var(--z-modal);
  display: flex;
  align-items: center;
  justify-content: center;
}
.inv-modal {
  width: 780px;
  max-width: 94vw;
  height: 520px;
  max-height: 88vh;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.3);
}
.inv-hdr {
  height: 28px;
  padding: 0 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}
.inv-bar {
  padding: 5px 8px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  display: flex;
  align-items: center;
  gap: 6px;
}
.spacer {
  flex: 1;
}
.inv-prog {
  padding: 3px 8px;
  font-size: 11px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-color);
}
.inv-err {
  padding: 4px 8px;
  color: var(--danger);
  background: var(--env-prd-bg);
  font-size: 11px;
}
.inv-table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
.inv-empty {
  padding: 20px;
  text-align: center;
  color: var(--text-muted);
}
.inv-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
}
.inv-table th,
.inv-table td {
  padding: 3px 8px;
  border-bottom: 1px solid var(--border-color);
  text-align: left;
}
.inv-table th {
  background: var(--bg-subtle);
  position: sticky;
  top: 0;
}
.inv-table input[type='checkbox'] {
  height: auto;
}
.st-valid {
  color: var(--env-dev-fg);
  font-weight: 700;
}
.st-invalid {
  color: var(--danger);
  font-weight: 700;
}
.msg-cell {
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
