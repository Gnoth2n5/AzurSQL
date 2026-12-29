<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useDialogStore } from '../../stores/dialogStore'
import appIcon from '../../assets/app-icon.png'

const dialog = useDialogStore()
const inputRef = ref<HTMLInputElement | null>(null)
const okBtnRef = ref<HTMLButtonElement | null>(null)

watch(
  () => dialog.open,
  async (isOpen) => {
    if (!isOpen) return
    await nextTick()
    if (dialog.mode === 'prompt' && inputRef.value) {
      inputRef.value.focus()
      inputRef.value.select()
    } else if (okBtnRef.value) {
      okBtnRef.value.focus()
    }
  }
)

function onDialogKeyDown(e: KeyboardEvent) {
  if (!dialog.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    dialog.cancel()
  } else if (e.key === 'Enter') {
    if (dialog.mode === 'prompt' && !dialog.inputValue.trim()) {
      e.preventDefault()
      return
    }
    e.preventDefault()
    e.stopPropagation()
    dialog.submit()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onDialogKeyDown, true)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onDialogKeyDown, true)
})
</script>

<template>
  <div v-if="dialog.open" class="dlg-backdrop" @mousedown.self="dialog.cancel()">
    <div v-draggable-modal class="dlg-box" role="dialog" aria-modal="true" :aria-label="dialog.title">
      <div class="dlg-hdr">
        <span class="dlg-title"><img :src="appIcon" alt="" class="dlg-hdr-icon" />{{ dialog.title }}</span>
        <button class="dlg-x" title="Close (Esc)" @click="dialog.cancel()">×</button>
      </div>

      <div class="dlg-body">
        <div class="dlg-row">
          <span class="dlg-ico" :class="'tone-' + dialog.tone">
            <svg v-if="dialog.tone === 'danger'" viewBox="0 0 20 20" width="22" height="22">
              <circle cx="10" cy="10" r="8.5" fill="none" stroke="currentColor" stroke-width="1.6" />
              <path d="M7 7l6 6M13 7l-6 6" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
            </svg>
            <svg v-else-if="dialog.tone === 'warn'" viewBox="0 0 20 20" width="22" height="22">
              <path d="M10 2.5L18.2 17H1.8z" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" />
              <path d="M10 7.6v4.6M10 14.2v.8" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
            </svg>
            <svg v-else viewBox="0 0 20 20" width="22" height="22">
              <circle cx="10" cy="10" r="8.5" fill="none" stroke="currentColor" stroke-width="1.6" />
              <path d="M10 8.5v5.5M10 5.5v.8" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
            </svg>
          </span>

          <div class="dlg-content">
            <div class="dlg-msg">{{ dialog.message }}</div>
            <input
              v-if="dialog.mode === 'prompt'"
              ref="inputRef"
              v-model="dialog.inputValue"
              class="dlg-input"
              :placeholder="dialog.placeholder"
            />
          </div>
        </div>
      </div>

      <div class="dlg-ftr">
        <button
          v-if="dialog.mode !== 'alert'"
          class="dlg-btn"
          @click="dialog.cancel()"
        >
          {{ dialog.cancelLabel }}
        </button>
        <button
          ref="okBtnRef"
          class="dlg-btn"
          :class="dialog.tone === 'danger' ? 'danger' : 'primary'"
          :disabled="dialog.mode === 'prompt' && !dialog.inputValue.trim()"
          @click="dialog.submit()"
        >
          {{ dialog.confirmLabel }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dlg-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-dialog);
  background: rgba(15, 23, 25, 0.48);
  display: flex;
  align-items: center;
  justify-content: center;
}
.dlg-box {
  width: 390px;
  max-width: 92vw;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.32);
  overflow: hidden;
}
.dlg-hdr {
  height: 28px;
  padding: 0 8px 0 10px;
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  border-bottom: 1px solid var(--sb-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  font-weight: 600;
}
.dlg-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dlg-hdr-icon {
  width: 14px;
  height: 14px;
  border-radius: 2px;
  flex-shrink: 0;
  display: block;
}
.dlg-x {
  height: 20px;
  width: 20px;
  padding: 0;
  border: none;
  border-radius: 2px;
  background: transparent;
  color: var(--sb-muted);
  font-size: 14px;
}
.dlg-x:hover {
  background: var(--sb-hover);
  color: var(--sb-text-strong);
}
.dlg-body {
  padding: 12px 14px;
}
.dlg-row {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}
.dlg-ico {
  flex-shrink: 0;
  display: inline-flex;
  margin-top: 1px;
}
.dlg-ico.tone-info {
  color: var(--accent);
}
.dlg-ico.tone-warn {
  color: var(--env-qas-fg);
}
.dlg-ico.tone-danger {
  color: var(--danger);
}
.dlg-content {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.dlg-msg {
  font-size: 12px;
  line-height: 1.45;
  white-space: pre-line;
  word-break: break-word;
  user-select: text;
}
.dlg-input {
  width: 100%;
  height: 24px;
  padding: 2px 6px;
  border-radius: 2px;
}
.dlg-ftr {
  padding: 7px 12px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}
.dlg-btn {
  height: 24px;
  padding: 0 12px;
  border-radius: 2px;
  font-size: 11px;
  font-weight: 600;
}
.dlg-btn:disabled {
  opacity: 0.45;
}
</style>
