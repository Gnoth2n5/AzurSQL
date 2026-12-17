<script setup lang="ts">
import { computed, ref } from 'vue'

const props = defineProps<{
  lines: string[]
  enabled: boolean
}>()

const emit = defineEmits<{
  (e: 'toggleEnabled'): void
  (e: 'clear'): void
}>()

const search = ref('')
const copied = ref(false)

const filteredLines = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return props.lines
  return props.lines.filter((l) => l.toLowerCase().includes(q))
})

async function copyAll() {
  const txt = filteredLines.value.join('\n')
  if (!txt) return
  await navigator.clipboard.writeText(txt).catch(() => {})
  copied.value = true
  setTimeout(() => {
    copied.value = false
  }, 1200)
}
</script>

<template>
  <div class="dbms-wrap">
    <div class="dbms-bar">
      <label class="dbms-chk">
        <input type="checkbox" :checked="enabled" @change="emit('toggleEnabled')" />
        Enable DBMS_OUTPUT
      </label>
      <input v-model="search" class="dbms-filter" placeholder="Filter output lines..." />
      <span class="dbms-cnt mono">{{ filteredLines.length }}/{{ lines.length }} lines</span>
      <button :disabled="filteredLines.length === 0" @click="copyAll">
        {{ copied ? 'Copied' : 'Copy' }}
      </button>
      <button :disabled="lines.length === 0" @click="emit('clear')">Clear</button>
    </div>
    <div class="dbms-log mono">
      <div v-if="filteredLines.length === 0" class="dbms-empty">
        {{ enabled ? 'No DBMS_OUTPUT lines captured.' : 'DBMS_OUTPUT capture is disabled for this window.' }}
      </div>
      <div v-for="(ln, idx) in filteredLines" :key="idx" class="dbms-line">
        <span class="ln-num">{{ idx + 1 }}</span>
        <span class="ln-txt">{{ ln }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dbms-wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.dbms-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 3px 6px;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--border-color);
  font-size: 11px;
}
.dbms-chk {
  display: flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}
.dbms-chk input {
  height: 13px;
}
.dbms-filter {
  width: 180px;
}
.dbms-cnt {
  color: var(--text-muted);
  margin-left: auto;
  font-size: 10px;
}
.dbms-log {
  flex: 1;
  overflow: auto;
  padding: 4px 8px;
  background: var(--bg-surface);
  font-size: 12px;
}
.dbms-empty {
  color: var(--text-muted);
  padding: 6px 0;
}
.dbms-line {
  display: flex;
  gap: 8px;
  padding: 1px 0;
  border-bottom: 1px dashed var(--border-color);
  white-space: pre-wrap;
  word-break: break-word;
}
.ln-num {
  color: var(--text-muted);
  min-width: 28px;
  text-align: right;
  user-select: none;
}
</style>
