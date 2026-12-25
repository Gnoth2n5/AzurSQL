import type { ObjectDirective } from 'vue'

const DEFAULT_HANDLE_SELECTOR = '.modal-hdr, .dlg-hdr, .lob-hdr, .inv-hdr, .pkg-modal-hdr'
const INTERACTIVE_SELECTOR = 'button, a, input, select, textarea, [data-no-drag]'

type ResizeDir = 'n' | 's' | 'e' | 'w' | 'nw' | 'ne' | 'sw' | 'se'

const RESIZE_SPECS: Array<{ dir: ResizeDir; css: string; cursor: string }> = [
  { dir: 'n', css: 'top:0;left:10px;right:10px;height:5px;', cursor: 'ns-resize' },
  { dir: 's', css: 'bottom:0;left:10px;right:10px;height:5px;', cursor: 'ns-resize' },
  { dir: 'e', css: 'right:0;top:10px;bottom:10px;width:5px;', cursor: 'ew-resize' },
  { dir: 'w', css: 'left:0;top:10px;bottom:10px;width:5px;', cursor: 'ew-resize' },
  { dir: 'nw', css: 'top:0;left:0;width:11px;height:11px;', cursor: 'nwse-resize' },
  { dir: 'ne', css: 'top:0;right:0;width:11px;height:11px;', cursor: 'nesw-resize' },
  { dir: 'sw', css: 'bottom:0;left:0;width:11px;height:11px;', cursor: 'nesw-resize' },
  {
    dir: 'se',
    css:
      'bottom:0;right:0;width:12px;height:12px;opacity:0.75;border-bottom-right-radius:4px;' +
      'background-image:linear-gradient(135deg,transparent 42%,var(--border-strong,var(--border-color)) 42%,var(--border-strong,var(--border-color)) 50%,transparent 50%,transparent 66%,var(--border-strong,var(--border-color)) 66%,var(--border-strong,var(--border-color)) 74%,transparent 74%);',
    cursor: 'nwse-resize'
  }
]

const cleanupMap = new WeakMap<HTMLElement, () => void>()

export const vDraggableModal: ObjectDirective<HTMLElement, string | undefined> = {
  mounted(el, binding) {
    const selector = binding.value || DEFAULT_HANDLE_SELECTOR
    const handle = el.querySelector<HTMLElement>(selector)
    if (!handle) {
      return
    }

    const resizable = Boolean(binding.modifiers.resizable)

    handle.style.cursor = 'grab'
    handle.style.userSelect = 'none'

    let dx = 0
    let dy = 0
    let initialW: number | null = null
    let initialH: number | null = null
    let removeActiveListeners: (() => void) | null = null
    let removeActiveResize: (() => void) | null = null
    const resizeHandles: HTMLElement[] = []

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
      if (resizable) {
        el.style.width = ''
        el.style.height = ''
        el.style.maxWidth = ''
        el.style.maxHeight = ''
      }
    }

    handle.addEventListener('mousedown', onMouseDown)
    handle.addEventListener('dblclick', onDblClick)

    const resizeDetachFns: Array<() => void> = []
    if (resizable) {
      if (getComputedStyle(el).position === 'static') {
        el.style.position = 'relative'
      }
      el.style.boxSizing = 'border-box'

      const PAD = 8
      for (const spec of RESIZE_SPECS) {
        const grip = document.createElement('div')
        grip.setAttribute('data-modal-resize', spec.dir)
        grip.style.cssText = `position:absolute;z-index:20;cursor:${spec.cursor};${spec.css}`

        const onResizeDown = (ev: MouseEvent) => {
          if (ev.button !== 0) {
            return
          }
          ev.preventDefault()
          ev.stopPropagation()

          const startRect = el.getBoundingClientRect()
          const startW = startRect.width
          const startH = startRect.height
          const startX = ev.clientX
          const startY = ev.clientY
          const startDx = dx
          const startDy = dy

          if (initialW === null || initialH === null) {
            initialW = startW
            initialH = startH
          }

          const minW = Math.min(360, Math.round(initialW))
          const minH = Math.min(240, Math.round(initialH))
          const maxW = spec.dir.includes('e')
            ? Math.max(minW, Math.min(window.innerWidth - PAD * 2, window.innerWidth - PAD - startRect.left))
            : spec.dir.includes('w')
              ? Math.max(minW, Math.min(window.innerWidth - PAD * 2, startRect.right - PAD))
              : startW
          const maxH = spec.dir.includes('s')
            ? Math.max(minH, Math.min(window.innerHeight - PAD * 2, window.innerHeight - PAD - startRect.top))
            : spec.dir.includes('n')
              ? Math.max(minH, Math.min(window.innerHeight - PAD * 2, startRect.bottom - PAD))
              : startH

          el.style.maxWidth = 'calc(100vw - 16px)'
          el.style.maxHeight = 'calc(100vh - 16px)'

          const prevUserSelect = document.body.style.userSelect
          const prevCursor = document.body.style.cursor
          document.body.style.userSelect = 'none'
          document.body.style.cursor = spec.cursor

          const onResizeMove = (moveEv: MouseEvent) => {
            let nextW = startW
            let nextH = startH
            let nextDx = startDx
            let nextDy = startDy

            if (spec.dir.includes('e')) {
              nextW = Math.min(maxW, Math.max(minW, startW + (moveEv.clientX - startX)))
              nextDx = startDx + (nextW - startW) / 2
            } else if (spec.dir.includes('w')) {
              nextW = Math.min(maxW, Math.max(minW, startW - (moveEv.clientX - startX)))
              nextDx = startDx - (nextW - startW) / 2
            }

            if (spec.dir.includes('s')) {
              nextH = Math.min(maxH, Math.max(minH, startH + (moveEv.clientY - startY)))
              nextDy = startDy + (nextH - startH) / 2
            } else if (spec.dir.includes('n')) {
              nextH = Math.min(maxH, Math.max(minH, startH - (moveEv.clientY - startY)))
              nextDy = startDy - (nextH - startH) / 2
            }

            dx = nextDx
            dy = nextDy
            el.style.width = `${Math.round(nextW)}px`
            el.style.height = `${Math.round(nextH)}px`
            el.style.transform = `translate3d(${dx}px, ${dy}px, 0)`
          }

          const stopResize = () => {
            window.removeEventListener('mousemove', onResizeMove)
            window.removeEventListener('mouseup', stopResize)
            window.removeEventListener('blur', stopResize)
            document.body.style.userSelect = prevUserSelect
            document.body.style.cursor = prevCursor
            removeActiveResize = null
          }

          removeActiveResize = stopResize
          window.addEventListener('mousemove', onResizeMove)
          window.addEventListener('mouseup', stopResize)
          window.addEventListener('blur', stopResize)
        }

        grip.addEventListener('mousedown', onResizeDown)
        el.appendChild(grip)
        resizeHandles.push(grip)
        resizeDetachFns.push(() => grip.removeEventListener('mousedown', onResizeDown))
      }
    }

    cleanupMap.set(el, () => {
      removeActiveListeners?.()
      removeActiveResize?.()
      handle.removeEventListener('mousedown', onMouseDown)
      handle.removeEventListener('dblclick', onDblClick)
      for (const fn of resizeDetachFns) fn()
      for (const grip of resizeHandles) grip.remove()
    })
  },

  beforeUnmount(el) {
    cleanupMap.get(el)?.()
    cleanupMap.delete(el)
  }
}
