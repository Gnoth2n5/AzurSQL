# AzurSQL v1.0.0 — Walkthrough & Verification Report

**AzurSQL** là ứng dụng Oracle IDE độc lập cho Windows x64 Portable (`CGO_ENABLED=0`), xây dựng bằng **Pure Go + Wails v2 + `go-ora/v2` + `modernc.org/sqlite` + Vue 3 / TypeScript / Monaco Editor**, hoàn thành đầy đủ 6 Goal theo [PLAN.md](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/PLAN.md), [AGENTS.md](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/AGENTS.md) và [DESIGN.md](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/DESIGN.md).

---

## 1. Tổng Quan Kiến Trúc & Kết Quả 6 Goal

| Goal | Chức năng chính đã hoàn thiện | File / Package trọng tâm | Trạng thái |
|---|---|---|---|
| **Goal 1** | Portable `data/` path, Win32 DPAPI (`crypt32.dll`) + AES-GCM fallback, TNS Parser (`tnsnames.ora`), `go-ora/v2`, Stateful `SessionManager` (Multi/Dual/Single, Keep-Alive, Auto-Reconnect an toàn không crash), Connection Tree (`DEV`/`QAS`/`PRD`), Tab Pinning | [session_manager.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/oracle/session_manager.go), [goora_driver.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/oracle/goora_driver.go), [parser.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/oracle/tns/parser.go), [connection_repo.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/storage/connection_repo.go) | Done |
| **Goal 2** | Compact IDE Shell, `F8` Statement Splitter & Oracle Lexer (`q'[...]'`, `--`, `/* */`), Lazy Streaming Cursor Engine (`FetchNextPage`/`FetchAll`/`CancelTab`), Custom Virtual Data Grid + LOB Viewer, Inline `ROWID` Editor (`Edit Lock` → `Post` → `F10`/`Shift+F10`), Export `.xlsx`/`.csv`/SQL `INSERT`, Object Browser đầy đủ | [splitter.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/sqlparse/splitter.go), [query_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/query_service.go), [browser_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/browser_service.go), [VirtualDataGrid.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/grid/VirtualDataGrid.vue), [SqlWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/SqlWindow.vue) | Done |
| **Goal 3** | Program Window tách `Spec`/`Body` (`.pck`/`.spc`/`.bdy`/`.prc`/`.fnc`/`.trg`/`.vw`), Code Outline, Biên dịch `ALL_ERRORS` + Monaco error markers + nhảy dòng lỗi, Compile Invalid Objects theo dependency order, Side-by-Side Diff (File / DB / cross-env `QAS` vs `PRD`), Async Code Assistant (từ khóa, bảng, cột theo alias, package member signatures) | [program_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/program_service.go), [metadata_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/metadata_service.go), [ProgramWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/ProgramWindow.vue), [DiffWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/DiffWindow.vue) | Done |
| **Goal 4** | Test Window tự sinh script từ `ALL_ARGUMENTS`, trích xuất `:bind` chuẩn lexer, nhập biến `IN`/`OUT`/`IN OUT` (`String`, `Integer`, `Float`, `Date`, `CLOB`, `Cursor`) + lưu lịch sử bind, mở `SYS_REFCURSOR` ra Virtual Data Grid, `DBMS_OUTPUT` panel trên cả SQL Window & Test Window, Explain Plan (`F5`) dạng cây + cảnh báo `TABLE ACCESS FULL` + lưu/so sánh Snapshot | [binds.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/sqlparse/binds.go), [test_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/test_service.go), [plan_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/plan_service.go), [TestWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/TestWindow.vue), [PlanWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/PlanWindow.vue) | Done |
| **Goal 5** | Parallel Quick Data Search (1–8 worker sessions, 2-step `EXISTS` + batch 15-col `COUNT`, skip patterns `*_LOG`/`*TEMP*`/`*_HIS`/custom + preset SQLite, double-click mở SQL Window), Session Monitor & Locks (`V$SESSION`/`V$SQLAREA`/`V$LOCKED_OBJECT`, báo lịch sự khi thiếu quyền `V$`, 2-step Kill Session), Crash Auto-Recovery 20s, Query History SQLite FTS5 (`Ctrl+E`) & SQL Snippets CRUD, Save/Load Workspaces | [search_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/search_service.go), [monitor_service.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/monitor_service.go), [tools_repo.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/storage/tools_repo.go), [QuickSearchWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/QuickSearchWindow.vue), [SessionMonitorWindow.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/SessionMonitorWindow.vue), [HistoryRecallModal.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/windows/HistoryRecallModal.vue) | Done |
| **Goal 6** | Preferences Modal (`classic` / `night`, font Editor/Grid, định dạng Date/Number), Recent Files, Drag-and-Drop `.sql`/`.pck` từ Explorer, cảnh báo Unsaved Changes / Uncommitted Transactions khi đóng tab hoặc thoát app (`OnBeforeClose`), cờ `-pprof` tùy chọn, Soak & Memory Leak Tests, đóng gói `AzurSQL-win64-portable/` kèm `.ico`, High-DPI `PerMonitorV2` manifest và Version Info `1.0.0.0` | [settings.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/config/settings.go), [hardening_test.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/internal/services/hardening_test.go), [SettingsModal.vue](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend/src/components/shell/SettingsModal.vue), [main.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/main.go), [cmd/gen-winres/main.go](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/cmd/gen-winres/main.go) | Done |

