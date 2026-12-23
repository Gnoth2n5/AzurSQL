# AzurSQL Engineering Rules (`AGENTS.md`)

Quy tắc bắt buộc cho mọi Goal (`Goal 1` – `Goal 12+`) khi phát triển **AzurSQL** tại `/home/v25050017/project/other/PL_SQL_Developer/AzurSQL/`.

## 1. Kiến trúc & Bất biến Bắt Buộc (Non-Negotiable Invariants)
- **Zero-CGO Portable Build:** Toàn bộ Go codebase phải giữ `CGO_ENABLED=0`. Tuyệt đối **không** dùng `mattn/go-sqlite3`, `godror`, hoặc thư viện C/C++ cần `oci.dll`.
  - Oracle driver: `github.com/sijms/go-ora/v2` (Pure-Go Thin).
  - SQLite: `modernc.org/sqlite` (Pure-Go).
  - Mã hóa mật khẩu Windows: Win32 DPAPI qua `syscall.NewLazyDLL("crypt32.dll")` (`internal/crypto/dpapi_windows.go`) + AES-256-GCM fallback cho Linux test (`internal/crypto/dpapi_other.go`).
- **Tách biệt Wails GUI khỏi `internal/`:** Không import trực tiếp `github.com/wailsapp/wails/v2` trong `internal/oracle`, `internal/storage`, `internal/crypto`, `internal/config`, `internal/sqlparse`, `internal/services`, `internal/importer`, `internal/pipeline`, `internal/updater`, `internal/pluginhost`, `internal/applog`, `internal/sysmem`. Giao tiếp event đi qua interface `EventEmitter` để mọi package trong `internal/` chạy `go test -race` thuần trên Linux/WSL2 mà không cần `libwebkit2gtk`.
- **Phân tầng rõ ràng (Laravel-inspired Clean Layering):**
  - `main.go`: phân giải đường dẫn portable `data/`, khởi tạo dependency injection, gắn vào Wails v2.
  - `cmd/`: `cmd/oracle-smoke` (test Oracle thật), `cmd/gen-winres` (icon & manifest Windows), `cmd/update-server` (kênh update local IPv4 cho WSL2).
  - `internal/app/`: lớp Wails bound API (`ConnectionAPI`, `QueryAPI`, `BrowserAPI`, `ProgramAPI`, `TestAPI`, `ToolsAPI`, `PluginAPI`, `PipelineAPI`, `ImportAPI`, `UpdaterAPI`), validate input & map DTO cho frontend.
  - `internal/services/`: nghiệp vụ Oracle cốt lõi (query, export, browser, program, metadata, test, plan, search, monitor).
  - `internal/importer/`, `internal/pipeline/`, `internal/pluginhost/`, `internal/updater/`: module tách biệt, độc lập với core query/storage.
  - `internal/oracle/`: driver abstraction, `tnsnames.ora` parser, stateful `SessionManager`.
  - `internal/storage/`: SQLite migrations + repositories.
  - `internal/crypto/`, `internal/config/`, `internal/applog/`, `internal/sysmem/`: bảo mật credential, cấu hình portable, logging và đo bộ nhớ tiến trình.

## 2. An toàn Session & Bảo mật Secrets
- **Chống sập app khi rớt mạng:** Mọi kết nối DB chạy tách khỏi UI; mặc định `AutoCommit = false`; luôn kiểm tra `IsDisconnectError(err)` (`ORA-03113`, `ORA-03114`, `ORA-03135`, EOF, broken pipe) để chuyển trạng thái tab sang `disconnected` và phát event `session:disconnected` thay vì panic hoặc làm đơ app.
- **Bảo vệ thông tin nhạy cảm:**
  - Tuyệt đối **không** commit hoặc ghi cứng nội dung `dbtest.txt`, `tnsnames.ora`, mật khẩu hay chuỗi DSN thô có password vào source code, test fixture, log hoặc câu trả lời.
  - Mọi password lưu trong `data/azursql.db` phải đi qua `crypto.Protector.Encrypt(...)` khi `SavePassword == true`; nếu `SavePassword == false` thì chỉ giữ cột encrypted là `NULL`/rỗng.

## 3. Quy tắc Frontend (Vue 3 + TypeScript + Pinia)
- Dùng Vue 3 `<script setup lang="ts">` + TypeScript strict (`vue-tsc --noEmit`).
- Toàn bộ text giao diện (nhãn, menu, tooltip, dialog, toast) viết **100% tiếng Anh**.
- Dùng component icon SVG thống nhất `AppIcon.vue` thay vì ký tự Unicode trên các nút thao tác.
- Không dùng `window.alert` / `window.confirm` / `window.prompt`; mọi hộp thoại xác nhận/nhập liệu phải đi qua `dialogStore` (`AppDialogModal.vue`).
- Tuân thủ mật độ hiển thị compact và bảng màu từ `DESIGN.md` (11–12px UI, 12px monospace cho code/grid, phân màu môi trường `DEV`/`QAS`/`PRD`, chuẩn bo góc: `6px` modal shell, `5px` concentric child header/footer, `4px` inner panel, `3px` controls, `2px` nút nhỏ trên grid/toolbar).
- Mọi lời gọi backend phải đi qua lớp wrapper typed dùng helper generic `callAPI<T>(ns, method, ...args)` tại `frontend/src/api/azursql.ts` (gọi `window.go.app.*` và `window.runtime.EventsOn`), kèm kiểm tra `isWailsRuntime()` an toàn khi preview ngoài Wails.

## 4. Quy trình Hoàn thành & Kiểm thử Bắt Buộc
Mỗi khi kết thúc một Milestone/Goal:
1. Chạy `go test -race ./internal/...` (100% pass).
2. Chạy `cd frontend && pnpm typecheck && pnpm build` (0 lỗi TypeScript/Vite).
3. Chạy `make build-win && make package-win` xác nhận tạo thành công `build/bin/AzurSQL.exe` (`PE32+ executable (GUI) x86-64`) và thư mục `AzurSQL-win64-portable/`.
4. Cập nhật trạng thái `[x]` tương ứng trong `PLAN.md`.
