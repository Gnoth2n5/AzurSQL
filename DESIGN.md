# AzurSQL UI/UX Design System (`DESIGN.md`)

Tài liệu đặc tả giao diện cho **AzurSQL** — lấy chuẩn **mật độ gọn gàng, tốc độ phản hồi tức thì và phím tắt quen thuộc của PL/SQL Developer 14**.

---

## 1. Triết lý Bố cục (Compact IDE Ergonomics)
- Không thừa khoảng trắng kiểu landing page; ưu tiên mật độ thông tin cao, ranh giới rõ bằng viền `1px solid`, bo góc tối đa `2px`.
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
- **Tier 1 — Merged Frameless Title & Menu Bar (`#1F3033`):** cao `30px`, gộp trực tiếp với Title Bar (`Frameless: true`, viền tối Windows), menu `File | Session | Tools | Configure` + vùng kéo cửa sổ hiển thị ngữ cảnh `USER@DB — TabTitle` (`--wails-draggable: drag`, double-click phóng to/thu nhỏ) + Theme toggle, Settings, Action Bar collapse + 3 nút caption `—`, `❐/□`, `✕` (`--wails-draggable: no-drag`).
- **Tier 2 — Action Toolbar (`#F0F2F5`):** cao `30px` (có nút `^`/`v` thu/mở nhanh), tối giản các nút thường dùng kèm icon SVG (`white-space: nowrap`, tự rút gọn nhãn phụ dưới `1120px`).
- **Left Sidebar (`#1F3033`):** chỉ gồm **2 tab chuẩn `Connections | Objects`**, mặc định rộng `240px` (kéo chỉnh `180px`–`460px`, thu gọn bằng `Ctrl+B`), không có ô nhập tay TNS.
- **Center MDI Tab Strip (`#F0F2F5` / tab active `#FFFFFF`):** cao `26px`, tab cuộn ngang tự động, bên phải tích hợp **Connection Pill (`[ENV] user@db ▾`)** và nút **Window List (`▾`)** — xóa bỏ thanh phụ `Tab Connection` và thanh toolbar dọc bên trái từng editor để trả 100% chiều rộng cho SQL/PLSQL Editor.
- **Bottom Status Bar (`#1F3033`):** cao `22px`, hiển thị `Env Badge`, `USER@DATABASE`, `SID`, Transaction, Elapsed, Rows, Cursor Ln/Col, `RAM` (tổng Private Working Set của App + cây tiến trình WebView2, hover xem chi tiết & click làm mới), Version.
- **Data Grid (`VirtualDataGrid.vue`, cập nhật Goal 9–11):** Toolbar dùng hoàn toàn icon SVG `24×22px` chuẩn PL/SQL Developer 14 (`Edit Lock`, `+ Row`, `- Row`, `Post`, `Next 100`, `Fetch All`, `Copy`, `Copy+Hdr`, `Export ▾`); tích hợp song song ô lọc dữ liệu (`Filter rows...`) và ô tìm/nhảy/lọc cột (`Find column...`); hỗ trợ chọn cả dòng (click `#`), chọn cả cột (click header), kéo-thả tiêu đề cột để đổi vị trí hiển thị (tự cuộn ngang + giữ nguyên khi `F8` cùng tập cột + `Reset Column Order`), chọn vùng/tất cả (`Ctrl+A`), menu chuột phải đầy đủ, đếm thay đổi trực tiếp khi gõ (`Post` 1 chạm), tùy chọn hiển thị `{NULL}` / Zebra / Commit on Post, và thanh **Column Info Status Bar (`.grid-col-bar`)** ở đáy lưới hiển thị `row pos | col_name, data_type(len/prec), mandatory/nullable, [PK], default, comments` kèm nút `OWNER.TABLE ↗` cho truy vấn một bảng.
- **Editor `Ctrl+Hover` / `Ctrl+Click` Navigation (`MonacoSqlEditor.vue`, cập nhật Goal 11):** Giữ `Ctrl` gạch chân token `[owner.]identifier` (bỏ qua comment, string literal và từ khóa PL/SQL); `Ctrl+Click` phân giải qua Oracle Data Dictionary (gỡ tối đa 2 tầng Synonym) để mở Package/Procedure/Function/Trigger/Type ở **Program Window** hoặc Table/View/Materialized View ở **Table / View Inspector**.
- **Table / View Inspector (`TableInspectorWindow.vue`, cập nhật Goal 11):** Cửa sổ 5 tab (`Columns` với thêm/sửa/đổi tên/xóa cột + sửa Table/Column Comments kèm `View SQL` preview & xác nhận `Apply` DDL; `Indexes`; `Constraints`; `Triggers` có nút `Open Source`; `DDL` viewer).
- **Preferences Dialog (`SettingsModal.vue`, cập nhật Goal 10):** Thiết kế **2 cột (`720×530px`)** chuẩn PL/SQL Developer: Sidebar trái nền `#172427` (`168px`, viền active `#8CC63E`) gồm 7 nhóm (`Oracle & Session`, `SQL Window & Grid`, `Editor & Formatter`, `AutoReplace`, `Code Assistant`, `Files & History`, `Key Configuration`), bên phải là bảng tùy chọn cuộn độc lập cùng nút `Reset All Defaults`.
- **Global Toast Notifications (`ToastHost.vue`):** Góc dưới-phải (`right: 12px; bottom: 30px`, ngay trên Status Bar), tối đa 4 toast đồng thời, dải màu trái phân loại `success` / `info` / `warn` / `error`.
- **Draggable Modals (`v-draggable-modal`):** Toàn bộ 9 hộp thoại modal (`LogonModal`, `SettingsModal`, `AppDialogModal`, `LobModal`, `HistoryRecallModal`, `WorkspaceModal`, `CompileInvalidModal`, `SessionMonitorWindow` Kill confirm, `ObjectBrowser` Package member picker) kéo tự do bằng thanh tiêu đề trong phạm vi viewport (`translate3d`, bỏ qua nút bấm), double-click tiêu đề để đưa về giữa.

---

## 5. Bản đồ Phím tắt Chuẩn (Keyboard Shortcuts)
- `F8`: Execute statement tại con trỏ (Goal 2)
- `Shift+Esc`: Break / Cancel query đang chạy (Goal 2)
- `F5`: Explain Plan (Goal 4)
- `F10`: Commit transaction của tab hiện tại
- `Shift+F10`: Rollback transaction của tab hiện tại
- `Ctrl+E`: Recall Statement từ History (Goal 5)
- `Ctrl+N`: Mở tab mới
- `Ctrl+Tab`: Chuyển nhanh giữa các tab
- `Ctrl+Click` trên `[owner.]identifier`: Nhảy tới Program Window (PL/SQL unit) hoặc Table/View Inspector (Table/View/MView/Synonym) (Goal 11)

---

## 6. Hợp đồng Wails Events (Backend -> Frontend)
| Event Name | Payload | Ý nghĩa |
|---|---|---|
| `session:state` | `TabSessionInfo` | Trạng thái tab thay đổi (kết nối mới, `dirtyTx`, đổi mode) |
| `session:disconnected` | `{ tabId, reason }` | Mất kết nối Oracle (`ORA-03114`/timeout), UI hiện banner Reconnect an toàn |
| `session:reconnected` | `TabSessionInfo` | Phục hồi kết nối tab thành công |
| `session:init-warning` | `{ tabId, sql, error }` | Cảnh báo khi câu `SessionInitSQL` chạy lỗi lúc mở phiên mới |
