export interface AppInfo {
  name: string
  version: string
  dataDir: string
  dbPath: string
  exeDir: string
}

export interface AppSettings {
  sessionMode: 'multi' | 'dual' | 'single'
  keepAliveSeconds: number
  tnsAdminPath: string
  theme: 'classic' | 'night'
}

export interface TNSEntry {
  alias: string
  rawDescriptor: string
  host: string
  port: string
  serviceName: string
  sid: string
  addresses: string[]
}

export interface TNSDiscovery {
  files: string[]
  entries: TNSEntry[]
  activeFile: string
}

export interface Folder {
  id: number
  name: string
  sortOrder: number
}

export interface ConnectionProfile {
  id: number
  folderId: number | null
  name: string
  envTag: 'DEV' | 'QAS' | 'PRD'
  connType: 'tns' | 'direct'
  tnsAlias: string
  tnsDescriptor: string
  host: string
  port: number
  serviceName: string
  sid: string
  username: string
  password?: string
  savePassword: boolean
  hasPassword: boolean
  connectAs: 'NORMAL' | 'SYSDBA' | 'SYSOPER'
  lastUsedAt: string
}

export interface TestResult {
  ok: boolean
  sid: string
  latencyMs: number
  message: string
}

export interface TabSessionInfo {
  tabId: string
  profileId: number
  profileName: string
  envTag: string
  username: string
  database: string
  sid: string
  status: 'connected' | 'disconnected' | 'reconnecting'
  dirtyTx: boolean
  lastError: string
  connectedAt: string
  sessionMode: 'multi' | 'dual' | 'single'
}

interface ConnectionAPIBindings {
  GetAppInfo(): Promise<AppInfo>
  GetSettings(): Promise<AppSettings>
  SaveSettings(s: AppSettings): Promise<AppSettings>
  DiscoverTNS(customPath: string): Promise<TNSDiscovery>
  ListTNSEntries(filePath: string): Promise<TNSEntry[]>
  ListFolders(): Promise<Folder[]>
  SaveFolder(f: Folder): Promise<Folder>
  DeleteFolder(id: number): Promise<void>
  ListConnections(): Promise<ConnectionProfile[]>
  SaveConnection(p: ConnectionProfile): Promise<ConnectionProfile>
  DeleteConnection(id: number): Promise<void>
  TestConnection(p: ConnectionProfile, passwordOverride: string): Promise<TestResult>
  ConnectTab(tabId: string, p: ConnectionProfile, passwordOverride: string): Promise<TabSessionInfo>
  SwitchTabConnection(tabId: string, profileId: number, passwordOverride: string): Promise<TabSessionInfo>
  DisconnectTab(tabId: string): Promise<void>
  ReconnectTab(tabId: string): Promise<TabSessionInfo>
  CommitTab(tabId: string): Promise<TabSessionInfo>
  RollbackTab(tabId: string): Promise<TabSessionInfo>
  ListTabSessions(): Promise<TabSessionInfo[]>
}

declare global {
  interface Window {
    go?: {
      app?: {
        ConnectionAPI?: ConnectionAPIBindings
      }
    }
    runtime?: {
      EventsOn(eventName: string, cb: (...args: unknown[]) => void): () => void
    }
  }
}

function getConnAPI(): ConnectionAPIBindings {
  const api = window.go?.app?.ConnectionAPI
  if (!api) {
    throw new Error('Wails runtime is not attached. Launch inside AzurSQL.exe desktop shell.')
  }
  return api
}

export const isWailsRuntime = (): boolean => Boolean(window.go?.app?.ConnectionAPI)

export const azurApi = {
  getAppInfo: (): Promise<AppInfo> => getConnAPI().GetAppInfo(),
  getSettings: (): Promise<AppSettings> => getConnAPI().GetSettings(),
  saveSettings: (s: AppSettings): Promise<AppSettings> => getConnAPI().SaveSettings(s),
  discoverTNS: (customPath = ''): Promise<TNSDiscovery> => getConnAPI().DiscoverTNS(customPath),
  listTNSEntries: (filePath: string): Promise<TNSEntry[]> => getConnAPI().ListTNSEntries(filePath),
  listFolders: (): Promise<Folder[]> => getConnAPI().ListFolders(),
  saveFolder: (f: Folder): Promise<Folder> => getConnAPI().SaveFolder(f),
  deleteFolder: (id: number): Promise<void> => getConnAPI().DeleteFolder(id),
  listConnections: (): Promise<ConnectionProfile[]> => getConnAPI().ListConnections(),
  saveConnection: (p: ConnectionProfile): Promise<ConnectionProfile> => getConnAPI().SaveConnection(p),
  deleteConnection: (id: number): Promise<void> => getConnAPI().DeleteConnection(id),
  testConnection: (p: ConnectionProfile, passwordOverride = ''): Promise<TestResult> =>
    getConnAPI().TestConnection(p, passwordOverride),
  connectTab: (tabId: string, p: ConnectionProfile, passwordOverride = ''): Promise<TabSessionInfo> =>
    getConnAPI().ConnectTab(tabId, p, passwordOverride),
  switchTabConnection: (tabId: string, profileId: number, passwordOverride = ''): Promise<TabSessionInfo> =>
    getConnAPI().SwitchTabConnection(tabId, profileId, passwordOverride),
  disconnectTab: (tabId: string): Promise<void> => getConnAPI().DisconnectTab(tabId),
  reconnectTab: (tabId: string): Promise<TabSessionInfo> => getConnAPI().ReconnectTab(tabId),
  commitTab: (tabId: string): Promise<TabSessionInfo> => getConnAPI().CommitTab(tabId),
  rollbackTab: (tabId: string): Promise<TabSessionInfo> => getConnAPI().RollbackTab(tabId),
  listTabSessions: (): Promise<TabSessionInfo[]> => getConnAPI().ListTabSessions(),
  onEvent: (name: string, cb: (...args: unknown[]) => void): (() => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn(name, cb)
    }
    return () => {}
  }
}
