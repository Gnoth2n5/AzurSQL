# Implementation Plan: AzurSQL — Ứng Dụng Desktop Oracle IDE Độc Lập (Go + Wails v2)

## 1. Tổng Quan Mục Tiêu & Quyết Định Kiến Trúc (ADR)

Mục tiêu của kế hoạch này là xây dựng **AzurSQL** — một **ứng dụng Desktop Windows x64 độc lập, hoàn chỉnh** (không phải bản MVP tạm thời), tái tạo đầy đủ trải nghiệm làm việc, mật độ giao diện gọn gàng và cơ chế thực thi đặc trưng của **PL/SQL Developer**, đồng thời khắc phục triệt để các điểm yếu của phần mềm gốc:

- **Triệt tiêu lỗi bộ nhớ & sập app khi rớt mạng (`ORA-03114` / Access Violation):** Tách biệt hoàn toàn goroutine kết nối Oracle DB khỏi luồng giao diện, kết hợp cơ chế Heartbeat Keep-Alive và Auto-Reconnect an toàn theo từng tab.
- **Không bản quyền thương mại, không cần cài Oracle Instant Client (`oci.dll`) hay quyền Admin:** Dùng 100% thư viện **Pure-Go** (`go-ora/v2` + `modernc.org/sqlite` + `Wails v2` WebView2) để đóng gói thành bản **Windows x64 Portable** (`AzurSQL.exe` + thư mục `data/` nằm ngay cạnh file chạy), cross-build trực tiếp từ WSL2 với `CGO_ENABLED=0`.

### Bảng Quyết Định Kiến Trúc & Đánh Giá `laravel/go` + `Wails`

| Hạng mục | Quyết định đã chốt | Lý do kỹ thuật & Kết quả review |
|---|---|---|
| **Backend & IPC** | **Wails v2 (`v2.17.3`) + Pure Go Services** (tổ chức thư mục theo tầng kiểu Laravel: `internal/app`, `internal/services`, `internal/oracle`, `internal/storage`), dùng **Wails Bindings + Events** | Đã review trực tiếp **`laravel/go`** (`github.com/laravel/go-framework`, MIT): dự án mới ra bản beta sớm (`v0.1.0` ngày 02/12/2026, hiện ~`v0.3.0`), yêu cầu **Go 1.27+**, API còn thay đổi trước 1.0, và bản chất thiết kế cho HTTP stateless. Tuy gắn được `http.Handler` vào `AssetServer.Middleware` của Wails v2, nhưng Oracle IDE là **stateful desktop app** (session mở dài hạn từng tab, streaming cursor phân trang, transaction `F10`/`Shift+F10`, hủy query theo `context`, `DBMS_OUTPUT`). Chọn Pure Go Services + Wails Bindings chạy trên **`go 1.26.0`**, auto-sinh TypeScript types, độ trễ IPC thấp và 0 rủi ro beta. |
| **Oracle Driver** | **`github.com/sijms/go-ora/v2`** + **Parser `tnsnames.ora` nội bộ** (`go_ora.BuildJDBC(...)`), bọc sau interface `OracleDriver` | 100% Pure-Go Oracle Thin (hỗ trợ Oracle 10.2+), khớp trực tiếp với hạ tầng đang dùng `ojdbc6.jar` + `tnsnames.ora`, không cần `oci.dll`/Instant Client, tránh rò rỉ bộ nhớ C-heap. Có **cổng kiểm định sớm tại Milestone 1.2** để test trực tiếp với DB thật. |
| **Frontend Stack** | **Vue 3 + TypeScript + Pinia + Vite + Monaco Editor + Custom Virtual Data Grid** | Dễ kiểm soát từng pixel cho bố cục compact mật độ cao (font 11–12px chuẩn PL/SQL Developer 14), ảo hóa bảng dữ liệu 100k+ dòng mượt trên WebView2. |
| **Lưu trữ & Bảo mật** | **Windows x64 Portable** (`AzurSQL.exe` + `data/azursql.db` bằng **`modernc.org/sqlite`** Pure-Go) + **Windows DPAPI** (`crypt32.dll` `CryptProtectData`/`CryptUnprotectData`, fallback AES-256-GCM trên Linux khi chạy test) | Toàn bộ stack **Zero-CGO (`CGO_ENABLED=0`)** → cross-build trực tiếp ra `.exe` Windows 64-bit từ WSL2 (`GOOS=windows GOARCH=amd64`). Mật khẩu DB mã hóa an toàn theo tài khoản Windows, toàn bộ cấu hình/lịch sử/recovery gói gọn trong `data/`. |
| **Thư mục mã nguồn** | `/home/v25050017/project/other/PL_SQL_Developer/AzurSQL/` | Dự án độc lập, tách biệt hoàn toàn với các DLL plugin cũ. |

> [!WARNING]
> **Cổng kiểm định sớm bắt buộc (Early Risk Gate — Goal 1 / Milestone 1.2):**
> Vì môi trường thực tế đang dùng `ojdbc6.jar` (thường gắn với Oracle 11g hoặc cấu hình `SQLNET.ALLOWED_LOGON_VERSION` đời cũ), **Milestone 1.2** bắt buộc chạy công cụ CLI `cmd/oracle-smoke` bằng `go-ora/v2` kết nối vào DB thật của bạn (kiểm tra đăng nhập, `SID`/`SERVICE_NAME` từ `tnsnames.ora`, tiếng Việt/UTF-8, `DBMS_OUTPUT`, `SYS_REFCURSOR`, `ROWID`, `CLOB`, hủy query) **trước khi bắt đầu xây Goal 2**.

---

## 2. Sơ Đồ Kiến Trúc & Cấu Trúc Thư Mục

### Sơ đồ Kiến trúc Tổng Thể

```mermaid
flowchart TD
    subgraph UI["Frontend (Wails WebView2 - Vue 3 + TS + Pinia)"]
        Shell["IDE Shell (Tabs, Window List, Splitters, Shortcuts)"]
        BrowserUI["Object Browser Tree"]
        SQLUI["SQL Window (Monaco + Virtual Data Grid + LOB Viewer)"]
        ProgUI["Program Window (Spec/Body + Error Gutter + Diff)"]
        TestUI["Test Window (Binds + REFCURSOR Grid + DBMS_OUTPUT)"]
        PlanUI["Explain Plan Tree (F5)"]
        ToolsUI["Power Tools (Quick Data Search + Session Monitor)"]
    end

    subgraph IPC["Wails v2 IPC Layer (Zero-HTTP Overhead)"]
        Bindings["Typed Go-to-TS Bindings"]
        Events["Async Event Bus (Progress, Output, Reconnect)"]
    end

    subgraph Core["Go Backend Services (Pure Go, CGO_ENABLED=0)"]
        ConnSvc["ConnectionService + TNS Parser"]
        SessMgr["Stateful SessionManager (Single/Dual/Multi + KeepAlive)"]
        QuerySvc["QueryExecutor (Streaming Cursor + Cancel + Inline DML)"]
        SqlParse["SQL/PLSQL Lexer & F8 Splitter"]
        ProgSvc["ProgramCompiler (ALL_SOURCE, ALL_ERRORS, Metadata Cache)"]
        TestSvc["TestRunner (Binds, REFCURSOR, DBMS_OUTPUT, ExplainPlan)"]
        SearchSvc["Parallel QuickSearch Worker Pool"]
        MonitorSvc["SessionMonitor (V$SESSION / Locks)"]
    end

    subgraph Infra["Infrastructure & Portable Storage"]
        GoOra["go-ora/v2 (Oracle Thin Protocol)"]
        SQLite["modernc.org/sqlite (data/azursql.db)"]
        DPAPI["Windows DPAPI (crypt32.dll)"]
        Recovery["Auto-Recovery & Workspace Store"]
    end

    UI <--> IPC
    IPC <--> Core
    ConnSvc --> DPAPI
    ConnSvc --> SQLite
    SessMgr --> GoOra
    QuerySvc --> SessMgr
    QuerySvc --> SqlParse
    ProgSvc --> SessMgr
    TestSvc --> SessMgr
    SearchSvc --> SessMgr
    MonitorSvc --> SessMgr
    Recovery --> SQLite
```

