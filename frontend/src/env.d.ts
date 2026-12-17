/// <reference types="vite/client" />

declare module 'monaco-editor/editor/editor.api.js' {
  export * from 'monaco-editor'
}

declare module 'monaco-editor/editor/contrib/*' {}
declare module 'monaco-editor/editor/browser/*' {}