---

## 2. Kết Quả Kiểm Định Tự Động (Sau Chỉnh Sửa Cuối Cùng)

### 2.1 Go Core Unit, Race, Soak & Memory Profiling (`CGO_ENABLED=0`)
Lệnh: `go test -timeout 60s -race -count=1 ./internal/...`
- `azursql/internal/crypto`: **PASS**
- `azursql/internal/oracle`: **PASS**
- `azursql/internal/oracle/tns`: **PASS**
- `azursql/internal/services`: **PASS**
- `azursql/internal/sqlparse`: **PASS**
- `azursql/internal/storage`: **PASS**

Kiểm thử độ bền & bộ nhớ (`go test -timeout 60s -race -count=1 -v ./internal/services -run TestHardening`):
- `TestHardening_NetworkDropAndReconnectSoak`: **PASS (0.06s)** — 20 tab đồng thời, ngắt truy vấn liên tiếp (`CancelTab`), rớt mạng đột ngột (`ORA-03113` / `ORA-03114`), phục hồi đủ 20 tab qua `ReconnectTab`, **0 panic, 0 goroutine leak**.
- `TestHardening_MemoryAndCursorLeak`: **PASS (0.89s)** — 24 tab mở song song, streaming 100,000 dòng qua `FetchNextPage`, `FetchAll`, CSV streaming & XLSX export rồi đóng sạch toàn bộ tab/cursor:
  - `HeapBefore=1.31 MB -> HeapAfter=1.36 MB`
  - `Goroutines=2->2`
  - `ActiveCursors=0`

### 2.2 Live Oracle Integration Tests trên `dev-oracle`
Lệnh: `go test -tags=oracle_integration -timeout 120s -race -count=1 -v ./internal/services -run TestLiveOracle`
- **15 / 15 test cases PASS (5.614s)**:
  1. `TestLiveOracle_G01_DirectAndTNSConnection` — PASS
  2. `TestLiveOracle_G01_SessionModesAndPinning` — PASS
  3. `TestLiveOracle_G01_TxIsolationCommitRollbackReconnect` — PASS
  4. `TestLiveOracle_G01_KeepAliveAndCancelQuery` — PASS (`ORA-01013` hủy sạch)
  5. `TestLiveOracle_G02_BatchParseTypesAndPagination` — PASS
  6. `TestLiveOracle_G02_InlineEditingRealRowID` — PASS
  7. `TestLiveOracle_G02_ExportStreamingXlsxCsvSql` — PASS
  8. `TestLiveOracle_G02_ObjectBrowserFullLifecycle` — PASS
  9. `TestLiveOracle_G03_ProgramCompileErrorsAndInvalidObjects` — PASS
  10. `TestLiveOracle_G03_MetadataCacheAndCodeAssistant` — PASS
  11. `TestLiveOracle_G04_TestWindowBindsRefCursorAndDbmsOutput` — PASS (`IN`/`IN OUT`/`CLOB`/`SYS_REFCURSOR`/`DBMS_OUTPUT`)
  12. `TestLiveOracle_G04_ExplainPlanAndSnapshots` — PASS (`PLAN_TABLE` + `DBMS_XPLAN` + cảnh báo Full Scan)
  13. `TestLiveOracle_G05_ParallelQuickSearchAndCancel` — PASS (Worker Pool 3 luồng, skip `*_LOG` / `*TEMP*`)
  14. `TestLiveOracle_G05_SessionMonitorAndHistory` — PASS (`V$` graceful degrade + FTS5 History)
  15. `TestLiveOracle_G06_MultiTabAndLargeCursor` — PASS (8 tab sống, stream 25,000 dòng ra CSV, 0 leak)