### Cấu Trúc Thư Mục Dự Án (`AzurSQL/`)

```text
/home/v25050017/project/other/PL_SQL_Developer/AzurSQL/
├── PLAN.md                          # Bản kế hoạch chi tiết & theo dõi tiến độ
├── main.go                          # Wails entry point, portable path resolver, service wiring
├── wails.json                       # Cấu hình Wails v2
├── go.mod / go.sum
├── Makefile                         # Targets: dev, test, build-win, smoke-oracle
├── build/
│   ├── windows/                     # Icon (.ico), High-DPI manifest, version info
│   └── bin/AzurSQL.exe              # Kết quả cross-build Windows x64 Portable
├── cmd/
│   ├── oracle-smoke/main.go         # CLI kiểm định go-ora/v2 với DB thật (Goal 1 Gate)
│   ├── gen-winres/main.go           # Sinh icon .ico, manifest High-DPI & version info Windows
│   └── update-server/main.go        # Kênh HTTP IPv4 update local từ WSL2
├── plugins/                         # Folder Plug-Ins (vd: mini-web/)
├── internal/
│   ├── app/                         # Wails bound facade structs (ConnectionAPI, QueryAPI, BrowserAPI, ProgramAPI, TestAPI, ToolsAPI, PluginAPI, PipelineAPI, ImportAPI, UpdaterAPI)
│   ├── applog/                      # Logger file hàng ngày + che thông tin nhạy cảm
│   ├── config/                      # Phân giải thư mục data/ portable, app settings, keybindings
│   ├── crypto/                      # Windows DPAPI (dpapi_windows.go) + AES-GCM fallback (dpapi_other.go)
│   ├── importer/                    # Engine nhập Excel/CSV độc lập (preview, batch, cancel, log)
│   ├── pipeline/                    # Engine & JSON store cho Task Pipeline Runbook
│   ├── pluginhost/                  # HTTP host & proxy cho folder plug-ins (AdBlock, extensions)
│   ├── sysmem/                      # Đo RAM Private Working Set của App + cây WebView2
│   ├── updater/                     # Client tự cập nhật an toàn (SHA-256, per-file plugin sync)
│   ├── storage/                     # modernc.org/sqlite, schema migrations, repositories
│   │   ├── migrations/              # SQLite schema (connections, history_fts, workspaces, recovery)
│   │   └── repos/                   # ConnectionRepo, HistoryRepo, RecoveryRepo, SnippetRepo
│   ├── oracle/                      # Tầng kết nối & trừu tượng Oracle
│   │   ├── driver.go                # OracleDriver & Session interfaces
│   │   ├── goora_driver.go          # Adapter go-ora/v2
│   │   ├── tns/parser.go            # Parser tnsnames.ora (SID/SERVICE_NAME/ADDRESS_LIST)
│   │   └── session_manager.go       # Single/Dual/Multi Session, Pinning, KeepAlive, AutoReconnect
│   ├── sqlparse/                    # Oracle Lexer, F8 Splitter, Bind Extractor
│   └── services/                    # Nghiệp vụ độc lập theo từng Goal
│       ├── browser_service.go       # Object Browser & DBMS_METADATA
│       ├── query_service.go         # Cursor pagination, Cancel, Inline ROWID DML, Export XLSX/CSV/SQL
│       ├── program_service.go       # Load/Compile ALL_SOURCE + ALL_ERRORS + Diff + Code Assistant
│       ├── test_service.go          # Anonymous block binds, SYS_REFCURSOR, DBMS_OUTPUT
│       ├── plan_service.go          # EXPLAIN PLAN + PLAN_TABLE / DBMS_XPLAN tree builder
│       ├── search_service.go        # Quick Schema-wide Data Search (goroutine worker pool)
│       └── monitor_service.go       # V$SESSION / Locks monitor
└── frontend/                        # Vue 3 + TypeScript + Pinia + Vite + Monaco
    └── src/
        ├── api/azursql.ts           # Typed wrapper dùng helper generic callAPI<T>
        ├── stores/                  # connectionStore, workspaceStore, browserStore, programStore, testStore, toolsStore, pipelineStore, importStore, toastStore, dialogStore
        ├── components/
        │   ├── shell/               # TopNavigation, AppIcon, ObjectBrowser, SettingsModal, AppDialogModal, ToastHost
        │   ├── connection/          # ConnectionTree, LogonModal
        │   ├── editor/              # MonacoSqlEditor, MonacoDiffViewer, codeAssistant, sqlFormatter, sqlInHelper
        │   ├── grid/                # VirtualDataGrid, LobModal
        │   └── windows/             # SqlWindow, ProgramWindow, TestWindow, PlanWindow, DiffWindow, TableInspectorWindow, ImportDataModal, TaskPipelineWindow, QuickSearchWindow, SessionMonitorWindow
        └── styles/                  # theme.css (Azur Teal Light & Deep Night + unified modal scale)
```

---

## 3. Lộ Trình 6 Goal Độc Lập (Chi Tiết Từng Milestone & Phase)

Mỗi **Goal** có đầu ra chạy thật (`AzurSQL.exe`) và tiêu chí nghiệm thu độc lập.

---

### GOAL 1: Nền Tảng App Portable, Lớp Kết Nối Oracle (`go-ora/v2`) & Connection Manager
**Đầu ra độc lập (Definition of Done):** Cross-build thành công `AzurSQL.exe` từ WSL2 (`CGO_ENABLED=0`), đọc được `tnsnames.ora`, lưu & mã hóa credential bằng DPAPI vào `data/azursql.db`, chứng minh kết nối ổn định với DB thật và quản lý Single/Dual/Multi Session không crash khi mất mạng.

- [x] **Milestone 1.1: Khởi tạo Project, Cross-Build Pipeline & Portable Storage**
  - [x] **Phase 1.1.1 — Wails v2 + Vue 3 Scaffold:** Khởi tạo dự án `AzurSQL` với Wails v2 (`v2.17.3`) + Vue 3 TypeScript + Pinia + Vite; thiết lập `Makefile` cho `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` build ra `build/bin/AzurSQL.exe` trực tiếp trong WSL2.
  - [x] **Phase 1.1.2 — Portable Path & SQLite (`modernc.org/sqlite`):** Tạo `internal/config/paths.go` phân giải thư mục `data/` cạnh file thực thi (`os.Executable()`), khởi tạo `data/azursql.db` với schema migration cho `connections`, `connection_folders`, `settings`.
  - [x] **Phase 1.1.3 — Credential Encryption:** Triển khai `internal/crypto` dùng Windows DPAPI (`CryptProtectData` / `CryptUnprotectData` qua `syscall.NewLazyDLL("crypt32.dll")`) trên Windows và AES-256-GCM fallback trên Linux để chạy `go test` trong WSL2.
- [x] **Milestone 1.2: Parser `tnsnames.ora` & Live Oracle Smoke-Test Gate *(Cổng kiểm định bắt buộc)***
  - [x] **Phase 1.2.1 — TNS Parser (`internal/oracle/tns/parser.go`):** Đọc `tnsnames.ora` hỗ trợ nhiều dòng, lồng ngoặc `(...)`, comment `#`, multi-alias (`A, B = ...`), trích xuất `HOST`/`PORT`/`SID`/`SERVICE_NAME`/`ADDRESS_LIST` và giữ nguyên khối `(DESCRIPTION=...)`. Tự quét `%TNS_ADMIN%`, `%ORACLE_HOME%\network\admin`, hoặc file người dùng chọn.
  - [x] **Phase 1.2.2 — `go-ora/v2` Driver Adapter (`internal/oracle/`):** Bọc `go-ora/v2` sau interface `OracleDriver`, dùng `go_ora.BuildJDBC(user, pass, tnsBlock, opts)` cho TNS alias và `go_ora.BuildUrl(...)` cho Direct EZConnect, hỗ trợ `NORMAL` / `SYSDBA` / `SYSOPER`, timeout, UTF-8/NLS.
  - [x] **Phase 1.2.3 — Live Smoke-Test CLI (`cmd/oracle-smoke`):** Kiểm định thực tế với DB thật của bạn: login, `SELECT SYSDATE, USER FROM DUAL`, tiếng Việt/UTF-8, `DBMS_OUTPUT`, `SYS_REFCURSOR`, `ROWID`, `CLOB`, và hủy query bằng `context.WithCancel`. *(Đã PASS 6/6 checks trên DB `WVN_LMS_QAS`.)*
