import { PLSQL_KEYWORDS } from './plsqlLanguage'

export type SqlKeywordCase = 'upper' | 'lower' | 'preserve'

export interface SqlFormatOptions {
  keywordCase: SqlKeywordCase
  tabSize: number
  insertSpaces: boolean
}

const KEYWORD_SET = new Set(PLSQL_KEYWORDS.map((k) => k.toUpperCase()))

const MAJOR_CLAUSES = new Set([
  'SELECT',
  'FROM',
  'WHERE',
  'HAVING',
  'VALUES',
  'SET',
  'UNION',
  'INTERSECT',
  'MINUS',
  'RETURNING'
])

const TWO_WORD_CLAUSES = new Set([
  'GROUP BY',
  'ORDER BY',
  'FOR UPDATE',
  'LEFT JOIN',
  'RIGHT JOIN',
  'INNER JOIN',
  'OUTER JOIN',
  'FULL JOIN',
  'CROSS JOIN',
  'START WITH',
  'CONNECT BY',
  'UNION ALL'
])

interface Tok {
  kind: 'space' | 'comment' | 'string' | 'ident' | 'word' | 'punct'
  text: string
  upper: string
}

function tokenizeSql(src: string): Tok[] {
  const toks: Tok[] = []
  let i = 0
  const n = src.length
  while (i < n) {
    const ch = src[i]
    if (ch === ' ' || ch === '\t' || ch === '\r' || ch === '\n') {
      let j = i + 1
      while (j < n && (src[j] === ' ' || src[j] === '\t' || src[j] === '\r' || src[j] === '\n')) j++
      toks.push({ kind: 'space', text: src.slice(i, j), upper: ' ' })
      i = j
      continue
    }
    if (ch === '-' && src[i + 1] === '-') {
      let j = i + 2
      while (j < n && src[j] !== '\n') j++
      toks.push({ kind: 'comment', text: src.slice(i, j), upper: '' })
      i = j
      continue
    }
    if (ch === '/' && src[i + 1] === '*') {
      const end = src.indexOf('*/', i + 2)
      const j = end >= 0 ? end + 2 : n
      toks.push({ kind: 'comment', text: src.slice(i, j), upper: '' })
      i = j
      continue
    }
    if ((ch === 'q' || ch === 'Q') && src[i + 1] === "'" && i + 2 < n) {
      const d = src[i + 2]
      const endD = d === '[' ? ']' : d === '(' ? ')' : d === '{' ? '}' : d === '<' ? '>' : d
      const end = src.indexOf(endD + "'", i + 3)
      const j = end >= 0 ? end + 2 : n
      toks.push({ kind: 'string', text: src.slice(i, j), upper: '' })
      i = j
      continue
    }
    if (ch === "'") {
      let j = i + 1
      while (j < n) {
        if (src[j] === "'") {
          if (src[j + 1] === "'") {
            j += 2
            continue
          }
          j++
          break
        }
        j++
      }
      toks.push({ kind: 'string', text: src.slice(i, j), upper: '' })
      i = j
      continue
    }
    if (ch === '"') {
      let j = i + 1
      while (j < n && src[j] !== '"') j++
      if (j < n) j++
      toks.push({ kind: 'ident', text: src.slice(i, j), upper: '' })
      i = j
      continue
    }
    if (/[a-zA-Z0-9_$#]/.test(ch)) {
      let j = i + 1
      while (j < n && /[a-zA-Z0-9_$#]/.test(src[j])) j++
      const word = src.slice(i, j)
      toks.push({ kind: 'word', text: word, upper: word.toUpperCase() })
      i = j
      continue
    }
    toks.push({ kind: 'punct', text: ch, upper: ch })
    i++
  }
  return toks
}

function formatKeyword(t: Tok, kwCase: SqlKeywordCase): string {
  if (t.kind !== 'word' || !KEYWORD_SET.has(t.upper)) return t.text
  if (kwCase === 'upper') return t.upper
  if (kwCase === 'lower') return t.text.toLowerCase()
  return t.text
}

export function formatOracleSql(sql: string, opts: SqlFormatOptions): string {
  const toks = tokenizeSql(sql)
  const indentUnit = opts.insertSpaces ? ' '.repeat(Math.max(1, opts.tabSize || 2)) : '\t'

  // Collapse whitespace tokens while tracking significant tokens
  const sig: Tok[] = toks.filter((t) => t.kind !== 'space')
  if (sig.length === 0) return sql

  const lines: string[] = []
  let cur = ''
  let depth = 0
  let inSelectCols = false

  const flushLine = (extraIndent = 0) => {
    const trimmed = cur.trimEnd()
    if (trimmed) {
      lines.push(indentUnit.repeat(Math.max(0, depth + extraIndent)) + trimmed)
    }
    cur = ''
  }

  for (let i = 0; i < sig.length; i++) {
    const t = sig[i]
    const prev = i > 0 ? sig[i - 1] : null
    const next = i + 1 < sig.length ? sig[i + 1] : null

    if (t.kind === 'comment') {
      if (t.text.startsWith('--')) {
        if (cur.trim()) cur += ' ' + t.text
        else cur = t.text
        flushLine()
      } else {
        if (cur.trim()) flushLine()
        lines.push(indentUnit.repeat(depth) + t.text)
      }
      continue
    }

    if (t.kind === 'punct') {
      if (t.text === ';') {
        cur = cur.trimEnd() + ';'
        flushLine()
        inSelectCols = false
        continue
      }
      if (t.text === '(') {
        cur = cur.trimEnd() + '('
        depth++
        continue
      }
      if (t.text === ')') {
        depth = Math.max(0, depth - 1)
        cur = cur.trimEnd() + ')'
        continue
      }
      if (t.text === ',') {
        cur = cur.trimEnd() + ','
        if (inSelectCols && depth === 0) {
          flushLine(1)
        } else {
          cur += ' '
        }
        continue
      }
      if (t.text === '.') {
        cur = cur.trimEnd() + '.'
        continue
      }
      // Binary punctuation like =, <, >, +, -, ||, :=
      if (cur && !cur.endsWith(' ') && !cur.endsWith('(') && !cur.endsWith('.')) {
        const twoChar = prev && prev.kind === 'punct' && ['<', '>', ':', '!', '|'].includes(prev.text)
        if (!twoChar) cur += ' '
      }
      cur += t.text
      const nextIsCompound = next && next.kind === 'punct' && ['=', '>', '|'].includes(next.text)
      if (!nextIsCompound) cur += ' '
      continue
    }

    // Two-word clause check at top level
    const pairUpper = next && next.kind === 'word' ? `${t.upper} ${next.upper}` : ''
    if (t.kind === 'word' && pairUpper && TWO_WORD_CLAUSES.has(pairUpper)) {
      inSelectCols = false
      if (cur.trim()) flushLine()
      cur = formatKeyword(t, opts.keywordCase) + ' ' + formatKeyword(next!, opts.keywordCase) + ' '
      i++
      continue
    }

    if (t.kind === 'word' && MAJOR_CLAUSES.has(t.upper)) {
      if (cur.trim()) flushLine()
      inSelectCols = t.upper === 'SELECT'
      cur = formatKeyword(t, opts.keywordCase) + ' '
      continue
    }

    if (t.kind === 'word' && (t.upper === 'AND' || t.upper === 'OR') && depth === 0) {
      if (cur.trim()) flushLine()
      cur = indentUnit + formatKeyword(t, opts.keywordCase) + ' '
      continue
    }

    const txt = formatKeyword(t, opts.keywordCase)
    if (cur && !cur.endsWith(' ') && !cur.endsWith('(') && !cur.endsWith('.')) {
      cur += ' '
    }
    cur += txt
  }

  if (cur.trim()) {
    flushLine()
  }
  return lines.join('\n')
}
