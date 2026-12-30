<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { azurApi } from '../../api/azursql'
import { useConnectionStore } from '../../stores/connectionStore'
import { useToastStore } from '../../stores/toastStore'
import { buildPluginThemePayload } from '../../styles/themes'

const props = defineProps<{
  tabId: string
  active: boolean
}>()

const connStore = useConnectionStore()
const toast = useToastStore()
const frameRef = ref<HTMLIFrameElement | null>(null)
const hasAppOverlay = ref(false)
let overlayObserver: MutationObserver | null = null
let frameResizeObserver: ResizeObserver | null = null
let rectRafId: number | null = null

const OVERLAY_SEL = '[role="dialog"], .menu-drop, .tb-split-drop, .ctx-menu, .sb-ctx, .strip-drop'

const tabObj = computed(() => connStore.tabs.find((t) => t.tabId === props.tabId) ?? null)

function refreshOverlayState() {
  const next = Boolean(document.querySelector(OVERLAY_SEL))
  if (next !== hasAppOverlay.value) {
    hasAppOverlay.value = next
  }
}

function scheduleSyncHostRect() {
  if (rectRafId !== null) return
  rectRafId = requestAnimationFrame(() => {
    rectRafId = null
    syncHostRectToFrame()
  })
}

function syncHostRectToFrame() {
  const el = frameRef.value
  if (!el?.contentWindow) return
  const r = el.getBoundingClientRect()
  const visible = Boolean(props.active && !connStore.pluginsHidden && !hasAppOverlay.value && r.width > 0 && r.height > 0)
  try {
    el.contentWindow.postMessage(
      {
        type: 'azur:host-rect',
        x: r.left,
        y: r.top,
        width: r.width,
        height: r.height,
        dpr: window.devicePixelRatio || 1,
        visible
      },
      '*'
    )
  } catch {
    // ignore before load
  }
}

function syncThemeToFrame() {
  try {
    frameRef.value?.contentWindow?.postMessage(
      buildPluginThemePayload(connStore.activeTheme),
      '*'
    )
  } catch {
    // ignore cross-origin before load
  }
}

function syncSettingsToFrame() {
  try {
    frameRef.value?.contentWindow?.postMessage(
      {
        type: 'azur:settings',
        exportFilenamePattern: connStore.settings.exportFilenamePattern || '{{table}}_{{timestamp}}'
      },
      '*'
    )
  } catch {
    // ignore cross-origin before load
  }
}

function flushPendingAction() {
  const act = connStore.pendingPluginAction
  const pid = tabObj.value?.pluginId || ''
  if (!act || !pid || act.pluginId !== pid || !frameRef.value?.contentWindow) return
  try {
    frameRef.value.contentWindow.postMessage(act.payload, '*')
    connStore.clearPendingPluginAction(act.seq)
  } catch {
    // retry on load
  }
}

function onFrameLoad() {
  syncThemeToFrame()
  syncSettingsToFrame()
  flushPendingAction()
  scheduleSyncHostRect()
}

async function onMessage(ev: MessageEvent) {
  if (!frameRef.value || ev.source !== frameRef.value.contentWindow) return
  const d = ev.data || {}
  const pid = tabObj.value?.pluginId || ''

  if (d.type === 'azur:boss-key') {
    connStore.togglePluginBossKey()
  } else if (d.type === 'azur:request-host-rect') {
    scheduleSyncHostRect()
  } else if (d.type === 'azur:set-tab-title' && typeof d.title === 'string' && tabObj.value) {
    const clean = d.title.trim()
    if (clean) tabObj.value.title = clean
  } else if (d.type === 'azur:open-extensions-folder' && pid) {
    try {
      await azurApi.openPluginExtensionsFolder(pid)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e))
    }
  } else if (d.type === 'azur:install-extension' && pid) {
    try {
      const info = await azurApi.installExtensionFolder(pid)
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:extension-installed', ok: true, info },
        '*'
      )
      if (info?.id) {
        toast.success(`Installed extension: ${info.name}`)
      }
    } catch (e) {
      const errMsg = e instanceof Error ? e.message : String(e)
      toast.error('Install extension failed: ' + errMsg)
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:extension-installed', ok: false, error: errMsg },
        '*'
      )
    }
  } else if (d.type === 'azur:browse-dir') {
    try {
      const path = await azurApi.chooseDirectory(String(d.title || 'Select Export Folder'))
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:browse-dir-result', reqId: d.reqId, path: path || '' },
        '*'
      )
    } catch (e) {
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:browse-dir-result', reqId: d.reqId, path: '', error: e instanceof Error ? e.message : String(e) },
        '*'
      )
    }
  } else if (d.type === 'azur:browse-html-file') {
    try {
      const path = await azurApi.chooseHTMLFile(String(d.title || 'Open HTML File'))
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:browse-html-file-result', reqId: d.reqId, path: path || '' },
        '*'
      )
    } catch (e) {
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:browse-html-file-result', reqId: d.reqId, path: '', error: e instanceof Error ? e.message : String(e) },
        '*'
      )
    }
  } else if (d.type === 'azur:copy-text') {
    try {
      await navigator.clipboard.writeText(String(d.text ?? ''))
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:copy-text-result', reqId: d.reqId, ok: true },
        '*'
      )
    } catch (e) {
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:copy-text-result', reqId: d.reqId, ok: false, error: e instanceof Error ? e.message : String(e) },
        '*'
      )
    }
  } else if (d.type === 'azur:read-clipboard-image') {
    try {
      if (!navigator.clipboard || typeof navigator.clipboard.read !== 'function') {
        throw new Error('Clipboard image read API unavailable')
      }
      const items = await navigator.clipboard.read()
      let foundMime = ''
      let foundBuf: ArrayBuffer | null = null
      for (const item of items) {
        const imgType = item.types.find((t) => t.startsWith('image/'))
        if (imgType) {
          const blob = await item.getType(imgType)
          foundBuf = await blob.arrayBuffer()
          foundMime = imgType
          break
        }
      }
      if (foundBuf) {
        frameRef.value?.contentWindow?.postMessage(
          { type: 'azur:read-clipboard-image-result', reqId: d.reqId, ok: true, mime: foundMime, buffer: foundBuf },
          '*',
          [foundBuf]
        )
      } else {
        frameRef.value?.contentWindow?.postMessage(
          { type: 'azur:read-clipboard-image-result', reqId: d.reqId, ok: false, empty: true, error: 'No image found in clipboard' },
          '*'
        )
      }
    } catch (e) {
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:read-clipboard-image-result', reqId: d.reqId, ok: false, error: e instanceof Error ? e.message : String(e) },
        '*'
      )
    }
  } else if (d.type === 'azur:write-clipboard-image' && d.buffer instanceof ArrayBuffer) {
    try {
      const mime = String(d.mime || 'image/png')
      const blob = new Blob([d.buffer], { type: mime })
      await navigator.clipboard.write([new ClipboardItem({ [mime]: blob })])
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:write-clipboard-image-result', reqId: d.reqId, ok: true },
        '*'
      )
    } catch (e) {
      frameRef.value?.contentWindow?.postMessage(
        { type: 'azur:write-clipboard-image-result', reqId: d.reqId, ok: false, error: e instanceof Error ? e.message : String(e) },
        '*'
      )
    }
  }
}

