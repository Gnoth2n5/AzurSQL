<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  DEFAULT_AUTO_REPLACE_RULES,
  createDefaultSettings,
  useConnectionStore
} from '../../stores/connectionStore'
import { useDialogStore } from '../../stores/dialogStore'
import { azurApi, isWailsRuntime, type AppSettings } from '../../api/azursql'
import {
  DEFAULT_KEY_BINDINGS,
  SHORTCUT_LABELS,
  SHORTCUT_ORDER,
  eventToShortcut,
  type ShortcutAction
} from '../../utils/shortcuts'
import appIcon from '../../assets/app-icon.png'
import AppIcon from './AppIcon.vue'
import {
  ACCENT_PRESETS,
  THEME_PRESETS,
  resolveTheme,
  serializeThemeToJson
} from '../../styles/themes'
import {
  DEFAULT_EXPORT_FILENAME_PATTERN,
  EXPORT_FILENAME_TOKENS,
  renderExportFilename
} from '../../utils/exportFilename'
import { useToastStore } from '../../stores/toastStore'

const toast = useToastStore()
const lightThemes = THEME_PRESETS.filter((t) => t.mode === 'light')
const darkThemes = THEME_PRESETS.filter((t) => t.mode === 'dark')

type PrefCategory =
  | 'oracle'
  | 'sqlwin'
  | 'editor'
  | 'autoreplace'
  | 'assist'
  | 'files'
  | 'keys'

const CATEGORIES: { id: PrefCategory; label: string }[] = [
  { id: 'oracle', label: 'Oracle & Session' },
  { id: 'sqlwin', label: 'SQL Window & Grid' },
  { id: 'editor', label: 'Editor & Formatter' },
  { id: 'autoreplace', label: 'AutoReplace' },
  { id: 'assist', label: 'Code Assistant' },
  { id: 'files', label: 'Files & History' },
  { id: 'keys', label: 'Key Configuration' }
]

const connStore = useConnectionStore()
const dialog = useDialogStore()

const activeCat = ref<PrefCategory>('oracle')
const form = ref<AppSettings>(cloneSettings(connStore.settings))
const busy = ref(false)

// AutoReplace add-rule inputs
const newArKey = ref('')
const newArVal = ref('')

// Active shortcut recording action
const capturingAction = ref<ShortcutAction | null>(null)

function cloneSettings(src: AppSettings): AppSettings {
  return {
    ...src,
    recentFiles: [...(src.recentFiles ?? [])],
    autoReplaceRules: { ...(src.autoReplaceRules ?? DEFAULT_AUTO_REPLACE_RULES) },
    keyBindings: { ...DEFAULT_KEY_BINDINGS, ...(src.keyBindings ?? {}) }
  }
}

watch(
  () => connStore.settingsOpen,
  (open) => {
    if (open) {
      form.value = cloneSettings(connStore.settings)
      capturingAction.value = null
      newArKey.value = ''
      newArVal.value = ''
    } else {
      // Restore persisted appearance if modal closed without saving.
      connStore.applyAppearancePrefs()
    }
  }
)

watch(
  () => [form.value.theme, form.value.accentColor] as const,
  ([th, acc]) => {
    if (connStore.settingsOpen) {
      connStore.previewAppearance(th, acc)
    }
  }
)

async function handleExportTheme() {
  if (!isWailsRuntime()) return
  try {
    const sysDark = window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false
    const def = resolveTheme(form.value.theme, sysDark, connStore.customThemes, form.value.accentColor)
    const slug = def.id.replace(/^custom:/, '') + '-custom.json'
    const saved = await azurApi.exportCustomTheme(slug, serializeThemeToJson(def))
    if (saved) {
      await connStore.loadCustomThemes(false)
      toast.success(`Exported theme to ${saved}`)
    }
  } catch (e) {
    toast.error('Export theme failed: ' + (e instanceof Error ? e.message : String(e)))
  }
}

async function save() {
  busy.value = true
  try {
    await connStore.savePreferences(form.value)
    connStore.settingsOpen = false
  } finally {
    busy.value = false
  }
}

async function handleResetAll() {
  const ok = await dialog.confirm({
    title: 'Reset Preferences',
    message: 'Reset all AzurSQL preferences, AutoReplace rules, and shortcuts to PL/SQL Developer defaults?',
    confirmLabel: 'Reset Defaults',
    tone: 'danger'
  })
  if (!ok) return
  busy.value = true
  try {
    const def = await connStore.resetPreferences()
    form.value = cloneSettings(def)
  } finally {
    busy.value = false
  }
}

