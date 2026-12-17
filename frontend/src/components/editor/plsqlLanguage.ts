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
      { token: 'keyword', foreground: '0000cc', fontStyle: 'bold' },
      { token: 'predefined', foreground: '7928a1' },
      { token: 'string', foreground: 'a31515' },
      { token: 'comment', foreground: '008000', fontStyle: 'italic' },
      { token: 'number', foreground: '098658' },
      { token: 'variable', foreground: 'b26a00' }
    ],
    colors: {
      'editor.background': '#ffffff',
      'editorLineNumber.foreground': '#7b8491',
      'editorGutter.background': '#f5f6f8'
    }
  })

  monaco.editor.defineTheme('azursql-night', {
    base: 'vs-dark',
    inherit: true,
    rules: [
      { token: 'keyword', foreground: '7aa6f8', fontStyle: 'bold' },
      { token: 'predefined', foreground: 'c59cf8' },
      { token: 'string', foreground: 'd99b7c' },
      { token: 'comment', foreground: '759e78', fontStyle: 'italic' },
      { token: 'number', foreground: '89c999' },
      { token: 'variable', foreground: 'e6a23c' }
    ],
    colors: {
      'editor.background': '#14171a',
      'editorLineNumber.foreground': '#636d78',
      'editorGutter.background': '#1c1f24'
    }
  })
}
