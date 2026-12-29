import type { CustomThemeFile, ThemeId } from '../styles/themes'

export interface AppInfo {
  name: string
  version: string
  dataDir: string
  dbPath: string
  exeDir: string
  logDir?: string
  logFile?: string
}

export interface AppSettings {
  // Oracle & Session
  sessionMode: 'multi' | 'dual' | 'single'
  keepAliveSeconds: number
  forUpdateLockMode: 'optimistic' | 'eager'
  tnsAdminPath: string
  sessionInitSql: string
  useDbaViews: boolean
  queryTimeoutSeconds: number
  autoReconnect: boolean
  envColorDev: string
  envColorQas: string
  envColorPrd: string

  // SQL Window & Grid
  autoSelectDefault: boolean
  commitOnPost: boolean
  confirmCommitMode: 'prd' | 'qas_prd' | 'always' | 'never'
  unsafeDmlGuardMode: 'all' | 'qas_prd' | 'prd' | 'never'
  defaultPageSize: number
  gridShowNullLabel: boolean
  gridZebraRows: boolean
  gridCopyWithHeader: boolean
  dbmsOutputDefault: boolean
  dbmsOutputBufferSize: number
  numberFormat: 'plain' | 'grouped'
  gridFontSize: number

  // Editor, AutoReplace & Formatter
  theme: ThemeId
  accentColor: string
  editorFontFamily: string
  editorFontSize: number
  editorTabSize: number
  editorInsertSpaces: boolean
  editorWordWrap: boolean
  editorHighlightActiveLine: boolean
  editorShowWhitespace: boolean
  editorFolding: boolean
  autoReplaceEnabled: boolean
  autoReplaceRules: Record<string, string>
  sqlFormatKeywordCase: 'upper' | 'lower' | 'preserve'
  sqlFormatBeforeSave: boolean

  // Code Assistant
  codeAssistAutoPopup: boolean
  codeAssistDelayMs: number
  codeAssistInsertCase: 'preserve' | 'upper' | 'lower'
  codeAssistAliasAware: boolean

  // Files, History & Auto-Recovery
  defaultSqlDir: string
  defaultExportDir: string
  exportFilenamePattern: string
  storeQueryHistory: boolean
  historyMaxEntries: number
  historyStoreErrors: boolean
  autoRecoverySeconds: number
  recentFiles: string[]

  // Local Update Channel
  updateChannelUrl: string
  autoCheckUpdates: boolean
  syncPluginsOnUpdate: boolean

  // Key Configuration
  keyBindings: Record<string, string>
}