- [x] **Milestone 1.3: Stateful Session Manager (Chống Crash & Rớt Mạng)**
  - [x] **Phase 1.3.1 — Session Modes:** Hỗ trợ 3 chế độ chuẩn PL/SQL Dev: `Multi Session` (1 session riêng cho mỗi tab — mặc định), `Dual Session` (1 session cho Browser/Metadata + 1 session dùng chung cho SQL/Test), `Single Session`.
  - [x] **Phase 1.3.2 — Transaction State Tracking:** Thiết lập `AutoCommit = false` mặc định, theo dõi trạng thái *Dirty Transaction* (có DML chưa commit) từng tab để điều khiển nút `Commit (F10)` / `Rollback (Shift+F10)` và cảnh báo trước khi đóng tab.
  - [x] **Phase 1.3.3 — Keep-Alive & Safe Auto-Reconnect:** Background heartbeat nhẹ (tùy chỉnh chu kỳ, chỉ chạy khi session rảnh & không nằm trong transaction đang mở) + bắt lỗi mất kết nối (`ORA-03113`, `ORA-03114`, `ORA-03135`, EOF/broken pipe) phát sự kiện `session:disconnected` để Reconnect an toàn 1 click mà **không bao giờ sập app**.
- [x] **Milestone 1.4: Connection Manager UI**
  - [x] **Phase 1.4.1 — Logon & Saved Connections UI:** Hộp thoại Logon kiểu PL/SQL Dev (Username, Password, Database dropdown từ `tnsnames.ora` hoặc Direct, Connect As, Save Password, Test Connection) + Cây Connections theo folder + **gắn màu phân biệt môi trường** (`DEV` xanh lá, `QAS` vàng/cam, `PRD` đỏ cảnh báo).
  - [x] **Phase 1.4.2 — Multi-Connection & Tab Pinning:** Cho phép mở nhiều kết nối đồng thời và đổi/ghim kết nối riêng cho từng cửa sổ con (*Window Connection Pinning*) giống PL/SQL Developer 14.

---

### GOAL 2: Khung IDE Compact, Object Browser & SQL Window Đầy Đủ
**Đầu ra độc lập (Definition of Done):** Sử dụng **AzurSQL** thay thế trọn vẹn công việc truy vấn, xem/sửa dữ liệu, xuất file và duyệt đối tượng DB hàng ngày thay cho SQL Window & Object Browser của PL/SQL Developer.

- [x] **Milestone 2.1: Khung Giao Diện IDE Compact & Phím Tắt Chuẩn**
  - [x] **Phase 2.1.1 — Workspace Shell:** Xây dựng giao diện compact (font 11–12px): Top Ribbon/Toolbar gọn, Resizable Left Sidebar (`Object Browser` + `Window List`), khu vực MDI Tabs trung tâm, Bottom Status Bar (Connection, Session ID, Tx Status, Elapsed time, Row count, Cursor Ln/Col).
  - [x] **Phase 2.1.2 — Global Shortcut Engine:** Hệ thống phím tắt tương thích PL/SQL Dev: `F8` Execute, `Shift+Esc` Break, `F5` Explain Plan, `F10` Commit, `Shift+F10` Rollback, `Ctrl+Tab` chuyển tab, `Ctrl+N` mở SQL Window mới.
- [x] **Milestone 2.2: Oracle SQL/PLSQL Lexical Splitter (`internal/sqlparse`)**
  - [x] **Phase 2.2.1 — Oracle Lexer:** Tokenizer xử lý đầy đủ `'a''b'`, alternative quoting `q'[...]'` / `q'(...)'` / `q'{...}'`, line comment `--`, block comment `/* ... */`, double-quoted identifier `"COL"`.
  - [x] **Phase 2.2.2 — Statement & Block Splitter (`F8` Auto-Select):** Phân tách chính xác nhiều câu SQL + khối PL/SQL lồng nhau (`DECLARE`/`BEGIN ... END;`, `CREATE [OR REPLACE] ... END;`, dấu `/` độc lập dòng). Nhận `(line, col)` của con trỏ → cắt đúng 1 statement đang trỏ (hoặc chạy toàn bộ vùng bôi đen nếu đang chọn text).
- [x] **Milestone 2.3: Streaming Query Executor & Custom Virtual Data Grid**
  - [x] **Phase 2.3.1 — Lazy Streaming Cursor Engine:** Giữ `*sql.Rows` cursor gắn với `tabID` (bảo vệ bằng mutex + dọn sạch khi đóng tab/chạy câu mới), chỉ fetch trang đầu (mặc định 100 dòng) kèm metadata cột. Hỗ trợ `FetchNextPage(tabID, n)`, `FetchAll(tabID)` (có giới hạn bảo vệ RAM + progress event), `CancelQuery(tabID)` (`Break`).
  - [x] **Phase 2.3.2 — Multi-Result Support:** Khi chạy nhiều câu SQL cùng lúc, tự sinh các sub-tab `Result 1`, `Result 2`, ... kèm tab `Output / Statistics` hiển thị số dòng ảnh hưởng & thời gian chạy từng câu.
  - [x] **Phase 2.3.3 — Custom Virtual Data Grid & LOB Viewer:** Ảo hóa hàng + cột (mượt 100,000+ dòng trên WebView2): chọn cell/range/column/row, copy Tab-delimited dán thẳng Excel, copy kèm header, lọc nhanh trên lưới (client-side filter), hiển thị `{NULL}` nhạt, và **LOB Modal** xem/sửa `CLOB`/`NCLOB`/`XML`/`JSON` (có format JSON/XML) hoặc tải `BLOB`.
- [x] **Milestone 2.4: Inline Data Editing (`FOR UPDATE` / `ROWID`) & Data Export**
  - [x] **Phase 2.4.1 — ROWID-Backed Inline Editor:** Tự nhận diện truy vấn có `ROWID` hoặc `FOR UPDATE` (hoặc mở từ *Edit Data*), nút ổ khóa `Edit` bật chế độ sửa ô, thêm dòng (`+`), xóa dòng (`-`), đánh dấu ô thay đổi, bấm `Post (✓)` chạy DML parameterized (`UPDATE/INSERT/DELETE WHERE ROWID = :rid`) nằm trong transaction hiện tại để người dùng chủ động `F10` Commit / `Shift+F10` Rollback.
  - [x] **Phase 2.4.2 — Export Engine:** Xuất kết quả (trang hiện tại hoặc streaming toàn cursor trực tiếp từ Go) ra **Excel `.xlsx`** (`github.com/xuri/excelize/v2`), **CSV**, và **SQL `INSERT INTO ...`** (escape chuẩn chuỗi, `TO_DATE`, `NULL`).
