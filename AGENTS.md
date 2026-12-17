# AzurSQL Engineering Rules (`AGENTS.md`)

Quy tắc bắt buộc cho mọi Goal (`Goal 1` – `Goal 6`) khi phát triển **AzurSQL** tại `/home/v25050017/project/other/PL_SQL_Developer/AzurSQL/`.

## 1. Kiến trúc & Bất biến Bắt Buộc (Non-Negotiable Invariants)
- **Zero-CGO Portable Build:** Toàn bộ Go codebase phải giữ `CGO_ENABLED=0`. Tuyệt đối **không** dùng `mattn/go-sqlite3`, `godror`, hoặc thư viện C/C++ cần `oci.dll`.
  - Oracle driver: `github.com/sijms/go-ora/v2` (Pure-Go Thin).
  - SQLite: `modernc.org/sqlite` (Pure-Go).
  - Mã hóa mật khẩu Windows: Win32 DPAPI qua `syscall.NewLazyDLL("crypt32.dll")` (`internal/crypto/dpapi_windows.go`) + AES-256-GCM fallback cho Linux test (`internal/crypto/dpapi_other.go`).
- **Tách biệt Wails GUI khỏi `internal/`:** Không import trực tiếp `github.com/wailsapp/wails/v2` trong `internal/oracle`, `internal/storage`, `internal/crypto`, `internal/config`, `internal/sqlparse`, `internal/services`. Giao tiếp event đi qua interface `EventEmitter` để mọi package trong `internal/` chạy `go test -race` thuần trên Linux/WSL2 mà không cần `libwebkit2gtk`.
- **Phân tầng rõ ràng (Laravel-inspired Clean Layering):**
  - `main.go`: phân giải đường dẫn portable `data/`, khởi tạo dependency injection, gắn vào Wails v2.
  - `internal/app/`: lớp Wails bound API (`ConnectionAPI`, sau này là `QueryAPI`, `BrowserAPI`, ...), validate input & map DTO cho frontend.
  - `internal/services/`: nghiệp vụ từng phân hệ.
  - `internal/oracle/`: driver abstraction, `tnsnames.ora` parser, stateful `SessionManager`.
  - `internal/storage/`: SQLite migrations + repositories.
  - `internal/crypto/` & `internal/config/`: bảo mật credential & cấu hình portable.

## 2. An toàn Session & Bảo mật Secrets
- **Chống sập app khi rớt mạng:** Mọi kết nối DB chạy tách khỏi UI; mặc định `AutoCommit = false`; luôn kiểm tra `IsDisconnectError(err)` (`ORA-03113`, `ORA-03114`, `ORA-03135`, EOF, broken pipe) để chuyển trạng thái tab sang `disconnected` và phát event `session:disconnected` thay vì panic hoặc làm đơ app.
- **Bảo vệ thông tin nhạy cảm:**
  - Tuyệt đối **không** commit hoặc ghi cứng nội dung `dbtest.txt`, `tnsnames.ora`, mật khẩu hay chuỗi DSN thô có password vào source code, test fixture, log hoặc câu trả lời.
  - Mọi password lưu trong `data/azursql.db` phải đi qua `crypto.Protector.Encrypt(...)` khi `SavePassword == true`; nếu `SavePassword == false` thì chỉ giữ cột encrypted là `NULL`/rỗng.

## 3. Quy tắc Frontend (Vue 3 + TypeScript + Pinia)
- Dùng Vue 3 `<script setup lang="ts">` + TypeScript strict (`vue-tsc --noEmit`).
- Tuân thủ mật độ hiển thị compact và bảng màu từ `DESIGN.md` (11–12px UI, 12px monospace cho code/grid, tối đa `2px` border-radius, phân màu môi trường `DEV`/`QAS`/`PRD`).
- Mọi lời gọi backend phải đi qua lớp wrapper typed tại `frontend/src/api/azursql.ts` (gọi `window.go.app.*` và `window.runtime.EventsOn`), có fallback an toàn khi xem preview bên ngoài Wails runtime.

## 4. Quy trình Hoàn thành & Kiểm thử Bắt Buộc
Mỗi khi kết thúc một Milestone/Goal:
1. Chạy `go test -race -v ./internal/...` (100% pass).
2. Chạy `cd frontend && pnpm typecheck && pnpm build` (0 lỗi TypeScript/Vite).
3. Chạy `make build-win` xác nhận tạo thành công `build/bin/AzurSQL.exe` (`PE32+ executable (GUI) x86-64`).
4. Cập nhật trạng thái `[x]` tương ứng trong `PLAN.md`.
