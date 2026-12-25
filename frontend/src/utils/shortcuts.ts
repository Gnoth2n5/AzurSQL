export type ShortcutAction =
  | 'execute'
  | 'explainPlan'
  | 'commit'
  | 'rollback'
  | 'breakExec'
  | 'recallHistory'
  | 'newSql'
  | 'toggleSidebar'
  | 'formatSql'
  | 'toggleComment'
  | 'reloadCols'
  | 'reloadAllCols'
  | 'pasteAsIn'

export const SHORTCUT_ORDER: ShortcutAction[] = [
  'execute',
  'explainPlan',
  'commit',
  'rollback',
  'breakExec',
  'recallHistory',
  'newSql',
  'toggleSidebar',
  'formatSql',
  'toggleComment',
  'reloadCols',
  'reloadAllCols',
  'pasteAsIn'
]

export const SHORTCUT_LABELS: Record<ShortcutAction, string> = {
  execute: 'Execute SQL / Compile / Run Test',
  explainPlan: 'Explain Plan',
  commit: 'Commit Transaction',
  rollback: 'Rollback Transaction',
  breakExec: 'Break Running Execution',
  recallHistory: 'Recall Query History & Snippets',
  newSql: 'New SQL Window',
  toggleSidebar: 'Toggle Left Sidebar',
  formatSql: 'Format / Beautify SQL',
  toggleComment: 'Toggle Line Comment',
  reloadCols: 'Reload Columns at Cursor',
  reloadAllCols: 'Reload All Schema & Columns',
  pasteAsIn: 'Paste as IN (...) List'
}

export const DEFAULT_KEY_BINDINGS: Record<ShortcutAction, string> = {
  execute: 'F8',
  explainPlan: 'F5',
  commit: 'F10',
  rollback: 'Shift+F10',
  breakExec: 'Shift+Escape',
  recallHistory: 'Ctrl+E',
  newSql: 'Ctrl+N',
  toggleSidebar: 'Ctrl+B',
  formatSql: 'Ctrl+Shift+F',
  toggleComment: 'Ctrl+/',
  reloadCols: 'Ctrl+Shift+R',
  reloadAllCols: 'Ctrl+Alt+Shift+R',
  pasteAsIn: 'Ctrl+Shift+I'
}

function normalizeKeyToken(e: KeyboardEvent): string {
  const k = e.key
  if (!k) return ''
  if (/^F\d{1,2}$/i.test(k)) return k.toUpperCase()
  if (k === 'Escape' || k === 'Esc') return 'Escape'
  if (k === ' ') return 'Space'
  if (k === 'Tab') return 'Tab'
  if (k === 'Enter') return 'Enter'
  if (k === 'Backspace') return 'Backspace'
  if (k === 'Delete') return 'Delete'
  if (k.length === 1) return k.toUpperCase()
  return k
}

export function eventToShortcut(e: KeyboardEvent): string {
  if (['Control', 'Shift', 'Alt', 'Meta'].includes(e.key)) return ''
  const key = normalizeKeyToken(e)
  if (!key) return ''
  const parts: string[] = []
  if (e.ctrlKey || e.metaKey) parts.push('Ctrl')
  if (e.altKey) parts.push('Alt')
  if (e.shiftKey) parts.push('Shift')
  parts.push(key)
  return parts.join('+')
}

export function matchesShortcut(e: KeyboardEvent, binding: string | undefined): boolean {
  if (!binding) return false
  const pressed = eventToShortcut(e)
  if (!pressed) return false
  return pressed.toLowerCase() === binding.trim().toLowerCase()
}

export function formatShortcutBadge(binding: string | undefined, fallback: string): string {
  const b = (binding || fallback || '').trim()
  return b.replace('Escape', 'Esc')
}
