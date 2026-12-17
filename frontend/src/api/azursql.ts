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

export interface ColumnMeta {
  name: string
  databaseType: string
  nullable: boolean
  isLob: boolean
  isBinary: boolean
  isRowId: boolean
}

export interface CellValue {
  text: string
  isNull: boolean
  isLob: boolean
  isBinary: boolean
  byteLen?: number
  rawBase64?: string
}

export interface EditableTarget {
  owner: string
  tableName: string
  alias: string
  hasRowId: boolean
  isForUpdate: boolean
}

export interface ExecuteRequest {
  tabId: string
  sql: string
  selectedText: string
  cursorLine: number
  cursorCol: number
  autoSelect: boolean
  pageSize: number
}

export interface QueryResultSet {
  resultId: string
  statement: string
  kind: string
  columns: ColumnMeta[]
  rows: CellValue[][]
  hasMore: boolean
  totalFetched: number
  rowsAffected: number
  elapsedMs: number
  message: string
  error: string
  editable?: EditableTarget
  rowIdColIndex: number
}

export interface ExecuteBatchResponse {
  results: QueryResultSet[]
  totalElapsedMs: number
  dirtyTx: boolean
}

export interface FetchPageResponse {
  resultId: string
  rows: CellValue[][]
  hasMore: boolean
  totalFetched: number
  elapsedMs: number
}

export interface RowUpdate {
  rowId: string
  values: Record<string, string>
  nulls: Record<string, boolean>
}

export interface RowInsert {
  values: Record<string, string>
  nulls: Record<string, boolean>
}

export interface InlineEditRequest {
  owner: string
  tableName: string
  updates: RowUpdate[]
  inserts: RowInsert[]
  deletes: string[]
}

export interface InlineEditResult {
  updated: number
  inserted: number
  deleted: number
  dirtyTx: boolean
  message: string
}

export interface ExportRequest {
  filePath: string
  format: 'xlsx' | 'csv' | 'sql'
  tableName: string
  resultId: string
  streamAll: boolean
  columns: ColumnMeta[]
  rows: CellValue[][]
}

export interface ExportSummary {
  filePath: string
  format: string
  rowCount: number
}

export interface ObjectItem {
  owner: string
  objectName: string
  objectType: string
  status: string
}

export interface ColumnDetail {
  columnId: number
  columnName: string
  dataType: string
  nullable: boolean
  isPk: boolean
  dataDefault: string
}

export interface IndexDetail {
  indexName: string
  uniqueness: string
  columns: string
  status: string
}

export interface ConstraintDetail {
  constraintName: string
  constraintType: string
  columns: string
  searchCond: string
  status: string
}

export interface BrowserFavorite {
  id: number
  profileId: number
  owner: string
  objectType: string
  objectName: string
}

export interface BrowserFilter {
  id: number
  name: string
  ownerScope: string
  namePattern: string
  whereClause: string
}

export interface CompileError {
  section: 'spec' | 'body'
  owner: string
  objectName: string
  objectType: string
  line: number
  position: number
  text: string
  attribute: 'ERROR' | 'WARNING'
}

export interface ProgramSource {
  owner: string
  objectName: string
  objectType: string
  specSource: string
  bodySource: string
  hasBody: boolean
  filePath: string
  specStatus: string
  bodyStatus: string
  errors: CompileError[]
}

export interface CompileRequest {
  owner: string
  objectName: string
  objectType: string
  section: 'spec' | 'body' | 'both'
  specSource: string
  bodySource: string
}

export interface CompileResult {
  ok: boolean
  owner: string
  objectName: string
  objectType: string
  specStatus: string
  bodyStatus: string
  message: string
  elapsedMs: number
  errors: CompileError[]
}

export interface InvalidObject {
  owner: string
  objectName: string
  objectType: string
  status: string
}

export interface InvalidCompileOutcome {
  owner: string
  objectName: string
  objectType: string
  status: string
  errorCount: number
  message: string
}

export interface LocalTextFile {
  filePath: string
  name: string
  content: string
}

export interface SchemaObjectHint {
  owner: string
  name: string
  type: string
}

export interface ColumnHint {
  name: string
  dataType: string
  nullable: boolean
  isPk: boolean
}

export interface PackageMemberHint {
  packageName: string
  memberName: string
  kind: 'PROCEDURE' | 'FUNCTION'
  signature: string
}

export interface SchemaCatalogSummary {
  profileKey: string
  objectCount: number
  updatedAt: string
}

interface QueryAPIBindings {
  ExecuteSQL(req: ExecuteRequest): Promise<ExecuteBatchResponse>
  FetchNextPage(resultId: string, pageSize: number): Promise<FetchPageResponse>
  FetchAll(resultId: string, maxRows: number): Promise<FetchPageResponse>
  CancelTab(tabId: string): Promise<void>
  CloseTabCursors(tabId: string): Promise<void>
  ApplyInlineEdits(tabId: string, req: InlineEditRequest): Promise<InlineEditResult>
  ChooseExportPath(defaultName: string, format: string): Promise<string>
  ExportResult(req: ExportRequest): Promise<ExportSummary>
}