watch(
  () => [props.active, connStore.pluginsHidden, hasAppOverlay.value, connStore.settingsOpen, connStore.logonOpen],
  ([isActive]) => {
    if (!isActive && frameRef.value && document.activeElement === frameRef.value) {
      frameRef.value.blur()
    }
    scheduleSyncHostRect()
  }
)

watch(
  () => connStore.activeTheme,
  () => {
    syncThemeToFrame()
  }
)

watch(
  () => connStore.settings.exportFilenamePattern,
  () => {
    syncSettingsToFrame()
  }
)

watch(
  () => connStore.pendingPluginAction,
  () => {
    flushPendingAction()
  }
)

watch(
  () => frameRef.value,
  (el, prev) => {
    if (prev && frameResizeObserver) frameResizeObserver.unobserve(prev)
    if (el && frameResizeObserver) frameResizeObserver.observe(el)
    scheduleSyncHostRect()
  }
)

onMounted(() => {
  window.addEventListener('message', onMessage)
  window.addEventListener('resize', scheduleSyncHostRect)
  if (typeof ResizeObserver !== 'undefined') {
    frameResizeObserver = new ResizeObserver(scheduleSyncHostRect)
    if (frameRef.value) frameResizeObserver.observe(frameRef.value)
  }
  overlayObserver = new MutationObserver(() => {
    refreshOverlayState()
  })
  overlayObserver.observe(document.body, { childList: true, subtree: true })
  refreshOverlayState()
  scheduleSyncHostRect()
})

onUnmounted(() => {
  const pid = tabObj.value?.pluginId || ''
  const pUrl = tabObj.value?.pluginUrl || ''
  if (pid === 'mini-web' && pUrl) {
    try {
      const u = new URL(pUrl)
      const tok = u.searchParams.get('token') || ''
      if (tok) {
        void fetch(`${u.origin}/api/native-web/${encodeURIComponent(pid)}/cmd?token=${encodeURIComponent(tok)}`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ cmd: 'quit' }),
          keepalive: true
        }).catch(() => {})
      }
    } catch {
      // ignore invalid URL
    }
  }
  if (rectRafId !== null) {
    cancelAnimationFrame(rectRafId)
    rectRafId = null
  }
  overlayObserver?.disconnect()
  overlayObserver = null
  frameResizeObserver?.disconnect()
  frameResizeObserver = null
  window.removeEventListener('resize', scheduleSyncHostRect)
  window.removeEventListener('message', onMessage)
})
</script>

<template>
  <div class="plugin-tab-wrap" :class="{ 'plugin-tab-hidden': !props.active }">
    <iframe
      v-if="tabObj?.pluginUrl"
      ref="frameRef"
      :src="tabObj.pluginUrl"
      allow="clipboard-read; clipboard-write"
      class="plugin-iframe"
      @load="onFrameLoad"
    ></iframe>
    <div v-else class="plugin-empty mono">Plug-in URL unavailable.</div>
  </div>
</template>

<style scoped>
.plugin-tab-wrap {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface);
}
.plugin-tab-hidden {
  position: absolute;
  inset: 0;
  visibility: hidden;
  pointer-events: none;
  z-index: -1;
}
.plugin-iframe {
  width: 100%;
  height: 100%;
  flex: 1;
  border: none;
  background: var(--bg-surface);
}
.plugin-empty {
  padding: 16px;
  color: var(--text-muted);
}
</style>
