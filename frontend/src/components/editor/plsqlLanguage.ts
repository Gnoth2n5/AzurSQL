import * as monaco from 'monaco-editor/editor/editor.api.js'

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

  monaco.editor.defineTheme('azursql-classic', {
    base: 'vs',
    inherit: true,
    rules: [
      { token: 'keyword', foreground: '11769C', fontStyle: 'bold' },
      { token: 'predefined', foreground: '0D5F7F' },
      { token: 'string', foreground: '4D7C17' },
      { token: 'comment', foreground: '74898F', fontStyle: 'italic' },
      { token: 'number', foreground: '0E7A6D' },
      { token: 'variable', foreground: 'B86B00' }
    ],
    colors: {
      'editor.background': '#FFFFFF',
      'editorLineNumber.foreground': '#7C9096',
      'editorLineNumber.activeForeground': '#11769C',
      'editorGutter.background': '#F0F2F5',
      'editor.lineHighlightBackground': '#EEF5F8',
      'editor.selectionBackground': '#CBE4EE'
    }
  })

  monaco.editor.defineTheme('azursql-night', {
    base: 'vs-dark',
    inherit: true,
    rules: [
      { token: 'keyword', foreground: '4FB3D9', fontStyle: 'bold' },
      { token: 'predefined', foreground: '86C8DF' },
      { token: 'string', foreground: '9ED359' },
      { token: 'comment', foreground: '6D878E', fontStyle: 'italic' },
      { token: 'number', foreground: '72CFC0' },
      { token: 'variable', foreground: 'E6A23C' }
    ],
    colors: {
      'editor.background': '#152023',
      'editorLineNumber.foreground': '#5F777E',
      'editorLineNumber.activeForeground': '#8CC63E',
      'editorGutter.background': '#1B282B',
      'editor.lineHighlightBackground': '#1F3033',
      'editor.selectionBackground': '#1E4452'
    }
  })
}
