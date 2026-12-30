import { defineStore } from 'pinia'
import { ref, reactive, computed } from 'vue'
import {
  azurApi,
  isWailsRuntime,
  type AppInfo,
  type AppSettings,
  type ConnectionProfile,
  type Folder,
  type PluginManifest,
  type TabSessionInfo,
  type TNSDiscovery,
  type TNSEntry,
  type UpdateCheckResult
} from '../api/azursql'
import { useToastStore } from './toastStore'
import { useDialogStore } from './dialogStore'
import { DEFAULT_KEY_BINDINGS } from '../utils/shortcuts'
import { setCodeAssistantPrefs } from '../components/editor/codeAssistant'
import { syncMonacoTheme } from '../components/editor/plsqlLanguage'
import {
  applyThemeToDocument,
  compileCustomTheme,
  resolveTheme,
  type ThemeDefinition,
  type ThemeId
} from '../styles/themes'

export interface WorkspaceTab {
  tabId: string
  title: string
  kind: 'sql' | 'program' | 'table' | 'diff' | 'test' | 'plan' | 'search' | 'monitor' | 'plugin' | 'pipeline' | 'welcome'
  session: TabSessionInfo | null
  pluginId?: string
  pluginUrl?: string
  hidden?: boolean
  pinned?: boolean
  customTitle?: boolean
}

export interface UncommittedTxState {
  insertedRowIds: string[]
  updatedRowIds: string[]
  deletedCount: number
}

const EMPTY_UNCOMMITTED: UncommittedTxState = {
  insertedRowIds: [],
  updatedRowIds: [],
  deletedCount: 0
}

let tabCounter = 1

export const DEFAULT_AUTO_REPLACE_RULES: Record<string, string> = {
  sf: 'SELECT * FROM ',
  sfa: 'SELECT a.*, a.ROWID FROM ',
  scf: 'SELECT COUNT(*) FROM ',
  df: 'DELETE FROM ',
  uf: 'UPDATE ',
  wh: 'WHERE ',
  ob: 'ORDER BY ',
  gb: 'GROUP BY ',
  fu: 'FOR UPDATE',
  ii: 'INSERT INTO '
}

export function createDefaultSettings(): AppSettings {
  return {
    sessionMode: 'multi',
    keepAliveSeconds: 60,
    forUpdateLockMode: 'optimistic',
    tnsAdminPath: '',
    sessionInitSql: '',
    useDbaViews: false,
    queryTimeoutSeconds: 0,
    autoReconnect: false,
    envColorDev: '#11769C',
    envColorQas: '#D9822B',
    envColorPrd: '#C93B3B',
    autoSelectDefault: true,
    commitOnPost: false,
    confirmCommitMode: 'prd',
    unsafeDmlGuardMode: 'all',
    defaultPageSize: 100,
    gridShowNullLabel: true,
    gridZebraRows: true,
    gridCopyWithHeader: false,
    dbmsOutputDefault: false,
    dbmsOutputBufferSize: 0,
    numberFormat: 'plain',
    gridFontSize: 12,
    theme: 'classic',
    accentColor: '',
    editorFontFamily: 'Consolas, "Cascadia Mono", "Courier New", monospace',
    editorFontSize: 12,
    editorTabSize: 2,
    editorInsertSpaces: true,
    editorWordWrap: false,
    editorHighlightActiveLine: true,
    editorShowWhitespace: false,
    editorFolding: true,
    autoReplaceEnabled: true,
    autoReplaceRules: { ...DEFAULT_AUTO_REPLACE_RULES },
    sqlFormatKeywordCase: 'upper',
    sqlFormatBeforeSave: false,
    codeAssistAutoPopup: true,
    codeAssistDelayMs: 150,
    codeAssistInsertCase: 'preserve',
    codeAssistAliasAware: true,
    defaultSqlDir: '',
    defaultExportDir: '',
    exportFilenamePattern: '{{table}}_{{timestamp}}',
    storeQueryHistory: true,
    historyMaxEntries: 2000,
    historyStoreErrors: true,
    autoRecoverySeconds: 20,
    recentFiles: [],
    updateChannelUrl: 'http://127.0.0.1:17890',
    autoCheckUpdates: false,
    syncPluginsOnUpdate: true,
    keyBindings: { ...DEFAULT_KEY_BINDINGS }
  }
}

