import { defineStore } from 'pinia'
import { ref } from 'vue'

export type DialogMode = 'confirm' | 'prompt' | 'alert'
export type DialogTone = 'info' | 'warn' | 'danger'

interface PendingResolve {
  mode: DialogMode
  resolveConfirm?: (v: boolean) => void
  resolvePrompt?: (v: string | null) => void
  resolveAlert?: () => void
}

export const useDialogStore = defineStore('dialog', () => {
  const open = ref(false)
  const mode = ref<DialogMode>('confirm')
  const tone = ref<DialogTone>('info')
  const title = ref('AzurSQL')
  const message = ref('')
  const confirmLabel = ref('OK')
  const cancelLabel = ref('Cancel')
  const placeholder = ref('')
  const inputValue = ref('')

  let pending: PendingResolve | null = null

  function settleCancel() {
    if (!pending) return
    const p = pending
    pending = null
    if (p.mode === 'confirm') p.resolveConfirm?.(false)
    else if (p.mode === 'prompt') p.resolvePrompt?.(null)
    else p.resolveAlert?.()
  }

  function confirm(opts: {
    title?: string
    message: string
    confirmLabel?: string
    cancelLabel?: string
    tone?: DialogTone
  }): Promise<boolean> {
    settleCancel()
    mode.value = 'confirm'
    tone.value = opts.tone ?? 'info'
    title.value = opts.title || 'Confirm — AzurSQL'
    message.value = opts.message
    confirmLabel.value = opts.confirmLabel || 'OK'
    cancelLabel.value = opts.cancelLabel || 'Cancel'
    placeholder.value = ''
    inputValue.value = ''
    open.value = true
    return new Promise<boolean>((resolve) => {
      pending = { mode: 'confirm', resolveConfirm: resolve }
    })
  }

  function prompt(opts: {
    title?: string
    message: string
    defaultValue?: string
    placeholder?: string
    confirmLabel?: string
    cancelLabel?: string
  }): Promise<string | null> {
    settleCancel()
    mode.value = 'prompt'
    tone.value = 'info'
    title.value = opts.title || 'Input — AzurSQL'
    message.value = opts.message
    confirmLabel.value = opts.confirmLabel || 'OK'
    cancelLabel.value = opts.cancelLabel || 'Cancel'
    placeholder.value = opts.placeholder || ''
    inputValue.value = opts.defaultValue ?? ''
    open.value = true
    return new Promise<string | null>((resolve) => {
      pending = { mode: 'prompt', resolvePrompt: resolve }
    })
  }

  function alert(opts: { title?: string; message: string; tone?: DialogTone }): Promise<void> {
    settleCancel()
    mode.value = 'alert'
    tone.value = opts.tone ?? 'info'
    title.value = opts.title || 'Notice — AzurSQL'
    message.value = opts.message
    confirmLabel.value = 'OK'
    cancelLabel.value = ''
    placeholder.value = ''
    inputValue.value = ''
    open.value = true
    return new Promise<void>((resolve) => {
      pending = { mode: 'alert', resolveAlert: resolve }
    })
  }

  function submit() {
    if (!open.value) return
    if (mode.value === 'prompt' && !inputValue.value.trim()) {
      return
    }
    const p = pending
    pending = null
    open.value = false
    if (!p) return
    if (p.mode === 'confirm') p.resolveConfirm?.(true)
    else if (p.mode === 'prompt') p.resolvePrompt?.(inputValue.value)
    else p.resolveAlert?.()
  }

  function cancel() {
    if (!open.value) return
    open.value = false
    settleCancel()
  }

  return {
    open,
    mode,
    tone,
    title,
    message,
    confirmLabel,
    cancelLabel,
    placeholder,
    inputValue,
    confirm,
    prompt,
    alert,
    submit,
    cancel
  }
})