- [x] **Milestone 2.5: Object Browser Hoàn Chỉnh**
  - [x] **Phase 2.5.1 — Schema Tree & Filters:** Cây đối tượng lazy-load (`Tables`, `Views`, `Packages`, `Package Bodies`, `Procedures`, `Functions`, `Triggers`, `Types`, `Sequences`, `Synonyms`, `Indexes`, `DB Links`, `Jobs`), chọn Owner (`My Objects` / `All Objects` / schema cụ thể), ô lọc nhanh + Custom Browser Filters & Favorites.
  - [x] **Phase 2.5.2 — Sub-nodes & Context Menu:** Mở rộng Table xem `Columns` (data type, PK/Nullable), `Indexes`, `Constraints`, `Triggers`, `Referenced by`; chuột phải hỗ trợ `Query Data`, `Edit Data`, `Describe`, `View DDL` (`DBMS_METADATA.GET_DDL`), `Recompile`, `Drop` (có xác nhận), và kéo-thả tên bảng/cột vào Editor.

---

### GOAL 3: Program Window, Compiler (`ALL_ERRORS`), Diff & Code Assistant
**Đầu ra độc lập (Definition of Done):** Lập trình PL/SQL hoàn chỉnh (Package Spec/Body, Procedure, Function, Trigger, View) với biên dịch, nhảy dòng lỗi trực tiếp, so sánh Diff giữa 2 môi trường và gợi ý code theo ngữ cảnh.

- [x] **Milestone 3.1: Program Window & Outline Navigator**
  - [x] **Phase 3.1.1 — Multi-Section Program Editor:** Tự động tách **2 tab con `Spec` và `Body`** khi mở Package từ DB (`ALL_SOURCE`) hoặc file `.pck`, hỗ trợ mở/lưu `.spc`, `.bdy`, `.prc`, `.fnc`, `.trg`, `.vw` và quản lý dirty state độc lập.
  - [x] **Phase 3.1.2 — Code Outline Panel:** Quét danh sách `PROCEDURE`, `FUNCTION`, `TYPE`, `CURSOR` trong file hiện tại lên cây Outline bên trái để click nhảy nhanh tới định nghĩa.
- [x] **Milestone 3.2: Compiler Engine & `ALL_ERRORS` Integration**
  - [x] **Phase 3.2.1 — Compile & Error Mapping:** Thực thi `CREATE OR REPLACE ...` (`F8`), ngay sau đó đọc `ALL_ERRORS` theo `(owner, name, type)` lấy danh sách lỗi/cảnh báo `(line, position, text, attribute)`.
  - [x] **Phase 3.2.2 — Monaco Error Squiggles & Jump-to-Error:** Gắn marker đỏ/vàng lên đúng dòng/cột trong Monaco + danh sách lỗi ở đáy (click nhảy đúng dòng/cột và tự chuyển đúng tab Spec hoặc Body).
  - [x] **Phase 3.2.3 — Compile Invalid Objects Tool:** Quét `ALL_OBJECTS WHERE STATUS = 'INVALID'` theo schema và compile lại hàng loạt với tiến trình real-time.
- [x] **Milestone 3.3: Diff / Compare Viewer**
  - [x] **Phase 3.3.1 — Side-by-Side Diff (`Monaco DiffEditor`):** So sánh trực tiếp giữa: (a) 2 file local, (b) bản đang sửa vs bản hiện tại trên DB (`ALL_SOURCE`), (c) cùng 1 Package/Procedure giữa **2 kết nối khác nhau** (ví dụ `QAS` vs `PRD`).
  - [x] **Phase 3.3.2 — Diff Controls:** Tùy chọn Ignore Whitespace / Ignore Case và điều hướng nhanh đến khác biệt kế tiếp/trước đó.
- [x] **Milestone 3.4: Oracle Code Assistant (IntelliSense)**
  - [x] **Phase 3.4.1 — Async Schema Metadata Cache:** Nạp nền bảng, view, synonym, cột (theo bảng đang chạm tới) và thành viên package (`ALL_PROCEDURES`, `ALL_ARGUMENTS`) vào cache RAM/SQLite theo connection, có nút Refresh nhẹ không khóa UI.
  - [x] **Phase 3.4.2 — Context-Aware Monaco Completion Provider:** Gợi ý từ khóa SQL/PLSQL, tên bảng sau `FROM`/`JOIN`, cột theo alias (`FROM ppsfcdata t` → gõ `t.` gợi ý cột kèm data type), và danh sách thủ tục/hàm + signature tham số sau `pkg_name.`.

---

### GOAL 4: Test Window, Bind Variables, `DBMS_OUTPUT` & Explain Plan (`F5`)
**Đầu ra độc lập (Definition of Done):** Chạy thử khối PL/SQL với đầy đủ tham số bind, mở trực tiếp `SYS_REFCURSOR` ra lưới dữ liệu, đọc `DBMS_OUTPUT` và phân tích tối ưu truy vấn qua Explain Plan dạng cây.

- [x] **Milestone 4.1: Test Window & Bind Variable Engine**
  - [x] **Phase 4.1.1 — Auto-Generate Test Script:** Chuột phải vào Procedure/Function trong Object Browser → `Test` tự sinh khối `BEGIN ... END;` kèm khai báo đủ biến bind `:p_xxx` từ `ALL_ARGUMENTS`.
  - [x] **Phase 4.1.2 — Bind Variable Grid & Persistence:** Quét `:name` trong editor (bỏ qua chuỗi/comment/`:NEW`/`:OLD`), hiển thị bảng nhập biến ở đáy (Name, Type: `String`/`Integer`/`Float`/`Date`/`CLOB`/`Cursor`, Direction: `IN`/`OUT`/`IN OUT`, Value) và lưu lại giá trị bind gần nhất để chạy lặp lại nhanh.
- [x] **Milestone 4.2: `SYS_REFCURSOR` Viewer & `DBMS_OUTPUT` Tab**
  - [x] **Phase 4.2.1 — `SYS_REFCURSOR` Output Handling:** Bind tham số `go_ora.RefCursor`, lấy dữ liệu kết quả và hiện nút `(...)` ngay trên dòng biến trong bảng Bind → click mở **Virtual Data Grid** để xem/copy/export.
  - [x] **Phase 4.2.2 — `DBMS_OUTPUT` Capture:** Hỗ trợ bật/tắt `DBMS_OUTPUT` trên cả SQL Window và Test Window (`DBMS_OUTPUT.ENABLE(NULL)` trước khi chạy, đọc vòng lặp `DBMS_OUTPUT.GET_LINES` sau khi chạy) với nút Copy/Clear/Search.
- [x] **Milestone 4.3: Explain Plan Window (`F5`)**
  - [x] **Phase 4.3.1 — Plan Collector (`internal/services/plan_service.go`):** Chạy `EXPLAIN PLAN SET STATEMENT_ID = :id FOR <sql>`, đọc từ `PLAN_TABLE` (fallback qua `DBMS_XPLAN.DISPLAY` nếu thiếu quyền đọc bảng) dựng cây theo `ID`/`PARENT_ID`.
  - [x] **Phase 4.3.2 — Interactive Plan Tree UI:** Tree Table (`Operation`, `Object Name`, `Options`, `Cost`, `Cardinality`, `Bytes`, `CPU Cost`, `Access/Filter Predicates`), highlight cảnh báo `TABLE ACCESS FULL` chi phí cao và cho phép lưu snapshot so sánh 2 Explain Plan.

---

### GOAL 5: Power Tools, Session Monitor & Độ Bền Sản Phẩm
**Đầu ra độc lập (Definition of Done):** Đưa toàn bộ tiện ích thực chiến hiệu năng cao và lớp bảo vệ chống mất dữ liệu thành tính năng native tích hợp sâu trong AzurSQL.

- [x] **Milestone 5.1: Multi-Threaded Quick Data Search (Native Go Edition)**
  - [x] **Phase 5.1.1 — Parallel 1-Pass Search Engine (`internal/services/search_service.go`):** Thuật toán 2 bước tối ưu (`EXISTS` 1-pass + batch `COUNT` 15 cột) chạy song song trên **Go Worker Pool** (`1..8` worker sessions độc lập).
  - [x] **Phase 5.1.2 — Flexible Filter & Interactive UI:** Chọn Owner, Exact/Contains, cấu hình nhóm bảng bỏ qua lưu vĩnh viễn (`Skip *_LOG`, `Skip *TEMP*`, `Skip *_HIS`, danh sách custom patterns), giới hạn `max_rows`, cảnh báo `[SLOW]`, progress + nút `Stop` tức thì, và **double-click kết quả mở ngay SQL Window với câu `SELECT * FROM ... WHERE ...`**.
