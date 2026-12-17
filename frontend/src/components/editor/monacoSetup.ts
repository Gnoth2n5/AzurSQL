import * as monaco from 'monaco-editor/editor/editor.api.js'
import editorWorker from 'monaco-editor/editor/editor.worker.js?worker'

import 'monaco-editor/editor/contrib/bracketMatching/browser/bracketMatching.js'
import 'monaco-editor/editor/contrib/clipboard/browser/clipboard.js'
import 'monaco-editor/editor/contrib/comment/browser/comment.js'
import 'monaco-editor/editor/contrib/contextmenu/browser/contextmenu.js'
import 'monaco-editor/editor/contrib/find/browser/findController.js'
import 'monaco-editor/editor/contrib/folding/browser/folding.js'
import 'monaco-editor/editor/contrib/gotoError/browser/gotoError.js'
import 'monaco-editor/editor/contrib/hover/browser/hoverContribution.js'
import 'monaco-editor/editor/contrib/multicursor/browser/multicursor.js'
import 'monaco-editor/editor/contrib/parameterHints/browser/parameterHints.js'
import 'monaco-editor/editor/contrib/snippet/browser/snippetController2.js'
import 'monaco-editor/editor/contrib/suggest/browser/suggestController.js'
import 'monaco-editor/editor/contrib/wordHighlighter/browser/wordHighlighter.js'
import 'monaco-editor/editor/browser/widget/diffEditor/diffEditor.contribution.js'

import { ensurePlsqlLanguageAndThemes } from './plsqlLanguage'
import { ensureCodeAssistantRegistered } from './codeAssistant'

let initialized = false

export function initMonaco(): typeof monaco {
  if (!initialized) {
    initialized = true
    const w = window as unknown as { MonacoEnvironment?: { getWorker: () => Worker } }
    if (!w.MonacoEnvironment) {
      w.MonacoEnvironment = {
        getWorker: () => new editorWorker()
      }
    }
    ensurePlsqlLanguageAndThemes()
    ensureCodeAssistantRegistered()
  }
  return monaco
}

export { monaco }
