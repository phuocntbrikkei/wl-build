package blocker

import (
	"os"
	"path/filepath"
	"strings"
)

// Ứng dụng / tiến trình của Windows luôn được phép (GV không cần thêm vào danh sách).
//
// Luật (áp dụng theo thứ tự trong isWindowsSystemApp):
//  1. Tên nằm trong windowsNotAutoAllowed -> không tự cho phép (đi theo danh sách của GV):
//     trình duyệt, điều khiển máy từ xa, trợ lý AI có sẵn trong Windows.
//  2. File chạy nằm trong thư mục của Windows (C:\Windows\System32, SysWOW64, SystemApps,
//     ImmersiveControlPanel, ngay trong C:\Windows, Windows Defender, bàn phím cảm ứng...)
//     -> là thành phần hệ điều hành: Service Host, hộp thoại mở file, Cài đặt, Control Panel,
//     báo lỗi, UAC... Người dùng thường không ghi được vào các thư mục này.
//  3. Tên nằm trong windowsAnywhereApps -> cho phép dù cài ở đâu: ứng dụng mặc định cài qua
//     Store (Máy tính, Notepad, Paint, Ảnh, Snipping Tool...), driver, phần mềm diệt virus,
//     bộ gõ tiếng Việt, công cụ lập trình, chính app giám sát.
//  4. Không đọc được đường dẫn file (tiến trình được bảo vệ) và tên nằm trong windowsCoreNames
//     -> cho phép. Đọc được đường dẫn mà file không nằm trong thư mục Windows thì KHÔNG cho phép
//     theo tên: chặn kiểu đổi tên app khác thành "explorer.exe" để lách.
//
// Danh sách hiển thị cho GV ở lms-admin lấy từ simple-care-server (handlers/system_apps.go);
// thêm/bớt ở đây thì sửa cả bên đó cho khớp.

// windowsNotAutoAllowed: có sẵn trong Windows nhưng dễ dùng để gian lận -> GV tự quyết.
var windowsNotAutoAllowed = toSet(
	"mstsc.exe",           // Remote Desktop — điều khiển máy khác
	"msra.exe",            // Windows Remote Assistance
	"quickassist.exe",     // Quick Assist — người khác điều khiển máy này
	"microsoftedge.exe",   // Edge cũ (SystemApps)
	"microsoftedgecp.exe", // tiến trình nội dung của Edge cũ
	"iexplore.exe",        // Internet Explorer
	"cortana.exe",         // trợ lý Cortana
	"msrdc.exe",           // cửa sổ app Linux chạy qua WSL (WSLg) — mở được mọi app Linux
	// Nghe nhạc / xem phim: GV tự quyết (giống Music, TV trên macOS)
	"wmplayer.exe", "microsoft.media.player.exe", "video.ui.exe", "music.ui.exe",
)

