<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { useToastStore } from '../../stores/toastStore'

const props = defineProps<{
  open: boolean
  text: string
  title?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const toast = useToastStore()

async function copyText() {
  if (!props.text) return
  try {
    await navigator.clipboard.writeText(props.text)
    toast.success('Copied to clipboard.')
  } catch (e) {
    toast.error('Copy failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

function onKeyDown(e: KeyboardEvent) {
  if (!props.open) return
  if (e.key === 'Escape' || e.key === 'Enter') {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown, true))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown, true))
</script>

<template>
  <div v-if="open" class="modal-backdrop" @mousedown.self="emit('close')">
    <div v-draggable-modal class="modal-box" role="dialog" aria-modal="true" :aria-label="title || 'Information'">
      <div class="modal-hdr">
        <span>{{ title || 'Information' }}</span>
        <button class="hdr-close" title="Close (Esc)" @click="emit('close')">×</button>
      </div>

      <div class="modal-body">
        <span class="info-ico" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="32" height="32">
            <circle cx="12" cy="12" r="10.5" fill="var(--accent)" />
            <circle cx="12" cy="7.3" r="1.4" fill="#ffffff" />
            <rect x="10.75" y="10.2" width="2.5" height="7.5" rx="1.1" fill="#ffffff" />
          </svg>
        </span>
        <div class="info-text">{{ text }}</div>
      </div>

      <div class="modal-ftr">
        <button @click="copyText">Copy</button>
        <div class="spacer"></div>
        <button class="primary ok-btn" @click="emit('close')">OK</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.32);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 80;
}
.modal-box {
  width: 500px;
  max-width: calc(100vw - 32px);
  max-height: 70vh;
  background: var(--bg-surface);
  border: 1px solid var(--border-color);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.28);
  display: flex;
  flex-direction: column;
  color: var(--text-primary);
}
.modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 10px;
  background: var(--sb-bg);
  color: #ffffff;
  border-bottom: 1px solid var(--sb-border);
  font-weight: 600;
  font-size: 12px;
}
.hdr-close {
  background: transparent;
  border: none;
  color: var(--sb-text);
  font-size: 15px;
  line-height: 1;
  padding: 0 4px;
  cursor: pointer;
}
.hdr-close:hover {
  color: #ffffff;
}
.modal-body {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  padding: 16px 16px 14px;
  overflow: auto;
}
.info-ico {
  flex-shrink: 0;
  line-height: 0;
  margin-top: 1px;
}
.info-text {
  flex: 1;
  min-width: 0;
  font-size: 12.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
  user-select: text;
}
.modal-ftr {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 12px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
.spacer {
  flex: 1;
}
.ok-btn {
  min-width: 72px;
}
</style>
