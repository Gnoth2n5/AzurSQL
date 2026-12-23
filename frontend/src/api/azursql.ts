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
  warnPrdUnsafeDml: boolean
  unsafeDmlGuardMode: 'all' | 'qas_prd' | 'prd' | 'never'
  defaultPageSize: number
  gridShowNullLabel: boolean
  gridZebraRows: boolean
  gridCopyWithHeader: boolean
  dbmsOutputDefault: boolean
  dbmsOutputBufferSize: number
  dateFormat: string
  numberFormat: 'plain' | 'grouped'
  gridFontSize: number

  // Editor, AutoReplace & Formatter
  theme: 'classic' | 'night'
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

interface ConnectionAPIBindings {
  GetAppInfo(): Promise<AppInfo>
  GetMemoryUsage(): Promise<MemoryUsage>
  GetSettings(): Promise<AppSettings>
  SaveSettings(s: AppSettings): Promise<AppSettings>
  ResetSettings(): Promise<AppSettings>
  ChooseDirectory(title: string): Promise<string>
  DiscoverTNS(customPath: string): Promise<TNSDiscovery>
  ListTNSEntries(filePath: string): Promise<TNSEntry[]>
  ChooseTNSFile(): Promise<TNSDiscovery>
  AutoDetectTNS(): Promise<TNSDiscovery>
  ListFolders(): Promise<Folder[]>
  SaveFolder(f: Folder): Promise<Folder>
  DeleteFolder(id: number): Promise<void>
  ReorderFolders(orderedIds: number[]): Promise<void>
  ListConnections(): Promise<ConnectionProfile[]>
  SaveConnection(p: ConnectionProfile): Promise<ConnectionProfile>
  DeleteConnection(id: number): Promise<void>
  ReorderConnections(folderId: number | null, orderedIds: number[]): Promise<void>
  TestConnection(p: ConnectionProfile, passwordOverride: string): Promise<TestResult>
  ConnectTab(tabId: string, p: ConnectionProfile, passwordOverride: string): Promise<TabSessionInfo>
  SwitchTabConnection(tabId: string, profileId: number, passwordOverride: string): Promise<TabSessionInfo>
  DisconnectTab(tabId: string): Promise<void>
  ReconnectTab(tabId: string): Promise<TabSessionInfo>
  CommitTab(tabId: string): Promise<TabSessionInfo>
  RollbackTab(tabId: string): Promise<TabSessionInfo>
  ListTabSessions(): Promise<TabSessionInfo[]>
  SetDirtyEditorCount(n: number): Promise<void>
  AddRecentFile(path: string): Promise<string[]>
  ClearRecentFiles(): Promise<string[]>
  LogClientEvent(level: string, source: string, message: string, detail: string): Promise<void>
  GetLogFilePath(): Promise<string>
  OpenLogFile(): Promise<void>
  OpenLogFolder(): Promise<void>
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
  editable?: EditableTarget
  rowIdColIndex: number
  sourceOwner?: string
  sourceTable?: string
}

export interface ExecuteBatchResponse {
  results: QueryResultSet[]
  dbmsOutput?: string[]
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
  columnTypes?: Record<string, string>
  updates: RowUpdate[]
  inserts: RowInsert[]
  deletes: string[]
}