interface BrowserAPIBindings {
  ListOwners(tabId: string): Promise<string[]>
  ListObjects(tabId: string, ownerScope: string, objectType: string, nameFilter: string): Promise<ObjectItem[]>
  ListTableColumns(tabId: string, owner: string, tableName: string): Promise<ColumnDetail[]>
  ListTableIndexes(tabId: string, owner: string, tableName: string): Promise<IndexDetail[]>
  ListTableConstraints(tabId: string, owner: string, tableName: string): Promise<ConstraintDetail[]>
  ListTableTriggers(tabId: string, owner: string, tableName: string): Promise<ObjectItem[]>
  ListReferences(tabId: string, owner: string, objectName: string): Promise<ObjectItem[]>
  GetObjectDDL(tabId: string, owner: string, objectType: string, objectName: string): Promise<string>
  RecompileObject(tabId: string, owner: string, objectType: string, objectName: string): Promise<string>
  DropObject(tabId: string, owner: string, objectType: string, objectName: string): Promise<void>
  ListFavorites(profileId: number): Promise<BrowserFavorite[]>
  AddFavorite(fav: BrowserFavorite): Promise<BrowserFavorite>
  RemoveFavorite(profileId: number, owner: string, objectType: string, objectName: string): Promise<void>
  ListFilters(): Promise<BrowserFilter[]>
  SaveFilter(f: BrowserFilter): Promise<BrowserFilter>
  DeleteFilter(id: number): Promise<void>
}

interface ProgramAPIBindings {
  LoadProgramSource(tabId: string, owner: string, objectType: string, objectName: string): Promise<ProgramSource>
  CompileProgram(tabId: string, req: CompileRequest): Promise<CompileResult>
  ListInvalidObjects(tabId: string, ownerScope: string): Promise<InvalidObject[]>
  CompileInvalidObjects(tabId: string, items: InvalidObject[]): Promise<InvalidCompileOutcome[]>
  CancelInvalidCompile(tabId: string): Promise<void>
  OpenProgramFile(): Promise<ProgramSource>
  OpenTextFile(): Promise<LocalTextFile>
  SaveProgramFile(src: ProgramSource, saveAs: boolean): Promise<string>
  LoadObjectSourceFromProfile(
    profileId: number,
    passwordOverride: string,
    owner: string,
    objectType: string,
    objectName: string,
    section: string
  ): Promise<string>
  RefreshSchemaMetadata(tabId: string, profileKey: string): Promise<SchemaCatalogSummary>
  GetSchemaObjects(tabId: string, profileKey: string, prefix: string, limit: number): Promise<SchemaObjectHint[]>
  GetTableColumns(tabId: string, profileKey: string, owner: string, tableName: string): Promise<ColumnHint[]>
  GetPackageMembers(tabId: string, profileKey: string, owner: string, pkgName: string): Promise<PackageMemberHint[]>
}

