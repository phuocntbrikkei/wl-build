package blocker

import "testing"

func TestIsWindowsSystemApp(t *testing.T) {
	roots := newWindowsRoots(`C:\Windows`, `C:\Program Files`, `C:\Program Files (x86)`, `C:\ProgramData`)
	cases := []struct {
		name, path string
		want       bool
		why        string
	}{
		{"svchost.exe", `C:\Windows\System32\svchost.exe`, true, "Service Host"},
		{"explorer.exe", `C:\Windows\explorer.exe`, true, "Explorer ngay trong C:\\Windows"},
		{"rundll32.exe", `C:\Windows\SysWOW64\rundll32.exe`, true, "hộp thoại Control Panel"},
		{"OpenWith.exe", `C:\Windows\System32\OpenWith.exe`, true, "hộp thoại Mở bằng"},
		{"SystemSettings.exe", `C:\Windows\ImmersiveControlPanel\SystemSettings.exe`, true, "Cài đặt"},
		{"Docker Desktop.exe", `C:\Program Files\Docker\Docker\Docker Desktop.exe`, true, "công cụ lập trình"},
		{"wmplayer.exe", `C:\Program Files (x86)\Windows Media Player\wmplayer.exe`, false, "nghe nhạc / xem phim: GV tự quyết"},
		{"GitHubDesktop.exe", `C:\Users\sv\AppData\Local\GitHubDesktop\app-3.4.0\GitHubDesktop.exe`, true, "công cụ lập trình"},
		{"SearchHost.exe", `C:\Windows\SystemApps\MicrosoftWindows.Client.CBS_cw5n1h2txyewy\SearchHost.exe`, true, "Tìm kiếm"},
		{"lạ.exe", `C:\Windows\System32\la.exe`, true, "mọi file trong System32 là của Windows"},
		{"MsMpEng.exe", `C:\ProgramData\Microsoft\Windows Defender\Platform\4.18\MsMpEng.exe`, true, "Defender"},
		{"TabTip.exe", `C:\Program Files\Common Files\microsoft shared\ink\TabTip.exe`, true, "bàn phím cảm ứng"},
		{"svchost.exe", `\\?\C:\WINDOWS\system32\svchost.exe`, true, "đường dẫn dạng \\\\?\\ và chữ hoa"},
		{"svchost.exe", "C:/Windows/System32/svchost.exe", true, "dấu / thay cho \\"},
		{"csrss.exe", "", true, "không đọc được đường dẫn (tiến trình được bảo vệ) -> theo tên"},

		{"Notepad.exe", `C:\Program Files\WindowsApps\Microsoft.WindowsNotepad_11.2410.21.0_x64__8wekyb3d8bbwe\Notepad\Notepad.exe`, true, "Notepad bản Store"},
		{"CalculatorApp.exe", `C:\Program Files\WindowsApps\Microsoft.WindowsCalculator_11.2502.2.0_x64__8wekyb3d8bbwe\CalculatorApp.exe`, true, "Máy tính"},
		{"mspaint.exe", `C:\Program Files\WindowsApps\Microsoft.Paint_11.2410.28.0_x64__8wekyb3d8bbwe\PaintApp\mspaint.exe`, true, "Paint"},
		{"unikey.exe", `D:\Tools\UniKey\unikey.exe`, true, "bộ gõ tiếng Việt cài ở đâu cũng được"},

		{"game.exe", `C:\Windows\Temp\game.exe`, false, "thư mục con người dùng ghi được"},
		{"explorer.exe", `C:\Users\sv\Downloads\explorer.exe`, false, "đổi tên app khác thành explorer.exe"},
		{"mstsc.exe", `C:\Windows\System32\mstsc.exe`, false, "Remote Desktop"},
		{"quickassist.exe", `C:\Windows\System32\quickassist.exe`, false, "Quick Assist"},
		{"msedge.exe", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, false, "trình duyệt: GV tự quyết"},
		{"chrome.exe", `C:\Program Files\Google\Chrome\Application\chrome.exe`, false, "trình duyệt"},
		{"WhatsApp.exe", `C:\Program Files\WindowsApps\5319275A.WhatsAppDesktop_2.2450.6.0_x64__cv1g1gvanyjgm\WhatsApp.exe`, false, "app chat từ Store"},
		{"steam.exe", `C:\Program Files (x86)\Steam\steam.exe`, false, "trò chơi"},
		{"", "", false, "tên rỗng"},
	}
	for _, c := range cases {
		if got := isWindowsSystemApp(c.name, c.path, roots); got != c.want {
			t.Errorf("%s (%s) [%s] = %v, muốn %v", c.name, c.path, c.why, got, c.want)
		}
	}
}

func TestWindowsRootsTheoMayCaiOOKhac(t *testing.T) {
	roots := newWindowsRoots(`D:\Win`, "", "", "")
	if !isWindowsSystemApp("svchost.exe", `D:\Win\System32\svchost.exe`, roots) {
		t.Error("Windows cài ở D:\\Win vẫn phải nhận ra System32")
	}
	if isWindowsSystemApp("app.exe", `C:\Windows\System32\app.exe`, roots) {
		t.Error("C:\\Windows không phải thư mục Windows của máy này")
	}
}

func TestIsMacSystemApp(t *testing.T) {
	cases := []struct {
		name, bundle string
		want         bool
		why          string
	}{
		{"Finder", "com.apple.finder", true, "Finder"},
		{"TextEdit", "com.apple.TextEdit", true, "app mặc định của Apple"},
		{"CoreServicesUIAgent", "com.apple.coreservices.uiagent", true, "hộp thoại cấp quyền"},
		{"Captive Network Assistant", "com.apple.CaptiveNetworkAssistant", true, "trang đăng nhập WiFi"},
		{"Xcode", "com.apple.dt.Xcode", true, "công cụ lập trình của Apple"},
		{"Finder", "", true, "không có bundle ID -> theo tên"},
		{"iTerm2", "com.googlecode.iterm2", true, "terminal bên thứ ba trong danh sách"},
		{"EVKey", "com.lamquangminh.evkey", true, "bộ gõ tiếng Việt"},

		{"Safari", "com.apple.Safari", false, "trình duyệt"},
		{"ChatGPT", "com.apple.Safari.WebApp.1A2B3C", false, "web app tạo từ Safari"},
		{"Messages", "com.apple.MobileSMS", false, "nhắn tin"},
		{"FaceTime", "com.apple.FaceTime", false, "gọi video"},
		{"iPhone Mirroring", "com.apple.ScreenContinuity", false, "phản chiếu iPhone"},
		{"Screen Sharing", "com.apple.ScreenSharing", false, "chia sẻ màn hình"},
		{"Music", "com.apple.Music", false, "giải trí"},
		{"QuickTime Player", "com.apple.QuickTimePlayerX", false, "xem phim"},
		{"QuickTime Player", "", false, "xem phim (không đọc được bundle)"},
		{"Finder", "com.evil.fakefinder", false, "đổi tên app khác thành Finder"},
		{"Discord", "com.hnc.Discord", false, "app chat"},
		{"AnyDesk", "com.philandro.anydesk", false, "điều khiển từ xa: GV tự quyết"},
		{"Steam", "", false, "không có trong danh sách"},
	}
	for _, c := range cases {
		if got := isMacSystemApp(c.name, c.bundle); got != c.want {
			t.Errorf("%s (%s) [%s] = %v, muốn %v", c.name, c.bundle, c.why, got, c.want)
		}
	}
}
