# AzurSQL UI/UX Design System (`DESIGN.md`)

Tài liệu đặc tả giao diện cho **AzurSQL** — lấy chuẩn **mật độ gọn gàng, tốc độ phản hồi tức thì và phím tắt quen thuộc của PL/SQL Developer 14**.

---

## 1. Triết lý Bố cục (Compact IDE Ergonomics)
- Không thừa khoảng trắng kiểu landing page; ưu tiên mật độ thông tin cao, ranh giới rõ bằng viền `1px solid`.
- Thang bo góc chuẩn hóa trong `theme.css`: `2px` nút nhỏ trên grid/toolbar, `3px` input/button chuẩn, `4px` inner panel/popup, `6px` khung modal `[role='dialog']` (kèm `5px` đồng tâm cho header/footer). Đồng bộ `accent-color: var(--accent)` cho checkbox/radio và **không** đặt `overflow: hidden` toàn cục trên modal để dropdown combobox (như TNS search) không bị cắt.
- Font UI: `"Segoe UI", Tahoma, Arial, sans-serif`, cỡ chuẩn `12px` (nhãn phụ/status `11px`).
- Font SQL / Grid / TNS / SID: `Consolas, "Cascadia Mono", "Courier New", monospace`, cỡ `12px`.

## 2. Hai Bảng Màu Chính (Themes — Cập nhật Goal 7 Azur Teal)

### Theme 1: `classic` — Azur Teal Light (Mặc định, chống chói)
| Token | Giá trị | Mục đích sử dụng |
|---|---|---|
| `--accent` (Primary) | `#11769C` | Nút hành động chính (`Logon`, `Save`, focus ring, active stripe) |
| `--sb-bg` (Sidebar) | `#1F3033` | Nền Menu Bar trên cùng, Left Sidebar (`Objects`/`Connections`/`Windows`), Status Bar |
| `--accent-lime` (Accent) | `#8CC63E` | Trạng thái Connected, icon Execute, active sidebar tab underline |
| `--bg-chrome` (Background) | `#F0F2F5` | Nền Action Toolbar, Tab Strip không active, header bảng, splitters |
| `--bg-surface` (Surface) | `#FFFFFF` | Nền Editor, Grid cells, tab đang active, modal |
| `--bg-subtle` | `#E4E8EE` | Nền hover control, sub-header |
| `--bg-selected` | `#D9EDF4` | Dòng/ô đang chọn |
| `--border-color` | `#D0D7DE` | Viền 1px dịu mắt giữa các panel |
| `--text-primary` | `#1F3033` | Chữ chính |
| `--text-muted` | `#5F7075` | Chữ mô tả, metadata |
| `--danger` | `#C93B3B` | Nút Break/Xóa/Lỗi |

### Theme 2: `night` — Azur Deep Night (Ca đêm / Dịu mắt)
| Token | Giá trị | Mục đích sử dụng |
|---|---|---|
| `--accent` (Primary) | `#2B9AC4` | Hành động chính |
| `--sb-bg` (Sidebar) | `#141F22` | Nền Menu Bar, Left Sidebar, Status Bar |
| `--accent-lime` (Accent) | `#8CC63E` | Trạng thái Connected, Execute, active highlight |
| `--bg-chrome` (Background) | `#1B282B` | Toolbar, tab không active, header bảng |
| `--bg-surface` (Surface) | `#152023` | Tab active, Editor, Data Grid |
| `--bg-subtle` | `#233337` | Hover |
| `--bg-selected` | `#1E4452` | Dòng/ô đang chọn |
| `--border-color` | `#2E4247` | Viền 1px phân tách |
| `--text-primary` | `#DCE4E7` | Chữ chính |
| `--text-muted` | `#899EA4` | Chữ phụ |
| `--danger` | `#E05A5A` | Cảnh báo / ngắt |

---

## 3. Dải Màu An Toàn Môi Trường (Environment Safety Stripes)
Mỗi Saved Connection gắn `env_tag` (`DEV` / `QAS` / `PRD`) để hiển thị chấm màu trong Connection Tree, viền trên tab đang mở và dải màu ở Status Bar nhằm tránh chạy nhầm lệnh trên Production:

| Env Tag | Màu chữ / Viền (`classic`) | Nền nhạt (`classic`) | Mục đích |
|---|---|---|---|
| `DEV` | `#5E8F22` | `#EEF7E2` | Môi trường phát triển |
| `QAS` | `#B86B00` | `#FFF4E0` | Môi trường test / UAT / QAS |
| `PRD` | `#C93B3B` | `#FDECEC` | Production (cảnh báo đỏ rõ ràng) |

---

## 4. Kích thước Khung Cửa Sổ (Layout Metrics — Cập nhật Goal 8 Streamlined PL/SQL Dev 14)
- **Tier 1 — Merged Frameless Title & Menu Bar (`#1F3033`):** cao `30px`, gộp trực tiếp với Title Bar (`Frameless: true`, viền tối Windows), menu `File | Session | Tools | Configure | Plug-Ins` + vùng kéo cửa sổ hiển thị ngữ cảnh `USER@DB — TabTitle` (`--wails-draggable: drag`, double-click phóng to/thu nhỏ) + Theme toggle, Settings, Action Bar collapse + 3 nút caption `—`, `❐/□`, `✕` (`--wails-draggable: no-drag`).
- **Tier 2 — Action Toolbar (`#F0F2F5`):** cao `32px` (có nút `^`/`v` thu/mở nhanh), các nút icon SVG dùng CSS variables (`var(--accent)`, `var(--env-dev-fg)`, `var(--danger)`) tương thích cả `classic` và `night` theme, hỗ trợ `Logon`, `New SQL`, `Open`, `Save`, `Execute/Compile`, `Break`, `Explain`, `Commit`/`Rollback` (tự highlight xanh/đỏ khi `dirtyTx === true`), `Search`, `History`, `Diff`, `Reload Cols`. Mọi nút đều có `aria-label` và `white-space: nowrap`, tự rút gọn nhãn phụ dưới `1120px`.
- **Left Sidebar (`#1F3033`):** chỉ gồm **2 tab chuẩn `Connections | Objects`**, mặc định rộng `240px` (kéo chỉnh `180px`–`460px`, thu gọn bằng `Ctrl+B`), không có ô nhập tay TNS. Tab `Objects` dùng cây gọn đồng bộ với `Connections` (header 2 dòng kèm popover `Filter Presets`, debounce `280ms`, `Collapse All`, icon phân màu, đường kẻ chấm phân cấp, hover quick actions, guard chống bấm đúp khi gọi Oracle).
- **Center MDI Tab Strip (`#F0F2F5` / tab active `#FFFFFF`):** cao `26px`, tab cuộn ngang tự động, phân biệt rõ `•` (chưa lưu file) và `*` (uncommitted DB transaction), tooltip hiện full `filePath`. Bên phải tích hợp **Connection Pill (`[ENV] user@db ▾`)** và nút **Window List (`▾`)**.
- **Unified SVG Icon System (`AppIcon.vue`):** Bộ 27 icon SVG `16×16` sắc nét không phụ thuộc thư viện ngoài (thay thế inline SVG và ký tự Unicode trên các nút ở `TopNavigation`, `TaskPipelineWindow`, `ImportDataModal`, `DiffWindow`, `CompileInvalidModal`, `ConnectionTree`, `SettingsModal`, `LogonModal`, `App.vue`).
- **Bottom Status Bar (`#1F3033`):** cao `22px`, hiển thị `Env Badge`, `USER@DATABASE`, `SID`, Transaction, Elapsed, Rows, Cursor Ln/Col, `RAM` (tổng Private Working Set của App + cây tiến trình WebView2, hover xem chi tiết & click làm mới), và **Version `1.6.0` (click kiểm tra cập nhật) + pill `↑ Update`** cho Local Update Channel.
- **Data Grid (`VirtualDataGrid.vue`, cập nhật Goal 9–12):** Toolbar dùng hoàn toàn icon SVG `24×22px` tương thích Dark/Light theme (`Edit Lock`, `+ Row`, `- Row`, `Post`, `Next 100`, `Fetch All`, `Copy`, `Copy+Hdr`, `Export ▾`); hỗ trợ song song `Filter rows...`, `Find column...` và **Excel AutoFilter** (nút phễu trên header cột mở popup `position: fixed` hiển thị danh sách giá trị distinct kèm số lượng, `{NULL}`, tìm kiếm, `Select All`/`Clear`, giới hạn render 300 mục, cảnh báo khi `hasMore`, chip lọc trên toolbar); chọn cả dòng/cột/vùng/tất cả (`Ctrl+A`), **auto-scroll khi kéo chọn chạm/vượt mép bảng**, **kéo-thả đổi vị trí nhiều cột** (kèm ghost pill `COL (+N)`), **cập nhật hàng loạt theo cột** (`Fill Selected Value...`, `Fill Down` `Ctrl+D`, `Set Selected to NULL`, khóa an toàn `BULK_EDIT_MAX_ROWS = 100`), **menu chuột phải gom nhóm bằng hover submenu** (~9 dòng chính: `Copy`, `Copy Special ▸`, `Edit ▸`, `Filter ▸`, `Sort ▸`, `View Cell / LOB...`, `Column ▸`, `Select ▸`, `Fetch Rows ▸`, `Export Results ▸`, tự lật trái/lên khi sát cạnh), **Export không khóa UI** (`toRaw`, nhường repaint, mặc định `<dataDir>/export`), và thanh **Column Info Status Bar (`.grid-col-bar`)** ở đáy lưới kèm nút `↻` reload metadata và nút `OWNER.TABLE ↗`.
- **Searchable TNS Alias Combobox (`LogonModal.vue`):** Thay `<select>` cũ bằng combobox lọc theo `alias`, `host`, `serviceName`, `sid` (ưu tiên khớp tiền tố, điều hướng `↑`/`↓`/`Enter`/`Esc`, nút xóa `×`).
- **Editable Diff `Buffer / Paste` (`DiffWindow.vue`, `MonacoDiffViewer.vue`):** Cho phép gõ/dán trực tiếp cả 2 bên trong chế độ `Buffer / Paste` (tự khóa khi bật `Ignore Case`), kèm nút `Clear`.
- **Standalone Import Data Modal (`ImportDataModal.vue`):** Tách độc lập để dùng tự do hoặc từ Task Pipeline; bỏ DateFormat cố định, chia 3 nhóm rõ ràng (**Before Import** radio `Keep`/`Delete`/`Truncate`, **Duplicates** radio `Normal`/`Overwrite`/`Ignore`, **Execution** `Commit after import`), hỗ trợ cancel & log, giữ mở modal sau import kèm summary và nút `Query Table` / `Commit Now` / `Rollback`.
- **Task Pipeline Runbook (`TaskPipelineWindow.vue`):** Danh sách step card kéo-thả sắp xếp, cấu hình nổi/drawer, step `Export File` chọn thư mục mặc định `<dataDir>/export` (`Browse...`/`Reset`), hỗ trợ đổi tên pipeline trực tiếp trên toolbar và menu `⋯`.
- **View DDL (`BrowserService.GetObjectDDL`):** Chuẩn PL/SQL Developer gồm `DBMS_METADATA.GET_DDL` (`PRETTY`, `SQLTERMINATOR`, `STORAGE = FALSE`, `CONSTRAINTS_AS_ALTER = TRUE` cho `TABLE`) + `-- Add comments to the table/columns` + `-- Create/Recreate indexes` (bỏ qua PK/UK backing & LOB, hỗ trợ `UNIQUE`/`BITMAP`/`DESC`/`TABLESPACE`/function-based) + `-- Grant/Revoke object privileges`.
- **Layering Scale (`z-index`) & Accessibility:** Chuẩn hóa trong `theme.css`: `--z-dropdown: 120`, `--z-context: 200`, `--z-modal: 300`, `--z-toast: 350`, `--z-dialog: 400`, `--z-drag: 420`. Mọi modal có `role="dialog" aria-modal="true"` và đóng được bằng phím `Escape`. Điều hướng bàn phím có `:focus-visible` ring `1px solid var(--accent)`.
- **Editor `Ctrl+Hover` / `Ctrl+Click` Navigation (`MonacoSqlEditor.vue`, cập nhật Goal 11):** Giữ `Ctrl` gạch chân token `[owner.]identifier` (bỏ qua comment, string literal và từ khóa PL/SQL); `Ctrl+Click` phân giải qua Oracle Data Dictionary (gỡ tối đa 2 tầng Synonym) để mở Package/Procedure/Function/Trigger/Type ở **Program Window** hoặc Table/View/Materialized View ở **Table / View Inspector**.
- **Table / View Inspector (`TableInspectorWindow.vue`, cập nhật Goal 11):** Cửa sổ 5 tab (`Columns` với thêm/sửa/đổi tên/xóa cột + sửa Table/Column Comments kèm `View SQL` preview & xác nhận `Apply` DDL; `Indexes`; `Constraints`; `Triggers` có nút `Open Source`; `DDL` viewer).
- **Preferences Dialog (`SettingsModal.vue`, cập nhật Goal 10–12):** Thiết kế **2 cột (`720×530px`)** chuẩn PL/SQL Developer: Sidebar trái nền `#172427` (`168px`, viền active `#8CC63E`) gồm 7 nhóm (`Oracle & Session`, `SQL Window & Grid`, `Editor & Formatter`, `AutoReplace`, `Code Assistant`, `Files & History`, `Key Configuration`), bên phải là bảng tùy chọn cuộn độc lập cùng nút `Reset All Defaults`. Dùng dropdown `UnsafeDmlGuardMode` (`All` / `QAS+PRD` / `PRD` / `Never`), `QueryTimeoutSeconds = 0` thực sự không giới hạn (tách riêng `CONNECTION TIMEOUT` khỏi socket read timeout của `go-ora/v2`), và cấu hình **Local Update Channel** (`updateChannelUrl`, `autoCheckUpdates`, `syncPluginsOnUpdate`).
- **Global Toast Notifications (`ToastHost.vue`):** Góc dưới-phải (`right: 12px; bottom: 30px`, ngay trên Status Bar), tối đa 4 toast đồng thời, dải màu trái phân loại `success` / `info` / `warn` / `error`.
- **Draggable Modals (`v-draggable-modal`):** Các hộp thoại modal (`LogonModal`, `SettingsModal`, `AppDialogModal`, `LobModal`, `HistoryRecallModal`, `WorkspaceModal`, `CompileInvalidModal`, `ImportDataModal`, `SessionMonitorWindow` Kill confirm, `ObjectBrowser` Package member picker, `VirtualDataGrid` Column detail modal) đồng bộ chuẩn bo góc `6px` và kéo tự do bằng thanh tiêu đề trong phạm vi viewport (`translate3d`, bỏ qua nút bấm), double-click tiêu đề để đưa về giữa.