- [x] **Milestone 5.2: Session Monitor & Locks Tool**
  - [x] **Phase 5.2.1 — Active Sessions & Locks Inspector:** Đọc `V$SESSION`, `V$SQLAREA`, `V$LOCKED_OBJECT` (báo lịch sự khi tài khoản thiếu quyền `V$` mà không văng lỗi thô).
  - [x] **Phase 5.2.2 — Session Actions:** Lọc theo User/Machine/Status (`ACTIVE`/`INACTIVE`), xem full SQL text + Wait Event, tìm Blocking Session, và `Kill Session` (`ALTER SYSTEM KILL SESSION 'sid,serial#' IMMEDIATE`) có xác nhận 2 lớp.
- [x] **Milestone 5.3: Crash Auto-Recovery, Query History (FTS5) & Workspace**
  - [x] **Phase 5.3.1 — Crash Auto-Recovery:** Định kỳ mỗi 20 giây (và khi chuyển tab/chạy SQL) lưu snapshot tất cả tab chưa lưu file vào `recovery_tabs` trong SQLite → khôi phục nguyên trạng khi mở lại sau sự cố.
  - [x] **Phase 5.3.2 — Query History (SQLite FTS5) & Recall (`Ctrl+E`):** Tự lưu mọi SQL đã chạy (nội dung, connection, thời gian chạy, trạng thái), tìm kiếm toàn văn siêu nhanh (`Ctrl+E`) và quản lý **SQL Snippets / Templates**.
  - [x] **Phase 5.3.3 — Workspace & Desktop Save:** Lưu/tải lại toàn bộ tập tab đang mở, layout split và connection gắn với từng tab.

---

### GOAL 6: Hoàn Thiện UI/UX, Kiểm Thử Độ Bền Bộ Nhớ & Đóng Gói Phát Hành Portable
**Đầu ra độc lập (Definition of Done):** Sản phẩm `AzurSQL.exe` Windows x64 Portable hoàn chỉnh, vượt qua kiểm thử chạy dài ngày không rò rỉ bộ nhớ và chạy độc lập trên Windows sạch.

- [x] **Milestone 6.1: UI/UX Polish & Personalization**
  - [x] **Phase 6.1.1 — Themes & Visual Density:** Hoàn thiện 2 theme (Classic Light chuẩn PL/SQL Developer 14 + Low-Profile Grayscale/Dark dịu mắt cho ca đêm), tùy chỉnh font Editor/Grid, cỡ chữ, định dạng Date/Number.
  - [x] **Phase 6.1.2 — Desktop Polish:** Recent Files, kéo-thả `.sql`/`.pck` từ Windows Explorer vào app, cảnh báo *Unsaved Changes* & *Uncommitted Transactions* khi thoát.
- [x] **Milestone 6.2: Performance, Memory & Resilience Hardening**
  - [x] **Phase 6.2.1 — Soak & Network-Drop Testing:** Kiểm thử chạy liên tục với các ca: rớt mạng đột ngột, DB restart giữa phiên, idle quá timeout, bấm `Break` liên tục trên query lớn → 0 panic, 0 goroutine leak.
  - [x] **Phase 6.2.2 — Memory Profiling (`pprof` & WebView2 Heap):** Đo lường bộ nhớ khi mở 20+ tab, fetch 100,000+ dòng, export XLSX lớn và đóng tab (xác nhận GC thu hồi đúng, cursor đóng sạch).
- [x] **Milestone 6.3: Standalone Portable Release Packaging**
  - [x] **Phase 6.3.1 — Windows Binary Metadata & Packaging:** Gắn Application Icon (`.ico`), Windows High-DPI manifest, version info, build release stripped (`-ldflags="-s -w"`), đóng gói thư mục `AzurSQL-win64-portable/` chứa `AzurSQL.exe` + tự tạo `data/` ở lần chạy đầu.
  - [x] **Phase 6.3.2 — Clean-Machine Acceptance Check:** Copy thư mục portable sang Windows chạy độc lập (không cần WSL chạy nền, không cần Go/Node/Oracle Client), nghiệm thu toàn bộ checklist 6 Goal và tạo `walkthrough.md`. *(Toàn bộ automated gates trong WSL2 & đóng gói portable đã pass; sẵn sàng chạy manual check trên Windows GUI theo walkthrough.md.)*

---

### GOAL 7: Nâng Cấp UI/UX Chuẩn PL/SQL Dev 14, Bảng Màu Azur Teal & Responsive Polish (`v1.1.0`)
**Đầu ra độc lập (Definition of Done):** Loại bỏ hoàn toàn tình trạng chói trắng-trên-trắng, gãy chữ/vỡ layout trên thanh navbar khi cửa sổ hẹp, và tái cấu trúc thanh điều hướng thành Menu Bar + Action Toolbar chuẩn PL/SQL Developer 14 với bảng màu `#11769C` (Primary), `#1F3033` (Sidebar/Chrome tối), `#8CC63E` (Accent), `#F0F2F5` (Background), `#FFFFFF` (Surface).

- [x] **Milestone 7.1: Azur Teal Palette & Anti-Glare Theme System**
  - [x] **Phase 7.1.1 — Color System & Global Controls:** Chuẩn hóa biến CSS trong `theme.css` theo bộ `#11769C` / `#1F3033` / `#8CC63E` / `#F0F2F5` / `#FFFFFF` + Dark-Teal Night mode; khắc phục lỗi wrap/cắt chữ trên `button`/`input`/`select` bằng `inline-flex` + `white-space: nowrap`.
  - [x] **Phase 7.1.2 — Monaco Syntax & Surface Harmony:** Đồng bộ theme Monaco `azursql-classic` & `azursql-night` (màu từ khóa `#11769C`, chuỗi `#4D7C17`, highlight dòng dịu mắt).
- [x] **Milestone 7.2: Two-Tier Top Shell & Dark Slate Teal Sidebar (`#1F3033`)**
  - [x] **Phase 7.2.1 — Menu Bar + Compact Action Toolbar (`TopNavigation.vue`):** Tách thanh trên rối thành 2 tầng chuẩn PL/SQL Developer 14: Menu Bar (`File | Session | Tools | Configure`) trên nền `#1F3033` + Compact Action Toolbar (~10 nút chính kèm icon SVG, tự ẩn nhãn phụ ở `@media (max-width: 1120px)`).
  - [x] **Phase 7.2.2 — Dark Slate Sidebar & Collapsible Toggle:** Phủ nền `#1F3033` cho `ObjectBrowser`, `ConnectionTree`, `WindowList` và Status Bar, gắn gạch chân/chấm `#8CC63E` và phím tắt `Ctrl+B` thu/mở sidebar.
- [x] **Milestone 7.3: SVG Mini-Toolbars, Responsive Layout & Release `v1.1.0`**
  - [x] **Phase 7.3.1 — Window Mini-Toolbar & Tab Strip Polish:** Thay ký tự đơn (`A/O/P/C/R`) trên `SqlWindow` & `TestWindow` bằng SVG icons sắc nét, cho phép cuộn ngang gọn gàng trên Tab Strip và Result Tabs, rà soát responsive mọi sub-window.
  - [x] **Phase 7.3.2 — Build Portable `v1.1.0` & Verification:** Nâng version `1.1.0`, chạy `go test -race`, `pnpm typecheck && pnpm build`, đóng gói `AzurSQL-win64-portable/` và cập nhật `walkthrough.md`.

---