declare global {
  interface Window {
    go?: {
      app?: {
        ConnectionAPI?: ConnectionAPIBindings
        QueryAPI?: QueryAPIBindings
        BrowserAPI?: BrowserAPIBindings
        ProgramAPI?: ProgramAPIBindings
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

function getQueryAPI(): QueryAPIBindings {
  const api = window.go?.app?.QueryAPI
  if (!api) {
    throw new Error('QueryAPI unavailable outside Wails runtime.')
  }
  return api
}

function getBrowserAPI(): BrowserAPIBindings {
  const api = window.go?.app?.BrowserAPI
  if (!api) {
    throw new Error('BrowserAPI unavailable outside Wails runtime.')
  }
  return api
}

function getProgramAPI(): ProgramAPIBindings {
  const api = window.go?.app?.ProgramAPI
  if (!api) {
    throw new Error('ProgramAPI unavailable outside Wails runtime.')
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

  // QueryAPI
  executeSQL: (req: ExecuteRequest): Promise<ExecuteBatchResponse> => getQueryAPI().ExecuteSQL(req),
  fetchNextPage: (resultId: string, pageSize = 100): Promise<FetchPageResponse> =>
    getQueryAPI().FetchNextPage(resultId, pageSize),
  fetchAll: (resultId: string, maxRows = 100000): Promise<FetchPageResponse> =>
    getQueryAPI().FetchAll(resultId, maxRows),
  cancelTab: (tabId: string): Promise<void> => getQueryAPI().CancelTab(tabId),
  closeTabCursors: (tabId: string): Promise<void> => getQueryAPI().CloseTabCursors(tabId),
  applyInlineEdits: (tabId: string, req: InlineEditRequest): Promise<InlineEditResult> =>
    getQueryAPI().ApplyInlineEdits(tabId, req),
  chooseExportPath: (defaultName: string, format: string): Promise<string> =>
    getQueryAPI().ChooseExportPath(defaultName, format),
  exportResult: (req: ExportRequest): Promise<ExportSummary> => getQueryAPI().ExportResult(req),

  // BrowserAPI
  listOwners: (tabId: string): Promise<string[]> => getBrowserAPI().ListOwners(tabId),
  listObjects: (tabId: string, ownerScope: string, objectType: string, nameFilter: string): Promise<ObjectItem[]> =>
    getBrowserAPI().ListObjects(tabId, ownerScope, objectType, nameFilter),
  listTableColumns: (tabId: string, owner: string, tableName: string): Promise<ColumnDetail[]> =>
    getBrowserAPI().ListTableColumns(tabId, owner, tableName),
  listTableIndexes: (tabId: string, owner: string, tableName: string): Promise<IndexDetail[]> =>
    getBrowserAPI().ListTableIndexes(tabId, owner, tableName),
  listTableConstraints: (tabId: string, owner: string, tableName: string): Promise<ConstraintDetail[]> =>
    getBrowserAPI().ListTableConstraints(tabId, owner, tableName),
  listTableTriggers: (tabId: string, owner: string, tableName: string): Promise<ObjectItem[]> =>
    getBrowserAPI().ListTableTriggers(tabId, owner, tableName),
  listReferences: (tabId: string, owner: string, objectName: string): Promise<ObjectItem[]> =>
    getBrowserAPI().ListReferences(tabId, owner, objectName),
  getObjectDDL: (tabId: string, owner: string, objectType: string, objectName: string): Promise<string> =>
    getBrowserAPI().GetObjectDDL(tabId, owner, objectType, objectName),
  recompileObject: (tabId: string, owner: string, objectType: string, objectName: string): Promise<string> =>
    getBrowserAPI().RecompileObject(tabId, owner, objectType, objectName),
  dropObject: (tabId: string, owner: string, objectType: string, objectName: string): Promise<void> =>
    getBrowserAPI().DropObject(tabId, owner, objectType, objectName),
  listFavorites: (profileId: number): Promise<BrowserFavorite[]> => getBrowserAPI().ListFavorites(profileId),
  addFavorite: (fav: BrowserFavorite): Promise<BrowserFavorite> => getBrowserAPI().AddFavorite(fav),
  removeFavorite: (profileId: number, owner: string, objectType: string, objectName: string): Promise<void> =>
    getBrowserAPI().RemoveFavorite(profileId, owner, objectType, objectName),
  listFilters: (): Promise<BrowserFilter[]> => getBrowserAPI().ListFilters(),
  saveFilter: (f: BrowserFilter): Promise<BrowserFilter> => getBrowserAPI().SaveFilter(f),
  deleteFilter: (id: number): Promise<void> => getBrowserAPI().DeleteFilter(id),

  // ProgramAPI & Code Assistant
  loadProgramSource: (tabId: string, owner: string, objectType: string, objectName: string): Promise<ProgramSource> =>
    getProgramAPI().LoadProgramSource(tabId, owner, objectType, objectName),
  compileProgram: (tabId: string, req: CompileRequest): Promise<CompileResult> =>
    getProgramAPI().CompileProgram(tabId, req),
  listInvalidObjects: (tabId: string, ownerScope: string): Promise<InvalidObject[]> =>
    getProgramAPI().ListInvalidObjects(tabId, ownerScope),
  compileInvalidObjects: (tabId: string, items: InvalidObject[]): Promise<InvalidCompileOutcome[]> =>
    getProgramAPI().CompileInvalidObjects(tabId, items),
  cancelInvalidCompile: (tabId: string): Promise<void> => getProgramAPI().CancelInvalidCompile(tabId),
  openProgramFile: (): Promise<ProgramSource> => getProgramAPI().OpenProgramFile(),
  openTextFile: (): Promise<LocalTextFile> => getProgramAPI().OpenTextFile(),
  saveProgramFile: (src: ProgramSource, saveAs: boolean): Promise<string> =>
    getProgramAPI().SaveProgramFile(src, saveAs),
  loadObjectSourceFromProfile: (
    profileId: number,
    passwordOverride: string,
    owner: string,
    objectType: string,
    objectName: string,
    section: string
  ): Promise<string> =>
    getProgramAPI().LoadObjectSourceFromProfile(profileId, passwordOverride, owner, objectType, objectName, section),
  refreshSchemaMetadata: (tabId: string, profileKey: string): Promise<SchemaCatalogSummary> =>
    getProgramAPI().RefreshSchemaMetadata(tabId, profileKey),
  getSchemaObjects: (tabId: string, profileKey: string, prefix: string, limit = 150): Promise<SchemaObjectHint[]> =>
    getProgramAPI().GetSchemaObjects(tabId, profileKey, prefix, limit),
  getTableColumns: (tabId: string, profileKey: string, owner: string, tableName: string): Promise<ColumnHint[]> =>
    getProgramAPI().GetTableColumns(tabId, profileKey, owner, tableName),
  getPackageMembers: (tabId: string, profileKey: string, owner: string, pkgName: string): Promise<PackageMemberHint[]> =>
    getProgramAPI().GetPackageMembers(tabId, profileKey, owner, pkgName),

  onEvent: (name: string, cb: (...args: unknown[]) => void): (() => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn(name, cb)
    }
    return () => {}
  }
}
