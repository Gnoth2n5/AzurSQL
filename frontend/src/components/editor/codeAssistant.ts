import * as monaco from 'monaco-editor/editor/editor.api.js'
import { azurApi, isWailsRuntime } from '../../api/azursql'
import { PLSQL_BUILTINS, PLSQL_KEYWORDS } from './plsqlLanguage'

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

function extractCurrentStatement(fullText: string, cursorOffset: number): { text: string; cursorInStmt: number } {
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

function extractAliasTableMap(stmtText: string, cursorInStmt: number): Record<string, { owner: string; table: string }> {
  const map: Record<string, { owner: string; table: string }> = {}
  const definedBeforeCursor = new Set<string>()
  const masked = maskCommentsAndStrings(stmtText)

  const recordBinding = (rawTargetStr: string, rawAliasStr: string | undefined, matchOffset: number) => {
    const rawTarget = rawTargetStr.replace(/"/g, '').toUpperCase()
    const parts = rawTarget.split('.')
    const owner = parts.length === 2 ? parts[0] : ''
    const table = parts.length === 2 ? parts[1] : parts[0]
    if (!table || SQL_CLAUSE_STOPWORDS.has(table)) return

    const assign = (key: string) => {
      if (!key) return
      if (matchOffset <= cursorInStmt) {
        map[key] = { owner, table }
        definedBeforeCursor.add(key)
      } else if (!definedBeforeCursor.has(key) && !map[key]) {
        map[key] = { owner, table }
      }
    }

    assign(table)
    if (rawAliasStr) {
      const alias = rawAliasStr.replace(/"/g, '').toUpperCase()
      if (alias && !SQL_CLAUSE_STOPWORDS.has(alias)) {
        assign(alias)
      }
    }
  }

  const clauseRe =
    /\b(FROM|JOIN|UPDATE|INTO)\s+([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?)(?:\s+(?:AS\s+)?([a-zA-Z0-9_$#"]+))?/gi
  const commaRe =
    /^\s*,\s*([a-zA-Z0-9_$#"]+(?:\.[a-zA-Z0-9_$#"]+)?)(?:\s+(?:AS\s+)?([a-zA-Z0-9_$#"]+))?/i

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

let providerRegistered = false

export function ensureCodeAssistantRegistered() {
  if (providerRegistered) return
  providerRegistered = true

  monaco.languages.registerCompletionItemProvider('plsql', {
    triggerCharacters: ['.'],
    async provideCompletionItems(model, position) {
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

      // 1. Dot-completion: <alias>.col or <table>.col or <pkg>.member or <schema>.<object>
      const dotMatch = /(?:([a-zA-Z0-9_$#"]+)\.)?([a-zA-Z0-9_$#"]+)\.[a-zA-Z0-9_$#"]*$/i.exec(linePrefix)
      if (dotMatch && activeCtx.connected && activeCtx.tabId && isWailsRuntime()) {
        const part1 = (dotMatch[1] || '').replace(/"/g, '').toUpperCase()
        const part2 = dotMatch[2].replace(/"/g, '').toUpperCase()
        const fullText = model.getValue()
        const cursorOffset = model.getOffsetAt(position)
        const { text: stmtText, cursorInStmt } = extractCurrentStatement(fullText, cursorOffset)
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