async function handleBrowseTNS() {
  const d = await connStore.browseTNSFile()
  if (d) {
    form.value.tnsAdminPath = d.activeFile
  }
}

async function handleAutoTNS() {
  await connStore.autoDetectTNS()
  form.value.tnsAdminPath = ''
}

async function browseDirectory(field: 'defaultSqlDir' | 'defaultExportDir', title: string) {
  if (!isWailsRuntime()) return
  const chosen = await azurApi.chooseDirectory(title)
  if (chosen) {
    form.value[field] = chosen
  }
}

function appendExportToken(token: string) {
  const cur = (form.value.exportFilenamePattern || '').trim()
  if (!cur) {
    form.value.exportFilenamePattern = token
    return
  }
  const needsSep = !/[_\-/\\\s]$/.test(cur)
  form.value.exportFilenamePattern = needsSep ? `${cur}_${token}` : `${cur}${token}`
}

const exportFilenamePreview = computed(() =>
  renderExportFilename(
    form.value.exportFilenamePattern || DEFAULT_EXPORT_FILENAME_PATTERN,
    {
      table: 'orders',
      conn: 'F7V1_PRD',
      env: 'PRD',
      schema: 'TIBCOEAI',
      user: 'TIBCOEAI',
      db: 'ORCL',
      tab: 'check_dn'
    },
    'xlsx'
  )
)

async function handleCheckUpdateNow() {
  if (!isWailsRuntime()) return
  const nextUrl = (form.value.updateChannelUrl || '').trim()
  const cur = connStore.settings
  if (
    nextUrl !== (cur.updateChannelUrl || '').trim() ||
    form.value.autoCheckUpdates !== cur.autoCheckUpdates ||
    form.value.syncPluginsOnUpdate !== cur.syncPluginsOnUpdate
  ) {
    await connStore.savePreferences({
      ...cloneSettings(cur),
      updateChannelUrl: nextUrl,
      autoCheckUpdates: form.value.autoCheckUpdates,
      syncPluginsOnUpdate: form.value.syncPluginsOnUpdate
    })
  }
  await connStore.checkForUpdate(false)
}

function addAutoReplaceRule() {
  const k = newArKey.value.trim().toLowerCase()
  const v = newArVal.value
  if (!k || !v.trim()) return
  form.value.autoReplaceRules[k] = v
  newArKey.value = ''
  newArVal.value = ''
}

function removeAutoReplaceRule(k: string) {
  delete form.value.autoReplaceRules[k]
}

function restoreDefaultAutoReplace() {
  form.value.autoReplaceRules = { ...DEFAULT_AUTO_REPLACE_RULES }
}

function onShortcutKeyDown(action: ShortcutAction, e: KeyboardEvent) {
  e.preventDefault()
  e.stopPropagation()
  if (e.key === 'Escape' && !e.shiftKey && !e.ctrlKey && !e.altKey) {
    capturingAction.value = null
    return
  }
  const combo = eventToShortcut(e)
  if (!combo) return
  form.value.keyBindings[action] = combo
  capturingAction.value = null
}

function restoreDefaultKeys() {
  form.value.keyBindings = { ...DEFAULT_KEY_BINDINGS }
  capturingAction.value = null
}

function resetSingleKey(action: ShortcutAction) {
  form.value.keyBindings[action] = DEFAULT_KEY_BINDINGS[action]
}

function envColorReset() {
  const def = createDefaultSettings()
  form.value.envColorDev = def.envColorDev
  form.value.envColorQas = def.envColorQas
  form.value.envColorPrd = def.envColorPrd
}
</script>

