import { defineStore } from 'pinia'
import { ref } from 'vue'
import { logClient } from '../utils/clientLog'

export type ToastKind = 'success' | 'info' | 'warn' | 'error'

export interface ToastItem {
  id: number
  kind: ToastKind
  message: string
}

let nextToastId = 1

export const useToastStore = defineStore('toast', () => {
  const items = ref<ToastItem[]>([])
  const timers = new Map<number, ReturnType<typeof setTimeout>>()

  function dismiss(id: number) {
    const t = timers.get(id)
    if (t) {
      clearTimeout(t)
      timers.delete(id)
    }
    const idx = items.value.findIndex((x) => x.id === id)
    if (idx >= 0) items.value.splice(idx, 1)
  }

  function push(kind: ToastKind, message: string, durationMs?: number) {
    const clean = message.trim()
    if (!clean) return
    if (kind === 'error' || kind === 'warn') {
      logClient(kind === 'error' ? 'ERROR' : 'WARN', 'TOAST', clean)
    }
    const id = nextToastId++
    while (items.value.length >= 4) {
      const oldest = items.value[0]
      if (oldest) dismiss(oldest.id)
      else break
    }
    items.value.push({ id, kind, message: clean })
    const ttl = durationMs ?? (kind === 'error' || kind === 'warn' ? 4500 : 2800)
    if (ttl > 0) {
      timers.set(
        id,
        setTimeout(() => {
          dismiss(id)
        }, ttl)
      )
    }
  }

  function success(message: string, durationMs?: number) {
    push('success', message, durationMs)
  }
  function info(message: string, durationMs?: number) {
    push('info', message, durationMs)
  }
  function warn(message: string, durationMs?: number) {
    push('warn', message, durationMs)
  }
  function error(message: string, durationMs?: number) {
    push('error', message, durationMs)
  }

  return { items, push, success, info, warn, error, dismiss }
})