export const useConnectionStore = defineStore('connection', () => {
  const toast = useToastStore()
  const dialog = useDialogStore()
  const appInfo = ref<AppInfo | null>(null)
  const settings = ref<AppSettings>(createDefaultSettings())
  const settingsOpen = ref(false)

  const folders = ref<Folder[]>([])
  const connections = ref<ConnectionProfile[]>([])
  const tnsDiscovery = ref<TNSDiscovery>({ files: [], entries: [], activeFile: '' })
  const tnsEntries = ref<TNSEntry[]>([])

  const tabs = ref<WorkspaceTab[]>([
    {
      tabId: 'sql-1',
      title: 'SQL Window 1',
      kind: 'sql',
      session: null
    }
  ])
  const activeTabId = ref<string>('sql-1')

  const logonOpen = ref(false)
  const editingProfile = ref<ConnectionProfile | null>(null)
  const targetTabForConnect = ref<string>('sql-1')
  const lastBannerError = ref<string>('')
  const uncommittedTxMap = reactive<Record<string, UncommittedTxState>>({})
  const plugins = ref<PluginManifest[]>([])
  const pluginsHidden = ref(false)
  let pluginActionSeq = 0
  const pendingPluginAction = ref<{ pluginId: string; payload: Record<string, unknown>; seq: number } | null>(null)
  const updateChecking = ref(false)
  const updateApplying = ref(false)
  const updateInfo = ref<UpdateCheckResult | null>(null)
  const lastNonPluginTabId = ref<string>('sql-1')

  const activeTab = computed(() => tabs.value.find((t) => t.tabId === activeTabId.value) ?? null)

  function clearUncommittedTx(tabId: string) {
    delete uncommittedTxMap[tabId]
  }

  function getUncommittedTx(tabId: string): UncommittedTxState {
    return uncommittedTxMap[tabId] ?? EMPTY_UNCOMMITTED
  }

  function recordUncommittedEdits(
    tabId: string,
    payload: {
      insertedRowIds?: string[]
      updatedRowIds?: string[]
      deletedRowIds?: string[]
      deletedCount?: number
    }
  ) {
    if (!uncommittedTxMap[tabId]) {
      uncommittedTxMap[tabId] = { insertedRowIds: [], updatedRowIds: [], deletedCount: 0 }
    }
    const entry = uncommittedTxMap[tabId]
    const insSet = new Set(entry.insertedRowIds)
    const updSet = new Set(entry.updatedRowIds)

    for (const rid of payload.deletedRowIds ?? []) {
      const r = rid.trim()
      if (!r) continue
      insSet.delete(r)
      updSet.delete(r)
    }
    for (const rid of payload.insertedRowIds ?? []) {
      const r = rid.trim()
      if (!r) continue
      insSet.add(r)
      updSet.delete(r)
    }
    for (const rid of payload.updatedRowIds ?? []) {
      const r = rid.trim()
      if (!r || insSet.has(r)) continue
      updSet.add(r)
    }

    entry.insertedRowIds = Array.from(insSet)
    entry.updatedRowIds = Array.from(updSet)
    entry.deletedCount += payload.deletedCount ?? 0
  }

  const systemDark = ref(
    typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-color-scheme: dark)').matches
  )
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const onSchemeChange = (ev: MediaQueryListEvent) => {
      systemDark.value = ev.matches
      if (settings.value.theme === 'system') {
        applyAppearancePrefs()
      }
    }
    mq.addEventListener?.('change', onSchemeChange)
  }

  const customThemes = ref<ThemeDefinition[]>([])
  const activeTheme = computed(() =>
    resolveTheme(settings.value.theme, systemDark.value, customThemes.value, settings.value.accentColor)
  )

  function applyThemeObject(themeDef: ThemeDefinition) {
    applyThemeToDocument(themeDef)
    syncMonacoTheme(themeDef)
    const root = document.documentElement.style
    if (settings.value.envColorDev) root.setProperty('--env-dev-fg', settings.value.envColorDev)
    if (settings.value.envColorQas) root.setProperty('--env-qas-fg', settings.value.envColorQas)
    if (settings.value.envColorPrd) root.setProperty('--env-prd-fg', settings.value.envColorPrd)
  }

  function applyAppearancePrefs() {
    applyThemeObject(activeTheme.value)
    const root = document.documentElement.style
    root.setProperty('--editor-font', settings.value.editorFontFamily || 'Consolas, "Cascadia Mono", "Courier New", monospace')
    root.setProperty('--editor-font-size', `${settings.value.editorFontSize || 12}px`)
    root.setProperty('--grid-font-size', `${settings.value.gridFontSize || 12}px`)
    setCodeAssistantPrefs({
      insertCase: settings.value.codeAssistInsertCase,
      aliasAware: settings.value.codeAssistAliasAware
    })
  }

  function previewAppearance(themeId: string, accentColor: string) {
    applyThemeObject(resolveTheme(themeId, systemDark.value, customThemes.value, accentColor))
  }

  async function loadCustomThemes(showToast = false) {
    if (!isWailsRuntime()) return
    try {
      const files = await azurApi.listCustomThemes()
      const compiled: ThemeDefinition[] = []
      for (const f of Array.isArray(files) ? files : []) {
        const def = compileCustomTheme(f)
        if (def) compiled.push(def)
      }
      customThemes.value = compiled
      applyAppearancePrefs()
      if (showToast) {
        if (compiled.length > 0) {
          toast.success(`Loaded ${compiled.length} custom theme(s).`)
        } else {
          toast.info('No custom themes found in .\\data\\themes\\')
        }
      }
    } catch (e) {
      if (showToast) {
        toast.error('Failed to load custom themes: ' + (e instanceof Error ? e.message : String(e)))
      }
    }
  }

  async function init() {
    applyAppearancePrefs()
    if (!isWailsRuntime()) {
      return
    }
    try {
      const [info, st, flds, conns, plgs, themeFiles] = await Promise.all([
        azurApi.getAppInfo(),
        azurApi.getSettings(),
        azurApi.listFolders(),
        azurApi.listConnections(),
        azurApi.listPlugins().catch(() => []),
        azurApi.listCustomThemes().catch(() => [])
      ])
      const compiledThemes: ThemeDefinition[] = []
      for (const f of Array.isArray(themeFiles) ? themeFiles : []) {
        const def = compileCustomTheme(f)
        if (def) compiledThemes.push(def)
      }
      customThemes.value = compiledThemes
      appInfo.value = info
      settings.value = st
      applyAppearancePrefs()
      folders.value = flds
      connections.value = conns
      plugins.value = plgs

      // Discover TNS asynchronously so it never blocks initial window paint.
      azurApi
        .discoverTNS('')
        .then((tns) => {
          tnsDiscovery.value = tns
          tnsEntries.value = tns.entries
        })
        .catch(() => {})

      azurApi.onEvent('session:state', (payload) => {
        const s = payload as TabSessionInfo
        updateTabSession(s)
      })
      azurApi.onEvent('session:disconnected', (payload) => {
        const p = payload as { tabId: string; reason: string }
        const tab = tabs.value.find((t) => t.tabId === p.tabId)
        if (tab?.session) {
          const wasDirty = tab.session.dirtyTx
          tab.session.status = 'disconnected'
          tab.session.lastError = p.reason
          if (settings.value.autoReconnect && !wasDirty) {
            azurApi
              .reconnectTab(p.tabId)
              .then((info) => {
                updateTabSession(info)
                toast.info(`Auto-reconnected ${info.username}@${info.database}`)
              })
              .catch(() => {})
          }
        }
      })
      azurApi.onEvent('session:reconnected', (payload) => {
        const s = payload as TabSessionInfo
        updateTabSession(s)
      })
      azurApi.onEvent('session:init-warning', (payload) => {
        const w = payload as { sql: string; error: string }
        toast.warn(`Session Init SQL warning: ${w.error}`)
      })
    } catch (e) {
      lastBannerError.value = e instanceof Error ? e.message : String(e)
    }
  }

  function updateTabSession(s: TabSessionInfo) {
    const t = tabs.value.find((x) => x.tabId === s.tabId)
    if (t) {
      t.session = s
    }
    if (!s.dirtyTx || s.status !== 'connected') {
      clearUncommittedTx(s.tabId)
    }
  }

  function createSqlTab(openLogonAfter = false): WorkspaceTab {
    tabCounter++
    const id = `sql-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: `SQL Window ${tabCounter}`,
      kind: 'sql',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    if (openLogonAfter) {
      openLogonModal(null, id)
    }
    return tab
  }

  function createProgramTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `prog-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Program ${tabCounter}`,
      kind: 'program',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createTableTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `tbl-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Table ${tabCounter}`,
      kind: 'table',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createDiffTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `diff-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Compare ${tabCounter}`,
      kind: 'diff',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createTestTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `test-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Test Window ${tabCounter}`,
      kind: 'test',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createPlanTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `plan-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Explain Plan ${tabCounter}`,
      kind: 'plan',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createSearchTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `search-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Quick Data Search`,
      kind: 'search',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createMonitorTab(title = ''): WorkspaceTab {
    tabCounter++
    const id = `mon-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || `Session Monitor`,
      kind: 'monitor',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  function createPipelineTab(title = 'Task Pipeline'): WorkspaceTab {
    tabCounter++
    const id = `pipe-${tabCounter}`
    const tab: WorkspaceTab = {
      tabId: id,
      title: title || 'Task Pipeline',
      kind: 'pipeline',
      session: null
    }
    tabs.value.push(tab)
    activeTabId.value = id
    return tab
  }

  async function refreshPlugins(notify = false) {
    if (!isWailsRuntime()) return
    try {
      plugins.value = await azurApi.listPlugins()
      if (notify) {
        toast.info(`Loaded ${plugins.value.length} plug-in(s).`)
      }
    } catch (e) {
      toast.error('Load plug-ins failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function openPluginTab(pluginId: string) {
    const existing = tabs.value.find((t) => t.kind === 'plugin' && t.pluginId === pluginId)
    if (existing) {
      existing.hidden = false
      pluginsHidden.value = false
      activeTabId.value = existing.tabId
      return existing
    }
    try {
      const launch = await azurApi.getPluginURL(pluginId)
      tabCounter++
      const id = `plug-${tabCounter}`
      const tab: WorkspaceTab = {
        tabId: id,
        title: launch.manifest.tabTitle || launch.manifest.name,
        kind: 'plugin',
        session: null,
        pluginId: launch.manifest.id,
        pluginUrl: launch.url,
        hidden: false
      }
      tabs.value.push(tab)
      pluginsHidden.value = false
      activeTabId.value = id
      return tab
    } catch (e) {
      toast.error('Open plug-in failed: ' + (e instanceof Error ? e.message : String(e)))
      return null
    }
  }

  async function openPluginTabWithAction(pluginId: string, payload: Record<string, unknown>) {
    pluginActionSeq++
    pendingPluginAction.value = { pluginId, payload, seq: pluginActionSeq }
    return openPluginTab(pluginId)
  }

  function clearPendingPluginAction(seq: number) {
    if (pendingPluginAction.value?.seq === seq) {
      pendingPluginAction.value = null
    }
  }

  function togglePluginBossKey(): boolean {
    const bossIds = new Set(plugins.value.filter((p) => !!p.bossKey).map((p) => p.id))
    const pluginTabs = tabs.value.filter(
      (t) => t.kind === 'plugin' && !!t.pluginId && bossIds.has(t.pluginId)
    )
    if (pluginTabs.length === 0) return false
    const anyVisible = pluginTabs.some((t) => !t.hidden)
    if (anyVisible) {
      for (const t of pluginTabs) t.hidden = true
      pluginsHidden.value = true
      const fallback =
        tabs.value.find((t) => t.tabId === lastNonPluginTabId.value && !t.hidden) ??
        tabs.value.find((t) => t.kind !== 'plugin' && !t.hidden) ??
        tabs.value.find((t) => !t.hidden)
      if (fallback) {
        activeTabId.value = fallback.tabId
      } else {
        createSqlTab(false)
      }
    } else {
      for (const t of pluginTabs) t.hidden = false
      pluginsHidden.value = false
      activeTabId.value = pluginTabs[0].tabId
    }
    return true
  }

  function togglePinTab(tabId: string) {
    const idx = tabs.value.findIndex((t) => t.tabId === tabId)
    if (idx === -1) return
    const [tab] = tabs.value.splice(idx, 1)
    tab.pinned = !tab.pinned
    let insertAt = 0
    while (insertAt < tabs.value.length && tabs.value[insertAt].pinned) {
      insertAt++
    }
    tabs.value.splice(insertAt, 0, tab)
  }

  function renameTab(tabId: string, rawTitle: string) {
    const tab = tabs.value.find((t) => t.tabId === tabId)
    if (!tab) return
    const clean = rawTitle.trim()
    if (clean) {
      tab.title = clean
      tab.customTitle = true
    } else {
      tab.customTitle = false
    }
  }

  function reorderTab(fromTabId: string, toTabId: string) {
    if (!fromTabId || !toTabId || fromTabId === toTabId) return
    const fromIdx = tabs.value.findIndex((t) => t.tabId === fromTabId)
    const toIdx = tabs.value.findIndex((t) => t.tabId === toTabId)
    if (fromIdx === -1 || toIdx === -1) return
    if (Boolean(tabs.value[fromIdx].pinned) !== Boolean(tabs.value[toIdx].pinned)) return
    const [moved] = tabs.value.splice(fromIdx, 1)
    tabs.value.splice(toIdx, 0, moved)
  }

  async function closeTab(tabId: string) {
    const idx = tabs.value.findIndex((t) => t.tabId === tabId)
    if (idx === -1) return
    if (isWailsRuntime()) {
      await azurApi.disconnectTab(tabId).catch(() => {})
    }
    clearUncommittedTx(tabId)
    tabs.value.splice(idx, 1)
    const remainingVisible = tabs.value.filter((t) => !t.hidden)
    if (remainingVisible.length === 0) {
      createSqlTab(false)
      return
    }
    if (activeTabId.value === tabId) {
      let next: WorkspaceTab | undefined
      for (let i = Math.min(idx - 1, tabs.value.length - 1); i >= 0; i--) {
        if (!tabs.value[i].hidden) {
          next = tabs.value[i]
          break
        }
      }
      activeTabId.value = (next ?? remainingVisible[0]).tabId
    }
  }

  function openLogonModal(profile: ConnectionProfile | null = null, forTabId = activeTabId.value) {
    editingProfile.value = profile ? { ...profile } : null
    targetTabForConnect.value = forTabId
    logonOpen.value = true
  }

  async function refreshCatalog() {
    if (!isWailsRuntime()) return
    const [flds, conns] = await Promise.all([azurApi.listFolders(), azurApi.listConnections()])
    folders.value = flds
    connections.value = conns
  }

  async function browseTNSFile() {
    if (!isWailsRuntime()) return
    const d = await azurApi.chooseTNSFile()
    tnsDiscovery.value = d
    tnsEntries.value = d.entries
    settings.value.tnsAdminPath = d.activeFile
    if (d.activeFile) {
      toast.success(`Loaded ${d.entries.length} TNS entries from ${d.activeFile}`)
    }
    return d
  }

  async function autoDetectTNS() {
    if (!isWailsRuntime()) return
    const d = await azurApi.autoDetectTNS()
    tnsDiscovery.value = d
    tnsEntries.value = d.entries
    settings.value.tnsAdminPath = ''
    if (d.entries.length > 0) {
      toast.success(`Auto-detected ${d.entries.length} TNS entries`)
    } else {
      toast.warn('No tnsnames.ora found automatically. Use Browse... to pick one.')
    }
    return d
  }

  async function connectWithProfile(p: ConnectionProfile, passwordOverride = '', tabId = activeTabId.value) {
    lastBannerError.value = ''
    try {
      const info = await azurApi.connectTab(tabId, p, passwordOverride)
      updateTabSession(info)
      await refreshCatalog()
      toast.success(`Connected to ${info.username}@${info.database}`)
      return info
    } catch (e) {
      toast.error('Connection failed: ' + (e instanceof Error ? e.message : String(e)))
      throw e
    }
  }

  async function switchActiveTabProfile(profileId: number) {
    if (!activeTab.value) return
    const prof = connections.value.find((c) => c.id === profileId)
    if (!prof) return
    if (!prof.hasPassword) {
      openLogonModal(prof, activeTab.value.tabId)
      return
    }
    try {
      const info = await azurApi.switchTabConnection(activeTab.value.tabId, profileId, '')
      updateTabSession(info)
      toast.success(`Connected to ${info.username}@${info.database}`)
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      toast.error('Connection failed: ' + msg)
    }
  }

  async function reconnectActiveTab() {
    if (!activeTab.value) return
    try {
      const info = await azurApi.reconnectTab(activeTab.value.tabId)
      updateTabSession(info)
      toast.success(`Reconnected to ${info.username}@${info.database}`)
    } catch (e) {
      toast.error('Reconnect failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function commitActiveTab() {
    if (!activeTab.value) return
    const mode = settings.value.confirmCommitMode
    const env = (activeTab.value.session?.envTag || '').trim().toUpperCase()
    const shouldConfirm =
      mode === 'always' ||
      (mode === 'qas_prd' && (env === 'QAS' || env === 'PRD')) ||
      (mode === 'prd' && env === 'PRD')
    if (shouldConfirm) {
      const target = `${activeTab.value.session?.username || ''}@${activeTab.value.session?.database || activeTab.value.title}`
      const isPrd = env === 'PRD'
      const ok = await dialog.confirm({
        title: env ? `Confirm Commit on ${env}` : 'Confirm Commit',
        message: `Commit uncommitted transaction on ${target}?`,
        confirmLabel: 'Commit (F10)',
        tone: isPrd ? 'danger' : 'warn'
      })
      if (!ok) return
    }
    try {
      const info = await azurApi.commitTab(activeTab.value.tabId)
      updateTabSession(info)
      toast.success('Transaction committed.')
    } catch (e) {
      toast.error('Commit failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function rollbackActiveTab() {
    if (!activeTab.value) return
    try {
      const info = await azurApi.rollbackTab(activeTab.value.tabId)
      updateTabSession(info)
      toast.info('Transaction rolled back.')
    } catch (e) {
      toast.error('Rollback failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function setSessionMode(mode: 'multi' | 'dual' | 'single') {
    settings.value.sessionMode = mode
    if (isWailsRuntime()) {
      settings.value = await azurApi.saveSettings(settings.value)
    }
    toast.info(`Session mode switched to ${mode.toUpperCase()}`)
  }

  async function setTheme(themeId: ThemeId) {
    settings.value.theme = themeId
    applyAppearancePrefs()
    if (isWailsRuntime()) {
      settings.value = await azurApi.saveSettings(settings.value)
      applyAppearancePrefs()
    }
  }

  async function toggleTheme() {
    await setTheme(activeTheme.value.mode === 'dark' ? 'classic' : 'night')
  }

  async function savePreferences(next: AppSettings) {
    settings.value = next
    applyAppearancePrefs()
    if (isWailsRuntime()) {
      settings.value = await azurApi.saveSettings(settings.value)
      applyAppearancePrefs()
    }
    toast.success('Preferences saved.')
  }

  async function resetPreferences() {
    const def = isWailsRuntime() ? await azurApi.resetSettings() : createDefaultSettings()
    settings.value = def
    applyAppearancePrefs()
    toast.info('Preferences reset to PL/SQL Developer defaults.')
    return def
  }

  async function trackRecentFile(filePath: string) {
    if (!filePath || !isWailsRuntime()) return
    try {
      settings.value.recentFiles = await azurApi.addRecentFile(filePath)
    } catch {
      // ignore
    }
  }

  async function clearRecentFiles() {
    if (!isWailsRuntime()) {
      settings.value.recentFiles = []
      return
    }
    settings.value.recentFiles = await azurApi.clearRecentFiles()
  }

  async function moveConnectionToFolder(conn: ConnectionProfile, targetFolderId: number | null) {
    if ((conn.folderId ?? null) === (targetFolderId ?? null)) return
    if (!isWailsRuntime()) {
      const found = connections.value.find((c) => c.id === conn.id)
      if (found) found.folderId = targetFolderId
      return
    }
    try {
      await azurApi.saveConnection({ ...conn, folderId: targetFolderId, password: '' })
      await refreshCatalog()
      const folderName = targetFolderId
        ? folders.value.find((f) => f.id === targetFolderId)?.name ?? 'Folder'
        : 'Root'
      toast.success(`Moved "${conn.name}" to ${folderName}.`)
    } catch (e) {
      toast.error('Move failed: ' + (e instanceof Error ? e.message : String(e)))
    }
  }

  async function reorderConnections(targetFolderId: number | null, orderedIds: number[]) {
    if (orderedIds.length === 0) return
    const orderMap = new Map<number, number>()
    orderedIds.forEach((id, idx) => orderMap.set(id, idx))
    for (const c of connections.value) {
      const idx = orderMap.get(c.id)
      if (idx !== undefined) {
        c.folderId = targetFolderId
        c.sortOrder = idx
      }
    }
    connections.value.sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0) || a.name.localeCompare(b.name))
    if (!isWailsRuntime()) return
    try {
      await azurApi.reorderConnections(targetFolderId, orderedIds)
      await refreshCatalog()
    } catch (e) {
      await refreshCatalog()
      toast.error(e instanceof Error ? e.message : String(e))
    }
  }

  async function reorderFolders(orderedIds: number[]) {
    if (orderedIds.length === 0) return
    const orderMap = new Map<number, number>()
    orderedIds.forEach((id, idx) => orderMap.set(id, idx))
    folders.value.sort((a, b) => (orderMap.get(a.id) ?? a.sortOrder) - (orderMap.get(b.id) ?? b.sortOrder))
    folders.value.forEach((f, idx) => {
      f.sortOrder = idx
    })
    if (!isWailsRuntime()) return
    try {
      await azurApi.reorderFolders(orderedIds)
      await refreshCatalog()
    } catch (e) {
      await refreshCatalog()
      toast.error(e instanceof Error ? e.message : String(e))
    }
  }

  async function checkForUpdate(silent = false) {
    if (!isWailsRuntime() || updateChecking.value) return
    const url = (settings.value.updateChannelUrl || '').trim()
    if (!url) {
      updateInfo.value = null
      if (!silent) toast.warn('Update channel URL is not configured (Configure → Preferences → Files & History).')
      return
    }
    updateChecking.value = true
    try {
      const res = await azurApi.checkForUpdate(silent)
      updateInfo.value = res.available ? res : null
      if (!silent) {
        if (res.available) {
          toast.success(res.summary + ' — click "↑ Update" on the status bar to install.')
        } else {
          toast.info(res.summary || 'AzurSQL is up to date.')
        }
      }
    } catch (e) {
      if (!silent) {
        toast.error('Update check failed: ' + (e instanceof Error ? e.message : String(e)))
      }
    } finally {
      updateChecking.value = false
    }
  }

  async function applyUpdateNow() {
    if (!isWailsRuntime() || updateApplying.value) return
    const info = updateInfo.value
    const hasDirty = tabs.value.some((t) => Boolean(t.session?.dirtyTx))
    const parts: string[] = []
    if (!info || info.exeChanged) parts.push('AzurSQL.exe')
    if (info?.pluginsChanged) parts.push('plugins/ folder')
    const what = parts.length ? parts.join(' + ') : 'update'
    const sizeText = info?.remoteSize ? ` (${(info.remoteSize / (1024 * 1024)).toFixed(1)} MB)` : ''
    const builtText = info?.builtAt ? `\nBuild: ${info.builtAt}` : ''
    const txWarn = hasDirty
      ? '\n\nWarning: You have uncommitted Oracle transactions. Installing will restart AzurSQL.'
      : '\n\nAzurSQL will download, verify SHA-256, replace the executable, and restart automatically.'
    const ok = await dialog.confirm({
      title: 'Install Local Update',
      message: `Download and install ${what}${sizeText}?${builtText}${txWarn}`,
      confirmLabel: 'Download & Restart',
      tone: hasDirty ? 'danger' : 'info'
    })
    if (!ok) return

    updateApplying.value = true
    try {
      const res = await azurApi.applyUpdateAndRestart()
      updateInfo.value = null
      toast.success(res.message || 'Update applied.')
    } catch (e) {
      toast.error('Update failed: ' + (e instanceof Error ? e.message : String(e)))
    } finally {
      updateApplying.value = false
    }
  }

  return {
    appInfo,
    settings,
    settingsOpen,
    folders,
    connections,
    tnsDiscovery,
    tnsEntries,
    tabs,
    activeTabId,
    activeTab,
    plugins,
    pluginsHidden,
    updateChecking,
    updateApplying,
    updateInfo,
    checkForUpdate,
    applyUpdateNow,
    lastNonPluginTabId,
    logonOpen,
    editingProfile,
    targetTabForConnect,
    lastBannerError,
    init,
    createSqlTab,
    createProgramTab,
    createTableTab,
    createDiffTab,
    createTestTab,
    createPlanTab,
    createSearchTab,
    createMonitorTab,
    createPipelineTab,
    togglePinTab,
    renameTab,
    reorderTab,
    closeTab,
    openLogonModal,
    refreshCatalog,
    browseTNSFile,
    autoDetectTNS,
    connectWithProfile,
    switchActiveTabProfile,
    reconnectActiveTab,
    commitActiveTab,
    rollbackActiveTab,
    setSessionMode,
    customThemes,
    activeTheme,
    loadCustomThemes,
    previewAppearance,
    applyAppearancePrefs,
    setTheme,
    toggleTheme,
    savePreferences,
    resetPreferences,
    trackRecentFile,
    clearRecentFiles,
    moveConnectionToFolder,
    reorderConnections,
    reorderFolders,
    updateTabSession,
    getUncommittedTx,
    recordUncommittedEdits,
    clearUncommittedTx,
    refreshPlugins,
    openPluginTab,
    openPluginTabWithAction,
    pendingPluginAction,
    clearPendingPluginAction,
    togglePluginBossKey
  }
})
