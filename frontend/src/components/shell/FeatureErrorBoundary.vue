<script setup lang="ts">
import { onErrorCaptured, ref } from 'vue'
import { azurApi, isWailsRuntime } from '../../api/azursql'

const props = defineProps<{
  featureName: string
  floating?: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const errorMsg = ref('')
const errorDetail = ref('')
const reloadKey = ref(0)

onErrorCaptured((err) => {
  const message = err instanceof Error ? err.message : String(err)
  const stack = err instanceof Error ? err.stack || '' : ''
  errorMsg.value = message
  errorDetail.value = stack
  if (isWailsRuntime()) {
    azurApi.logClientEvent('ERROR', 'BOUNDARY', `${props.featureName} crashed`, `${message}\n${stack}`).catch(() => {})
  }
  // Stop error propagation so the rest of AzurSQL remains completely unaffected.
  return false
})

function handleReload() {
  errorMsg.value = ''
  errorDetail.value = ''
  reloadKey.value++
}
</script>

<template>
  <div v-if="errorMsg" class="feature-error-card" :class="{ floating: props.floating }">
    <div class="fec-box">
      <div class="fec-title">{{ featureName }} encountered an unexpected error</div>
      <div class="fec-msg mono">{{ errorMsg }}</div>
      <p class="fec-hint">Other AzurSQL windows and database sessions were not affected.</p>
      <div class="fec-actions">
        <button class="primary" @click="handleReload">Reload Feature</button>
        <button @click="emit('close')">Close Tab</button>
      </div>
    </div>
  </div>
  <div v-else :key="reloadKey" :class="props.floating ? 'feature-boundary-floating' : 'feature-boundary-host'">
    <slot />
  </div>
</template>

<style scoped>
.feature-boundary-host {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  flex: 1;
}
.feature-boundary-floating {
  display: contents;
}
.feature-error-card {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
  padding: 24px;
  background: var(--bg-surface);
}
.feature-error-card.floating {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal, 300);
  background: rgba(0, 0, 0, 0.38);
}
.fec-box {
  max-width: 480px;
  width: 100%;
  border: 1px solid var(--danger);
  background: var(--bg-chrome);
  padding: 16px;
  border-radius: 2px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.fec-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--danger);
}
.fec-msg {
  font-size: 11px;
  color: var(--text-primary);
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  padding: 8px;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 140px;
  overflow-y: auto;
}
.fec-hint {
  margin: 0;
  font-size: 11px;
  color: var(--text-muted);
}
.fec-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