// windowsCoreNames: thành phần lõi nằm trong thư mục Windows. Chỉ dùng theo tên khi không
// đọc được đường dẫn file (khi đọc được, luật thư mục ở trên đã bao).
var windowsCoreNames = toSet(
	// Tiến trình lõi — tắt là treo / màn hình xanh
	"csrss.exe", "smss.exe", "wininit.exe", "winlogon.exe", "services.exe", "lsass.exe",
	"svchost.exe", "dwm.exe", "fontdrvhost.exe", "dashost.exe", "dllhost.exe", "rundll32.exe",
	"conhost.exe", "sihost.exe", "taskhostw.exe", "ctfmon.exe", "audiodg.exe", "spoolsv.exe",
	"splwow64.exe", "userinit.exe", "logonui.exe", "lockapp.exe", "consent.exe",
	// Explorer, Start, Search, khay hệ thống, Cài đặt nhanh
	"explorer.exe", "shellexperiencehost.exe", "shellhost.exe", "startmenuexperiencehost.exe",
	"searchhost.exe", "searchapp.exe", "searchui.exe", "searchindexer.exe", "searchprotocolhost.exe",
	"textinputhost.exe", "applicationframehost.exe", "runtimebroker.exe", "backgroundtaskhost.exe",
	"wwahost.exe", "pickerhost.exe", "openwith.exe", "useroobebroker.exe", "printdialog.exe",
	// Bảo mật, UAC, đăng nhập
	"credentialuibroker.exe", "smartscreen.exe", "securityhealthsystray.exe",
	"securityhealthservice.exe", "securityhealthhost.exe", "msascuil.exe", "msmpeng.exe", "nissrv.exe",
	// Cài đặt & công cụ hệ thống
	"systemsettings.exe", "systemsettingsbroker.exe", "systemsettingsadminflows.exe", "control.exe",
	"mmc.exe", "taskmgr.exe", "resmon.exe", "perfmon.exe", "msinfo32.exe", "dxdiag.exe",
	"regedit.exe", "eventvwr.exe", "cleanmgr.exe", "dfrgui.exe", "msconfig.exe", "msiexec.exe",
	"wusa.exe", "wuauclt.exe", "musnotification.exe", "musnotifyicon.exe", "werfault.exe",
	"wermgr.exe", "winver.exe", "charmap.exe", "fontview.exe", "psr.exe", "xpsrchvw.exe", "hh.exe",
	"cmd.exe", "powershell.exe", "powershell_ise.exe",
	// Trợ năng, âm thanh, bàn phím, bộ gõ của Windows
	"narrator.exe", "magnify.exe", "osk.exe", "sndvol.exe", "tabtip.exe", "tabtip32.exe",
	"chsime.exe", "imetip.exe", "imecmnt.exe",
)

// windowsAnywhereApps: cho phép theo tên dù file nằm ở đâu.
var windowsAnywhereApps = toSet(
	// Ứng dụng mặc định của Windows cài qua Store (thư mục WindowsApps) hoặc có cả 2 bản
	"notepad.exe", "calc.exe", "calculator.exe", "calculatorapp.exe", "mspaint.exe",
	"snippingtool.exe", "screensketch.exe", "screenclippinghost.exe", "photos.exe",
	"microsoft.photos.exe", "windowscamera.exe", "time.exe", "microsoft.notes.exe", "soundrec.exe", "voicerecorder.exe",
	"sechealthui.exe", "winstore.app.exe", "windowsstore.exe", "appinstaller.exe", "gethelp.exe",
	"pilotshubapp.exe", "widgets.exe", "widgetboard.exe", "widgetservice.exe", "wordpad.exe",
	"write.exe",
	"windowsterminal.exe", "wt.exe", "openconsole.exe", "pwsh.exe", "wsl.exe", "wslhost.exe",
	"bash.exe", "git-bash.exe", "mintty.exe",
	"onedrive.exe", "onedriveupdater.exe",

	// Driver & phần cứng (card màn hình, âm thanh, touchpad)
	"nvdisplay.container.exe", "nvcontainer.exe", "nvinject.exe", "nvtelemetrycontainer.exe",
	"nvvsvc.exe", "nvspcaps64.exe", "geforce experience.exe", "radeonsoftware.exe", "amddvr.exe",
	"igfxtray.exe", "igfxem.exe", "igfxhk.exe", "hkcmd.exe", "atk hub.exe", "atkex.exe",
	"asusoptimization.exe", "cmediaaudiocontrolpanel.exe", "syntpenh.exe",

	// Phần mềm diệt virus / bảo mật
	"avastui.exe", "avgui.exe", "mbam.exe", "mbamtray.exe", "bdagent.exe", "bdwtxag.exe",
	"uiseagnt.exe", "eguiproxy.exe", "egui.exe", "microsoftsecurityapp.exe", "seccenter.exe",
	"mc-web-view.exe", "rsappui.exe", "avpui.exe", "ksdeui.exe", "n360.exe", "nortonsecurity.exe",
	"sophos ui.exe",

	// Bộ gõ tiếng Việt / tiếng Trung
	"unikey.exe", "unikeyvnt.exe", "evkey.exe", "evkey64.exe", "openkey.exe", "openkey64.exe",
	"gotiengviet.exe", "vietkey.exe", "labankey.exe", "googlepinyin.exe", "baidu.exe",

	// Chính app giám sát + WebView2 (giao diện của app)
	"client.exe", "simple_care.exe", "simple_care_v1.0.exe", "simple_care_v1.1.exe",
	"simple_care_v1.2.exe", "simple_care_v1.3.exe", "wails.exe", "msedgewebview2.exe",

	// Công cụ lập trình (lớp học lập trình)
	"code.exe", "cursor.exe", "windsurf.exe", "goland.exe", "goland64.exe", "idea64.exe",
	"clion64.exe", "webstorm64.exe", "pycharm64.exe", "rider64.exe", "studio64.exe", "eclipse.exe",
	"sublime_text.exe", "notepad++.exe", "devenv.exe", "rescide.exe", "code - insiders.exe",
	"docker desktop.exe", "githubdesktop.exe", "sourcetree.exe", "fork.exe", "gitkraken.exe",
	"wezterm-gui.exe", "alacritty.exe", "hyper.exe",
)

