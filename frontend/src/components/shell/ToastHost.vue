<script setup lang="ts">
import { useToastStore } from '../../stores/toastStore'

const toast = useToastStore()
</script>

<template>
  <div class="toast-host" aria-live="polite">
    <TransitionGroup name="toast-anim">
      <div
        v-for="item in toast.items"
        :key="item.id"
        class="toast-card"
        :class="'t-' + item.kind"
        role="status"
      >
        <span class="t-ico">
          <svg v-if="item.kind === 'success'" viewBox="0 0 16 16" width="14" height="14">
            <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.5" />
            <path d="M5 8.2l2 2.1 4-4.3" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <svg v-else-if="item.kind === 'error'" viewBox="0 0 16 16" width="14" height="14">
            <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.5" />
            <path d="M5.5 5.5l5 5M10.5 5.5l-5 5" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
          </svg>
          <svg v-else-if="item.kind === 'warn'" viewBox="0 0 16 16" width="14" height="14">
            <path d="M8 2.2L14.3 13.5H1.7z" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" />
            <path d="M8 6.3v3.6M8 11.4v.6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
          </svg>
          <svg v-else viewBox="0 0 16 16" width="14" height="14">
            <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.5" />
            <path d="M8 7v4.3M8 4.6v.6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
          </svg>
        </span>
        <span class="t-msg">{{ item.message }}</span>
        <button class="t-close" title="Dismiss" @click="toast.dismiss(item.id)">×</button>
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toast-host {
  position: fixed;
  right: 12px;
  bottom: 30px;
  z-index: var(--z-toast);
  pointer-events: none;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
  max-width: 380px;
}
.toast-card {
  pointer-events: auto;
  min-width: 220px;
  max-width: 380px;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 5px 8px;
  background: var(--bg-surface);
  color: var(--text-primary);
  border: 1px solid var(--border-color);
  border-left-width: 3px;
  border-radius: var(--radius-sm);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.2);
  font-size: 11px;
  line-height: 1.35;
}
.toast-card.t-success {
  border-left-color: var(--success);
}
.toast-card.t-success .t-ico {
  color: var(--success);
}
.toast-card.t-info {
  border-left-color: var(--accent);
}
.toast-card.t-info .t-ico {
  color: var(--accent);
}
.toast-card.t-warn {
  border-left-color: var(--warning);
}
.toast-card.t-warn .t-ico {
  color: var(--warning);
}
.toast-card.t-error {
  border-left-color: var(--danger);
}
.toast-card.t-error .t-ico {
  color: var(--danger);
}
.t-ico {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}
.t-msg {
  flex: 1;
  min-width: 0;
  word-break: break-word;
}
.t-close {
  height: 18px;
  width: 18px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--text-muted);
  font-size: 13px;
  flex-shrink: 0;
}
.t-close:hover {
  color: var(--text-primary);
  background: var(--bg-subtle);
}
.toast-anim-enter-active,
.toast-anim-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}
.toast-anim-enter-from,
.toast-anim-leave-to {
  opacity: 0;
  transform: translateY(8px);
}
</style>
