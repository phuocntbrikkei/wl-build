# Build Client — Rikkei LMS Connect (Windows + macOS + Linux)

Repo này là **Client** — Rikkei LMS Connect, ứng dụng giám sát (Wails/Go). Rikkei Ide
(Theia/Electron) nằm ở repo riêng `rikkei-ide`.

Gốc repo có sẵn script cho cả hai HĐH: `build.ps1` (Windows, PowerShell) và
`build.sh` (macOS/Linux, bash). **Build trên chính HĐH đích** — không cross-compile
giữa Windows ↔ macOS (native module + WebView khác nhau).

---

## 1. Yêu cầu cài đặt

| Công cụ | Ghi chú |
|---|---|
| Go ≥ 1.21 | `go version` (CI ghim 1.24.x để app còn chạy macOS 11) |
| Node.js ≥ 18 + npm | build frontend |
| Wails CLI v2 | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` |
| Windows | WebView2 Runtime (thường có sẵn Win10/11) |
| macOS | Xcode Command Line Tools — `xcode-select --install` |
| Linux | webkit2gtk, gcc — build tag `webkit2_41` |

---

## 2. Build

**Windows:**
```powershell
.\build.ps1
# -> build\bin\RikkeiLmsConnect_v<phiên bản>.exe
```

**macOS / Linux:**
```bash
./build.sh
# macOS: build universal (arm64 + amd64) -> build/bin/*.app (+ .zip/.dmg)
# Linux: amd64 (-tags webkit2_41)
```

### Khác biệt trên macOS (quan trọng)
Client **cố ý KHÔNG bật proxy hệ thống trên macOS** — cơ chế proxy (bắt URL đã
truy cập + chặn web ở tầng mạng) chỉ cài cho Windows (`internal/netproxy/*_windows.go`,
`internal/proxywatch/*_windows.go`); macOS dùng bản `*_other.go` **no-op**. Mọi
tính năng khác chạy bình thường vì đã có bản `*_darwin.go` thật:

- ✅ Chụp/stream màn hình (`screen_darwin.go`), webcam (`camera_darwin.go` — AVFoundation)
- ✅ Wi-Fi (`wifi_darwin.go`), cửa sổ/ứng dụng đang mở (`window_darwin.go`)
- ✅ Chặn ứng dụng (`blocker_darwin.go`), guard, thi, chat, báo vi phạm, quay video
- ❌ Proxy hệ thống → **không** bắt được "URL đã truy cập" và **không** chặn web ở
  tầng mạng trên macOS. Chặn theo ứng dụng vẫn hoạt động.

Không cần sửa gì để build macOS — build tag tự chọn đúng file.

---

## 3. Build trên GitHub Actions (repo wl-build)

`make-wl-build.ps1` sinh repo **wl-build** = bản source sạch của Client (bỏ
`node_modules`, `build/bin`, `frontend/dist`, `*.exe`) kèm workflow
`.github/wl/build-client.yml` → GitHub Actions build Windows/macOS/Linux.

```powershell
.\make-wl-build.ps1 -Version 1.4.7          # ghi VERSION + wails.json, sinh lại wl-build
.\make-wl-build.ps1 -Version 1.4.7 -Push    # + commit, tag vX.Y.Z, push -> tạo Release
```

Thư mục wl-build: tham số `-OutDir`, hoặc biến môi trường `WL_BUILD_DIR`; mặc định
`..\..\wl-build` so với repo này (= `simple_care_project\wl-build` khi repo nằm ở
`simple_care_project\other_project\lms-connect-client`). Script giữ nguyên `.git` của
wl-build, chỉ thay nội dung.

---

## 4. Đầu ra

| Windows | macOS | Linux |
|---|---|---|
| `build/bin/RikkeiLmsConnect_v<phiên bản>.exe` | `build/bin/*.app` | `build/bin/` |

Sau khi build xong, upload/dán link các file này vào **lms-admin → Cấu hình giám sát
→ Ứng dụng học tập** để sinh viên tải ở mục "Ứng dụng học tập".