<template>
  <div v-if="connStore.settingsOpen" class="modal-bg" @mousedown.self="connStore.settingsOpen = false">
    <div v-draggable-modal.resizable class="set-modal" role="dialog" aria-modal="true" aria-label="Preferences">
      <div class="modal-hdr">
        <span class="hdr-title"><img :src="appIcon" alt="" class="hdr-icon" />Preferences — AzurSQL</span>
        <button @click="connStore.settingsOpen = false">×</button>
      </div>

      <div class="pref-shell">
        <!-- Left Category Sidebar (PL/SQL Developer style) -->
        <aside class="pref-nav">
          <button
            v-for="cat in CATEGORIES"
            :key="cat.id"
            class="pref-nav-btn"
            :class="{ active: activeCat === cat.id }"
            @click="activeCat = cat.id; capturingAction = null"
          >
            {{ cat.label }}
          </button>
        </aside>

        <!-- Right Options Pane -->
        <div class="pref-pane">
          <!-- 1. Oracle & Session -->
          <template v-if="activeCat === 'oracle'">
            <div class="sec-title">Connection & Transaction Behavior</div>

            <div class="fld">
              <label>Session Mode:</label>
              <select v-model="form.sessionMode">
                <option value="multi">Multi Session (1 per tab)</option>
                <option value="dual">Dual Session (1 Browser + 1 Work)</option>
                <option value="single">Single Session (Shared)</option>
              </select>
            </div>

            <div class="fld">
              <label>Keep-Alive Interval (s):</label>
              <input v-model.number="form.keepAliveSeconds" type="number" min="0" max="600" />
            </div>

            <div class="fld">
              <label>Query Timeout (s):</label>
              <div class="inline-num">
                <input v-model.number="form.queryTimeoutSeconds" type="number" min="0" max="3600" />
                <span class="hint-inline">(0 = unlimited)</span>
              </div>
            </div>

            <div class="fld">
              <label>FOR UPDATE Locking:</label>
              <select v-model="form.forUpdateLockMode">
                <option value="optimistic">Lock on Post (Safe, default)</option>
                <option value="eager">Lock on Execute (PL/SQL Dev style)</option>
              </select>
            </div>
            <div class="fld">
              <span></span>
              <span class="fld-hint">
                {{
                  form.forUpdateLockMode === 'eager'
                    ? 'Sends FOR UPDATE to Oracle on F8; locks returned rows and enables Commit/Rollback immediately.'
                    : 'SELECT with hidden ROWID; opens transaction and enables Commit only after Post (✓).'
                }}
              </span>
            </div>

            <div class="fld">
              <label>Dictionary Views:</label>
              <label class="chk-lbl">
                <input v-model="form.useDbaViews" type="checkbox" />
                Use DBA_* views when accessible (auto-fallback to ALL_*)
              </label>
            </div>

            <div class="fld">
              <label>Session Recovery:</label>
              <label class="chk-lbl">
                <input v-model="form.autoReconnect" type="checkbox" />
                Auto-reconnect dropped idle session silently
              </label>
            </div>

            <div class="fld fld-top">
              <label>Session Init SQL:</label>
              <div class="col-stack">
                <textarea
                  v-model="form.sessionInitSql"
                  class="mono init-sql"
                  rows="3"
                  placeholder="e.g. ALTER SESSION SET NLS_DATE_FORMAT = 'YYYY-MM-DD HH24:MI:SS';"
                ></textarea>
                <span class="fld-hint">Semicolon-separated SQL run automatically on each new Oracle session (AfterConnect.sql).</span>
              </div>
            </div>

            <div class="fld">
              <label>tnsnames.ora File:</label>
              <div class="tns-pick">
                <span class="tns-val mono" :title="form.tnsAdminPath || connStore.tnsDiscovery.activeFile">
                  {{ form.tnsAdminPath || connStore.tnsDiscovery.activeFile || 'Auto-detect (TNS_ADMIN / PATH)' }}
                </span>
                <button type="button" @click="handleBrowseTNS">Browse...</button>
                <button type="button" title="Reset to automatic discovery" @click="handleAutoTNS">Auto</button>
              </div>
            </div>

            <hr class="sep" />
            <div class="sec-title">Environment Accent Stripes</div>
            <div class="fld">
              <label>Env Colors:</label>
              <div class="env-colors">
                <label class="env-pick"><span>DEV</span><input v-model="form.envColorDev" type="color" /></label>
                <label class="env-pick"><span>QAS</span><input v-model="form.envColorQas" type="color" /></label>
                <label class="env-pick"><span>PRD</span><input v-model="form.envColorPrd" type="color" /></label>
                <button type="button" @click="envColorReset">Default</button>
              </div>
            </div>
          </template>

          <!-- 2. SQL Window & Grid -->
          <template v-else-if="activeCat === 'sqlwin'">
            <div class="sec-title">Execution & PRD Guards</div>

            <div class="fld">
              <label>Auto-Select SQL:</label>
              <label class="chk-lbl">
                <input v-model="form.autoSelectDefault" type="checkbox" />
                Enable Auto-Select statement at cursor on new SQL tabs
              </label>
            </div>

            <div class="fld">
              <label>Commit on Post:</label>
              <label class="chk-lbl">
                <input v-model="form.commitOnPost" type="checkbox" />
                Automatically Commit immediately after clicking Grid Post (✓)
              </label>
            </div>

            <div class="fld">
              <label>Confirm Commit:</label>
              <select v-model="form.confirmCommitMode">
                <option value="prd">Confirm on PRD connections only</option>
                <option value="qas_prd">Confirm on QAS & PRD connections</option>
                <option value="always">Always confirm before Commit</option>
                <option value="never">Never confirm</option>
              </select>
            </div>

            <div class="fld">
              <label>Unsafe DML Guard:</label>
              <select v-model="form.unsafeDmlGuardMode">
                <option value="all">Warn on all connections (DEV / QAS / PRD)</option>
                <option value="qas_prd">Warn on QAS & PRD connections</option>
                <option value="prd">Warn on PRD connections only</option>
                <option value="never">Never warn</option>
              </select>
            </div>

            <hr class="sep" />
            <div class="sec-title">Data Grid & Output Defaults</div>

            <div class="fld">
              <label>Records per Page:</label>
              <select v-model.number="form.defaultPageSize">
                <option :value="50">50 rows</option>
                <option :value="100">100 rows (default)</option>
                <option :value="200">200 rows</option>
                <option :value="500">500 rows</option>
                <option :value="1000">1000 rows</option>
              </select>
            </div>

            <div class="fld">
              <label>Grid Font Size (px):</label>
              <input v-model.number="form.gridFontSize" type="number" min="9" max="22" />
            </div>

            <div class="fld">
              <label>Grid Display:</label>
              <div class="chk-col">
                <label class="chk-lbl"><input v-model="form.gridShowNullLabel" type="checkbox" /> Show {NULL} tag for empty/NULL cells</label>
                <label class="chk-lbl"><input v-model="form.gridZebraRows" type="checkbox" /> Alternate row shading (zebra stripes)</label>
                <label class="chk-lbl"><input v-model="form.gridCopyWithHeader" type="checkbox" /> Include column headers on Ctrl+C Copy</label>
              </div>
            </div>

            <div class="fld">
              <label>Number Display Format:</label>
              <select v-model="form.numberFormat">
                <option value="plain">Plain (1234567.89)</option>
                <option value="grouped">Grouped (1,234,567.89)</option>
              </select>
            </div>

            <div class="fld">
              <label>DBMS_OUTPUT Default:</label>
              <label class="chk-lbl">
                <input v-model="form.dbmsOutputDefault" type="checkbox" />
                Enable DBMS_OUTPUT capture on new SQL tabs
              </label>
            </div>

            <div class="fld">
              <label>DBMS_OUTPUT Buffer:</label>
              <select v-model.number="form.dbmsOutputBufferSize">
                <option :value="0">Unlimited (NULL)</option>
                <option :value="10000">10,000 bytes</option>
                <option :value="100000">100,000 bytes</option>
                <option :value="1000000">1,000,000 bytes</option>
              </select>
            </div>
          </template>

          <!-- 3. Editor & Formatter -->
          <template v-else-if="activeCat === 'editor'">
            <div class="sec-title">Appearance & Monaco Editor</div>

            <div class="fld">
              <label>Theme:</label>
              <select v-model="form.theme">
                <optgroup label="Auto">
                  <option value="system">System (Windows)</option>
                </optgroup>
                <optgroup label="Light">
                  <option v-for="t in lightThemes" :key="t.id" :value="t.id">{{ t.name }}</option>
                </optgroup>
                <optgroup label="Dark">
                  <option v-for="t in darkThemes" :key="t.id" :value="t.id">{{ t.name }}</option>
                </optgroup>
                <optgroup v-if="connStore.customThemes.length" label="Custom">
                  <option v-for="t in connStore.customThemes" :key="t.id" :value="t.id">{{ t.name }}</option>
                </optgroup>
              </select>
            </div>

            <div class="fld">
              <label>Accent Override:</label>
              <div class="accent-row">
                <button
                  type="button"
                  class="accent-def-btn"
                  :class="{ active: !form.accentColor }"
                  @click="form.accentColor = ''"
                >Default</button>
                <button
                  v-for="ap in ACCENT_PRESETS"
                  :key="ap.hex"
                  type="button"
                  class="accent-dot"
                  :class="{ active: form.accentColor.toUpperCase() === ap.hex }"
                  :style="{ background: ap.hex }"
                  :title="`${ap.label} (${ap.hex})`"
                  @click="form.accentColor = ap.hex"
                ></button>
                <input
                  type="color"
                  class="accent-picker"
                  :value="form.accentColor || connStore.activeTheme.vars['--accent']"
                  title="Custom accent color"
                  @input="form.accentColor = ($event.target as HTMLInputElement).value.toUpperCase()"
                />
              </div>
            </div>

            <div class="fld">
              <label>Custom Themes:</label>
              <div class="inline-row">
                <button type="button" @click="connStore.loadCustomThemes(true)">Reload Themes</button>
                <button type="button" @click="handleExportTheme">Export Current...</button>
                <button type="button" @click="azurApi.openThemesFolder()">Open Folder</button>
              </div>
            </div>

            <div class="fld">
              <label>Editor Font Family:</label>
              <input v-model="form.editorFontFamily" class="mono" />
            </div>

            <div class="fld">
              <label>Editor Font Size (px):</label>
              <input v-model.number="form.editorFontSize" type="number" min="9" max="24" />
            </div>

            <div class="fld">
              <label>Tab Size:</label>
              <input v-model.number="form.editorTabSize" type="number" min="2" max="8" />
            </div>

            <div class="fld">
              <label>Editor Options:</label>
              <div class="chk-col">
                <label class="chk-lbl"><input v-model="form.editorInsertSpaces" type="checkbox" /> Insert spaces instead of Tab characters</label>
                <label class="chk-lbl"><input v-model="form.editorWordWrap" type="checkbox" /> Word wrap long lines</label>
                <label class="chk-lbl"><input v-model="form.editorHighlightActiveLine" type="checkbox" /> Highlight active line</label>
                <label class="chk-lbl"><input v-model="form.editorShowWhitespace" type="checkbox" /> Show whitespace / invisible characters</label>
                <label class="chk-lbl"><input v-model="form.editorFolding" type="checkbox" /> Allow PL/SQL code folding</label>
              </div>
            </div>

            <hr class="sep" />
            <div class="sec-title">SQL Formatter / Beautifier</div>

            <div class="fld">
              <label>Keyword Case:</label>
              <select v-model="form.sqlFormatKeywordCase">
                <option value="upper">UPPERCASE (SELECT, FROM, WHERE)</option>
                <option value="lower">lowercase (select, from, where)</option>
                <option value="preserve">Preserve existing case</option>
              </select>
            </div>

            <div class="fld">
              <label>Format on Save:</label>
              <label class="chk-lbl">
                <input v-model="form.sqlFormatBeforeSave" type="checkbox" />
                Beautify Program / SQL source automatically before saving to file
              </label>
            </div>
          </template>

          <!-- 4. AutoReplace -->
          <template v-else-if="activeCat === 'autoreplace'">
            <div class="sec-title">SQL AutoReplace Shorthand</div>

            <div class="fld">
              <label>Enable AutoReplace:</label>
              <label class="chk-lbl">
                <input v-model="form.autoReplaceEnabled" type="checkbox" />
                Expand shorthand keywords automatically when pressing Space
              </label>
            </div>

            <div class="ar-add">
              <input v-model="newArKey" class="mono ar-k" placeholder="Key (e.g. sf)" @keydown.enter.prevent="addAutoReplaceRule" />
              <input v-model="newArVal" class="mono ar-v" placeholder="Replacement (e.g. SELECT * FROM )" @keydown.enter.prevent="addAutoReplaceRule" />
              <button type="button" @click="addAutoReplaceRule">Add</button>
              <button type="button" @click="restoreDefaultAutoReplace">Restore Defaults</button>
            </div>

            <div class="ar-list">
              <div v-for="(val, key) in form.autoReplaceRules" :key="key" class="ar-row">
                <span class="ar-key mono">{{ key }}</span>
                <input v-model="form.autoReplaceRules[key]" class="mono ar-val" />
                <button type="button" class="danger-btn" title="Delete rule" @click="removeAutoReplaceRule(String(key))">×</button>
              </div>
              <div v-if="Object.keys(form.autoReplaceRules).length === 0" class="empty-msg">
                No AutoReplace rules configured.
              </div>
            </div>
          </template>

          <!-- 5. Code Assistant -->
          <template v-else-if="activeCat === 'assist'">
            <div class="sec-title">Oracle Code Assistant (IntelliSense)</div>

            <div class="fld">
              <label>Auto-Popup Suggest:</label>
              <label class="chk-lbl">
                <input v-model="form.codeAssistAutoPopup" type="checkbox" />
                Automatically show suggestions while typing and after "."
              </label>
            </div>

            <div class="fld">
              <label>Popup Delay (ms):</label>
              <input v-model.number="form.codeAssistDelayMs" type="number" min="0" max="2000" step="50" />
            </div>

            <div class="fld">
              <label>Inserted Identifier Case:</label>
              <select v-model="form.codeAssistInsertCase">
                <option value="preserve">Preserve Oracle dictionary case (UPPER)</option>
                <option value="upper">Force UPPERCASE</option>
                <option value="lower">Force lowercase</option>
              </select>
            </div>

            <div class="fld">
              <label>Alias Awareness:</label>
              <label class="chk-lbl">
                <input v-model="form.codeAssistAliasAware" type="checkbox" />
                Resolve table aliases (e.g. FROM emp e → e.) for column completion
              </label>
            </div>
          </template>

          <!-- 6. Files & History -->
          <template v-else-if="activeCat === 'files'">
            <div class="sec-title">Default Directories</div>

            <div class="fld">
              <label>Default SQL/Program Dir:</label>
              <div class="tns-pick">
                <span class="tns-val mono" :title="form.defaultSqlDir">{{ form.defaultSqlDir || '(OS Last Folder)' }}</span>
                <button type="button" @click="browseDirectory('defaultSqlDir', 'Select Default SQL / Program Directory')">Browse...</button>
                <button type="button" @click="form.defaultSqlDir = ''">Clear</button>
              </div>
            </div>

            <div class="fld">
              <label>Default Export Dir:</label>
              <div class="tns-pick">
                <span class="tns-val mono" :title="form.defaultExportDir">{{ form.defaultExportDir || '(OS Last Folder)' }}</span>
                <button type="button" @click="browseDirectory('defaultExportDir', 'Select Default Export Directory')">Browse...</button>
                <button type="button" @click="form.defaultExportDir = ''">Clear</button>
              </div>
            </div>

            <div class="fld fld-top">
              <label>Export File Pattern:</label>
              <div class="exp-pat-wrap">
                <div class="tns-pick">
                  <input
                    v-model="form.exportFilenamePattern"
                    type="text"
                    class="mono exp-pat-in"
                    :placeholder="DEFAULT_EXPORT_FILENAME_PATTERN"
                  />
                  <button type="button" @click="form.exportFilenamePattern = DEFAULT_EXPORT_FILENAME_PATTERN">Reset</button>
                </div>
                <div class="exp-tok-row">
                  <button
                    v-for="t in EXPORT_FILENAME_TOKENS"
                    :key="t.token"
                    type="button"
                    class="exp-tok-chip mono"
                    :title="t.desc"
                    @click="appendExportToken(t.token)"
                  >
                    +{{ t.label }}
                  </button>
                </div>
                <div class="exp-pat-preview mono">Preview: {{ exportFilenamePreview }}</div>
              </div>
            </div>

            <hr class="sep" />
            <div class="sec-title">Query History (FTS5) & Crash Auto-Recovery</div>

            <div class="fld">
              <label>Store Query History:</label>
              <label class="chk-lbl">
                <input v-model="form.storeQueryHistory" type="checkbox" />
                Save executed SQL statements to SQLite FTS5 history
              </label>
            </div>

            <div class="fld">
              <label>Store Failed Queries:</label>
              <label class="chk-lbl">
                <input v-model="form.historyStoreErrors" type="checkbox" :disabled="!form.storeQueryHistory" />
                Include statements that returned ORA errors
              </label>
            </div>

            <div class="fld">
              <label>Max History Entries:</label>
              <div class="inline-num">
                <input v-model.number="form.historyMaxEntries" type="number" min="0" max="50000" step="100" />
                <span class="hint-inline">(0 = unlimited)</span>
              </div>
            </div>

            <div class="fld">
              <label>Auto-Recovery Interval (s):</label>
              <div class="inline-num">
                <input v-model.number="form.autoRecoverySeconds" type="number" min="0" max="600" />
                <span class="hint-inline">(0 = disabled)</span>
              </div>
            </div>

            <hr class="sep" />
            <div class="sec-title">Local Update Channel</div>

            <div class="fld">
              <label>Update Channel URL:</label>
              <div class="tns-pick">
                <input
                  v-model="form.updateChannelUrl"
                  class="mono"
                  placeholder="http://127.0.0.1:17890 (blank = disabled)"
                  style="flex: 1; min-width: 0;"
                />
                <button type="button" :disabled="connStore.updateChecking" @click="handleCheckUpdateNow">
                  {{ connStore.updateChecking ? 'Checking...' : 'Check Now' }}
                </button>
              </div>
            </div>

            <div class="fld">
              <label>Auto-Check Updates:</label>
              <label class="chk-lbl">
                <input v-model="form.autoCheckUpdates" type="checkbox" />
                Automatically check on startup and every 30s (manual by default)
              </label>
            </div>

            <div class="fld">
              <label>Sync Plugins:</label>
              <label class="chk-lbl">
                <input v-model="form.syncPluginsOnUpdate" type="checkbox" />
                Also synchronize bundled plugins/ folder when updating
              </label>
            </div>

            <div class="fld">
              <span></span>
              <span class="fld-hint">Run <code>make serve-update</code> inside WSL to open the local update channel.</span>
            </div>
          </template>

          <!-- 7. Key Configuration -->
          <template v-else-if="activeCat === 'keys'">
            <div class="keys-hdr">
              <span class="sec-title" style="margin: 0">Keyboard Shortcuts</span>
              <button type="button" @click="restoreDefaultKeys">Reset PL/SQL Dev Defaults</button>
            </div>
            <div class="fld-hint" style="margin-bottom: 6px">Click any shortcut box and press the desired key combination (Esc to cancel).</div>

            <div class="keys-list">
              <div v-for="act in SHORTCUT_ORDER" :key="act" class="key-row">
                <span class="key-lbl">{{ SHORTCUT_LABELS[act] }}</span>
                <input
                  readonly
                  class="key-cap mono"
                  :class="{ capturing: capturingAction === act }"
                  :value="capturingAction === act ? 'Press keys...' : form.keyBindings[act]"
                  @focus="capturingAction = act"
                  @blur="capturingAction = capturingAction === act ? null : capturingAction"
                  @keydown="onShortcutKeyDown(act, $event)"
                />
                <button type="button" title="Reset this shortcut" @click="resetSingleKey(act)"><AppIcon name="undo" :size="12" /></button>
              </div>
            </div>
          </template>
        </div>
      </div>

      <div class="modal-ftr">
        <button type="button" :disabled="busy" @click="handleResetAll">Reset All Defaults</button>
        <div class="spacer"></div>
        <button type="button" @click="connStore.settingsOpen = false">Cancel</button>
        <button type="button" class="primary" :disabled="busy" @click="save">Save Preferences</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-bg {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: rgba(0, 0, 0, 0.45);
  display: flex;
  align-items: center;
  justify-content: center;
}
.set-modal {
  width: min(720px, 95vw);
  height: min(530px, 90vh);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.modal-hdr {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  background: var(--sb-bg);
  color: var(--sb-text-strong);
  border-bottom: 1px solid var(--sb-border);
  font-weight: 700;
}
.hdr-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.hdr-icon {
  width: 16px;
  height: 16px;
  border-radius: 3px;
  flex-shrink: 0;
  display: block;
}
.modal-hdr button {
  background: transparent;
  border-color: var(--sb-border);
  color: var(--sb-text);
}
.pref-shell {
  flex: 1;
  min-height: 0;
  display: flex;
}
.pref-nav {
  width: 168px;
  flex-shrink: 0;
  background: var(--sb-deep);
  border-right: 1px solid var(--sb-border);
  display: flex;
  flex-direction: column;
  padding: 6px 0;
}
.pref-nav-btn {
  text-align: left;
  justify-content: flex-start;
  border: none;
  border-left: 3px solid transparent;
  border-radius: 0;
  background: transparent;
  color: var(--sb-text);
  padding: 7px 11px;
  font-size: 12px;
  cursor: pointer;
}
.pref-nav-btn:hover {
  background: var(--sb-hover);
}
.pref-nav-btn.active {
  background: var(--sb-selected);
  color: var(--accent-text);
  font-weight: 600;
  border-left-color: var(--accent-lime);
}
.pref-pane {
  flex: 1;
  min-width: 0;
  overflow-y: auto;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.sec-title {
  font-size: 11px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.4px;
  color: var(--accent);
  margin-bottom: 2px;
}
.fld {
  display: grid;
  grid-template-columns: 165px 1fr;
  align-items: center;
  gap: 8px;
}
.fld-top {
  align-items: start;
}
.fld > label {
  color: var(--text-primary);
}
.col-stack {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.init-sql {
  width: 100%;
  resize: vertical;
  padding: 4px 6px;
  font-size: 11px;
  border: 1px solid var(--border-color);
  border-radius: 2px;
  background: var(--bg-surface);
  color: var(--text-primary);
}
.chk-col {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.chk-lbl {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  font-size: 11.5px;
}
.inline-num {
  display: flex;
  align-items: center;
  gap: 8px;
}
.inline-num input {
  width: 95px;
}
.hint-inline,
.fld-hint {
  font-size: 11px;
  line-height: 1.35;
  color: var(--text-muted);
}
.sep {
  border: none;
  border-top: 1px solid var(--border-color);
  width: 100%;
  margin: 4px 0;
}
.tns-pick {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}
.tns-val {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  padding: 3px 6px;
  background: var(--bg-chrome);
  border: 1px solid var(--border-color);
  border-radius: 2px;
}
.env-colors {
  display: flex;
  align-items: center;
  gap: 10px;
}
.env-pick {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  font-weight: 600;
}
.env-pick input[type='color'] {
  width: 26px;
  height: 20px;
  padding: 0 1px;
  cursor: pointer;
}
.ar-add {
  display: flex;
  gap: 5px;
  align-items: center;
}
.ar-k {
  width: 85px;
}
.ar-v {
  flex: 1;
}
.ar-list,
.keys-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  border: 1px solid var(--border-color);
  background: var(--bg-subbar);
  padding: 6px;
  max-height: 310px;
  overflow-y: auto;
}
.ar-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.ar-key {
  width: 85px;
  font-weight: 700;
  color: var(--accent);
  overflow: hidden;
  text-overflow: ellipsis;
}
.ar-val {
  flex: 1;
}
.danger-btn {
  color: var(--danger);
}
.keys-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.key-row {
  display: grid;
  grid-template-columns: 1fr 140px 26px;
  align-items: center;
  gap: 6px;
}
.key-lbl {
  font-size: 11.5px;
}
.key-cap {
  text-align: center;
  cursor: pointer;
  background: var(--bg-surface);
  font-size: 11px;
  padding: 3px 6px;
}
.key-cap.capturing {
  border-color: var(--accent);
  background: var(--bg-selected);
  font-weight: 700;
}
.empty-msg {
  color: var(--text-muted);
  font-size: 11px;
  text-align: center;
  padding: 12px;
}
.modal-ftr {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  background: var(--bg-chrome);
  border-top: 1px solid var(--border-color);
}
.spacer {
  flex: 1;
}
.accent-row {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}
.accent-def-btn {
  height: 22px;
  padding: 0 7px;
  font-size: 10px;
}
.accent-def-btn.active {
  background: var(--bg-selected);
  border-color: var(--accent);
  color: var(--accent);
  font-weight: 600;
}
.accent-dot {
  width: 18px;
  height: 18px;
  min-width: 18px;
  padding: 0;
  border-radius: 50%;
  border: 1px solid rgba(128, 128, 128, 0.5);
  cursor: pointer;
}
.accent-dot.active {
  outline: 2px solid var(--text-primary);
  outline-offset: 1px;
}
.accent-picker {
  width: 26px;
  height: 22px;
  padding: 1px;
  cursor: pointer;
}
.fld-top {
  align-items: flex-start;
}
.exp-pat-wrap {
  display: flex;
  flex-direction: column;
  gap: 5px;
  flex: 1;
  min-width: 0;
}
.exp-pat-in {
  flex: 1;
  min-width: 0;
}
.exp-tok-row {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.exp-tok-chip {
  height: 20px;
  padding: 0 6px;
  font-size: 10px;
  border-radius: 3px;
  background: var(--bg-chrome);
  color: var(--text-primary);
}
.exp-tok-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
}
.exp-pat-preview {
  font-size: 10.5px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
