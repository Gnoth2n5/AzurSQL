# AzurSQL

Ứng dụng Desktop **Oracle Database IDE** độc lập cho Windows x64 Portable (`CGO_ENABLED=0`), xây dựng bằng **Pure Go + Wails v2 + `go-ora/v2` + `modernc.org/sqlite` + Vue 3 / TypeScript / Pinia / Monaco Editor**. Không cần Oracle Instant Client (`oci.dll`) hay quyền Admin.

---

## Stack kỹ thuật

- **Runtime:** Go `1.26.0`, Wails `v2.17.3` (WebView2), `CGO_ENABLED=0` (`GOOS=windows GOARCH=amd64`)
- **Database / Storage:** `github.com/sijms/go-ora/v2` (Oracle Thin), `modernc.org/sqlite` (`data/azursql.db`), `github.com/xuri/excelize/v2`
- **Bảo mật:** Win32 DPAPI (`crypt32.dll`) trên Windows, AES-256-GCM fallback trên Linux khi chạy test
- **Frontend:** Vue 3 (`<script setup lang="ts">`), TypeScript strict, Pinia, Vite, Monaco Editor, Custom Virtual Data Grid

---

## Tính năng chính

- **Connection Manager:** Tự dò `tnsnames.ora`, ô chọn TNS alias có tìm kiếm (`LogonModal`), Direct EZConnect, lưu mật khẩu mã hóa DPAPI, gắn màu môi trường `DEV` / `QAS` / `PRD`, 3 chế độ session (`Multi` / `Dual` / `Single`), Keep-Alive & Reconnect an toàn không sập app.
- **SQL Window & Editor:** Lexer/splitter cắt đúng statement khi nhấn `F8`, Code Assistant theo ngữ cảnh + `Ctrl+Shift+R` reload schema/cột, `Ctrl+Click` điều hướng object (gỡ tới 2 tầng Synonym), **`Paste as IN (...)`** tự loại trùng & tách chunk 1,000 phần tử chống `ORA-01795` (phím tắt tùy biến, mặc định `Ctrl+Shift+I`), SQL Formatter & AutoReplace.
- **Virtual Data Grid:** Ảo hóa mượt 100k+ dòng, **Excel AutoFilter** trên từng cột (nút phễu header + popup distinct kèm `{NULL}` & chip lọc), menu chuột phải **gom nhóm theo submenu** gọn gàng, kéo-thả nhiều cột đổi vị trí, sửa inline qua `FOR UPDATE`/`ROWID` + bulk fill/`Fill Down` (`Ctrl+D`) giới hạn an toàn 100 dòng, LOB Viewer, thanh Column Info Status Bar, Export `.xlsx`/`.csv`/`.sql` không khóa UI (mặc định `<dataDir>/export`, có log đo thời gian `[EXPORT]`).
- **Object Browser & Table/View Inspector:** Xem DDL đầy đủ chuẩn PL/SQL Developer (bảng, comments, indexes, grants); Table Inspector 5 tab (`Columns`, `Indexes`, `Constraints`, `Triggers`, `DDL`) kèm `View SQL` preview.
- **Program Window, Test Window & Explain Plan:** Tách `Spec`/`Body`, compile đọc `ALL_ERRORS` nhảy dòng lỗi, Compile Invalid Objects, Side-by-Side Diff (cho phép gõ/dán trực tiếp ở chế độ `Buffer / Paste`), Test Window hỗ trợ bind + `SYS_REFCURSOR` + `DBMS_OUTPUT`, Explain Plan (`F5`) dạng cây + lưu snapshot.
- **Standalone Data Importer & Task Pipeline:** `ImportDataModal` độc lập nhập Excel/CSV (preview 10 dòng, 4 tùy chọn kiểu PL/SQL Developer, cancel, ghi log, giữ mở modal sau import kèm `Query Table` / `Commit Now` / `Rollback`). `TaskPipelineWindow` chạy chuỗi tác vụ nhiều bước có thư mục export mặc định & đổi tên trực tiếp.
- **Power Tools & Update Channel:** Quick Data Search đa luồng, Session Monitor & Locks, Query History FTS5 (`Ctrl+E`), SQL Snippets, Workspaces, Crash Auto-Recovery, Folder Plug-Ins (`mini-web` proxy + extensions, `local-db` SQLite sheets + BLOB images), và **Local Update Channel** (`cmd/update-server` + nút `1.6.0` → `↑ Update` trong app).

---

## Lệnh phát triển & đóng gói

```bash
# Chạy toàn bộ Go unit & race tests
go test -race ./internal/...

# Typecheck & build frontend
cd frontend && pnpm typecheck && pnpm build

# Build binary Windows Portable (build/bin/AzurSQL.exe)
make build-win

# Đóng gói thư mục phát hành (AzurSQL-win64-portable/)
make package-win

# Mở kênh update local trong WSL2 để app Windows tự tải bản mới
make serve-update
```

---

## Cấu trúc thư mục bản Portable (`AzurSQL-win64-portable/`)

```text
AzurSQL-win64-portable/
├── AzurSQL.exe          # Binary Windows x64 Portable (CGO_ENABLED=0)
├── README.txt           # Hướng dẫn chạy nhanh & phím tắt
├── plugins/             # Plug-in thư mục (ví dụ: mini-web/)
└── data/                # Tự tạo ở lần chạy đầu cạnh AzurSQL.exe
    ├── azursql.db       # SQLite (connections mã hóa DPAPI, history FTS5, settings, snippets)
    ├── export/          # Thư mục mặc định khi export dữ liệu
    ├── logs/            # File log hàng ngày (azursql-YYYY-MM-DD.txt)
    └── pipelines/       # Định nghĩa Task Pipeline (.json)
```

---

## Tài liệu dự án

- [PLAN.md](PLAN.md) — Kiến trúc, ADR, lộ trình các Goal & roadmap tiếp theo
- [DESIGN.md](DESIGN.md) — Design system, bảng màu, chuẩn bo góc, layout & phím tắt
- [AGENTS.md](AGENTS.md) — Quy tắc kỹ thuật & quy trình kiểm thử bắt buộc
- [walkthrough.md](walkthrough.md) — Báo cáo nghiệm thu & kết quả kiểm định chi tiết
