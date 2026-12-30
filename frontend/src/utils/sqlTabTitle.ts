const SQL_LABEL_STOPWORDS = new Set([
  'DUAL',
  'SELECT',
  'WHERE',
  'SET',
  'VALUES',
  'TABLE',
  'LATERAL',
  'ONLY',
  'EACH',
  'ROW'
])

export function stripSqlCommentsAndStrings(sql: string): string {
  const out: string[] = new Array(sql.length)
  let i = 0
  while (i < sql.length) {
    const ch = sql[i]
    const next = i + 1 < sql.length ? sql[i + 1] : ''
    if (ch === "'") {
      out[i++] = ' '
      while (i < sql.length) {
        const c = sql[i]
        out[i] = c === '\n' ? '\n' : ' '
        i++
        if (c === "'") {
          if (i < sql.length && sql[i] === "'") {
            out[i++] = ' '
          } else {
            break
          }
        }
      }
      continue
    }
    if (ch === '-' && next === '-') {
      while (i < sql.length && sql[i] !== '\n') {
        out[i++] = ' '
      }
      continue
    }
    if (ch === '/' && next === '*') {
      out[i++] = ' '
      out[i++] = ' '
      while (i < sql.length) {
        const c = sql[i]
        const n = i + 1 < sql.length ? sql[i + 1] : ''
        out[i] = c === '\n' ? '\n' : ' '
        i++
        if (c === '*' && n === '/') {
          out[i++] = ' '
          break
        }
      }
      continue
    }
    out[i++] = ch
  }
  return out.join('')
}

/**
 * Extracts a compact primary table label from a SQL tab (e.g. "TMPPS021_N" or "LMDN@WVN_PRD").
 * Returns "" when empty, DUAL, or no concrete target table is found.
 */
export function inferSqlTabLabel(sqlText: string): string {
  if (!sqlText || !sqlText.trim()) return ''
  const cleaned = stripSqlCommentsAndStrings(sqlText)
  const re =
    /\b(?:FROM|UPDATE|INTO|DELETE\s+FROM|MERGE\s+INTO)\s+([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?(?:@[a-zA-Z0-9_$#."]+)?)/i
  const m = re.exec(cleaned)
  if (!m) return ''

  const raw = m[1].replace(/"/g, '').trim().toUpperCase()
  if (!raw) return ''

  const atIdx = raw.indexOf('@')
  const left = atIdx >= 0 ? raw.slice(0, atIdx) : raw
  const link = atIdx >= 0 ? raw.slice(atIdx + 1) : ''
  const parts = left.split('.')
  const tableName = (parts.length >= 2 ? parts[parts.length - 1] : parts[0]).trim()

  if (!tableName || SQL_LABEL_STOPWORDS.has(tableName)) return ''
  const full = link ? `${tableName}@${link}` : tableName
  return full.length > 24 ? `${full.slice(0, 23)}…` : full
}

/**
 * Builds a single-line compact SQL snippet preview for the searchable tab switcher.
 */
export function buildSqlSnippetPreview(sqlText: string, maxLen = 72): string {
  const flat = (sqlText || '').replace(/\s+/g, ' ').trim()
  if (!flat) return ''
  return flat.length > maxLen ? `${flat.slice(0, maxLen - 1)}…` : flat
}
