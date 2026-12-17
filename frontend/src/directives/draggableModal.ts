import type { ObjectDirective } from 'vue'

const DEFAULT_HANDLE_SELECTOR = '.modal-hdr, .dlg-hdr, .lob-hdr, .inv-hdr, .pkg-modal-hdr'
const INTERACTIVE_SELECTOR = 'button, a, input, select, textarea, [data-no-drag]'

const cleanupMap = new WeakMap<HTMLElement, () => void>()

export const vDraggableModal: ObjectDirective<HTMLElement, string | undefined> = {
  mounted(el, binding) {
    const selector = binding.value || DEFAULT_HANDLE_SELECTOR
    const handle = el.querySelector<HTMLElement>(selector)
    if (!handle) {
      return
    }

    handle.style.cursor = 'grab'
    handle.style.userSelect = 'none'

    let dx = 0
    let dy = 0
    let removeActiveListeners: (() => void) | null = null

    const onMouseDown = (ev: MouseEvent) => {
      if (ev.button !== 0) {
        return
      }
      const target = ev.target as HTMLElement | null
      if (target?.closest(INTERACTIVE_SELECTOR)) {
        return
      }

      ev.preventDefault()
      const startX = ev.clientX
      const startY = ev.clientY
      const startDx = dx
      const startDy = dy

      const rect = el.getBoundingClientRect()
      const baseLeft = rect.left - dx
      const baseTop = rect.top - dy
      const w = rect.width

      const minDx = -(baseLeft + w - 80)
      const maxDx = window.innerWidth - 80 - baseLeft
      const minDy = -baseTop
      const maxDy = window.innerHeight - 36 - baseTop

      handle.style.cursor = 'grabbing'

      const onMouseMove = (moveEv: MouseEvent) => {
        const nextDx = startDx + (moveEv.clientX - startX)
        const nextDy = startDy + (moveEv.clientY - startY)
        dx = Math.min(maxDx, Math.max(minDx, nextDx))
        dy = Math.min(maxDy, Math.max(minDy, nextDy))
        el.style.transform = `translate3d(${dx}px, ${dy}px, 0)`
      }

      const stopDrag = () => {
        window.removeEventListener('mousemove', onMouseMove)
        window.removeEventListener('mouseup', stopDrag)
        window.removeEventListener('blur', stopDrag)
        removeActiveListeners = null
        handle.style.cursor = 'grab'
      }

      removeActiveListeners = stopDrag
      window.addEventListener('mousemove', onMouseMove)
      window.addEventListener('mouseup', stopDrag)
      window.addEventListener('blur', stopDrag)
    }

    const onDblClick = (ev: MouseEvent) => {
      const target = ev.target as HTMLElement | null
      if (target?.closest(INTERACTIVE_SELECTOR)) {
        return
      }
      dx = 0
      dy = 0
      el.style.transform = ''
    }

    handle.addEventListener('mousedown', onMouseDown)
    handle.addEventListener('dblclick', onDblClick)

    cleanupMap.set(el, () => {
      removeActiveListeners?.()
      handle.removeEventListener('mousedown', onMouseDown)
      handle.removeEventListener('dblclick', onDblClick)
    })
  },

  beforeUnmount(el) {
    cleanupMap.get(el)?.()
    cleanupMap.delete(el)
  }
}
