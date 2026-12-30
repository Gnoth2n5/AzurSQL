import * as monaco from 'monaco-editor/editor/editor.api.js'
import { azurApi, isWailsRuntime } from '../../api/azursql'
import { PLSQL_BUILTINS, PLSQL_KEYWORDS } from './plsqlLanguage'
import { useClipStore } from '../../stores/clipStore'

interface AssistContext {
  tabId: string
  profileKey: string
  connected: boolean
}

const activeCtx: AssistContext = {
  tabId: '',
  profileKey: '',
  connected: false
}

const assistPrefs: { insertCase: 'preserve' | 'upper' | 'lower'; aliasAware: boolean } = {
  insertCase: 'preserve',
  aliasAware: true
}

export function setCodeAssistantPrefs(prefs: { insertCase: 'preserve' | 'upper' | 'lower'; aliasAware: boolean }) {
  assistPrefs.insertCase = prefs.insertCase
  assistPrefs.aliasAware = prefs.aliasAware
}

function applyInsertCase(text: string): string {
  if (assistPrefs.insertCase === 'upper') return text.toUpperCase()
  if (assistPrefs.insertCase === 'lower') return text.toLowerCase()
  return text
}

export function setCodeAssistantContext(tabId: string, profileKey: string, connected: boolean) {
  activeCtx.tabId = tabId
  activeCtx.profileKey = profileKey
  activeCtx.connected = connected
}

const SQL_CLAUSE_STOPWORDS = new Set([
  'WHERE', 'SET', 'ON', 'USING', 'JOIN', 'LEFT', 'RIGHT', 'INNER', 'OUTER', 'FULL', 'CROSS',
  'ORDER', 'GROUP', 'HAVING', 'VALUES', 'UNION', 'INTERSECT', 'MINUS', 'START', 'CONNECT',
  'SELECT', 'FROM', 'UPDATE', 'INTO', 'AS', 'AND', 'OR', 'FOR', 'FETCH', 'OFFSET', 'WITH',
  'WHEN', 'THEN', 'RETURN', 'RETURNING', 'BULK'
])

