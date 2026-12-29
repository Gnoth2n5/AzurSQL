import * as monaco from 'monaco-editor/editor/editor.api.js'
import { THEME_PRESETS, type ThemeDefinition } from '../../styles/themes'

export const MONACO_ACTIVE_THEME = 'azursql-active'
let currentThemeDef: ThemeDefinition = THEME_PRESETS[0]

export function syncMonacoTheme(def: ThemeDefinition) {
  currentThemeDef = def
  if (!registered) return
  const surface = def.vars['--bg-surface']
  const popupBg = def.mode === 'dark' ? def.vars['--bg-chrome'] : surface
  const border = def.vars['--border-color']
  const fg = def.vars['--text-primary']
  const muted = def.vars['--text-muted']
  const selected = def.vars['--bg-selected']
  const accent = def.vars['--accent']
  const accentBtn = def.vars['--accent-btn']
  const accentText = def.vars['--accent-text']
  const shadow = def.mode === 'dark' ? '#00000088' : '#00000033'
  monaco.editor.defineTheme(MONACO_ACTIVE_THEME, {
    base: def.mode === 'dark' ? 'vs-dark' : 'vs',
    inherit: true,
    rules: [
      { token: 'keyword', foreground: def.monaco.keyword, fontStyle: 'bold' },
      { token: 'predefined', foreground: def.monaco.predefined },
      { token: 'string', foreground: def.monaco.string },
      { token: 'comment', foreground: def.monaco.comment, fontStyle: 'italic' },
      { token: 'number', foreground: def.monaco.number },
      { token: 'variable', foreground: def.monaco.variable }
    ],
    colors: {
      'editor.background': surface,
      'editor.foreground': fg,
      'editorLineNumber.foreground': def.monaco.lineNumber,
      'editorLineNumber.activeForeground': def.monaco.lineNumberActive,
      'editorGutter.background': def.vars['--bg-chrome'],
      'editor.lineHighlightBackground': def.monaco.lineHighlight,
      'editor.selectionBackground': def.monaco.selection,
      'focusBorder': accent,
      'disabledForeground': muted,
      'descriptionForeground': muted,
      'widget.shadow': shadow,
      'menu.background': popupBg,
      'menu.foreground': fg,
      'menu.border': border,
      'menu.selectionBackground': selected,
      'menu.selectionForeground': fg,
      'menu.separatorBackground': border,
      'list.hoverBackground': selected,
      'list.hoverForeground': fg,
      'list.activeSelectionBackground': accentBtn,
      'list.activeSelectionForeground': accentText,
      'editorWidget.background': popupBg,
      'editorWidget.foreground': fg,
      'editorWidget.border': border,
      'editorSuggestWidget.background': popupBg,
      'editorSuggestWidget.border': border,
      'editorSuggestWidget.foreground': fg,
      'editorSuggestWidget.selectedBackground': selected,
      'editorSuggestWidget.selectedForeground': fg,
      'editorSuggestWidget.highlightForeground': accent,
      'editorHoverWidget.background': popupBg,
      'editorHoverWidget.border': border,
      'editorHoverWidget.foreground': fg,
      'input.background': surface,
      'input.foreground': fg,
      'input.border': border
    }
  })
  monaco.editor.setTheme(MONACO_ACTIVE_THEME)
}