export interface InlineEditResult {
  updated: number
  inserted: number
  deleted: number
  insertedRowIds?: string[]
  updatedRowIds?: string[]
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

export interface GeneratedTestScript {
  script: string
  binds: BindVariable[]
  scriptKey: string
}

export interface TestExecuteRequest {
  tabId: string
  script: string
  scriptKey: string
  binds: BindVariable[]
  enableDbmsOutput: boolean
  maxCursorRows: number
}

export interface TestExecuteResponse {
  binds: BindVariable[]
  cursors: Record<string, QueryResultSet>
  dbmsOutput: string[]
  elapsedMs: number
  dirtyTx: boolean
  message: string
  error: string
}

export interface BindValueRecord {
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

export interface QuickSearchRequest {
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

export interface OracleLockRow {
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
  ResolveObject(tabId: string, owner: string, name: string): Promise<ObjectItem>
  GetTableComment(tabId: string, owner: string, tableName: string): Promise<string>
  ExecuteDDLStatements(tabId: string, statements: string[]): Promise<string[]>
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
  OpenFile(): Promise<OpenedFileResult>
  OpenFileByPath(filePath: string): Promise<OpenedFileResult>
  SaveProgramFile(src: ProgramSource, saveAs: boolean): Promise<string>
  SaveTextFile(filePath: string, defaultName: string, content: string, saveAs: boolean): Promise<string>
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
  InvalidateColumnCache(profileKey: string, owner: string, tableName: string): Promise<void>
  GetPackageMembers(tabId: string, profileKey: string, owner: string, pkgName: string): Promise<PackageMemberHint[]>
}

interface TestAPIBindings {
  ExtractBinds(script: string): Promise<string[]>
  GenerateTestScript(tabId: string, owner: string, packageName: string, objectName: string, overload: string): Promise<GeneratedTestScript>
  ExecuteTest(req: TestExecuteRequest): Promise<TestExecuteResponse>
  CancelTestTab(tabId: string): Promise<void>
  LoadBindValues(scriptKey: string): Promise<BindValueRecord[]>
  ExplainPlan(tabId: string, sqlText: string): Promise<ExplainPlanResult>
  SavePlanSnapshot(name: string, sqlText: string, plan: ExplainPlanResult): Promise<PlanSnapshotRecord>
  ListPlanSnapshots(): Promise<PlanSnapshotRecord[]>
  DeletePlanSnapshot(id: number): Promise<void>
}

interface ToolsAPIBindings {
  StartQuickSearch(req: QuickSearchRequest): Promise<QuickSearchSummary>
  CancelQuickSearch(searchId: string): Promise<void>
  ListSearchPresets(): Promise<SearchPreset[]>
  SaveSearchPreset(p: SearchPreset): Promise<SearchPreset>
  DeleteSearchPreset(id: number): Promise<void>
  ListOracleSessions(tabId: string, userFilter: string, machineFilter: string, statusFilter: string): Promise<MonitorSessionsResponse>
  ListOracleLocks(tabId: string): Promise<MonitorLocksResponse>
  KillOracleSession(tabId: string, sid: number, serial: number, immediate: boolean): Promise<void>
  SaveRecoverySnapshot(tabs: RecoveryTab[]): Promise<void>
  LoadRecoverySnapshot(): Promise<RecoveryTab[]>
  ClearRecoverySnapshot(): Promise<void>
  SearchQueryHistory(query: string, limit: number): Promise<QueryHistoryEntry[]>
  DeleteHistoryEntry(id: number): Promise<void>
  ClearQueryHistory(): Promise<void>
  ListSnippets(): Promise<SqlSnippet[]>
  SaveSnippet(s: SqlSnippet): Promise<SqlSnippet>
  DeleteSnippet(id: number): Promise<void>
  ListWorkspaces(): Promise<WorkspaceRecord[]>
  SaveWorkspace(w: WorkspaceRecord): Promise<WorkspaceRecord>
  DeleteWorkspace(id: number): Promise<void>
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

export interface PluginLaunchInfo {
  manifest: PluginManifest
  url: string
}

export interface PluginExtensionInfo {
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
export type PipelineStepType = 'select' | 'import_file' | 'export' | 'dml' | 'plsql' | 'condition' | 'manual_commit'

export interface ImportColumnMap {
  sourceIndex: number
  sourceName: string
  targetColumn: string
  dataType: 'VARCHAR2' | 'NUMBER' | 'DATE'
  sqlExpr?: string
  include: boolean
  isKey?: boolean
}

export interface ImportPreviewRequest {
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

export interface ImportBuildRequest {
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

export interface ImportBuildResult {
  targetMode: string
  totalRows: number
  batches?: string[]
  extractedValues?: string
  extractedCount?: number
}

export interface PipelineParam {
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
  exportFormat?: 'xlsx' | 'csv' | 'sql'
  exportDir?: string
  exportTemplate?: string
  sourceStepId?: string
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

export interface PipelineListResult {
  pipelines: PipelineDefinition[]
  warnings?: string[]
}

export interface PipelineUnsafeCheck {
  unsafe: boolean
  reason?: string
}

interface PipelineAPIBindings {
  ListPipelines(): Promise<PipelineListResult>
  SavePipeline(def: PipelineDefinition): Promise<PipelineDefinition>
  DeletePipeline(id: string): Promise<void>
  RenderPipelineSQL(sqlText: string, params: PipelineParam[], values: Record<string, string>): Promise<string>
  ValidateQuickCheckSQL(sqlText: string): Promise<void>
  CheckPipelineUnsafeDML(sqlText: string): Promise<PipelineUnsafeCheck>
  GetDefaultExportDir(): Promise<string>
  PrepareExportPath(tpl: string, exportDir: string, values: Record<string, string>): Promise<string>
  ImportPipelineJSON(): Promise<PipelineDefinition>
  ExportPipelineJSON(def: PipelineDefinition): Promise<string>
  OpenLocalFile(filePath: string): Promise<void>
  OpenPipelinesFolder(): Promise<void>
  GetStarterTemplate(): Promise<PipelineDefinition>
  EvaluateCondition(actual: string, op: string, expected: string): Promise<boolean>
}

interface ImportAPIBindings {
  ChooseImportFile(): Promise<string>
  PreviewImportFile(req: ImportPreviewRequest): Promise<ImportPreviewResult>
  BuildImportBatches(req: ImportBuildRequest): Promise<ImportBuildResult>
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

export interface UpdateApplyResult {
  updatedExe: boolean
  updatedPlugins: boolean
  restartRequired: boolean
  message: string
}

interface UpdaterAPIBindings {
  CheckForUpdate(silent: boolean): Promise<UpdateCheckResult>
  ApplyUpdateAndRestart(): Promise<UpdateApplyResult>
}

interface PluginAPIBindings {
  ListPlugins(): Promise<PluginManifest[]>
  GetPluginURL(pluginId: string): Promise<PluginLaunchInfo>
  OpenPluginsFolder(): Promise<void>
  OpenPluginExtensionsFolder(pluginId: string): Promise<void>
  InstallExtensionFolder(pluginId: string): Promise<PluginExtensionInfo>
}

declare global {
  interface Window {
    go?: {
      app?: {
        ConnectionAPI?: ConnectionAPIBindings
        QueryAPI?: QueryAPIBindings
        BrowserAPI?: BrowserAPIBindings
        ProgramAPI?: ProgramAPIBindings
        TestAPI?: TestAPIBindings
        ToolsAPI?: ToolsAPIBindings
        PluginAPI?: PluginAPIBindings
        PipelineAPI?: PipelineAPIBindings
        ImportAPI?: ImportAPIBindings
        UpdaterAPI?: UpdaterAPIBindings
      }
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

function getTestAPI(): TestAPIBindings {
  const api = window.go?.app?.TestAPI
  if (!api) {
    throw new Error('TestAPI unavailable outside Wails runtime.')
  }
  return api
}

function getToolsAPI(): ToolsAPIBindings {
  const api = window.go?.app?.ToolsAPI
  if (!api) {
    throw new Error('ToolsAPI unavailable outside Wails runtime.')
  }
  return api
}

function getPluginAPI(): PluginAPIBindings {
  const api = window.go?.app?.PluginAPI
  if (!api) {
    throw new Error('PluginAPI unavailable outside Wails runtime.')
  }
  return api
}

function getPipelineAPI(): PipelineAPIBindings {
  const api = window.go?.app?.PipelineAPI
  if (!api) {
    throw new Error('PipelineAPI unavailable outside Wails runtime.')
  }
  return api
}

function getImportAPI(): ImportAPIBindings {
  const api = window.go?.app?.ImportAPI
  if (!api) {
    throw new Error('ImportAPI unavailable outside Wails runtime.')
  }
  return api
}

function getUpdaterAPI(): UpdaterAPIBindings {
  const api = window.go?.app?.UpdaterAPI
  if (!api) {
    throw new Error('UpdaterAPI unavailable outside Wails runtime.')
  }
  return api
}

export const isWailsRuntime = (): boolean => Boolean(window.go?.app?.ConnectionAPI)

export const azurApi = {
  getAppInfo: (): Promise<AppInfo> => getConnAPI().GetAppInfo(),
  getMemoryUsage: (): Promise<MemoryUsage> => getConnAPI().GetMemoryUsage(),
  getSettings: (): Promise<AppSettings> => getConnAPI().GetSettings(),
  saveSettings: (s: AppSettings): Promise<AppSettings> => getConnAPI().SaveSettings(s),
  resetSettings: (): Promise<AppSettings> => getConnAPI().ResetSettings(),
  chooseDirectory: (title: string): Promise<string> => getConnAPI().ChooseDirectory(title),
  discoverTNS: (customPath = ''): Promise<TNSDiscovery> => getConnAPI().DiscoverTNS(customPath),
  listTNSEntries: (filePath: string): Promise<TNSEntry[]> => getConnAPI().ListTNSEntries(filePath),
  chooseTNSFile: (): Promise<TNSDiscovery> => getConnAPI().ChooseTNSFile(),
  autoDetectTNS: (): Promise<TNSDiscovery> => getConnAPI().AutoDetectTNS(),
  listFolders: (): Promise<Folder[]> => getConnAPI().ListFolders(),
  saveFolder: (f: Folder): Promise<Folder> => getConnAPI().SaveFolder(f),
  deleteFolder: (id: number): Promise<void> => getConnAPI().DeleteFolder(id),
  reorderFolders: (orderedIds: number[]): Promise<void> => getConnAPI().ReorderFolders(orderedIds),
  listConnections: (): Promise<ConnectionProfile[]> => getConnAPI().ListConnections(),
  saveConnection: (p: ConnectionProfile): Promise<ConnectionProfile> => getConnAPI().SaveConnection(p),
  deleteConnection: (id: number): Promise<void> => getConnAPI().DeleteConnection(id),
  reorderConnections: (folderId: number | null, orderedIds: number[]): Promise<void> =>
    getConnAPI().ReorderConnections(folderId, orderedIds),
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
  setDirtyEditorCount: (n: number): Promise<void> => getConnAPI().SetDirtyEditorCount(n),
  addRecentFile: (path: string): Promise<string[]> => getConnAPI().AddRecentFile(path),
  clearRecentFiles: (): Promise<string[]> => getConnAPI().ClearRecentFiles(),
  logClientEvent: (level: string, source: string, message: string, detail = ''): Promise<void> =>
    getConnAPI().LogClientEvent(level, source, message, detail),
  getLogFilePath: (): Promise<string> => getConnAPI().GetLogFilePath(),
  openLogFile: (): Promise<void> => getConnAPI().OpenLogFile(),
  openLogFolder: (): Promise<void> => getConnAPI().OpenLogFolder(),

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
  resolveObject: (tabId: string, owner: string, name: string): Promise<ObjectItem> =>
    getBrowserAPI().ResolveObject(tabId, owner, name),
  getTableComment: (tabId: string, owner: string, tableName: string): Promise<string> =>
    getBrowserAPI().GetTableComment(tabId, owner, tableName),
  executeDDLStatements: (tabId: string, statements: string[]): Promise<string[]> =>
    getBrowserAPI().ExecuteDDLStatements(tabId, statements),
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
  openFile: (): Promise<OpenedFileResult> => getProgramAPI().OpenFile(),
  openFileByPath: (filePath: string): Promise<OpenedFileResult> => getProgramAPI().OpenFileByPath(filePath),
  saveProgramFile: (src: ProgramSource, saveAs: boolean): Promise<string> =>
    getProgramAPI().SaveProgramFile(src, saveAs),
  saveTextFile: (filePath: string, defaultName: string, content: string, saveAs: boolean): Promise<string> =>
    getProgramAPI().SaveTextFile(filePath, defaultName, content, saveAs),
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
  invalidateColumnCache: (profileKey: string, owner = '', tableName = ''): Promise<void> =>
    getProgramAPI().InvalidateColumnCache(profileKey, owner, tableName),
  getPackageMembers: (tabId: string, profileKey: string, owner: string, pkgName: string): Promise<PackageMemberHint[]> =>
    getProgramAPI().GetPackageMembers(tabId, profileKey, owner, pkgName),

  // TestAPI & Explain Plan
  extractBinds: (script: string): Promise<string[]> => getTestAPI().ExtractBinds(script),
  generateTestScript: (
    tabId: string,
    owner: string,
    packageName: string,
    objectName: string,
    overload = ''
  ): Promise<GeneratedTestScript> => getTestAPI().GenerateTestScript(tabId, owner, packageName, objectName, overload),
  executeTest: (req: TestExecuteRequest): Promise<TestExecuteResponse> => getTestAPI().ExecuteTest(req),
  cancelTestTab: (tabId: string): Promise<void> => getTestAPI().CancelTestTab(tabId),
  loadBindValues: (scriptKey: string): Promise<BindValueRecord[]> => getTestAPI().LoadBindValues(scriptKey),
  explainPlan: (tabId: string, sqlText: string): Promise<ExplainPlanResult> => getTestAPI().ExplainPlan(tabId, sqlText),
  savePlanSnapshot: (name: string, sqlText: string, plan: ExplainPlanResult): Promise<PlanSnapshotRecord> =>
    getTestAPI().SavePlanSnapshot(name, sqlText, plan),
  listPlanSnapshots: (): Promise<PlanSnapshotRecord[]> => getTestAPI().ListPlanSnapshots(),
  deletePlanSnapshot: (id: number): Promise<void> => getTestAPI().DeletePlanSnapshot(id),

  // ToolsAPI (Search, Monitor, Recovery, History FTS5, Snippets, Workspaces)
  startQuickSearch: (req: QuickSearchRequest): Promise<QuickSearchSummary> => getToolsAPI().StartQuickSearch(req),
  cancelQuickSearch: (searchId: string): Promise<void> => getToolsAPI().CancelQuickSearch(searchId),
  listSearchPresets: (): Promise<SearchPreset[]> => getToolsAPI().ListSearchPresets(),
  saveSearchPreset: (p: SearchPreset): Promise<SearchPreset> => getToolsAPI().SaveSearchPreset(p),
  deleteSearchPreset: (id: number): Promise<void> => getToolsAPI().DeleteSearchPreset(id),
  listOracleSessions: (tabId: string, userFilter: string, machineFilter: string, statusFilter: string): Promise<MonitorSessionsResponse> =>
    getToolsAPI().ListOracleSessions(tabId, userFilter, machineFilter, statusFilter),
  listOracleLocks: (tabId: string): Promise<MonitorLocksResponse> => getToolsAPI().ListOracleLocks(tabId),
  killOracleSession: (tabId: string, sid: number, serial: number, immediate: boolean): Promise<void> =>
    getToolsAPI().KillOracleSession(tabId, sid, serial, immediate),
  saveRecoverySnapshot: (tabs: RecoveryTab[]): Promise<void> => getToolsAPI().SaveRecoverySnapshot(tabs),
  loadRecoverySnapshot: (): Promise<RecoveryTab[]> => getToolsAPI().LoadRecoverySnapshot(),
  clearRecoverySnapshot: (): Promise<void> => getToolsAPI().ClearRecoverySnapshot(),
  searchQueryHistory: (query: string, limit = 200): Promise<QueryHistoryEntry[]> =>
    getToolsAPI().SearchQueryHistory(query, limit),
  deleteHistoryEntry: (id: number): Promise<void> => getToolsAPI().DeleteHistoryEntry(id),
  clearQueryHistory: (): Promise<void> => getToolsAPI().ClearQueryHistory(),
  listSnippets: (): Promise<SqlSnippet[]> => getToolsAPI().ListSnippets(),
  saveSnippet: (s: SqlSnippet): Promise<SqlSnippet> => getToolsAPI().SaveSnippet(s),
  deleteSnippet: (id: number): Promise<void> => getToolsAPI().DeleteSnippet(id),
  listWorkspaces: (): Promise<WorkspaceRecord[]> => getToolsAPI().ListWorkspaces(),
  saveWorkspace: (w: WorkspaceRecord): Promise<WorkspaceRecord> => getToolsAPI().SaveWorkspace(w),
  deleteWorkspace: (id: number): Promise<void> => getToolsAPI().DeleteWorkspace(id),

  // PluginAPI
  listPlugins: (): Promise<PluginManifest[]> => getPluginAPI().ListPlugins(),
  getPluginURL: (pluginId: string): Promise<PluginLaunchInfo> => getPluginAPI().GetPluginURL(pluginId),
  openPluginsFolder: (): Promise<void> => getPluginAPI().OpenPluginsFolder(),
  openPluginExtensionsFolder: (pluginId: string): Promise<void> =>
    getPluginAPI().OpenPluginExtensionsFolder(pluginId),
  installExtensionFolder: (pluginId: string): Promise<PluginExtensionInfo> =>
    getPluginAPI().InstallExtensionFolder(pluginId),

  // PipelineAPI (isolated JSON-backed Task Pipeline runbooks)
  listPipelines: (): Promise<PipelineListResult> => getPipelineAPI().ListPipelines(),
  savePipeline: (def: PipelineDefinition): Promise<PipelineDefinition> => getPipelineAPI().SavePipeline(def),
  deletePipeline: (id: string): Promise<void> => getPipelineAPI().DeletePipeline(id),
  renderPipelineSQL: (sqlText: string, params: PipelineParam[], values: Record<string, string>): Promise<string> =>
    getPipelineAPI().RenderPipelineSQL(sqlText, params, values),
  validateQuickCheckSQL: (sqlText: string): Promise<void> => getPipelineAPI().ValidateQuickCheckSQL(sqlText),
  checkPipelineUnsafeDML: (sqlText: string): Promise<PipelineUnsafeCheck> =>
    getPipelineAPI().CheckPipelineUnsafeDML(sqlText),
  getDefaultExportDir: (): Promise<string> => getPipelineAPI().GetDefaultExportDir(),
  prepareExportPath: (tpl: string, exportDir: string, values: Record<string, string>): Promise<string> =>
    getPipelineAPI().PrepareExportPath(tpl, exportDir, values),
  importPipelineJSON: (): Promise<PipelineDefinition> => getPipelineAPI().ImportPipelineJSON(),
  exportPipelineJSON: (def: PipelineDefinition): Promise<string> => getPipelineAPI().ExportPipelineJSON(def),
  openLocalFile: (filePath: string): Promise<void> => getPipelineAPI().OpenLocalFile(filePath),
  openPipelinesFolder: (): Promise<void> => getPipelineAPI().OpenPipelinesFolder(),
  getStarterTemplate: (): Promise<PipelineDefinition> => getPipelineAPI().GetStarterTemplate(),
  evaluateCondition: (actual: string, op: string, expected: string): Promise<boolean> =>
    getPipelineAPI().EvaluateCondition(actual, op, expected),

  // Standalone ImportAPI (Excel / CSV Text Importer)
  chooseImportFile: (): Promise<string> => getImportAPI().ChooseImportFile(),
  previewImportFile: (req: ImportPreviewRequest): Promise<ImportPreviewResult> =>
    getImportAPI().PreviewImportFile(req),
  buildImportBatches: (req: ImportBuildRequest): Promise<ImportBuildResult> =>
    getImportAPI().BuildImportBatches(req),

  // Local Update Channel (UpdaterAPI)
  checkForUpdate: (silent: boolean): Promise<UpdateCheckResult> => getUpdaterAPI().CheckForUpdate(silent),
  applyUpdateAndRestart: (): Promise<UpdateApplyResult> => getUpdaterAPI().ApplyUpdateAndRestart(),

  onEvent: (name: string, cb: (...args: unknown[]) => void): (() => void) => {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn(name, cb)
    }
    return () => {}
  }
}