---

## 5. Bản đồ Phím tắt Chuẩn (Keyboard Shortcuts)
- `F8`: Execute statement tại con trỏ (Goal 2)
- `Shift+Esc`: Break / Cancel query đang chạy (Goal 2)
- `F5`: Explain Plan (Goal 4)
- `F10`: Commit transaction của tab hiện tại
- `Shift+F10`: Rollback transaction của tab hiện tại
- `Ctrl+E`: Recall Statement từ History (Goal 5)
- `Ctrl+N`: Mở tab mới
- `Ctrl+O`: Mở file `.sql` / `.pck` / `.prc` / `.fnc` / `.trg` / `.vw` / `.tst`
- `Ctrl+S` / `Ctrl+Shift+S`: Save / Save As file đang mở (SQL, Program, Test)
- `Ctrl+Shift+I`: Paste as `IN (...)` List — tự dedup & tách chunk 1,000 phần tử `ORA-01795` (tùy chỉnh trong Settings → Key Configuration)
- `Ctrl+Shift+R`: Reload Columns & Schema Cache (tùy chỉnh trong Settings → Key Configuration)
- `Ctrl+D`: Fill Down trên vùng ô đang chọn khi bật Edit Mode trong Data Grid
- `Ctrl+Tab`: Chuyển nhanh giữa các tab
- `Esc`: Đóng modal / popup / menu đang mở
- `Ctrl+Click` trên `[owner.]identifier`: Nhảy tới Program Window (PL/SQL unit) hoặc Table/View Inspector (Table/View/MView/Synonym) (Goal 11)

---

## 6. Hợp đồng Wails Events (Backend -> Frontend)
| Event Name | Payload | Ý nghĩa |
|---|---|---|
| `session:state` | `TabSessionInfo` | Trạng thái tab thay đổi (kết nối mới, `dirtyTx`, đổi mode) |
| `session:disconnected` | `{ tabId, reason }` | Mất kết nối Oracle (`ORA-03114`/timeout), UI hiện banner Reconnect an toàn |
| `session:reconnected` | `TabSessionInfo` | Phục hồi kết nối tab thành công |
| `session:init-warning` | `{ tabId, sql, error }` | Cảnh báo khi câu `SessionInitSQL` chạy lỗi lúc mở phiên mới |
