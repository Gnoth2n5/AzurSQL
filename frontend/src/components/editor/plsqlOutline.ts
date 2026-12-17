export interface PlsqlOutlineNode {
  kind: 'PACKAGE' | 'PACKAGE BODY' | 'PROCEDURE' | 'FUNCTION' | 'TYPE' | 'SUBTYPE' | 'CURSOR' | 'TRIGGER' | 'VIEW'
  name: string
  signature: string
  line: number
  col: number
  section: 'spec' | 'body'
}

// Fast comment/string stripper preserving line breaks so 1-based line numbers remain exact.
function maskStringsAndComments(src: string): string {
  const chars = src.split('')
  const n = chars.length
  let i = 0
  while (i < n) {
    const c = src[i]
    if (c === '-' && i + 1 < n && src[i + 1] === '-') {
      while (i < n && src[i] !== '\n') {
        chars[i++] = ' '
      }
      continue
    }
    if (c === '/' && i + 1 < n && src[i + 1] === '*') {
      chars[i++] = ' '
      chars[i++] = ' '
      while (i + 1 < n && !(src[i] === '*' && src[i + 1] === '/')) {
        if (src[i] !== '\n') chars[i] = ' '
        i++
      }
      if (i + 1 < n) {
        chars[i++] = ' '
        chars[i++] = ' '
      }
      continue
    }
    if (c === "'") {
      chars[i++] = ' '
      while (i < n) {
        if (src[i] === "'") {
          chars[i++] = ' '
          if (i < n && src[i] === "'") {
            chars[i++] = ' '
            continue
          }
          break
        }
        if (src[i] !== '\n') chars[i] = ' '
        i++
      }
      continue
    }
    i++
  }
  return chars.join('')
}

export function extractPlsqlOutline(src: string, section: 'spec' | 'body'): PlsqlOutlineNode[] {
  if (!src.trim()) return []
  const cleaned = maskStringsAndComments(src)
  const lines = cleaned.split('\n')
  const out: PlsqlOutlineNode[] = []

  const declRe =
    /^\s*(?:CREATE\s+(?:OR\s+REPLACE\s+)?(?:(?:NON)?EDITIONABLE\s+)?(?:FORCE\s+)?)?(PACKAGE\s+BODY|PACKAGE|PROCEDURE|FUNCTION|TYPE\s+BODY|TYPE|SUBTYPE|CURSOR|TRIGGER|VIEW)\s+(?:([a-zA-Z0-9_$#"]+)\.)?([a-zA-Z0-9_$#"]+)\s*(.*)$/i

  for (let idx = 0; idx < lines.length; idx++) {
    const rawLine = lines[idx]
    const m = declRe.exec(rawLine)
    if (!m) continue

    const rawKind = m[1].replace(/\s+/g, ' ').toUpperCase()
    const rawName = (m[3] || '').replace(/"/g, '').toUpperCase()
    if (!rawName) continue

    // Ignore false-positive "TYPE" field declarations inside RECORD/TABLE unless "IS|AS|UNDER|(" follows
    const tail = (m[4] || '').trim()
    if (rawKind === 'TYPE' && !/^(IS|AS|UNDER|\()/i.test(tail)) {
      continue
    }

    let sig = ''
    if (rawKind === 'PROCEDURE' || rawKind === 'FUNCTION' || rawKind === 'CURSOR') {
      sig = tail.replace(/\s+(IS|AS)\b.*$/i, '').replace(/;$/, '').trim()
      if (sig.length > 72) {
        sig = sig.slice(0, 69) + '...'
      }
    }

    const col = Math.max(1, rawLine.search(/\S/) + 1)
    out.push({
      kind: rawKind as PlsqlOutlineNode['kind'],
      name: rawName,
      signature: sig,
      line: idx + 1,
      col,
      section
    })
  }
  return out
}
