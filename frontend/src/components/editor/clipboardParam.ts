export interface ClipTokenMatch {
  kind: 'clip' | 'named'
  slotName: string
  numeric: boolean
  rawToken: string
  start: number
  end: number
}

export interface ClipExpandSummary {
  token: string
  count: number
  chunkCount: number
  sourceLabel: string
  preview: string
}

export type ClipExpandResult =
  | {
      ok: true
      sql: string
      replacements: number
      maxChunkCount: number
      summaries: ClipExpandSummary[]
      sampleValues: string[]
    }
  | {
      ok: false
      error: string
    }

const PLAIN_NUMBER_RE = /^-?\d+(?:\.\d+)?$/
const MAX_SLOT_NAME_LEN = 24

function isIdentStart(ch: string): boolean {
  return (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || ch === '_'
}

function isIdentChar(ch: string): boolean {
  return isIdentStart(ch) || (ch >= '0' && ch <= '9') || ch === '_'
}

function isPrevIdentChar(ch: string): boolean {
  return isIdentChar(ch) || ch === '$' || ch === '#'
}

function sqlQuote(val: string): string {
  return `'${val.replace(/'/g, "''")}'`
}

/**
 * Normalizes a user-supplied clipboard list name into a valid uppercase token identifier.
 * Rejects reserved names CLIP and CLIP_NUM by returning an empty string.
 */
export function sanitizeClipSlotName(raw: string): string {
  let cleaned = (raw || '')
    .trim()
    .replace(/^:+/, '')
    .toUpperCase()
    .replace(/[^A-Z0-9_]+/g, '_')
    .replace(/_+/g, '_')
    .replace(/^_+|_+$/g, '')
  if (!cleaned) return ''
  if (/^[0-9]/.test(cleaned)) {
    cleaned = 'L_' + cleaned
  }
  cleaned = cleaned.slice(0, MAX_SLOT_NAME_LEN).replace(/_+$/g, '')
  if (!cleaned || cleaned === 'CLIP' || cleaned === 'CLIP_NUM') return ''
  return cleaned
}

/**
 * Returns a short, single-line human-readable preview of a clipboard value list.
 */
export function formatClipPreview(values: string[], maxItems = 4): string {
  if (!values || values.length === 0) return '(empty)'
  const head = values.slice(0, maxItems).map((v) => (v.length > 24 ? v.slice(0, 21) + '...' : v))
  const rest = values.length - head.length
  return head.join(', ') + (rest > 0 ? ` (+${rest} more)` : '')
}

/**
 * Scans SQL outside comments, string literals, and quoted identifiers for
 * :CLIP, :CLIP_NUM, and any declared named slot tokens (:<NAME>, :<NAME>_NUM).
 */
export function findClipParamTokens(sql: string, knownSlotNames: string[]): ClipTokenMatch[] {
  const known = new Set<string>()
  for (const name of knownSlotNames) {
    const up = (name || '').trim().toUpperCase()
    if (up && up !== 'CLIP' && up !== 'CLIP_NUM') {
      known.add(up)
    }
  }

  const matches: ClipTokenMatch[] = []
  const n = sql.length
  let i = 0

  while (i < n) {
    const ch = sql[i]

    // Line comment: -- ... \n
    if (ch === '-' && i + 1 < n && sql[i + 1] === '-') {
      i += 2
      while (i < n && sql[i] !== '\n') i++
      continue
    }

    // Block comment: /* ... */
    if (ch === '/' && i + 1 < n && sql[i + 1] === '*') {
      i += 2
      while (i + 1 < n && !(sql[i] === '*' && sql[i + 1] === '/')) i++
      i = i + 1 < n ? i + 2 : n
      continue
    }

    // Single-quoted string literal (handles '' escapes)
    if (ch === "'") {
      i++
      while (i < n) {
        if (sql[i] === "'") {
          if (i + 1 < n && sql[i + 1] === "'") {
            i += 2
            continue
          }
          i++
          break
        }
        i++
      }
      continue
    }

    // Double-quoted identifier (handles "" escapes)
    if (ch === '"') {
      i++
      while (i < n) {
        if (sql[i] === '"') {
          if (i + 1 < n && sql[i + 1] === '"') {
            i += 2
            continue
          }
          i++
          break
        }
        i++
      }
      continue
    }

    // Colon bind token
    if (ch === ':' && i + 1 < n && isIdentStart(sql[i + 1])) {
      if (i > 0 && (sql[i - 1] === ':' || isPrevIdentChar(sql[i - 1]))) {
        i++
        continue
      }
      let j = i + 1
      while (j < n && isIdentChar(sql[j])) j++
      // Skip := assignment
      if (j < n && sql[j] === '=') {
        i = j + 1
        continue
      }
      const rawToken = sql.slice(i + 1, j)
      const up = rawToken.toUpperCase()

      if (up === 'CLIP') {
        matches.push({ kind: 'clip', slotName: 'CLIP', numeric: false, rawToken, start: i, end: j })
      } else if (up === 'CLIP_NUM') {
        matches.push({ kind: 'clip', slotName: 'CLIP', numeric: true, rawToken, start: i, end: j })
      } else if (up.endsWith('_NUM') && known.has(up.slice(0, -4))) {
        matches.push({ kind: 'named', slotName: up.slice(0, -4), numeric: true, rawToken, start: i, end: j })
      } else if (known.has(up)) {
        matches.push({ kind: 'named', slotName: up, numeric: false, rawToken, start: i, end: j })
      }
      i = j
      continue
    }

    i++
  }

  return matches
}

/**
 * Expands :CLIP, :CLIP_NUM, and named clip tokens right-to-left with Oracle
 * ORA-01795 auto-chunking when wrapped in `col [NOT] IN (:TOKEN)`.
 */
export function expandClipboardParams(
  sql: string,
  sources: {
    clipValues?: string[]
    clipSourceLabel?: string
    namedValues: Record<string, string[]>
  },
  opts?: { chunkSize?: number }
): ClipExpandResult {
  const chunkSize = opts?.chunkSize ?? 1000
  const matches = findClipParamTokens(sql, Object.keys(sources.namedValues))
  if (matches.length === 0) {
    return { ok: true, sql, replacements: 0, maxChunkCount: 0, summaries: [], sampleValues: [] }
  }

  // Validate all matches first before modifying SQL
  const resolvedVals: string[][] = []
  for (const m of matches) {
    const vals = m.kind === 'clip' ? (sources.clipValues ?? []) : (sources.namedValues[m.slotName] ?? [])
    if (!vals || vals.length === 0) {
      return {
        ok: false,
        error: `:${m.rawToken} has no values. Copy values to clipboard or select a saved Clip list.`
      }
    }
    if (m.numeric) {
      for (const v of vals) {
        if (!PLAIN_NUMBER_RE.test(v.trim())) {
          const base = m.kind === 'clip' ? 'CLIP' : m.slotName
          return {
            ok: false,
            error: `:${m.rawToken} expects numeric values, but found "${v.slice(0, 40)}". Use :${base} for strings or Edit the list to remove header rows.`
          }
        }
      }
    }
    resolvedVals.push(vals)
  }

  // Replace right-to-left so earlier match offsets stay valid
  let outSql = sql
  let maxChunkCount = 1
  const summaryMap = new Map<string, ClipExpandSummary>()
  const sampleValues = resolvedVals[0] ? resolvedVals[0].slice(0, 5) : []

  for (let idx = matches.length - 1; idx >= 0; idx--) {
    const m = matches[idx]
    const vals = resolvedVals[idx]
    const formatted = vals.map((v) => (m.numeric ? v.trim() : sqlQuote(v)))
    const chunkCount = Math.ceil(formatted.length / chunkSize)
    if (chunkCount > maxChunkCount) maxChunkCount = chunkCount

    const sourceLabel = m.kind === 'clip' ? (sources.clipSourceLabel || 'Live clipboard') : m.slotName
    const key = m.rawToken.toUpperCase()
    if (!summaryMap.has(key)) {
      summaryMap.set(key, {
        token: ':' + key,
        count: vals.length,
        chunkCount,
        sourceLabel,
        preview: formatClipPreview(vals, 4)
      })
    }

    if (chunkCount <= 1) {
      outSql = outSql.slice(0, m.start) + formatted.join(', ') + outSql.slice(m.end)
      continue
    }

    const before = outSql.slice(0, m.start)
    const after = outSql.slice(m.end)
    const inOpen = /([a-zA-Z_][\w$#."]*)\s+(NOT\s+)?IN\s*\(\s*$/i.exec(before)
    const closeParen = /^\s*\)/.exec(after)
    if (!inOpen || !closeParen) {
      return {
        ok: false,
        error: `:${m.rawToken} has ${vals.length} values (> Oracle ${chunkSize}-item IN limit). Use "column IN (:${m.rawToken})" for automatic chunking.`
      }
    }
    const col = inOpen[1]
    const isNot = Boolean(inOpen[2])
    const op = isNot ? 'NOT IN' : 'IN'
    const joiner = isNot ? ' AND ' : ' OR '
    const chunks: string[] = []
    for (let c = 0; c < formatted.length; c += chunkSize) {
      chunks.push(`${col} ${op} (${formatted.slice(c, c + chunkSize).join(', ')})`)
    }
    const replaceStart = m.start - inOpen[0].length
    const replaceEnd = m.end + closeParen[0].length
    outSql = outSql.slice(0, replaceStart) + `(${chunks.join(joiner)})` + outSql.slice(replaceEnd)
  }

  return {
    ok: true,
    sql: outSql,
    replacements: matches.length,
    maxChunkCount,
    summaries: Array.from(summaryMap.values()).reverse(),
    sampleValues
  }
}
