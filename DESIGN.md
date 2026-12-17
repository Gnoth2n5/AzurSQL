# AzurSQL UI/UX Design System (`DESIGN.md`)

Tài liệu đặc tả giao diện cho **AzurSQL** — lấy chuẩn **mật độ gọn gàng, tốc độ phản hồi tức thì và phím tắt quen thuộc của PL/SQL Developer 14**.

---

## 1. Triết lý Bố cục (Compact IDE Ergonomics)
- Không thừa khoảng trắng kiểu landing page; ưu tiên mật độ thông tin cao, ranh giới rõ bằng viền `1px solid`, bo góc tối đa `2px`.
- Font UI: `"Segoe UI", Tahoma, Arial, sans-serif`, cỡ chuẩn `12px` (nhãn phụ/status `11px`).
- Font SQL / Grid / TNS / SID: `Consolas, "Cascadia Mono", "Courier New", monospace`, cỡ `12px`.

## 2. Hai Bảng Màu Chính (Themes)

### Theme 1: `classic` — Classic PL/SQL Dev 14 Light (Mặc định)
| Token | Giá trị | Mục đích sử dụng |
|---|---|---|
| `--bg-chrome` | `#f5f6f8` | Nền thanh toolbar, sidebar header, status bar |
| `--bg-surface` | `#ffffff` | Nền vùng tab, tree view, modal, input, data grid |
| `--bg-subtle` | `#eceff4` | Nền hover, header bảng, tab không active |
| `--bg-selected` | `#dce8f7` | Dòng/node đang chọn |
| `--border-color` | `#c8cdd5` | Viền 1px giữa các panel, bảng, nút |
| `--text-primary` | `#1e242b` | Chữ chính |
| `--text-muted` | `#5c6672` | Chữ mô tả, timestamp, metadata |
| `--accent` | `#1f6feb` | Nút hành động chính, viền focus |
| `--danger` | `#c62828` | Nút Break/Xóa/Lỗi |

### Theme 2: `night` — Night Low-Profile (Ca đêm / Dịu mắt)
| Token | Giá trị | Mục đích sử dụng |
|---|---|---|
| `--bg-chrome` | `#1c1f24` | Nền toolbar, sidebar, status bar |
| `--bg-surface` | `#14171a` | Nền tab, tree view, grid |
| `--bg-subtle` | `#252a31` | Hover, header bảng, tab không active |
| `--bg-selected` | `#2a394a` | Dòng/node đang chọn |
| `--border-color` | `#323842` | Viền 1px phân tách |
| `--text-primary` | `#d8dde6` | Chữ chính (độ tương phản dịu, không chói) |
| `--text-muted` | `#8b949e` | Chữ phụ |
| `--accent` | `#4c8bf5` | Hành động chính |
| `--danger` | `#e05252` | Cảnh báo / ngắt |

---

## 3. Dải Màu An Toàn Môi Trường (Environment Safety Stripes)
Mỗi Saved Connection gắn `env_tag` (`DEV` / `QAS` / `PRD`) để hiển thị chấm màu trong Connection Tree, viền trên tab đang mở và dải màu ở Status Bar nhằm tránh chạy nhầm lệnh trên Production:

| Env Tag | Màu chữ / Viền (`classic`) | Nền nhạt (`classic`) | Mục đích |
|---|---|---|---|
| `DEV` | `#2e7d32` | `#e8f5e9` | Môi trường phát triển |
| `QAS` | `#b26a00` | `#fff4e0` | Môi trường test / UAT / QAS |
| `PRD` | `#c62828` | `#fdecea` | Production (cảnh báo đỏ rõ ràng) |

---

## 4. Kích thước Khung Cửa Sổ (Layout Metrics)
- **Top Toolbar:** cao `30px`, 1 hàng nút compact (Logon, New Tab, Session Mode selector, Commit `F10`, Rollback `Shift+F10`, Theme toggle).
- **Left Sidebar (`ConnectionTree` / sau này kèm `ObjectBrowser` & `WindowList`):** mặc định rộng `240px` (kéo chỉnh `180px`–`420px`).
- **Center MDI Tab Strip:** cao `26px`, hiển thị biểu tượng trạng thái session (xanh = `connected`, đỏ = `disconnected`, vàng = `reconnecting`), dấu `*` khi `dirtyTx`, nút đổi connection pin cho tab và nút đóng `×`.
- **Bottom Status Bar:** cao `22px`, hiển thị `Env Badge`, `USER@DATABASE`, `SID`, trạng thái Transaction (`Clean` / `Uncommitted Tx`), và trạng thái App/Theme.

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

---

## 6. Hợp đồng Wails Events (Backend -> Frontend)
| Event Name | Payload | Ý nghĩa |
|---|---|---|
| `session:state` | `TabSessionInfo` | Trạng thái tab thay đổi (kết nối mới, `dirtyTx`, đổi mode) |
| `session:disconnected` | `{ tabId, reason }` | Mất kết nối Oracle (`ORA-03114`/timeout), UI hiện banner Reconnect an toàn |
| `session:reconnected` | `TabSessionInfo` | Phục hồi kết nối tab thành công |