### GOAL 8: Tự Động Dò `tnsnames.ora` (Native File Picker) & Tối Giản Cấu Trúc Giao Diện Chuẩn PL/SQL Developer 14 (`v1.2.0`)
**Đầu ra độc lập (Definition of Done):** Loại bỏ hoàn toàn việc phải gõ tay đường dẫn `tnsnames.ora` (tự động quét sâu `%TNS_ADMIN%`, `%ORACLE_HOME%`, `%PATH%`, thư mục Oracle/Instant Client trên Windows + nút Browse native), và tinh gọn triệt để cấu trúc giao diện theo đúng PL/SQL Developer 14 (loại bỏ các thanh thừa, trả lại 100% chiều rộng cho Editor).

- [x] **Milestone 8.1: Smart TNS Auto-Discovery & Native File Dialog**
  - [x] **Phase 8.1.1 — Deep TNS Discovery (`internal/oracle/tns/parser.go`):** Mở rộng quét qua `%PATH%` (`dir`, `dir/network/admin`, `../network/admin`) và các thư mục cài Oracle / Instant Client phổ biến trên Windows (`C:\oracle`, `D:\oracle`, `C:\app`, `C:\instantclient*`, `D:\App`).
  - [x] **Phase 8.1.2 — Native `Browse tnsnames.ora...` (`ConnectionAPI` + UI):** Bổ sung `ChooseTNSFile()` (Wails `OpenFileDialog`) và `AutoDetectTNS()`, gắn nút Browse & Auto-Detect ngay trong `LogonModal` và `SettingsModal`, xóa bỏ hộp nhập tay path ở đáy `ConnectionTree`.
- [x] **Milestone 8.2: Structural Streamlining (Loại Bỏ Khối Thừa Theo PL/SQL Dev 14)**
  - [x] **Phase 8.2.1 — 2-Tab Sidebar & Clean Tab Strip (`App.vue`, `TopNavigation.vue`):** Sidebar trái chỉ giữ đúng 2 tab `Connections | Objects`; xóa bỏ hoàn toàn thanh phụ `Tab Connection:` phía trên Editor, thay bằng Connection Pill + nút danh sách cửa sổ `▾` nằm gọn ngay góc phải Tab Strip; đưa `Session Mode` vào menu `Session` + `SettingsModal` và thêm nút thu/mở Action Toolbar (`^`/`v`).
  - [x] **Phase 8.2.2 — Full-Width Editors & Data Grid Polish:** Loại bỏ cột mini-toolbar dọc dư thừa ở `SqlWindow`, `TestWindow`, `ProgramWindow` để Editor rộng 100%; chuyển toggle `Auto-Select`/`DBMS_OUTPUT`/`Outline`/`Save` lên thanh header/tab sẵn có; thêm zebra striping, con trỏ dòng `▸` và menu `Export ▾` gọn trên `VirtualDataGrid`.
- [x] **Milestone 8.3: Release `v1.2.0` & Verification**
  - [x] **Phase 8.3.1 — Build & Test Gates:** Chạy `go test -race ./internal/...`, `pnpm typecheck && pnpm build`, đóng gói `AzurSQL-win64-portable/` bản `v1.2.0`, cập nhật `PLAN.md` và `walkthrough.md`.

---

### GOAL 9: Sửa Lỗi `F8`, Data Grid Chuẩn PL/SQL Developer 14 (Icons, Chọn Cả Dòng/Cột, Chuột Phải, Tìm Cột) & Toast Thông Báo (`v1.3.0`)
**Đầu ra độc lập (Definition of Done):** Phím `F8` chạy ổn định trên mọi tab (không bị Monaco `gotoError` chiếm hoặc sai snapshot), Data Grid có toolbar icon gọn chuẩn PL/SQL Developer 14, hỗ trợ chọn cả dòng/cột/vùng/tất cả, menu chuột phải đầy đủ, thanh tìm kiếm cột (`Find column...` nhảy & lọc cột) bên cạnh lọc dữ liệu, và hệ thống Toast thông báo kết quả mọi thao tác.

- [x] **Milestone 9.1: Fix `F8` Execution & Global Action Feedback (Toast)**
  - [x] **Phase 9.1.1 — Fix `F8` Keybinding Hijack & Selection Sync (`MonacoSqlEditor.vue`, `App.vue`, `SqlWindow.vue`, `workspaceStore.ts`):** Gỡ bỏ `editor.addCommand(F8/F5/Shift+Esc/Ctrl+S)` khỏi Monaco; bắt phím nóng `F8`/`F5`/`Shift+Esc`/`F10`/`Shift+F10` ở capture phase của `window` (có guard modal); đăng ký snapshot provider theo `tabId` để cả `F8` lẫn nút Execute luôn lấy đúng `sqlText`, vùng chọn và vị trí con trỏ mới nhất.
  - [x] **Phase 9.1.2 — Global Toast Notification System (`toastStore.ts`, `ToastHost.vue`):** Tạo hệ thống thông báo nổi góc dưới-phải (`success`/`info`/`warn`/`error`), gắn phản hồi rõ ràng cho Execute DML/DDL/PLSQL/Test, Commit/Rollback, Connect/Switch/Reconnect, TNS Browse/Auto-Detect, Copy/Export/Post/Paste, Preferences, Save File, Compile và Workspace.
- [x] **Milestone 9.2: PL/SQL Developer 14 Data Grid Upgrade (`VirtualDataGrid.vue`)**
  - [x] **Phase 9.2.1 — Icon-Only Grid Toolbar:** Chuyển `Next 100`, `Fetch All`, `Copy`, `Copy+Hdr`, `Edit Lock`, `+ Row`, `- Row`, `Post`, `Export ▾` sang nút icon SVG `24×22px` sắc nét có tooltip & phím tắt.
  - [x] **Phase 9.2.2 — Full Row / Column / Range Selection & Right-Click Context Menu:** Click cột `#` chọn cả dòng (`Shift`/`Ctrl`/kéo), click header cột chọn cả cột, click `#` góc trên-trái hoặc `Ctrl+A` chọn toàn bộ, kéo chuột chọn vùng ô; thêm menu chuột phải chuẩn PL/SQL Dev 14 (`Copy`, `Copy with Header`, `Copy Header`, `Copy as Expression List`, `Copy as SQL INSERT`, `Paste`, `Select All`, `Select Row`, `Open Cell Viewer`, `Column Totals`, `Fetch Next Page`, `Fetch Last Page`, `Export Results`).
  - [x] **Phase 9.2.3 — Column Search Bar (Jump + Filter Columns):** Bổ sung ô `Find column...` cạnh `Filter rows...` kèm dropdown cột khớp, `Enter`/`Shift+Enter` cuộn ngang nhảy thẳng tới cột và highlight header, cùng nút funnel lọc chỉ hiện các cột khớp.
- [x] **Milestone 9.3: Release `v1.3.0` & Verification**
  - [x] **Phase 9.3.1 — Build, Race Tests & Portable Packaging:** Chạy `go test -timeout 60s -race -count=1 ./internal/...`, `pnpm typecheck && pnpm build`, `make package-win` đóng gói `v1.3.0`, cập nhật `PLAN.md` và `walkthrough.md`.

---

### GOAL 10: Bộ Preferences Toàn Diện Chuẩn PL/SQL Developer (`v1.4.0`)
**Đầu ra độc lập (Definition of Done):** Hộp thoại Preferences 2 cột đầy đủ 6 nhóm tùy chọn cốt lõi của PL/SQL Developer (`Oracle & Session`, `SQL Window & Grid`, `Editor & Formatter`, `AutoReplace`, `Code Assistant`, `Files & History`, `Key Configuration`), có nút `Reset All Defaults`, lưu bền vững và tương thích ngược SQLite, áp dụng tức thì không cần khởi động lại app.