export interface OpenedFileResult {
  kind: 'sql' | 'program' | 'test'
  filePath: string
  name: string
  text: string
  program?: ProgramSource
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
  sortOrder?: number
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

interface TestResult {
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
  actualUser?: string
  actualDb?: string
  actualService?: string
  status: 'connected' | 'disconnected' | 'reconnecting'
  dirtyTx: boolean
  lastError: string
  connectedAt: string
  sessionMode: 'multi' | 'dual' | 'single'
}

export interface MemoryUsage {
  totalBytes: number
  appBytes: number
  webViewBytes: number
  webViewProcesses: number
}

export interface ColumnMeta {
  name: string
  databaseType: string
  nullable: boolean
  isLob: boolean
  isBinary: boolean
  isRowId: boolean
  hidden?: boolean
}

export interface CellValue {
  text: string
  isNull: boolean
  isLob: boolean
  isBinary: boolean
  byteLen?: number
  rawBase64?: string
}

interface EditableTarget {
  owner: string
  tableName: string
  alias: string
  hasRowId: boolean
  isForUpdate: boolean
}

interface ExecuteRequest {
  tabId: string
  sql: string
  selectedText: string
  cursorLine: number
  cursorCol: number
  autoSelect: boolean
  pageSize: number
  enableDbmsOutput?: boolean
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
  cancelled?: boolean
  editable?: EditableTarget
  rowIdColIndex: number
  sourceOwner?: string
  sourceTable?: string
}

interface ExecuteBatchResponse {
  results: QueryResultSet[]
  dbmsOutput?: string[]
  totalElapsedMs: number
  dirtyTx: boolean
}

interface FetchPageResponse {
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

interface InlineEditRequest {
  owner: string
  tableName: string
  columnTypes?: Record<string, string>
  updates: RowUpdate[]
  inserts: RowInsert[]
  deletes: string[]
}

interface InlineEditResult {
  updated: number
  inserted: number
  deleted: number
  insertedRowIds?: string[]
  updatedRowIds?: string[]
  dirtyTx: boolean
  message: string
}

interface ExportRequest {
  filePath: string
  format: 'xlsx' | 'csv' | 'sql'
  tableName: string
  resultId: string
  streamAll: boolean
  columns: ColumnMeta[]
  rows: CellValue[][]
}

interface ExportTargetInfo {
  dir: string
  fileName: string
  fullPath: string
  exists: boolean
}

interface ExportSummary {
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
  comments?: string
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

interface ProgramSource {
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

interface CompileRequest {
  owner: string
  objectName: string
  objectType: string
  section: 'spec' | 'body' | 'both'
  specSource: string
  bodySource: string
}

interface CompileResult {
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

interface LocalTextFile {
  filePath: string
  name: string
  content: string
}

interface SchemaObjectHint {
  owner: string
  name: string
  type: string
}

export interface ColumnHint {
  owner?: string
  tableName?: string
  name: string
  dataType: string
  nullable: boolean
  isPk: boolean
  dataDefault?: string
  comments?: string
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

export interface BindVariable {
  name: string
  type: 'String' | 'Integer' | 'Float' | 'Date' | 'CLOB' | 'Cursor'
  direction: 'IN' | 'OUT' | 'IN OUT'
  value: string
  isNull: boolean
}

interface GeneratedTestScript {
  script: string
  binds: BindVariable[]
  scriptKey: string
}

interface TestExecuteRequest {
  tabId: string
  script: string
  scriptKey: string
  binds: BindVariable[]
  enableDbmsOutput: boolean
  maxCursorRows: number
}

interface TestExecuteResponse {
  binds: BindVariable[]
  cursors: Record<string, QueryResultSet>
  dbmsOutput: string[]
  elapsedMs: number
  dirtyTx: boolean
  message: string
  error: string
}

interface BindValueRecord {
  scriptKey: string
  varName: string
  varType: string
  direction: string
  varValue: string
  isNull: boolean
  updatedAt: string
}

export interface PlanNode {
  id: number
  parentId: number
  depth: number
  operation: string
  options: string
  objectOwner: string
  objectName: string
  cost: number
  cardinality: number
  bytes: number
  cpuCost: number
  ioCost: number
  accessPredicates: string
  filterPredicates: string
  fullTableScan: boolean
  warningLevel: '' | 'warn' | 'high'
}

export interface ExplainPlanResult {
  statementId: string
  sql: string
  nodes: PlanNode[]
  rawText: string
  totalCost: number
  warnings: string[]
  usedFallback: boolean
  elapsedMs: number
}

export interface PlanSnapshotRecord {
  id: number
  name: string
  sqlText: string
  totalCost: number
  planJson: string
  rawText: string
  createdAt: string
}

interface QuickSearchRequest {
  tabId: string
  owner: string
  searchValue: string
  exactMatch: boolean
  tableFilter: string
  skipPatterns: string[]
  maxRows: number
  workers: number
  slowThresholdMs: number
}

export interface SearchHit {
  owner: string
  tableName: string
  columnName: string
  matchCount: number
  sampleSql: string
  elapsedMs: number
}

export interface SlowTableNotice {
  owner: string
  tableName: string
  numRows: number
  elapsedMs: number
}

export interface QuickSearchSummary {
  searchId: string
  totalTables: number
  scannedTables: number
  matchedTables: number
  totalHits: number
  elapsedMs: number
  canceled: boolean
  hits: SearchHit[]
  slowTables: SlowTableNotice[]
  error: string
}

export interface SearchPreset {
  id: number
  name: string
  skipPatterns: string[]
  maxRows: number
  workerCount: number
  slowThresholdMs: number
  updatedAt: string
}

export interface OracleSessionRow {
  sid: number
  serial: number
  username: string
  osUser: string
  machine: string
  program: string
  status: string
  event: string
  waitClass: string
  secondsInWait: number
  blockingSession: number | null
  sqlId: string
  sqlText: string
  logonTime: string
}

interface OracleLockRow {
  sid: number
  serial: number
  username: string
  objectOwner: string
  objectName: string
  objectType: string
  lockedMode: string
  osUser: string
  machine: string
}

export interface MonitorSessionsResponse {
  sessions: OracleSessionRow[]
  permissionDenied: boolean
  permissionMessage: string
}

export interface MonitorLocksResponse {
  locks: OracleLockRow[]
  permissionDenied: boolean
  permissionMessage: string
}

export interface RecoveryTab {
  tabId: string
  kind: string
  title: string
  profileId: number
  filePath: string
  contentJson: string
  isDirty: boolean
  sortOrder: number
  updatedAt: string
}

export interface QueryHistoryEntry {
  id: number
  executedAt: string
  profileId: number
  profileName: string
  username: string
  databaseName: string
  sqlText: string
  elapsedMs: number
  status: 'OK' | 'ERROR'
  errorMsg: string
  rowsInfo: string
}

export interface SqlSnippet {
  id: number
  name: string
  category: string
  shortcut: string
  body: string
  updatedAt: string
}

export interface WorkspaceRecord {
  id: number
  name: string
  layoutJson: string
  updatedAt: string
}

export interface PluginManifest {
  id: string
  name: string
  tabTitle: string
  version: string
  description: string
  entry: string
  icon?: string
  shortcut?: string
  bossKey?: string
  permissions?: string[]
}

interface PluginLaunchInfo {
  manifest: PluginManifest
  url: string
}

interface PluginExtensionInfo {
  id: string
  name: string
  version: string
  description: string
  enabled: boolean
  hasBackground: boolean
  backgroundScript?: string
  popupPath?: string
  iconPath?: string
}

export type PipelineParamKind = 'string' | 'number' | 'csv_strings' | 'raw'
export interface BatchExportRequest {
  tabId: string
  sql: string
  format: 'xlsx' | 'sql' | 'both'
  fileMode: 'combined' | 'per_query'
  basePath: string
  continueOnError: boolean
  skipEmpty: boolean
}

export interface BatchExportItemResult {
  index: number
  name: string
  tableName: string
  status: 'ok' | 'empty' | 'error' | 'cancelled'
  rowCount: number
  elapsedMs: number
  error?: string
  files?: string[]
}

export interface BatchExportResult {
  outputDir: string
  primaryFiles: string[]
  items: BatchExportItemResult[]
  totalQueries: number
  successCount: number
  emptyCount: number
  errorCount: number
  totalRows: number
  totalElapsedMs: number
  cancelled: boolean
}

export interface BatchExportProgressEvent {
  tabId: string
  current: number
  total: number
  name: string
  status: string
  rows: number
}

export type PipelineStepType = 'select' | 'import_file' | 'export' | 'batch_export' | 'dml' | 'plsql' | 'condition' | 'manual_commit'

export interface ImportColumnMap {
  sourceIndex: number
  sourceName: string
  targetColumn: string
  dataType: 'VARCHAR2' | 'NUMBER' | 'DATE'
  sqlExpr?: string
  include: boolean
  isKey?: boolean
}

interface ImportPreviewRequest {
  filePath: string
  sheetName?: string
  delimiter?: string
  hasHeader: boolean
  skipEmptyLines?: boolean
  maxRows?: number
}

export interface ImportPreviewResult {
  filePath: string
  fileType: 'xlsx' | 'csv'
  sheets?: string[]
  activeSheet?: string
  headers: string[]
  rows: string[][]
  totalRows: number
  suggestedColumns: ImportColumnMap[]
}

interface ImportBuildRequest {
  filePath: string
  sheetName?: string
  delimiter?: string
  hasHeader: boolean
  trimValues: boolean
  skipEmptyLines?: boolean
  startRow?: number
  endRow?: number
  targetMode: 'table' | 'param'
  targetOwner?: string
  targetTable?: string
  duplicateMode?: 'normal' | 'overwrite' | 'ignore'
  batchSize?: number
  columns: ImportColumnMap[]
}

interface ImportBuildResult {
  targetMode: string
  totalRows: number
  batches?: string[]
  extractedValues?: string
  extractedCount?: number
}

export interface ImportBulkRequest {
  tabId: string
  build: ImportBuildRequest
  beforeMode?: 'keep' | 'delete' | 'truncate'
  commitAfterImport?: boolean
}

export interface ImportBulkResult {
  target: string
  totalRows: number
  insertedRows: number
  batches: number
  batchSize: number
  elapsedMs: number
  committed: boolean
  cancelled: boolean
  dirtyTx: boolean
}

export interface ImportProgressEvent {
  tabId: string
  target: string
  batchIndex: number
  totalBatches: number
  insertedRows: number
  totalRows: number
}

interface PipelineParam {
  key: string
  label: string
  kind: PipelineParamKind
  defaultValue: string
}

export interface PipelineStep {
  id: string
  type: PipelineStepType
  name: string
  enabled: boolean
  sql?: string
  stopIfEmpty?: boolean
  exportFormat?: 'xlsx' | 'csv' | 'sql' | 'both'
  exportDir?: string
  exportTemplate?: string
  sourceStepId?: string
  continueOnError?: boolean
  batchFileMode?: 'combined' | 'per_query'
  skipEmpty?: boolean
  unsafeGuard?: boolean
  autoRollback?: boolean
  requireCheckOnPrd?: boolean
  enableDbmsOutput?: boolean