// windowsRoots: các thư mục gốc để nhận diện file của Windows (đã viết thường, có "\" cuối).
type windowsRoots struct {
	systemRoot      string // C:\windows\
	programFiles    string // C:\program files\
	programFilesX86 string // C:\program files (x86)\
	programData     string // C:\programdata\
}

func newWindowsRoots(systemRoot, programFiles, programFilesX86, programData string) windowsRoots {
	norm := func(p, fallback string) string {
		p = strings.TrimSpace(p)
		if p == "" {
			p = fallback
		}
		p = strings.ToLower(filepath.Clean(strings.ReplaceAll(p, "/", `\`)))
		return strings.TrimSuffix(p, `\`) + `\`
	}
	return windowsRoots{
		systemRoot:      norm(systemRoot, `C:\Windows`),
		programFiles:    norm(programFiles, `C:\Program Files`),
		programFilesX86: norm(programFilesX86, `C:\Program Files (x86)`),
		programData:     norm(programData, `C:\ProgramData`),
	}
}

func windowsRootsFromEnv() windowsRoots {
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = os.Getenv("windir")
	}
	return newWindowsRoots(systemRoot, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData"))
}

// isWindowsSystemPath: file chạy (đường dẫn đầy đủ) có phải thành phần của Windows không.
func isWindowsSystemPath(path string, roots windowsRoots) bool {
	p := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(path), "/", `\`))
	if p == "" {
		return false
	}
	p = strings.TrimPrefix(p, `\\?\`)
	// Ngay trong C:\Windows (explorer.exe, regedit.exe, splwow64.exe...) — KHÔNG gồm thư mục con
	// như C:\Windows\Temp (người dùng ghi được).
	if rest, ok := strings.CutPrefix(p, roots.systemRoot); ok {
		if !strings.Contains(rest, `\`) {
			return true
		}
		for _, dir := range []string{`system32\`, `syswow64\`, `sysnative\`, `systemapps\`, `immersivecontrolpanel\`} {
			if strings.HasPrefix(rest, dir) {
				return true
			}
		}
		return false
	}
	for _, base := range []string{roots.programFiles, roots.programFilesX86} {
		for _, dir := range []string{
			`windows defender\`, `windows defender advanced threat protection\`,
			`common files\microsoft shared\ink\`, `windows nt\accessories\`,
			`windows media player\`, `windows photo viewer\`,
		} {
			if strings.HasPrefix(p, base+dir) {
				return true
			}
		}
	}
	return strings.HasPrefix(p, roots.programData+`microsoft\windows defender\`)
}

// isWindowsSystemApp: tiến trình (tên file .exe + đường dẫn nếu đọc được) có được tự cho phép không.
func isWindowsSystemApp(processName, exePath string, roots windowsRoots) bool {
	name := strings.ToLower(strings.TrimSpace(processName))
	if name == "" {
		return false
	}
	if windowsNotAutoAllowed[name] {
		return false
	}
	if exePath != "" && isWindowsSystemPath(exePath, roots) {
		return true
	}
	if windowsAnywhereApps[name] {
		return true
	}
	return exePath == "" && windowsCoreNames[name]
}

func toSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[strings.ToLower(strings.TrimSpace(it))] = true
	}
	return m
}