- [x] **Milestone 10.1: Expanded Settings Schema & Runtime Backend Hooks**
  - [x] **Phase 10.1.1 — Schema & Normalization (`settings.go`, `connection_repo.go`, `tools_repo.go`):** Mở rộng `AppSettings` cho cả 6 nhóm, chuẩn hóa an toàn mọi giá trị/màu hex/phím tắt, bổ sung `TrimHistory(max)` và test tương thích ngược JSON cũ.
  - [x] **Phase 10.1.2 — Session & Query Runtime (`session_manager.go`, `query_service.go`, `dbms_output.go`, `browser_service.go`):** Thực thi `SessionInitSQL` (giống `AfterConnect.sql`), `QueryTimeoutSeconds` (hủy query quá ngưỡng không làm hỏng cursor đang phân trang), `DbmsOutputBufferSize`, `UseDBAViews` (fallback `ORA-00942` sang `ALL_*`), thư mục mặc định cho dialog Save/Open/Export (`ChooseDirectory`), và `ResetSettings()`.
- [x] **Milestone 10.2: Editor, SQL Window, Code Assistant, Shortcuts & 2-Column Preferences UI**
  - [x] **Phase 10.2.1 — SQL & Grid Controls (`workspaceStore.ts`, `connectionStore.ts`, `VirtualDataGrid.vue`, `SqlWindow.vue`):** Áp dụng `AutoSelectDefault`, `CommitOnPost`, `ConfirmCommitMode`, `WarnPrdUnsafeDml` (cảnh báo `UPDATE`/`DELETE` thiếu `WHERE` trên `PRD`), `DefaultPageSize`, `GridShowNullLabel`, `GridZebraRows`, `GridCopyWithHeader`, `DbmsOutputDefault`, `AutoReconnect` và màu viền môi trường tùy chỉnh.
  - [x] **Phase 10.2.2 — Editor, AutoReplace, Formatter & Shortcuts (`MonacoSqlEditor.vue`, `sqlFormatter.ts`, `codeAssistant.ts`, `shortcuts.ts`, `App.vue`, `TopNavigation.vue`):** Mở rộng AutoReplace khi bấm `Space`, `formatOracleSql` (`Format on Save`, `Keyword Case`), tùy chọn Monaco (`TabSize`, `InsertSpaces`, `WordWrap`, `HighlightActiveLine`, `ShowWhitespace`, `Folding`), Code Assistant (`AutoPopup`, `DelayMs`, `InsertCase`, `AliasAware`), `AutoRecoverySeconds` động, và 10 phím tắt tùy biến.
  - [x] **Phase 10.2.3 — 2-Column Preferences Modal (`SettingsModal.vue`):** Giao diện 2 cột Sidebar trái + Bảng cấu hình phải, bảng chỉnh AutoReplace, chọn thư mục native, bộ ghi phím tắt trực tiếp và `Reset All Defaults`.
- [x] **Milestone 10.3: Live Oracle Test & Release `v1.4.0`**
  - [x] **Phase 10.3.1 — Verification & Packaging:** Pass `go test -race`, `TestLiveOracle_G10_PreferencesFeatures` trên `dev-oracle`, `vue-tsc`, `vite build`, và `make package-win` đóng gói `v1.4.0`.

---

### Goal 11 (Option A): Grid Column Info Bar, Editor `Ctrl+Click` Object Navigation & Table/View Inspector (`v1.5.0`)
- [x] **Milestone 11.1: Column Metadata Pipeline & Primary Table Detection**
  - [x] Thêm `DetectPrimaryTable` trong `internal/sqlparse/splitter.go` (`SELECT` một bảng/owner không join) + unit test `TestDetectPrimaryTable`.
  - [x] Populate `SourceOwner`, `SourceTable` và độ chính xác kiểu cột (`DecimalSize`/`Length`) trong `QueryService.execSingle` / `inspectColumns`.
  - [x] Mở rộng `ColumnHint` & `ColumnDetail` (`DataDefault`, `Comments`, `CHAR_USED`, `all_col_comments`), thêm `ResolveObject` (gỡ tới 2 tầng Synonym), `GetTableComment`, `ExecuteDDLStatements` trong `BrowserService` / `BrowserAPI`.
- [x] **Milestone 11.2: Grid Column Info Status Bar**
  - [x] Nạp lười metadata bảng từ dictionary (`azurApi.getTableColumns`) và hiển thị `.grid-col-bar` ở đáy `VirtualDataGrid.vue` (`row pos | col_name, data_type, mandatory/nullable, [PK], default, comments`) + nút `OWNER.TABLE ↗`.
- [x] **Milestone 11.3: Editor `Ctrl+Hover` / `Ctrl+Click` Navigation & Table Inspector**
  - [x] Thêm `.ctrl-link-token` underline khi giữ `Ctrl` + emit `ctrlClickIdentifier` trong `MonacoSqlEditor.vue` (bỏ qua comment, chuỗi, `PLSQL_KEYWORDS`).
  - [x] Mở Package/Proc/Func/Trigger/Type sang Program Window và Table/View/Materialized View sang `TableInspectorWindow.vue` (5 tab: `Columns` sửa cấu trúc + comment kèm `View SQL` preview & `Apply`, `Indexes`, `Constraints`, `Triggers`, `DDL`), kèm `View / Edit Table...` trong `ObjectBrowser.vue`.
- [x] **Milestone 11.4: Live Oracle Test & Release `v1.5.0`**
  - [x] Pass `TestLiveOracle_G11_ColumnMetadataAndObjectResolve` (và 19/19 live Oracle tests), nâng version `1.5.0`, pass `go test -race`, `vue-tsc`, `vite build`, `make package-win`.

---

### Goal 12: Plug-In Host, Task Pipeline, Standalone Data Importer, Local Update Channel, Đợt 1 Productivity Pack & Audit Cleanup (`v1.5.0+`)
- [x] **Milestone 12.1: Folder Plug-In Host & Local Update Channel**
  - [x] Hoàn thiện `internal/pluginhost` (`mini-web` proxy, AdBlock, unpacked extensions, khôi phục vị trí cuộn) và `internal/updater` + `cmd/update-server` (`net.Listen("tcp4", ...)`, per-file SHA-256 bỏ qua `extensions/`, ghi/swap `.exe` an toàn trên Windows, bật tay mặc định + tùy chọn auto-check & đồng bộ plug-in).
- [x] **Milestone 12.2: Task Pipeline Runbook & Standalone Excel/CSV Data Importer**
  - [x] Triển khai `internal/pipeline` + `TaskPipelineWindow.vue` (kéo-thả sắp xếp step, `Export File` mặc định `<dataDir>/export`, đổi tên inline) và tách riêng `internal/importer` + `ImportDataModal.vue` (preview 10 dòng, 4 tùy chọn kiểu PL/SQL Developer, radio group `Before Import`/`Duplicates`/`Execution`, cancel, log, giữ mở modal sau import kèm `Query Table` / `Commit Now` / `Rollback`).
- [x] **Milestone 12.3: Daily SQL & Grid Productivity Pack (Đợt 1 + Fix)**
  - [x] **Paste as `IN (...)` (`sqlInHelper.ts`):** tự dedup, mặc định quote chuỗi giữ số `0` đầu, chế độ `Numbers`, chia chunk 1,000 phần tử `ORA-01795` (luật De Morgan `AND` cho `NOT IN`), phím tắt tùy biến `pasteAsIn` (mặc định `Ctrl+Shift+I`).
  - [x] **Excel AutoFilter trên `VirtualDataGrid.vue`:** nút phễu header cột, popup `position: fixed` kèm count/`{NULL}`/search/cap 300 mục, chuột phải `Filter by This Value`/`Exclude This Value`, chip lọc toolbar.
  - [x] **Grid & UX upgrades:** gom gọn menu chuột phải theo submenu, kéo-thả nhiều cột, bulk update giới hạn cứng 100 dòng (`Fill Selected Value`, `Fill Down` `Ctrl+D`, `Set NULL`), searchable TNS combobox (`LogonModal`), `Buffer / Paste` edit được trên Diff Viewer, sửa bug `CONNECTION TIMEOUT` (timeout `0` chạy không giới hạn), dropdown `UnsafeDmlGuardMode`, sửa lỗi Duplicate Row / TDZ / Export khựng (nhường frame + `toRaw` + mặc định `<dataDir>/export` + log `[EXPORT]`).
