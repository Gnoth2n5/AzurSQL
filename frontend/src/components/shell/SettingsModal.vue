<script setup lang="ts">
import { ref, watch } from 'vue'
import { useConnectionStore } from '../../stores/connectionStore'
import type { AppSettings } from '../../api/azursql'

const connStore = useConnectionStore()
const form = ref<AppSettings>({ ...connStore.settings })
const busy = ref(false)

watch(
  () => connStore.settingsOpen,
  (open) => {
    if (open) {
      form.value = {
        ...connStore.settings,
        recentFiles: [...(connStore.settings.recentFiles ?? [])]
      }
    }
  }
)

async function save() {
  busy.value = true
  try {
    await connStore.savePreferences(form.value)
    connStore.settingsOpen = false
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="connStore.settingsOpen" class="modal-bg" @click.self="connStore.settingsOpen = false">
    <div class="set-modal">
      <div class="modal-hdr">
        <span>Preferences & Appearance — AzurSQL</span>
        <button @click="connStore.settingsOpen = false">×</button>
      </div>

      <div class="modal-body">
        <div class="fld">
          <label>Theme:</label>
          <select v-model="form.theme">
            <option value="classic">Classic Light (PL/SQL Developer 14)</option>
            <option value="night">Night Low-Profile (Dark Shift)</option>
          </select>
        </div>

        <div class="fld">
          <label>Session Mode:</label>
          <select v-model="form.sessionMode">
            <option value="multi">Multi Session (1 per tab)</option>
            <option value="dual">Dual Session (1 Browser + 1 Work)</option>
            <option value="single">Single Session (Shared)</option>
          </select>
        </div>

        <div class="fld">
          <label>Keep-Alive Interval (s):</label>
          <input v-model.number="form.keepAliveSeconds" type="number" min="0" max="600" />
        </div>

        <div class="fld">
          <label>Custom TNS Path:</label>
          <input v-model="form.tnsAdminPath" class="mono" placeholder="Auto-discover TNS_ADMIN / ORACLE_HOME" />
        </div>

        <hr class="sep" />

        <div class="fld">
          <label>Editor Font Family:</label>
          <input v-model="form.editorFontFamily" class="mono" />
        </div>

        <div class="fld">
          <label>Editor Font Size (px):</label>
          <input v-model.number="form.editorFontSize" type="number" min="10" max="22" />
        </div>

        <div class="fld">
          <label>Grid Font Size (px):</label>
          <input v-model.number="form.gridFontSize" type="number" min="10" max="20" />
        </div>

        <div class="fld">
          <label>Date Display Format:</label>
          <select v-model="form.dateFormat">
            <option value="YYYY-MM-DD HH24:MI:SS">YYYY-MM-DD HH24:MI:SS</option>
            <option value="DD/MM/YYYY HH24:MI:SS">DD/MM/YYYY HH24:MI:SS</option>
            <option value="YYYY-MM-DD">YYYY-MM-DD</option>
          </select>
        </div>

        <div class="fld">
          <label>Number Display Format:</label>
          <select v-model="form.numberFormat">
            <option value="plain">Plain (1234567.89)</option>
            <option value="grouped">Grouped (1,234,567.89)</option>
          </select>
        </div>
      </div>

      <div class="modal-ftr">
        <button @click="connStore.settingsOpen = false">Cancel</button>
        <button class="primary" :disabled="busy" @click="save">Save Preferences</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-bg {
  position: fixed;
  inset: 0;
  z-index: 98;
  background: rgba(0, 0, 0, 0.42);
  display: flex;
  align-items: center;
  justify-content: center;
}
.set-modal {
  width: 460px;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
}
.modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-weight: 700;
}
.modal-body {
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.fld {
  display: grid;
  grid-template-columns: 155px 1fr;
  align-items: center;
  gap: 8px;
}
.sep {
  border: none;
  border-top: 1px solid var(--border-color);
  width: 100%;
  margin: 2px 0;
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