- Kiểm tra dọn dẹp DB sau test: `SELECT COUNT(*) FROM user_objects WHERE object_name LIKE 'AZUR_TEST%'` → **0**.
- Kiểm tra kiến trúc tách GUI khỏi `internal/`: không có import `github.com/wailsapp/wails` trong `internal/{oracle,storage,crypto,config,sqlparse,services}` (`NONE_FOUND_OK`).

### 2.3 Frontend & Cross-Compile Release Packaging
- `cd frontend && pnpm typecheck && pnpm build`: **PASS** (`vue-tsc --noEmit` 0 lỗi; Vite build 985 modules).
- `make package-win`: **PASS** (`CGO_ENABLED=0 GOOS=windows GOARCH=amd64`, `-tags desktop,production -ldflags="-H windowsgui -s -w"` + `rsrc_windows_amd64.syso`).
- Thư mục phát hành: [AzurSQL-win64-portable/](file:///home/v25050017/project/other/PL_SQL_Developer/AzurSQL/AzurSQL-win64-portable)
  - `AzurSQL.exe`: `39,091,200` bytes (`PE32+ executable for MS Windows 6.01 (GUI), x86-64, 9 sections`), nhúng Icon nhiều kích thước, Manifest `PerMonitorV2` High-DPI, Version Info `1.0.0.0`.
  - `SHA256`: `08d39c765adae3de232542fb49717808d3c4a71a6d05bd3d77ad0fd30ee12846`
  - `README.txt`: hướng dẫn chạy portable và bảng phím tắt.
  - Không chứa sẵn `data/azursql.db` hay thông tin đăng nhập DB mẫu.

---

## 3. Hướng Dẫn Nghiệm Thu Thủ Công Trên Windows Sạch
1. Copy nguyên thư mục `AzurSQL-win64-portable\` sang máy Windows (ví dụ `D:\App\AzurSQL\`), không cần chạy WSL hay cài Oracle Instant Client.
2. Nhấp đúp `AzurSQL.exe` → kiểm tra icon AzurSQL, hiển thị nét trên màn hình High-DPI, tự tạo `.\data\azursql.db`.
3. Đăng nhập via `tnsnames.ora` hoặc Direct, kiểm tra lưu mật khẩu mã hóa DPAPI.
4. Kiểm thử nhanh các luồng hàng ngày:
   - SQL Window: `F8` tự cắt câu tại con trỏ, kéo lưới dữ liệu, `Edit Lock` → sửa ô → `Post` → `F10` / `Shift+F10`, xuất `.xlsx`, bật `DBMS_OUTPUT (O)`, nhấn `F5` xem Explain Plan.
   - Program Window: mở Package (`Spec`/`Body`), biên dịch lỗi nhảy dòng `ALL_ERRORS`, mở Diff so sánh 2 môi trường, nhấn kéo-thả file `.sql`/`.pck` từ Explorer vào cửa sổ app.
   - Test Window: chuột phải Procedure/Package trong Object Browser → `Test...`, chạy với bind và mở `SYS_REFCURSOR`.
   - Power Tools: `Quick Search` đa luồng + double-click kết quả; `Sessions` kiểm tra locks; `Ctrl+E` tìm Query History FTS5; thử sửa SQL rồi đóng tab/thoát app để xác nhận hộp thoại cảnh báo *Unsaved Changes / Uncommitted Transactions*.