export const PLSQL_KEYWORDS = [
  'SELECT', 'FROM', 'WHERE', 'AND', 'OR', 'NOT', 'IN', 'EXISTS', 'BETWEEN', 'LIKE', 'IS', 'NULL',
  'ORDER', 'BY', 'GROUP', 'HAVING', 'ASC', 'DESC', 'DISTINCT', 'UNIQUE', 'AS', 'ON', 'USING',
  'JOIN', 'INNER', 'LEFT', 'RIGHT', 'FULL', 'OUTER', 'CROSS', 'UNION', 'ALL', 'INTERSECT', 'MINUS',
  'INSERT', 'INTO', 'VALUES', 'UPDATE', 'SET', 'DELETE', 'MERGE', 'MATCHED', 'WHEN', 'THEN', 'ELSE',
  'CASE', 'END', 'FOR', 'LOOP', 'WHILE', 'EXIT', 'CONTINUE', 'IF', 'ELSIF', 'BEGIN', 'DECLARE',
  'EXCEPTION', 'OTHERS', 'RAISE', 'RETURN', 'PROCEDURE', 'FUNCTION', 'PACKAGE', 'BODY', 'TRIGGER',
  'TYPE', 'SUBTYPE', 'RECORD', 'TABLE', 'INDEX', 'VIEW', 'SEQUENCE', 'SYNONYM', 'CREATE', 'REPLACE', 'ALTER',
  'DROP', 'TRUNCATE', 'COMMIT', 'ROLLBACK', 'SAVEPOINT', 'GRANT', 'REVOKE', 'EXPLAIN', 'PLAN',
  'WITH', 'CONNECT', 'START', 'PRIOR', 'OVER', 'PARTITION', 'ROWNUM', 'ROWID', 'DUAL', 'SYSDATE',
  'VARCHAR2', 'NVARCHAR2', 'NUMBER', 'INTEGER', 'PLS_INTEGER', 'DATE', 'TIMESTAMP', 'CLOB', 'BLOB',
  'BOOLEAN', 'TRUE', 'FALSE', 'BULK', 'COLLECT', 'FORALL', 'EXECUTE', 'IMMEDIATE', 'PRAGMA',
  'AUTONOMOUS_TRANSACTION', 'OPEN', 'FETCH', 'CLOSE', 'CURSOR', 'OUT', 'NOCOPY', 'DEFAULT'
]

export const PLSQL_BUILTINS = [
  'NVL', 'NVL2', 'COALESCE', 'DECODE', 'TO_CHAR', 'TO_DATE', 'TO_NUMBER', 'TO_TIMESTAMP',
  'TRUNC', 'ROUND', 'MOD', 'ABS', 'CEIL', 'FLOOR', 'SUBSTR', 'INSTR', 'LENGTH', 'TRIM',
  'LTRIM', 'RTRIM', 'UPPER', 'LOWER', 'INITCAP', 'REPLACE', 'REGEXP_LIKE', 'REGEXP_SUBSTR',
  'COUNT', 'SUM', 'AVG', 'MIN', 'MAX', 'LISTAGG', 'ROW_NUMBER', 'RANK', 'DENSE_RANK',
  'DBMS_OUTPUT', 'PUT_LINE', 'DBMS_METADATA', 'GET_DDL', 'SYS_CONTEXT', 'USERENV'
]

let registered = false

export function ensurePlsqlLanguageAndThemes() {
  if (registered) return
  registered = true

  monaco.languages.register({ id: 'plsql' })

  monaco.languages.setLanguageConfiguration('plsql', {
    comments: {
      lineComment: '--',
      blockComment: ['/*', '*/']
    },
    brackets: [
      ['(', ')'],
      ['[', ']']
    ],
    autoClosingPairs: [
      { open: '(', close: ')' },
      { open: "'", close: "'", notIn: ['string', 'comment'] },
      { open: '"', close: '"', notIn: ['string', 'comment'] },
      { open: '/*', close: '*/', notIn: ['string'] }
    ]
  })

  monaco.languages.setMonarchTokensProvider('plsql', {
    ignoreCase: true,
    keywords: PLSQL_KEYWORDS,
    builtinFunctions: PLSQL_BUILTINS,
    tokenizer: {
      root: [
        [/--.*$/, 'comment'],
        [/\/\*/, 'comment', '@comment'],
        [/[qQ]'\[/, { token: 'string', next: '@altQuoteBracket' }],
        [/'([^']|'')*'/, 'string'],
        [/"([^"]|"")*"/, 'identifier.quoted'],
        [/\b\d+(\.\d+)?\b/, 'number'],
        [/:[a-zA-Z_$#][a-zA-Z0-9_$#]*/, 'variable'],
        [
          /[a-zA-Z_$#][a-zA-Z0-9_$#]*/,
          {
            cases: {
              '@keywords': 'keyword',
              '@builtinFunctions': 'predefined',
              '@default': 'identifier'
            }
          }
        ],
        [/[;,.()]/, 'delimiter'],
        [/[=<>!+\-*/|]+/, 'operator']
      ],
      comment: [
        [/[^/*]+/, 'comment'],
        [/\*\//, 'comment', '@pop'],
        [/[/*]/, 'comment']
      ],
      altQuoteBracket: [
        [/\]'/, 'string', '@pop'],
        [/[^\]]+/, 'string'],
        [/\]/, 'string']
      ]
    }
  })

  syncMonacoTheme(currentThemeDef)
}