function maskCommentsAndStrings(sql: string): string {
  const out: string[] = new Array(sql.length)
  let i = 0
  while (i < sql.length) {
    const ch = sql[i]
    const next = i + 1 < sql.length ? sql[i + 1] : ''
    // Single-quoted string literal (handles '' escapes)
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
    // Line comment -- ...
    if (ch === '-' && next === '-') {
      while (i < sql.length && sql[i] !== '\n') {
        out[i++] = ' '
      }
      continue
    }
    // Block comment /* ... */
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

export function extractCurrentStatement(fullText: string, cursorOffset: number): { text: string; cursorInStmt: number } {
  const masked = maskCommentsAndStrings(fullText)
  let stmtStart = 0
  for (let i = 0; i < masked.length; i++) {
    if (masked[i] === ';') {
      if (cursorOffset <= i) {
        return {
          text: fullText.slice(stmtStart, i),
          cursorInStmt: Math.max(0, cursorOffset - stmtStart)
        }
      }
      stmtStart = i + 1
    }
  }
  return {
    text: fullText.slice(stmtStart),
    cursorInStmt: Math.max(0, cursorOffset - stmtStart)
  }
}

function splitTargetIdent(rawTargetStr: string): { owner: string; baseTable: string; table: string } | null {
  const clean = rawTargetStr.replace(/"/g, '').trim().toUpperCase()
  if (!clean) return null
  const atIdx = clean.indexOf('@')
  const left = atIdx >= 0 ? clean.slice(0, atIdx).trim() : clean
  const link = atIdx >= 0 ? clean.slice(atIdx + 1).trim() : ''
  const parts = left.split('.')
  const owner = parts.length === 2 ? parts[0] : ''
  const baseTable = parts.length === 2 ? parts[1] : parts[0]
  if (!baseTable || SQL_CLAUSE_STOPWORDS.has(baseTable)) return null
  return {
    owner,
    baseTable,
    table: link ? `${baseTable}@${link}` : baseTable
  }
}

function extractAliasTableMap(stmtText: string, cursorInStmt: number): Record<string, { owner: string; table: string }> {
  const map: Record<string, { owner: string; table: string }> = {}
  const definedBeforeCursor = new Set<string>()
  const masked = maskCommentsAndStrings(stmtText)

  const recordBinding = (rawTargetStr: string, rawAliasStr: string | undefined, matchOffset: number) => {
    const parsed = splitTargetIdent(rawTargetStr)
    if (!parsed) return
    const { owner, baseTable, table } = parsed

    const assign = (key: string) => {
      if (!key) return
      if (matchOffset <= cursorInStmt) {
        map[key] = { owner, table }
        definedBeforeCursor.add(key)
      } else if (!definedBeforeCursor.has(key) && !map[key]) {
        map[key] = { owner, table }
      }
    }

    assign(baseTable)
    if (rawAliasStr) {
      const alias = rawAliasStr.replace(/"/g, '').toUpperCase()
      if (alias && !SQL_CLAUSE_STOPWORDS.has(alias)) {
        assign(alias)
      }
    }
  }

  const clauseRe =
    /\b(FROM|JOIN|UPDATE|INTO)\s+([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?(?:@[a-zA-Z0-9_$#."]+)?)(?:\s+(?:AS\s+)?([a-zA-Z0-9_$#"]+))?/gi
  const commaRe =
    /^\s*,\s*([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?(?:@[a-zA-Z0-9_$#."]+)?)(?:\s+(?:AS\s+)?([a-zA-Z0-9_$#"]+))?/i

  let m: RegExpExecArray | null
  while ((m = clauseRe.exec(masked)) !== null) {
    recordBinding(m[2], m[3], m.index)
    if (m[1].toUpperCase() === 'FROM') {
      let pos = clauseRe.lastIndex
      while (pos < masked.length) {
        const cm = commaRe.exec(masked.slice(pos))
        if (!cm) break
        recordBinding(cm[1], cm[2], pos)
        pos += cm[0].length
      }
      clauseRe.lastIndex = pos
    }
  }
  return map
}

function lineColToOffset(text: string, line: number, col: number): number {
  const targetLine = Math.max(1, line)
  const targetCol = Math.max(1, col)
  let curLine = 1
  let lineStart = 0
  for (let i = 0; i < text.length && curLine < targetLine; i++) {
    if (text[i] === '\n') {
      curLine++
      lineStart = i + 1
    }
  }
  return Math.min(text.length, lineStart + targetCol - 1)
}

function cleanIdent(raw: string): string {
  return raw.replace(/"/g, '').trim().toUpperCase()
}

function isTableContextBefore(stmtText: string, startOffset: number): boolean {
  const prefix = maskCommentsAndStrings(stmtText.slice(0, startOffset)).trimEnd()
  return /\b(?:FROM|JOIN|UPDATE|INTO)\s*$/i.test(prefix) || /,\s*$/.test(prefix)
}

export function resolveTablesAtCursor(
  sqlText: string,
  cursorLine: number,
  cursorCol: number
): Array<{ owner: string; table: string }> {
  if (!sqlText || !sqlText.trim()) return []
  const cursorOffset = lineColToOffset(sqlText, cursorLine, cursorCol)
  const { text: stmtText, cursorInStmt } = extractCurrentStatement(sqlText, cursorOffset)
  if (!stmtText.trim()) return []

  const aliasMap = extractAliasTableMap(stmtText, cursorInStmt)
  const seen = new Set<string>()
  const out: Array<{ owner: string; table: string }> = []
  const pushUnique = (owner: string, table: string) => {
    const o = cleanIdent(owner)
    const t = cleanIdent(table)
    if (!t || SQL_CLAUSE_STOPWORDS.has(t)) return
    const key = `${o}.${t}`
    if (seen.has(key)) return
    seen.add(key)
    out.push({ owner: o, table: t })
  }

  // Priority 1: Cursor immediately after qualifier dot (alias.|, alias.col|, OWNER.TABLE.col|)
  const before = stmtText.slice(0, cursorInStmt)
  const m2 = /([a-zA-Z0-9_$#"]+)\.([a-zA-Z0-9_$#"]+)\.([a-zA-Z0-9_$#"]*)$/.exec(before)
  if (m2) {
    pushUnique(m2[1], m2[2])
    if (out.length > 0) return out
  }
  const m1 = /([a-zA-Z0-9_$#"]+)\.([a-zA-Z0-9_$#"]*)$/.exec(before)
  if (m1) {
    const q = cleanIdent(m1[1])
    const right = cleanIdent(m1[2])
    if (aliasMap[q]) {
      pushUnique(aliasMap[q].owner, aliasMap[q].table)
      if (out.length > 0) return out
    } else if (right && isTableContextBefore(stmtText, m1.index)) {
      pushUnique(q, right)
      if (out.length > 0) return out
    }
  }

  // Priority 2: Cursor directly on an identifier/table token (FROM tbl|, FROM owner.tb|l, FROM tbl@dblink, SELECT a|.col)
  const identCharRe = /[a-zA-Z0-9_$#".@]/
  let start = cursorInStmt
  let end = cursorInStmt
  while (start > 0 && identCharRe.test(stmtText[start - 1])) start--
  while (end < stmtText.length && identCharRe.test(stmtText[end])) end++
  const token = stmtText.slice(start, end)
  if (token) {
    if (token.includes('@')) {
      const parsed = splitTargetIdent(token)
      if (parsed) {
        pushUnique(parsed.owner, parsed.table)
        if (out.length > 0) return out
      }
    } else {
      const parts = token.split('.').map(cleanIdent)
      if (parts.length === 2 && parts[0] && parts[1]) {
        if (aliasMap[parts[0]]) {
          pushUnique(aliasMap[parts[0]].owner, aliasMap[parts[0]].table)
        } else if (!SQL_CLAUSE_STOPWORDS.has(parts[0]) && !SQL_CLAUSE_STOPWORDS.has(parts[1])) {
          pushUnique(parts[0], parts[1])
        }
        if (out.length > 0) return out
      } else if (parts.length === 1 && parts[0]) {
        const w = parts[0]
        if (aliasMap[w]) {
          pushUnique(aliasMap[w].owner, aliasMap[w].table)
        } else if (isTableContextBefore(stmtText, start)) {
          pushUnique('', w)
        }
        if (out.length > 0) return out
      }
    }
  }

  // Priority 3: Fallback to all unique tables in the current statement
  for (const entry of Object.values(aliasMap)) {
    pushUnique(entry.owner, entry.table)
  }
  return out
}

function isRelationType(t: string): boolean {
  return t === 'TABLE' || t === 'VIEW' || t === 'MATERIALIZED VIEW' || t === 'SYNONYM'
}

function mapObjectCompletionKind(type: string): monaco.languages.CompletionItemKind {
  switch (type) {
    case 'SCHEMA':
      return monaco.languages.CompletionItemKind.Folder
    case 'TABLE':
    case 'VIEW':
    case 'MATERIALIZED VIEW':
    case 'SYNONYM':
      return monaco.languages.CompletionItemKind.Struct
    case 'PACKAGE':
      return monaco.languages.CompletionItemKind.Module
    case 'FUNCTION':
    case 'PROCEDURE':
      return monaco.languages.CompletionItemKind.Function
    case 'SEQUENCE':
      return monaco.languages.CompletionItemKind.Constant
    case 'DATABASE LINK':
      return monaco.languages.CompletionItemKind.Reference
    default:
      return monaco.languages.CompletionItemKind.Class
  }
}

async function loadOwnerSuggestions(
  owner: string,
  sub: string,
  range: monaco.IRange,
  prioritizeRelations: boolean
): Promise<monaco.languages.CompletionItem[]> {
  const objs = await azurApi.getSchemaObjects(
    activeCtx.tabId,
    activeCtx.profileKey,
    `${owner}.${sub}`,
    150
  )
  return objs.map((o, idx) => {
    const rank = prioritizeRelations ? (isRelationType(o.type) ? '0_' : '1_') : '0_'
    return {
      label: o.name,
      kind: mapObjectCompletionKind(o.type),
      detail: `${o.owner}.${o.name} (${o.type})`,
      insertText: applyInsertCase(o.name),
      sortText: `${rank}${String(idx).padStart(4, '0')}_${o.name}`,
      range
    }
  })
}

function parseOwnerTable(rawTarget: string): { owner: string; table: string } | null {
  const parsed = splitTargetIdent(rawTarget)
  if (!parsed) return null
  return { owner: parsed.owner, table: parsed.table }
}

function detectDmlColumnContext(
  stmtText: string,
  cursorInStmt: number
): { kind: 'insert' | 'update'; owner: string; table: string; usedCols?: Set<string> } | null {
  const maskedBefore = maskCommentsAndStrings(stmtText.slice(0, cursorInStmt))

  // 1. INSERT [/*+ hint */] INTO [owner.]table[@dblink] (col1, |
  const insertRe = /\bINTO\s+([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?(?:@[a-zA-Z0-9_$#."]+)?)\s*\(/gi
  let lastInsert: RegExpExecArray | null = null
  let m: RegExpExecArray | null
  while ((m = insertRe.exec(maskedBefore)) !== null) {
    lastInsert = m
  }
  if (lastInsert) {
    const afterParen = maskedBefore.slice(lastInsert.index + lastInsert[0].length)
    let depth = 1
    for (let i = 0; i < afterParen.length; i++) {
      if (afterParen[i] === '(') depth++
      else if (afterParen[i] === ')') {
        depth--
        if (depth <= 0) break
      }
    }
    if (depth === 1) {
      const target = parseOwnerTable(lastInsert[1])
      if (target) {
        const usedCols = new Set<string>()
        const prevItems = afterParen.split(',').slice(0, -1)
        for (const item of prevItems) {
          const col = item.trim().replace(/"/g, '').toUpperCase()
          if (col && /^[A-Z0-9_$#]+$/.test(col)) usedCols.add(col)
        }
        return { kind: 'insert', owner: target.owner, table: target.table, usedCols }
      }
    }
  }

  // 2. UPDATE [owner.]table[@dblink] [alias] SET col1 = ...
  const updateRe =
    /\bUPDATE\s+([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?(?:@[a-zA-Z0-9_$#."]+)?)(?:\s+(?:AS\s+)?([a-zA-Z0-9_$#"]+))?\s+SET\b/gi
  let lastUpdate: RegExpExecArray | null = null
  while ((m = updateRe.exec(maskedBefore)) !== null) {
    lastUpdate = m
  }
  if (lastUpdate) {
    const afterSet = maskedBefore.slice(lastUpdate.index + lastUpdate[0].length)
    let depth = 0
    for (let i = 0; i < afterSet.length; i++) {
      if (afterSet[i] === '(') depth++
      else if (afterSet[i] === ')') depth--
    }
    if (depth === 0) {
      const target = parseOwnerTable(lastUpdate[1])
      if (target) {
        return { kind: 'update', owner: target.owner, table: target.table }
      }
    }
  }

  return null
}

let providerRegistered = false

export function ensureCodeAssistantRegistered() {
  if (providerRegistered) return
  providerRegistered = true

  monaco.languages.registerCompletionItemProvider('plsql', {
    triggerCharacters: ['.', '(', '@', ':'],
    async provideCompletionItems(model, position, context) {
      const word = model.getWordUntilPosition(position)
      const range: monaco.IRange = {
        startLineNumber: position.lineNumber,
        endLineNumber: position.lineNumber,
        startColumn: word.startColumn,
        endColumn: word.endColumn
      }

      const linePrefix = model.getLineContent(position.lineNumber).slice(0, position.column - 1)
      const suggestions: monaco.languages.CompletionItem[] = []
      const typedSub = word.word || ''
      const afterTableCtx =
        /\b(?:FROM|JOIN|UPDATE|INTO)\s+(?:[a-zA-Z0-9_$#"]+\.)?[a-zA-Z0-9_$#"]*$/i.test(linePrefix)

      const isParenTrigger =
        context.triggerKind === monaco.languages.CompletionTriggerKind.TriggerCharacter &&
        context.triggerCharacter === '('

      let stmtCtx: { text: string; cursorInStmt: number } | null = null
      const getStmtCtx = () => {
        if (!stmtCtx) {
          stmtCtx = extractCurrentStatement(model.getValue(), model.getOffsetAt(position))
        }
        return stmtCtx
      }

      if (isParenTrigger) {
        if (!activeCtx.connected || !activeCtx.tabId || !isWailsRuntime()) {
          return { suggestions: [] }
        }
        const { text: stmtText, cursorInStmt } = getStmtCtx()
        const dml = detectDmlColumnContext(stmtText, cursorInStmt)
        if (!dml || dml.kind !== 'insert') {
          return { suggestions: [] }
        }
      }

      // -1. Clipboard parameter completion: :CLIP, :CLIP_NUM, and saved :<NAME> / :<NAME>_NUM
      const clipMatch = /(?:^|[^a-zA-Z0-9_$#":]):([a-zA-Z0-9_]*)$/.exec(linePrefix)
      if (clipMatch) {
        const typed = clipMatch[1] || ''
        const clipRange: monaco.IRange = {
          startLineNumber: position.lineNumber,
          endLineNumber: position.lineNumber,
          startColumn: position.column - typed.length - 1,
          endColumn: position.column
        }
        let activeDesc = 'Live clipboard'
        let savedSlots: Array<{ name: string; count: number }> = []
        try {
          const cs = useClipStore()
          if (cs.activeSlot) {
            activeDesc = `Pinned :${cs.activeSlot.name} (${cs.activeSlot.values.length} items)`
          }
          savedSlots = cs.slots.map((s) => ({ name: s.name, count: s.values.length }))
        } catch {
          // Ignore if Pinia is not yet active
        }
        const clipItems: monaco.languages.CompletionItem[] = [
          {
            label: ':CLIP',
            kind: monaco.languages.CompletionItemKind.Variable,
            detail: `Clipboard string list — ${activeDesc}`,
            insertText: ':CLIP',
            filterText: ':CLIP',
            sortText: '0_CLIP',
            range: clipRange
          },
          {
            label: ':CLIP_NUM',
            kind: monaco.languages.CompletionItemKind.Variable,
            detail: `Clipboard numeric list — ${activeDesc}`,
            insertText: ':CLIP_NUM',
            filterText: ':CLIP_NUM',
            sortText: '0_CLIP_NUM',
            range: clipRange
          }
        ]
        savedSlots.forEach((s, idx) => {
          const pad = String(idx).padStart(3, '0')
          clipItems.push({
            label: `:${s.name}`,
            kind: monaco.languages.CompletionItemKind.Variable,
            detail: `Saved clip string list (${s.count} items)`,
            insertText: `:${s.name}`,
            filterText: `:${s.name}`,
            sortText: `1_${pad}_${s.name}`,
            range: clipRange
          })
          clipItems.push({
            label: `:${s.name}_NUM`,
            kind: monaco.languages.CompletionItemKind.Variable,
            detail: `Saved clip numeric list (${s.count} items)`,
            insertText: `:${s.name}_NUM`,
            filterText: `:${s.name}_NUM`,
            sortText: `2_${pad}_${s.name}_NUM`,
            range: clipRange
          })
        })
        return { suggestions: clipItems }
      }

      // 0. DB Link completion: <object>@<prefix> (must run before dot-completion for dotted links like LINK.WORLD)
      const dbLinkMatch = /[a-zA-Z0-9_$#"]+@([a-zA-Z0-9_$#."]*)$/i.exec(linePrefix)
      if (dbLinkMatch) {
        if (!activeCtx.connected || !activeCtx.tabId || !isWailsRuntime()) {
          return { suggestions: [] }
        }
        const typedLink = dbLinkMatch[1] || ''
        const linkRange: monaco.IRange = {
          startLineNumber: position.lineNumber,
          endLineNumber: position.lineNumber,
          startColumn: position.column - typedLink.length,
          endColumn: position.column
        }
        try {
          const objs = await azurApi.getSchemaObjects(
            activeCtx.tabId,
            activeCtx.profileKey,
            '@' + typedLink.replace(/"/g, ''),
            100
          )
          return {
            suggestions: objs.map((o, idx) => ({
              label: o.name,
              kind: monaco.languages.CompletionItemKind.Reference,
              detail: `${o.owner} (DATABASE LINK)`,
              insertText: applyInsertCase(o.name),
              filterText: o.name,
              sortText: `${o.owner === 'PUBLIC' ? '1_' : '0_'}${String(idx).padStart(4, '0')}_${o.name}`,
              range: linkRange
            }))
          }
        } catch {
          return { suggestions: [] }
        }
      }

      // 1. Dot-completion: <alias>.col or <table>.col or <pkg>.member or <schema>.<object>
      const dotMatch = /(?:([a-zA-Z0-9_$#"]+)\.)?([a-zA-Z0-9_$#"]+)\.[a-zA-Z0-9_$#"]*$/i.exec(linePrefix)
      if (dotMatch && activeCtx.connected && activeCtx.tabId && isWailsRuntime()) {
        const part1 = (dotMatch[1] || '').replace(/"/g, '').toUpperCase()
        const part2 = dotMatch[2].replace(/"/g, '').toUpperCase()
        const { text: stmtText, cursorInStmt } = getStmtCtx()
        const aliases = extractAliasTableMap(stmtText, cursorInStmt)

        // In FROM/JOIN/UPDATE/INTO <schema>.<prefix>, prioritize schema object lookup directly.
        if (afterTableCtx && !part1 && !aliases[part2]) {
          try {
            const ownerItems = await loadOwnerSuggestions(part2, typedSub, range, true)
            return { suggestions: ownerItems }
          } catch {
            return { suggestions: [] }
          }
        }

        let targetOwner = part1
        let targetName = part2
        if (!part1 && assistPrefs.aliasAware && aliases[part2]) {
          targetOwner = aliases[part2].owner
          targetName = aliases[part2].table
        }

        // Try table/view columns first
        try {
          const cols = await azurApi.getTableColumns(
            activeCtx.tabId,
            activeCtx.profileKey,
            targetOwner,
            targetName
          )
          if (cols.length > 0) {
            for (const c of cols) {
              suggestions.push({
                label: c.name,
                kind: monaco.languages.CompletionItemKind.Field,
                detail: `${c.dataType}${c.isPk ? ' [PK]' : c.nullable ? '' : ' NOT NULL'}`,
                insertText: applyInsertCase(c.name),
                sortText: '0_' + c.name,
                range
              })
            }
            return { suggestions }
          }
        } catch {
          // ignore transient assist error
        }

        // Try package members next (e.g. pkg_name.)
        try {
          const members = await azurApi.getPackageMembers(
            activeCtx.tabId,
            activeCtx.profileKey,
            part1,
            part2
          )
          if (members.length > 0) {
            for (const mem of members) {
              suggestions.push({
                label: mem.memberName,
                kind:
                  mem.kind === 'FUNCTION'
                    ? monaco.languages.CompletionItemKind.Function
                    : monaco.languages.CompletionItemKind.Method,
                detail: `${mem.kind} ${mem.signature}`,
                insertText: applyInsertCase(mem.memberName),
                sortText: '0_' + mem.memberName,
                range
              })
            }
            return { suggestions }
          }
        } catch {
          // ignore
        }

        // Could be OWNER.<object> -> load and filter objects by owner
        if (!part1 && activeCtx.connected) {
          try {
            const ownerItems = await loadOwnerSuggestions(part2, typedSub, range, false)
            if (ownerItems.length > 0) {
              return { suggestions: ownerItems }
            }
          } catch {
            // ignore
          }
        }
      }

      // 1b. Bare column completion for INSERT INTO [owner.]table (col1, |) and UPDATE [owner.]table SET |
      if (!dotMatch && !afterTableCtx && activeCtx.connected && activeCtx.tabId && isWailsRuntime()) {
        const { text: stmtText, cursorInStmt } = getStmtCtx()
        const dmlCtx = detectDmlColumnContext(stmtText, cursorInStmt)
        if (dmlCtx) {
          try {
            const cols = await azurApi.getTableColumns(
              activeCtx.tabId,
              activeCtx.profileKey,
              dmlCtx.owner,
              dmlCtx.table
            )
            if (cols.length > 0) {
              for (const c of cols) {
                const alreadyUsed = dmlCtx.kind === 'insert' && Boolean(dmlCtx.usedCols?.has(c.name.toUpperCase()))
                suggestions.push({
                  label: c.name,
                  kind: monaco.languages.CompletionItemKind.Field,
                  detail: `${c.dataType}${c.isPk ? ' [PK]' : c.nullable ? '' : ' NOT NULL'}`,
                  insertText: applyInsertCase(c.name),
                  sortText: (alreadyUsed ? '1_' : '0_') + c.name,
                  range
                })
              }
              if (dmlCtx.kind === 'insert') {
                return { suggestions }
              }
            }
          } catch {
            // ignore transient assist error
          }
        }
      }

      // 2. Context-aware TABLE/VIEW/SCHEMA completion after FROM / JOIN / UPDATE / INTO
      const afterTableKw = /\b(?:FROM|JOIN|UPDATE|INTO)\s+[a-zA-Z0-9_$#"]*$/i.test(linePrefix)
      if (activeCtx.connected && activeCtx.tabId && isWailsRuntime()) {
        try {
          const prefix = typedSub
          const objs = await azurApi.getSchemaObjects(activeCtx.tabId, activeCtx.profileKey, prefix, 120)
          for (const o of objs) {
            const isRel = isRelationType(o.type)
            if (afterTableKw && !isRel && o.type !== 'SCHEMA') continue
            suggestions.push({
              label: o.name,
              kind: mapObjectCompletionKind(o.type),
              detail: o.type === 'SCHEMA' ? 'SCHEMA' : `${o.owner}.${o.name} (${o.type})`,
              insertText: applyInsertCase(o.name),
              sortText:
                (afterTableKw ? '0_' : '1_') +
                (o.type === 'SCHEMA' ? '1_' : '0_') +
                o.name,
              range
            })
          }
        } catch {
          // ignore
        }
      }

      // 3. Always include Oracle SQL/PLSQL keywords & built-in functions
      if (!afterTableKw) {
        for (const kw of PLSQL_KEYWORDS) {
          suggestions.push({
            label: kw,
            kind: monaco.languages.CompletionItemKind.Keyword,
            insertText: kw,
            sortText: '2_' + kw,
            range
          })
        }
        for (const fn of PLSQL_BUILTINS) {
          suggestions.push({
            label: fn,
            kind: monaco.languages.CompletionItemKind.Function,
            insertText: fn,
            sortText: '2_' + fn,
            range
          })
        }
      }

      return { suggestions }
    }
  })
}
