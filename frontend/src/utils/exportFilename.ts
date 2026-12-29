export const DEFAULT_EXPORT_FILENAME_PATTERN = '{{table}}_{{timestamp}}'

export interface ExportFilenameToken {
  token: string
  label: string
  desc: string
}

export const EXPORT_FILENAME_TOKENS: ExportFilenameToken[] = [
  { token: '{{table}}', label: 'Table', desc: 'Table or sheet name (fallback: query_result)' },
  { token: '{{timestamp}}', label: 'Timestamp', desc: 'Local date & time (YYYYMMDD_HHmmss)' },
  { token: '{{date}}', label: 'Date', desc: 'Local date (YYYYMMDD)' },
  { token: '{{time}}', label: 'Time', desc: 'Local time (HHmmss)' },
  { token: '{{conn}}', label: 'Conn', desc: 'Connection profile name' },
  { token: '{{env}}', label: 'Env', desc: 'Environment tag (DEV / QAS / PRD)' },
  { token: '{{schema}}', label: 'Schema', desc: 'Table owner or Oracle username' },
  { token: '{{db}}', label: 'DB', desc: 'Database / TNS alias (Local DB: workbook name)' },
  { token: '{{tab}}', label: 'Tab', desc: 'Active SQL tab title (without extension)' }
]

export interface ExportFilenameContext {
  table?: string
  conn?: string
  env?: string
  schema?: string
  user?: string
  db?: string
  tab?: string
  now?: Date
}

const TOKEN_RE = /\{\{\s*([A-Za-z0-9_]+)\s*\}\}|\$\{\s*([A-Za-z0-9_]+)\s*\}/g
const HAS_TOKEN_RE = /\{\{\s*[A-Za-z0-9_]+\s*\}\}|\$\{\s*[A-Za-z0-9_]+\s*\}/
const EXT_RE = /\.(xlsx|csv|sql)$/i

export function formatLocalDateParts(now = new Date()): {
  date: string
  time: string
  timestamp: string
} {
  const pad = (n: number) => String(n).padStart(2, '0')
  const date = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}`
  const time = `${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
  return { date, time, timestamp: `${date}_${time}` }
}

export function sanitizeFilenameSegment(raw: string): string {
  return String(raw || '')
    .trim()
    .replace(/[<>:"/\\|?*\x00-\x1f]+/g, '_')
    .replace(/\s+/g, '_')
    .replace(/_{2,}/g, '_')
    .replace(/^[_.]+|[_.]+$/g, '')
}

export function hasExportFilenameTokens(raw: string): boolean {
  return HAS_TOKEN_RE.test(String(raw || ''))
}

export function renderExportFilename(
  pattern: string,
  ctx: ExportFilenameContext,
  ext?: string
): string {
  const tpl = (pattern || '').trim() || DEFAULT_EXPORT_FILENAME_PATTERN
  const parts = formatLocalDateParts(ctx.now ?? new Date())
  const tableVal = sanitizeFilenameSegment(ctx.table || '') || 'query_result'
  const cleanExt = ext ? ext.replace(/^\.+/, '').toLowerCase() : ''

  const values: Record<string, string> = {
    TABLE: tableVal,
    TIMESTAMP: parts.timestamp,
    DATETIME: parts.timestamp,
    DATE: parts.date,
    TIME: parts.time,
    CONN: sanitizeFilenameSegment(ctx.conn || ''),
    CONNECTION: sanitizeFilenameSegment(ctx.conn || ''),
    ENV: sanitizeFilenameSegment(ctx.env || ''),
    SCHEMA: sanitizeFilenameSegment(ctx.schema || ''),
    OWNER: sanitizeFilenameSegment(ctx.schema || ''),
    USER: sanitizeFilenameSegment(ctx.user || ''),
    DB: sanitizeFilenameSegment(ctx.db || ''),
    DATABASE: sanitizeFilenameSegment(ctx.db || ''),
    TAB: sanitizeFilenameSegment(ctx.tab || '')
  }

  let base = tpl.replace(TOKEN_RE, (_m, g1: string | undefined, g2: string | undefined) => {
    const key = (g1 || g2 || '').toUpperCase()
    return Object.prototype.hasOwnProperty.call(values, key) ? values[key] : ''
  })

  if (cleanExt) {
    base = base.replace(EXT_RE, '')
  }

  base = base
    .replace(/[<>:"/\\|?*\x00-\x1f]+/g, '_')
    .replace(/_{2,}/g, '_')
    .replace(/-{2,}/g, '-')
    .replace(/([_-])\./g, '$1')
    .replace(/\.([_-])/g, '$1')
    .replace(/^[_.\-\s]+|[_.\-\s]+$/g, '')

  if (!base) {
    base = tableVal
  }

  return cleanExt ? `${base}.${cleanExt}` : base
}