- [x] **Milestone 12.4: Unified SVG Icon System, Shared Modal Scale & `/ponytail-audit` Cleanup**
  - [x] Tạo `AppIcon.vue` (27 icon SVG `16×16`), đồng bộ bo góc toàn bộ modal `[role='dialog']` (`6px` / `5px` / `4px` / `3px`).
  - [x] Áp dụng dọn dẹp `/ponytail-audit`: gộp `azursql.ts` qua helper generic `callAPI<T>` (`-246` dòng), xóa `WindowList.vue` & dead code (`ExtractOutline`, `OpenProgramFile`, `DeleteSearchPreset`, `ClearRecoverySnapshot`, `openProgramFromFile`, `reloadTNS`, `activeState`, inline import thừa), bỏ field legacy `WarnPrdUnsafeDml` (giữ migrate đọc JSON cũ), tái dùng `openWithOS`, chuyển sang Go 1.26 stdlib (`min`, `slices.Sort`).

---

### Lộ Trình Đợt Tiếp Theo (Planned Roadmap)
- [ ] **Đợt 2 — Multi-Plant Query:** Chạy song song truy vấn chỉ đọc trên nhiều Connection / Folder đã lưu và tổng hợp kết quả.
- [ ] **Đợt 3 — Data Diff (`QAS` ↔ `PRD`):** So sánh dữ liệu theo khóa chính giữa 2 kết nối và sinh SQL đồng bộ.

---

## 4. Kế Hoạch Kiểm Thử & Cổng Nghiệm Thu (Verification Plan)

### Automated Tests (chạy ngay trong WSL2 sau mỗi Milestone)

```bash
# 1. Unit & Race tests cho Go core (TNS parser, SQL splitter, SessionManager, DPAPI/Crypto, SQLite)
cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL
go test -race -v ./internal/...

# 2. Frontend typecheck, unit tests & production bundle
cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend
pnpm typecheck && pnpm test && pnpm build

# 3. Cross-compile Windows x64 Portable binary (Zero-CGO check)
cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL
make build-win && file build/bin/AzurSQL.exe
```

### Live Oracle Integration & Manual Acceptance Gates
1. **Goal 1 Gate (bắt buộc trước Goal 2):** Chạy `cmd/oracle-smoke` vào DB thật qua `tnsnames.ora` (xác nhận login, UTF-8, `DBMS_OUTPUT`, `SYS_REFCURSOR`, `ROWID`, và `Cancel`).
2. **Goal 2–6 Acceptance trên `AzurSQL.exe` (Windows):**
   - `F8` tự cắt đúng 1 câu trong file chứa nhiều SQL + block `BEGIN..END;`.
   - Query bảng >10 triệu dòng chỉ fetch 100 dòng đầu trong <1s, bấm `Break` ngắt sạch.
   - `Edit Data` qua `ROWID` → `Post` → `Rollback (Shift+F10)` / `Commit (F10)` đúng transaction riêng của tab.
   - Compile Package có lỗi cú pháp → nhảy đúng dòng/cột từ `ALL_ERRORS`; Diff giữa 2 môi trường (`QAS` vs `PRD`).
   - Test Procedure có `OUT SYS_REFCURSOR` + `DBMS_OUTPUT`; chạy Explain Plan `F5`.
   - Chạy Quick Data Search đa luồng so sánh thời gian thực tế.
   - Rút mạng / để idle quá timeout → app không crash và Reconnect mượt; tắt nóng app → mở lại khôi phục đủ tab từ Auto-Recovery.

---

## 5. Bảng Theo Dõi Tiến Độ Tổng Hợp (Goal Tracker)

| Goal | Phạm vi chính | Trạng thái | Ghi chú / Cổng kiểm định |
|---|---|---|---|
| **Goal 1** | Portable Scaffold, `go-ora/v2`, TNS Parser, SessionManager, Connection UI | `Done` | Đã pass `go test -race`, `make build-win` (`AzurSQL.exe`) & 6/6 live smoke checks trên `WVN_LMS_QAS` |
| **Goal 2** | IDE Shell Compact, `F8` Splitter, Streaming Grid, `ROWID` Edit, Export, Browser | `Done` | Đã pass `go test -race`, `make build-win` (`35M`) & 3/3 live read-only checks trên `WVN_LMS_QAS` |
| **Goal 3** | Program Window (Spec/Body), `ALL_ERRORS`, Diff QAS/PRD, Code Assistant | `Done` | Đã pass `go test -race`, `pnpm typecheck/build`, `make build-win` & live G01-G03 suite trên `dev-oracle` |
| **Goal 4** | Test Window, Bind Grid, `SYS_REFCURSOR`, `DBMS_OUTPUT`, Explain Plan `F5` | `Done` | Đã pass `go test -race`, `pnpm typecheck/build`, `make build-win` & live `TestLiveOracle_G04_*` trên `dev-oracle` |
| **Goal 5** | Parallel Quick Search, Session Monitor/Locks, Auto-Recovery, FTS5 History | `Done` | Đã pass `go test -race`, `pnpm typecheck/build`, `make build-win` & live `TestLiveOracle_G05_*` trên `dev-oracle` |
| **Goal 6** | Themes, Soak/Network-Drop Test, `pprof` Memory Check, Portable Release | `Done` | `AzurSQL-win64-portable/` (`39,091,200` bytes), 15/15 live tests & soak tests PASS; kèm `walkthrough.md` |
| **Goal 7** | UI/UX Overhaul (PL/SQL Dev 14 Two-Tier Bar, Azur Teal Palette `#11769C`/`#1F3033`/`#8CC63E`, Responsive) | `Done` | Bản phát hành `v1.1.0` (`39,110,656` bytes), `go test -race` + `vue-tsc` + `vite build` PASS |
| **Goal 8** | Smart TNS Auto-Discovery (`PATH`/Native Browse) & PL/SQL Dev 14 Structural Streamlining | `Done` | Bỏ nhập tay path TNS, xóa các thanh dư thừa, nâng lên `v1.2.0` |
| **Goal 9** | Fix `F8`, Data Grid Icons/Row-Select/Right-Click/Column-Search & Global Toast | `Done` | Bản phát hành `v1.3.0`–`v1.3.5` + hotfix `FOR UPDATE`, `go test -race` + live Oracle + `make package-win` PASS |
| **Goal 10** | Full PL/SQL Developer Preferences Suite (6 nhóm: Oracle/SQL/Editor/AutoReplace/CodeAssist/Files/Keys) | `Done` | Giao diện Preferences 2 cột, `v1.4.0` pass `go test -race`, `TestLiveOracle_G10_PreferencesFeatures`, `vue-tsc`, `make package-win` |
| **Goal 11** | Option A: Grid Column Info Bar, Editor `Ctrl+Click` Navigation (Synonym unwrap) & Table/View Inspector | `Done` | `v1.5.0` (`39,554,560` bytes), `go test -race`, 19/19 live Oracle tests (`TestLiveOracle_G11_*`), `vue-tsc`, `make package-win` PASS |
| **Goal 12** | Plug-In Host, Task Pipeline, Standalone Data Importer, Local Update Channel, Đợt 1 (`Paste as IN`, AutoFilter), Export fix, Grouped Context Menu, `AppIcon`, `/ponytail-audit` Cleanup | `Done` | `v1.5.0+` (`40,666,624` bytes), 13/13 Go packages test PASS, `vue-tsc` + `vite build` + `make package-win` PASS |
| **Roadmap** | Đợt 2 (Multi-Plant Query) & Đợt 3 (Data Diff `QAS` ↔ `PRD`) | `Planned` | Triển khai khi người dùng yêu cầu |