  // Import Excel/CSV fields
  importFilePath?: string
  importSheet?: string
  importDelimiter?: string
  importHasHeader?: boolean
  importTrimValues?: boolean
  importTargetMode?: 'table' | 'param'
  importTargetOwner?: string
  importTargetTable?: string
  importTargetParam?: string
  importDuplicateMode?: 'normal' | 'overwrite' | 'ignore'
  importBatchSize?: number
  importColumns?: ImportColumnMap[]

  // Condition Gate fields
  conditionSourceStepId?: string
  conditionMetric?: 'rowCount' | 'rowsAffected' | 'importedRows' | 'firstCell'
  conditionOperator?: '>' | '>=' | '==' | '!=' | '<' | '<=' | 'contains' | 'is_empty'
  conditionValue?: string
  conditionFailMessage?: string
}

export interface PipelineDefinition {
  id: string
  name: string
  description?: string
  params: PipelineParam[]
  steps: PipelineStep[]
  updatedAt?: string
}

interface PipelineListResult {
  pipelines: PipelineDefinition[]
  warnings?: string[]
}

interface PipelineUnsafeCheck {
  unsafe: boolean
  reason?: string
}

export interface UpdateCheckResult {
  available: boolean
  exeChanged: boolean
  pluginsChanged: boolean
  channelUrl: string
  currentSha256: string
  remoteVersion: string
  remoteSha256: string
  remoteSize: number
  builtAt: string
  pluginsAvailable: boolean
  summary: string
}

interface UpdateApplyResult {
  updatedExe: boolean
  updatedPlugins: boolean
  restartRequired: boolean
  message: string
}

type ApiNamespace =
  | 'ConnectionAPI'
  | 'QueryAPI'
  | 'BrowserAPI'
  | 'ProgramAPI'
  | 'TestAPI'
  | 'ToolsAPI'
  | 'PluginAPI'
  | 'PipelineAPI'
  | 'ImportAPI'
  | 'UpdaterAPI'

declare global {
  interface Window {
    go?: {
      app?: Partial<Record<ApiNamespace, Record<string, (...args: unknown[]) => Promise<unknown>>>>
    }
    runtime?: {
      EventsOn(eventName: string, cb: (...args: unknown[]) => void): () => void
      WindowMinimise?(): void
      WindowToggleMaximise?(): void
      WindowIsMaximised?(): Promise<boolean>
      WindowSetTitle?(title: string): void
      Quit?(): void
    }
  }
}

function callAPI<T>(ns: ApiNamespace, method: string, ...args: unknown[]): Promise<T> {
  const api = window.go?.app?.[ns]
  if (!api) {
    throw new Error(`${ns} unavailable outside Wails runtime.`)
  }
  return api[method](...args) as Promise<T>
}

export const isWailsRuntime = (): boolean => Boolean(window.go?.app?.ConnectionAPI)

export const azurApi = {
  getAppInfo: (): Promise<AppInfo> => callAPI('ConnectionAPI', 'GetAppInfo'),
  getMemoryUsage: (): Promise<MemoryUsage> => callAPI('ConnectionAPI', 'GetMemoryUsage'),
  getSettings: (): Promise<AppSettings> => callAPI('ConnectionAPI', 'GetSettings'),
  saveSettings: (s: AppSettings): Promise<AppSettings> => callAPI('ConnectionAPI', 'SaveSettings', s),
  resetSettings: (): Promise<AppSettings> => callAPI('ConnectionAPI', 'ResetSettings'),
  listCustomThemes: (): Promise<CustomThemeFile[]> => callAPI('ConnectionAPI', 'ListCustomThemes'),
  openThemesFolder: (): Promise<void> => callAPI('ConnectionAPI', 'OpenThemesFolder'),
  exportCustomTheme: (defaultName: string, content: string): Promise<string> =>
    callAPI('ConnectionAPI', 'ExportCustomTheme', defaultName, content),
  chooseDirectory: (title: string): Promise<string> => callAPI('ConnectionAPI', 'ChooseDirectory', title),
  chooseHTMLFile: (title: string): Promise<string> => callAPI('ConnectionAPI', 'ChooseHTMLFile', title),
  discoverTNS: (customPath = ''): Promise<TNSDiscovery> => callAPI('ConnectionAPI', 'DiscoverTNS', customPath),
  listTNSEntries: (filePath: string): Promise<TNSEntry[]> => callAPI('ConnectionAPI', 'ListTNSEntries', filePath),
  chooseTNSFile: (): Promise<TNSDiscovery> => callAPI('ConnectionAPI', 'ChooseTNSFile'),
  autoDetectTNS: (): Promise<TNSDiscovery> => callAPI('ConnectionAPI', 'AutoDetectTNS'),
  listFolders: (): Promise<Folder[]> => callAPI('ConnectionAPI', 'ListFolders'),
  saveFolder: (f: Folder): Promise<Folder> => callAPI('ConnectionAPI', 'SaveFolder', f),
  deleteFolder: (id: number): Promise<void> => callAPI('ConnectionAPI', 'DeleteFolder', id),
  reorderFolders: (orderedIds: number[]): Promise<void> => callAPI('ConnectionAPI', 'ReorderFolders', orderedIds),
  listConnections: (): Promise<ConnectionProfile[]> => callAPI('ConnectionAPI', 'ListConnections'),
  saveConnection: (p: ConnectionProfile): Promise<ConnectionProfile> => callAPI('ConnectionAPI', 'SaveConnection', p),
  deleteConnection: (id: number): Promise<void> => callAPI('ConnectionAPI', 'DeleteConnection', id),
  reorderConnections: (folderId: number | null, orderedIds: number[]): Promise<void> =>
    callAPI('ConnectionAPI', 'ReorderConnections', folderId, orderedIds),
  testConnection: (p: ConnectionProfile, passwordOverride = ''): Promise<TestResult> =>
    callAPI('ConnectionAPI', 'TestConnection', p, passwordOverride),
  connectTab: (tabId: string, p: ConnectionProfile, passwordOverride = ''): Promise<TabSessionInfo> =>
    callAPI('ConnectionAPI', 'ConnectTab', tabId, p, passwordOverride),
  switchTabConnection: (tabId: string, profileId: number, passwordOverride = ''): Promise<TabSessionInfo> =>
    callAPI('ConnectionAPI', 'SwitchTabConnection', tabId, profileId, passwordOverride),
  disconnectTab: (tabId: string): Promise<void> => callAPI('ConnectionAPI', 'DisconnectTab', tabId),
  reconnectTab: (tabId: string): Promise<TabSessionInfo> => callAPI('ConnectionAPI', 'ReconnectTab', tabId),
  commitTab: (tabId: string): Promise<TabSessionInfo> => callAPI('ConnectionAPI', 'CommitTab', tabId),
  rollbackTab: (tabId: string): Promise<TabSessionInfo> => callAPI('ConnectionAPI', 'RollbackTab', tabId),
  setDirtyEditorCount: (n: number): Promise<void> => callAPI('ConnectionAPI', 'SetDirtyEditorCount', n),
  addRecentFile: (path: string): Promise<string[]> => callAPI('ConnectionAPI', 'AddRecentFile', path),
  clearRecentFiles: (): Promise<string[]> => callAPI('ConnectionAPI', 'ClearRecentFiles'),
  logClientEvent: (level: string, source: string, message: string, detail = ''): Promise<void> =>
    callAPI('ConnectionAPI', 'LogClientEvent', level, source, message, detail),
  openLogFile: (): Promise<void> => callAPI('ConnectionAPI', 'OpenLogFile'),
  openLogFolder: (): Promise<void> => callAPI('ConnectionAPI', 'OpenLogFolder'),

  // QueryAPI
  executeSQL: (req: ExecuteRequest): Promise<ExecuteBatchResponse> => callAPI('QueryAPI', 'ExecuteSQL', req),
  fetchNextPage: (resultId: string, pageSize = 100): Promise<FetchPageResponse> =>
    callAPI('QueryAPI', 'FetchNextPage', resultId, pageSize),
  fetchAll: (resultId: string, maxRows = 100000): Promise<FetchPageResponse> =>
    callAPI('QueryAPI', 'FetchAll', resultId, maxRows),
  cancelTab: (tabId: string): Promise<void> => callAPI('QueryAPI', 'CancelTab', tabId),
  applyInlineEdits: (tabId: string, req: InlineEditRequest): Promise<InlineEditResult> =>
    callAPI('QueryAPI', 'ApplyInlineEdits', tabId, req),
  resolveExportTarget: (dir: string, fileName: string, format: string): Promise<ExportTargetInfo> =>
    callAPI('QueryAPI', 'ResolveExportTarget', dir, fileName, format),
  exportResult: (req: ExportRequest): Promise<ExportSummary> => callAPI('QueryAPI', 'ExportResult', req),
  executeBatchExport: (req: BatchExportRequest): Promise<BatchExportResult> =>
    callAPI('QueryAPI', 'ExecuteBatchExport', req),

  // BrowserAPI
  listOwners: (tabId: string): Promise<string[]> => callAPI('BrowserAPI', 'ListOwners', tabId),
  listObjects: (tabId: string, ownerScope: string, objectType: string, nameFilter: string): Promise<ObjectItem[]> =>
    callAPI('BrowserAPI', 'ListObjects', tabId, ownerScope, objectType, nameFilter),
  listTableColumns: (tabId: string, owner: string, tableName: string): Promise<ColumnDetail[]> =>
    callAPI('BrowserAPI', 'ListTableColumns', tabId, owner, tableName),
  listTableIndexes: (tabId: string, owner: string, tableName: string): Promise<IndexDetail[]> =>
    callAPI('BrowserAPI', 'ListTableIndexes', tabId, owner, tableName),
  listTableConstraints: (tabId: string, owner: string, tableName: string): Promise<ConstraintDetail[]> =>
    callAPI('BrowserAPI', 'ListTableConstraints', tabId, owner, tableName),
  listTableTriggers: (tabId: string, owner: string, tableName: string): Promise<ObjectItem[]> =>
    callAPI('BrowserAPI', 'ListTableTriggers', tabId, owner, tableName),
  listReferences: (tabId: string, owner: string, objectName: string): Promise<ObjectItem[]> =>
    callAPI('BrowserAPI', 'ListReferences', tabId, owner, objectName),
  getObjectDDL: (tabId: string, owner: string, objectType: string, objectName: string): Promise<string> =>
    callAPI('BrowserAPI', 'GetObjectDDL', tabId, owner, objectType, objectName),
  recompileObject: (tabId: string, owner: string, objectType: string, objectName: string): Promise<string> =>
    callAPI('BrowserAPI', 'RecompileObject', tabId, owner, objectType, objectName),
  dropObject: (tabId: string, owner: string, objectType: string, objectName: string): Promise<void> =>
    callAPI('BrowserAPI', 'DropObject', tabId, owner, objectType, objectName),
  resolveObject: (tabId: string, owner: string, name: string): Promise<ObjectItem> =>
    callAPI('BrowserAPI', 'ResolveObject', tabId, owner, name),
  getTableComment: (tabId: string, owner: string, tableName: string): Promise<string> =>
    callAPI('BrowserAPI', 'GetTableComment', tabId, owner, tableName),
  executeDDLStatements: (tabId: string, statements: string[]): Promise<string[]> =>
    callAPI('BrowserAPI', 'ExecuteDDLStatements', tabId, statements),
  listFavorites: (profileId: number): Promise<BrowserFavorite[]> => callAPI('BrowserAPI', 'ListFavorites', profileId),
  addFavorite: (fav: BrowserFavorite): Promise<BrowserFavorite> => callAPI('BrowserAPI', 'AddFavorite', fav),
  removeFavorite: (profileId: number, owner: string, objectType: string, objectName: string): Promise<void> =>
    callAPI('BrowserAPI', 'RemoveFavorite', profileId, owner, objectType, objectName),
  listFilters: (): Promise<BrowserFilter[]> => callAPI('BrowserAPI', 'ListFilters'),
  saveFilter: (f: BrowserFilter): Promise<BrowserFilter> => callAPI('BrowserAPI', 'SaveFilter', f),
  deleteFilter: (id: number): Promise<void> => callAPI('BrowserAPI', 'DeleteFilter', id),

  // ProgramAPI & Code Assistant
  loadProgramSource: (tabId: string, owner: string, objectType: string, objectName: string): Promise<ProgramSource> =>
    callAPI('ProgramAPI', 'LoadProgramSource', tabId, owner, objectType, objectName),
  compileProgram: (tabId: string, req: CompileRequest): Promise<CompileResult> =>
    callAPI('ProgramAPI', 'CompileProgram', tabId, req),
  listInvalidObjects: (tabId: string, ownerScope: string): Promise<InvalidObject[]> =>
    callAPI('ProgramAPI', 'ListInvalidObjects', tabId, ownerScope),
  compileInvalidObjects: (tabId: string, items: InvalidObject[]): Promise<InvalidCompileOutcome[]> =>
    callAPI('ProgramAPI', 'CompileInvalidObjects', tabId, items),
  cancelInvalidCompile: (tabId: string): Promise<void> => callAPI('ProgramAPI', 'CancelInvalidCompile', tabId),
  openTextFile: (): Promise<LocalTextFile> => callAPI('ProgramAPI', 'OpenTextFile'),
  openFile: (): Promise<OpenedFileResult> => callAPI('ProgramAPI', 'OpenFile'),
  openFileByPath: (filePath: string): Promise<OpenedFileResult> => callAPI('ProgramAPI', 'OpenFileByPath', filePath),
  takeStartupFiles: (): Promise<string[]> => callAPI('ProgramAPI', 'TakeStartupFiles'),
  saveProgramFile: (src: ProgramSource, saveAs: boolean): Promise<string> =>
    callAPI('ProgramAPI', 'SaveProgramFile', src, saveAs),
  saveTextFile: (filePath: string, defaultName: string, content: string, saveAs: boolean): Promise<string> =>
    callAPI('ProgramAPI', 'SaveTextFile', filePath, defaultName, content, saveAs),
  loadObjectSourceFromProfile: (
    profileId: number,
    passwordOverride: string,
    owner: string,
    objectType: string,
    objectName: string,
    section: string
  ): Promise<string> =>
    callAPI('ProgramAPI', 'LoadObjectSourceFromProfile', profileId, passwordOverride, owner, objectType, objectName, section),
  refreshSchemaMetadata: (tabId: string, profileKey: string): Promise<SchemaCatalogSummary> =>
    callAPI('ProgramAPI', 'RefreshSchemaMetadata', tabId, profileKey),
  getSchemaObjects: (tabId: string, profileKey: string, prefix: string, limit = 150): Promise<SchemaObjectHint[]> =>
    callAPI('ProgramAPI', 'GetSchemaObjects', tabId, profileKey, prefix, limit),
  getTableColumns: (tabId: string, profileKey: string, owner: string, tableName: string): Promise<ColumnHint[]> =>
    callAPI('ProgramAPI', 'GetTableColumns', tabId, profileKey, owner, tableName),
  invalidateColumnCache: (profileKey: string, owner = '', tableName = ''): Promise<void> =>
    callAPI('ProgramAPI', 'InvalidateColumnCache', profileKey, owner, tableName),
  getPackageMembers: (tabId: string, profileKey: string, owner: string, pkgName: string): Promise<PackageMemberHint[]> =>
    callAPI('ProgramAPI', 'GetPackageMembers', tabId, profileKey, owner, pkgName),

  // TestAPI & Explain Plan
  extractBinds: (script: string): Promise<string[]> => callAPI('TestAPI', 'ExtractBinds', script),
  generateTestScript: (
    tabId: string,
    owner: string,
    packageName: string,
    objectName: string,
    overload = ''
  ): Promise<GeneratedTestScript> => callAPI('TestAPI', 'GenerateTestScript', tabId, owner, packageName, objectName, overload),
  executeTest: (req: TestExecuteRequest): Promise<TestExecuteResponse> => callAPI('TestAPI', 'ExecuteTest', req),
  cancelTestTab: (tabId: string): Promise<void> => callAPI('TestAPI', 'CancelTestTab', tabId),
  explainPlan: (tabId: string, sqlText: string): Promise<ExplainPlanResult> => callAPI('TestAPI', 'ExplainPlan', tabId, sqlText),
  savePlanSnapshot: (name: string, sqlText: string, plan: ExplainPlanResult): Promise<PlanSnapshotRecord> =>
    callAPI('TestAPI', 'SavePlanSnapshot', name, sqlText, plan),
  listPlanSnapshots: (): Promise<PlanSnapshotRecord[]> => callAPI('TestAPI', 'ListPlanSnapshots'),
  deletePlanSnapshot: (id: number): Promise<void> => callAPI('TestAPI', 'DeletePlanSnapshot', id),

  // ToolsAPI (Search, Monitor, Recovery, History FTS5, Snippets, Workspaces)
  startQuickSearch: (req: QuickSearchRequest): Promise<QuickSearchSummary> => callAPI('ToolsAPI', 'StartQuickSearch', req),
  cancelQuickSearch: (searchId: string): Promise<void> => callAPI('ToolsAPI', 'CancelQuickSearch', searchId),
  listSearchPresets: (): Promise<SearchPreset[]> => callAPI('ToolsAPI', 'ListSearchPresets'),
  saveSearchPreset: (p: SearchPreset): Promise<SearchPreset> => callAPI('ToolsAPI', 'SaveSearchPreset', p),
  listOracleSessions: (tabId: string, userFilter: string, machineFilter: string, statusFilter: string): Promise<MonitorSessionsResponse> =>
    callAPI('ToolsAPI', 'ListOracleSessions', tabId, userFilter, machineFilter, statusFilter),
  listOracleLocks: (tabId: string): Promise<MonitorLocksResponse> => callAPI('ToolsAPI', 'ListOracleLocks', tabId),
  killOracleSession: (tabId: string, sid: number, serial: number, immediate: boolean): Promise<void> =>
    callAPI('ToolsAPI', 'KillOracleSession', tabId, sid, serial, immediate),
  saveRecoverySnapshot: (tabs: RecoveryTab[]): Promise<void> => callAPI('ToolsAPI', 'SaveRecoverySnapshot', tabs),
  loadRecoverySnapshot: (): Promise<RecoveryTab[]> => callAPI('ToolsAPI', 'LoadRecoverySnapshot'),
  searchQueryHistory: (query: string, limit = 200): Promise<QueryHistoryEntry[]> =>
    callAPI('ToolsAPI', 'SearchQueryHistory', query, limit),
  deleteHistoryEntry: (id: number): Promise<void> => callAPI('ToolsAPI', 'DeleteHistoryEntry', id),
  clearQueryHistory: (): Promise<void> => callAPI('ToolsAPI', 'ClearQueryHistory'),
  listSnippets: (): Promise<SqlSnippet[]> => callAPI('ToolsAPI', 'ListSnippets'),
  saveSnippet: (s: SqlSnippet): Promise<SqlSnippet> => callAPI('ToolsAPI', 'SaveSnippet', s),
  deleteSnippet: (id: number): Promise<void> => callAPI('ToolsAPI', 'DeleteSnippet', id),
  listWorkspaces: (): Promise<WorkspaceRecord[]> => callAPI('ToolsAPI', 'ListWorkspaces'),
  saveWorkspace: (w: WorkspaceRecord): Promise<WorkspaceRecord> => callAPI('ToolsAPI', 'SaveWorkspace', w),
  deleteWorkspace: (id: number): Promise<void> => callAPI('ToolsAPI', 'DeleteWorkspace', id),

  // PluginAPI
  listPlugins: (): Promise<PluginManifest[]> => callAPI('PluginAPI', 'ListPlugins'),
  getPluginURL: (pluginId: string): Promise<PluginLaunchInfo> => callAPI('PluginAPI', 'GetPluginURL', pluginId),
  openPluginsFolder: (): Promise<void> => callAPI('PluginAPI', 'OpenPluginsFolder'),
  openPluginExtensionsFolder: (pluginId: string): Promise<void> =>
    callAPI('PluginAPI', 'OpenPluginExtensionsFolder', pluginId),
  installExtensionFolder: (pluginId: string): Promise<PluginExtensionInfo> =>
    callAPI('PluginAPI', 'InstallExtensionFolder', pluginId),
  listLocalDBWorkbooks: (): Promise<Array<{ name: string; sizeBytes: number; tableCount: number; attachmentCount: number }>> =>
    callAPI('PluginAPI', 'ListLocalDBWorkbooks'),
  listLocalDBTables: (dbName: string): Promise<Array<{ name: string; displayName: string; rowCount: number }>> =>
    callAPI('PluginAPI', 'ListLocalDBTables', dbName),
  exportQueryToLocalDB: (req: {
    dbName: string
    tableName: string
    displayName: string
    mode: 'create' | 'append'
    resultId: string
    streamAll: boolean
    columns: ColumnMeta[]
    rows: CellValue[][]
  }): Promise<{ dbName: string; tableName: string; displayName: string; rowsImported: number; elapsedMs: number }> =>
    callAPI('PluginAPI', 'ExportQueryToLocalDB', req),

  // PipelineAPI (isolated JSON-backed Task Pipeline runbooks)
  listPipelines: (): Promise<PipelineListResult> => callAPI('PipelineAPI', 'ListPipelines'),
  savePipeline: (def: PipelineDefinition): Promise<PipelineDefinition> => callAPI('PipelineAPI', 'SavePipeline', def),
  deletePipeline: (id: string): Promise<void> => callAPI('PipelineAPI', 'DeletePipeline', id),
  renderPipelineSQL: (sqlText: string, params: PipelineParam[], values: Record<string, string>): Promise<string> =>
    callAPI('PipelineAPI', 'RenderPipelineSQL', sqlText, params, values),
  validateQuickCheckSQL: (sqlText: string): Promise<void> => callAPI('PipelineAPI', 'ValidateQuickCheckSQL', sqlText),
  checkPipelineUnsafeDML: (sqlText: string): Promise<PipelineUnsafeCheck> =>
    callAPI('PipelineAPI', 'CheckPipelineUnsafeDML', sqlText),
  getDefaultExportDir: (): Promise<string> => callAPI('PipelineAPI', 'GetDefaultExportDir'),
  prepareExportPath: (tpl: string, exportDir: string, values: Record<string, string>): Promise<string> =>
    callAPI('PipelineAPI', 'PrepareExportPath', tpl, exportDir, values),
  importPipelineJSON: (): Promise<PipelineDefinition> => callAPI('PipelineAPI', 'ImportPipelineJSON'),
  exportPipelineJSON: (def: PipelineDefinition): Promise<string> => callAPI('PipelineAPI', 'ExportPipelineJSON', def),
  openLocalFile: (filePath: string): Promise<void> => callAPI('PipelineAPI', 'OpenLocalFile', filePath),
  openPipelinesFolder: (): Promise<void> => callAPI('PipelineAPI', 'OpenPipelinesFolder'),
  getStarterTemplate: (): Promise<PipelineDefinition> => callAPI('PipelineAPI', 'GetStarterTemplate'),
  evaluateCondition: (actual: string, op: string, expected: string): Promise<boolean> =>
    callAPI('PipelineAPI', 'EvaluateCondition', actual, op, expected),

  // Standalone ImportAPI (Excel / CSV Text Importer)
  chooseImportFile: (): Promise<string> => callAPI('ImportAPI', 'ChooseImportFile'),
  previewImportFile: (req: ImportPreviewRequest): Promise<ImportPreviewResult> =>
    callAPI('ImportAPI', 'PreviewImportFile', req),
  buildImportBatches: (req: ImportBuildRequest): Promise<ImportBuildResult> =>
    callAPI('ImportAPI', 'BuildImportBatches', req),
  executeBulkImport: (req: ImportBulkRequest): Promise<ImportBulkResult> =>
    callAPI('ImportAPI', 'ExecuteBulkImport', req),
  cancelImport: (tabId: string): Promise<void> => callAPI('ImportAPI', 'CancelTab', tabId),

  // Local Update Channel (UpdaterAPI)
  checkForUpdate: (silent: boolean): Promise<UpdateCheckResult> => callAPI('UpdaterAPI', 'CheckForUpdate', silent),
  applyUpdateAndRestart: (): Promise<UpdateApplyResult> => callAPI('UpdaterAPI', 'ApplyUpdateAndRestart'),

  onEvent: (name: string, cb: (...args: unknown[]) => void): (() => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn(name, cb)
    }
    return () => {}
  }
}
