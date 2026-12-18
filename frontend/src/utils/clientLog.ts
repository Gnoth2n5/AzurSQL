import type { App } from 'vue'
import { azurApi, isWailsRuntime } from '../api/azursql'

const WINDOW_MS = 10_000
const MAX_LOGS_PER_WINDOW = 120

let winStart = 0
let winCount = 0
let inLogger = false
let installed = false

function formatArg(a: unknown): string {
  if (a instanceof Error) {
    return a.stack ? `${a.message} | ${a.stack}` : a.message
  }
  if (typeof a === 'string') return a
  try {
    return JSON.stringify(a)
  } catch {
    return String(a)
  }
}

export function logClient(
  level: 'INFO' | 'WARN' | 'ERROR',
  source: string,
  message: string,
  detail = ''
): void {
  if (!isWailsRuntime() || inLogger) return
  const msg = message.trim()
  if (!msg && !detail.trim()) return

  const now = Date.now()
  if (now - winStart > WINDOW_MS) {
    winStart = now
    winCount = 0
  }
  if (winCount >= MAX_LOGS_PER_WINDOW) return
  winCount++

  inLogger = true
  try {
    void azurApi.logClientEvent(level, source, msg, detail).catch(() => {})
  } catch {
    // ignore logging bridge failures
  } finally {
    inLogger = false
  }
}

export function installGlobalErrorLogging(app: App): void {
  if (installed) return
  installed = true

  app.config.errorHandler = (err, instance, info) => {
    const compName =
      (instance?.$options as { name?: string; __name?: string } | undefined)?.name ||
      (instance?.$options as { __name?: string } | undefined)?.__name ||
      'AnonymousComponent'
    const msg = err instanceof Error ? err.message : String(err)
    const detail = `component=${compName} hook=${info}${err instanceof Error && err.stack ? ' | ' + err.stack : ''}`
    logClient('ERROR', 'VUE', msg, detail)
  }

  window.addEventListener('error', (ev) => {
    const loc = ev.filename ? `${ev.filename}:${ev.lineno}:${ev.colno}` : ''
    const stack = ev.error instanceof Error && ev.error.stack ? ev.error.stack : ''
    const detail = [loc, stack].filter(Boolean).join(' | ')
    logClient('ERROR', 'WINDOW', ev.message || 'Uncaught window error', detail)
  })

  window.addEventListener('unhandledrejection', (ev) => {
    const r = ev.reason
    const msg = r instanceof Error ? r.message : formatArg(r)
    const stack = r instanceof Error && r.stack ? r.stack : ''
    logClient('ERROR', 'PROMISE', msg || 'Unhandled promise rejection', stack)
  })

  const origConsoleError = console.error.bind(console)
  console.error = (...args: unknown[]) => {
    origConsoleError(...args)
    if (!inLogger) {
      const text = args.map(formatArg).join(' ')
      if (text) {
        logClient('ERROR', 'CONSOLE', text)
      }
    }
  }
}
