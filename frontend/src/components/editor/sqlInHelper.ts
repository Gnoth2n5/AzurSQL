export function parseClipboardValues(raw: string): { values: string[]; totalRaw: number } {
  const normalized = raw.replace(/\r\n?/g, '\n')
  let rawTokens: string[]
  if (normalized.includes('\n')) {
    rawTokens = normalized.split('\n').map((line) => {
      if (line.includes('\t')) {
        return line.split('\t')[0] ?? ''
      }
      return line
    })
  } else if (normalized.includes('\t')) {
    rawTokens = normalized.split('\t')
  } else if (normalized.includes(',')) {
    rawTokens = normalized.split(',')
  } else {
    rawTokens = [normalized]
  }

  let totalRaw = 0
  const seen = new Set<string>()
  const values: string[] = []

  for (const rawTok of rawTokens) {
    let tok = rawTok.trim()
    if (!tok) continue
    if (tok.length >= 2 && tok.startsWith("'") && tok.endsWith("'")) {
      tok = tok.slice(1, -1).replace(/''/g, "'").trim()
    } else if (tok.length >= 2 && tok.startsWith('"') && tok.endsWith('"')) {
      tok = tok.slice(1, -1).trim()
    }
    if (!tok) continue
    totalRaw++
    if (!seen.has(tok)) {
      seen.add(tok)
      values.push(tok)
    }
  }

  return { values, totalRaw }
}

export interface FormatInResult {
  text: string
  replaceBackChars: number
  replaceForwardChars: number
  totalRaw: number
  uniqueCount: number
  chunkCount: number
  autoWrappedColumn: boolean
}

export const PLAIN_NUMBER_RE = /^-?(?:0|[1-9]\d*)(?:\.\d+)?$/
export const NUMERIC_LITERAL_RE = /^-?\d+(?:\.\d+)?$/

function formatChunkBody(items: string[], itemsPerLine: number): string {
  const lines: string[] = []
  for (let i = 0; i < items.length; i += itemsPerLine) {
    lines.push(items.slice(i, i + itemsPerLine).join(', '))
  }
  return lines.join(',\n  ')
}

export function sqlQuote(v: string): string {
  return `'${v.replace(/'/g, "''")}'`
}

export function formatValuesAsInSQL(
  values: string[],
  totalRaw: number,
  textBeforeCursor: string,
  textAfterCursor: string,
  opts?: { quoteStrings?: boolean; chunkSize?: number; itemsPerLine?: number }
): FormatInResult {
  const quoteStrings = opts?.quoteStrings ?? true
  const chunkSize = opts?.chunkSize ?? 1000
  const itemsPerLine = opts?.itemsPerLine ?? 10

  const formatted = values.map((v) => {
    if (quoteStrings) return sqlQuote(v)
    return PLAIN_NUMBER_RE.test(v) ? v : sqlQuote(v)
  })

  const chunks: string[][] = []
  for (let i = 0; i < formatted.length; i += chunkSize) {
    chunks.push(formatted.slice(i, i + chunkSize))
  }

  const colInOpen = /([a-zA-Z_][\w$#."]*)\s+(NOT\s+)?IN\s*\(\s*$/i.exec(textBeforeCursor)
  const colInBare = /([a-zA-Z_][\w$#."]*)\s+(NOT\s+)?IN\s*$/i.exec(textBeforeCursor)
  const openParenOnly = /\(\s*$/.test(textBeforeCursor)
  const closingParenMatch = /^\s*\)/.exec(textAfterCursor)
  const hasClosingParen = Boolean(closingParenMatch)
  const closingParenLen = closingParenMatch?.[0].length ?? 0

  if (chunks.length <= 1) {
    const body = formatChunkBody(chunks[0] ?? [], itemsPerLine)
    let text: string
    if (colInOpen || openParenOnly) {
      text = hasClosingParen ? body : body + ')'
    } else if (colInBare) {
      const prefix = /\s$/.test(textBeforeCursor) ? '(' : ' ('
      text = prefix + body + ')'
    } else {
      text = '(' + body + ')'
    }
    return {
      text,
      replaceBackChars: 0,
      replaceForwardChars: 0,
      totalRaw,
      uniqueCount: values.length,
      chunkCount: chunks.length,
      autoWrappedColumn: false
    }
  }

  if (colInOpen || colInBare) {
    const match = (colInOpen ?? colInBare)!
    const col = match[1]
    const isNot = Boolean(match[2])
    const op = isNot ? 'NOT IN' : 'IN'
    const joiner = isNot ? '\n  AND ' : '\n  OR '
    const replaceBackChars = match[0].length
    const replaceForwardChars = colInOpen && hasClosingParen ? closingParenLen : 0
    const text =
      '(' +
      chunks.map((c) => `${col} ${op} (\n  ${formatChunkBody(c, itemsPerLine)}\n)`).join(joiner) +
      ')'
    return {
      text,
      replaceBackChars,
      replaceForwardChars,
      totalRaw,
      uniqueCount: values.length,
      chunkCount: chunks.length,
      autoWrappedColumn: true
    }
  }

  const firstBody = formatChunkBody(chunks[0], itemsPerLine)
  const firstChunk = openParenOnly ? `\n  ${firstBody}\n)` : `(\n  ${firstBody}\n)`
  const restChunks = chunks.slice(1).map((c, idx) => {
    const chunkNum = idx + 2
    return `\n-- Chunk ${chunkNum}/${chunks.length} (Oracle ORA-01795: max ${chunkSize} per IN list — replace <COL>)\nOR <COL> IN (\n  ${formatChunkBody(c, itemsPerLine)}\n)`
  })
  return {
    text: firstChunk + restChunks.join(''),
    replaceBackChars: 0,
    replaceForwardChars: openParenOnly && hasClosingParen ? closingParenLen : 0,
    totalRaw,
    uniqueCount: values.length,
    chunkCount: chunks.length,
    autoWrappedColumn: false
  }
}
