package blocker

import "strings"

// Ứng dụng / tiến trình của macOS luôn được phép (GV không cần thêm vào danh sách).
//
// Luật (isMacSystemApp):
//  1. Bundle ID bắt đầu bằng "com.apple." (mọi ứng dụng, tiện ích, hộp thoại của Apple: Finder,
//     Cài đặt hệ thống, TextEdit, Xem trước, Máy tính, Ghi chú, Terminal, Activity Monitor,
//     hộp thoại cấp quyền, trang đăng nhập WiFi...) -> cho phép, TRỪ macNotAutoAllowedBundles
//     (trình duyệt, nhắn tin / gọi điện, chia sẻ màn hình, phản chiếu iPhone, Siri, giải trí).
//  2. Tên nằm trong macAnywhereApps -> cho phép (bộ gõ, diệt virus, terminal, công cụ lập trình,
//     chính app giám sát).
//  3. Không có bundle ID (tiến trình không đóng gói .app) và tên nằm trong macAppleNames -> cho phép.
//     Có bundle ID mà không phải của Apple thì KHÔNG cho phép theo tên Apple (chặn đổi tên app
//     khác thành "Finder" để lách).
//
// Danh sách hiển thị cho GV ở lms-admin lấy từ simple-care-server (handlers/system_apps.go).

const appleBundlePrefix = "com.apple."

// macNotAutoAllowedBundles: app có sẵn của Apple nhưng dễ dùng để gian lận / giải trí -> GV tự quyết.
var macNotAutoAllowedBundles = toSet(
	"com.apple.Safari", "com.apple.SafariTechnologyPreview", // trình duyệt
	"com.apple.mail", "com.apple.MobileSMS", "com.apple.iChat", "com.apple.FaceTime",
	"com.apple.mobilephone",                                                            // nhắn tin, gọi điện, email
	"com.apple.ScreenSharing", "com.apple.RemoteDesktop", "com.apple.ScreenContinuity", // chia sẻ màn hình, phản chiếu iPhone
	"com.apple.Siri", // trợ lý giọng nói
	"com.apple.Music", "com.apple.TV", "com.apple.QuickTimePlayerX", "com.apple.podcasts", "com.apple.news",
	"com.apple.iBooksX",
	"com.apple.stocks", "com.apple.Chess", "com.apple.gamecenter", "com.apple.games",
	"com.apple.PhotoBooth", "com.apple.findmy", "com.apple.freeform", // giải trí, trò chơi, cộng tác trực tuyến
)

// macAppleNames: tên ứng dụng của Apple, chỉ dùng khi không đọc được bundle ID.
var macAppleNames = toSet(
	"finder", "dock", "windowserver", "loginwindow", "systemuiserver", "controlcenter",
	"notificationcenter", "spotlight", "launchpad", "mission control", "accessibilityuiagent",
	"securityagent", "coreservicesuiagent", "usernotificationcenter", "universalaccessauthwarn",
	"system preferences", "system settings", "software update", "app store", "activity monitor",
	"terminal", "textedit", "preview", "calculator", "notes", "stickies", "reminders", "calendar",
	"contacts", "photos", "screenshot", "image capture", "font book",
	"disk utility", "console", "system information", "keychain access", "passwords",
	"archive utility", "installer", "captive network assistant", "wireless diagnostics",
	"bluetooth setup assistant", "dictionary", "automator", "script editor", "shortcuts", "clock",
	"weather", "maps", "home", "voice memos", "digital color meter", "grapher", "migration assistant",
	"boot camp assistant", "audio midi setup", "colorsync utility", "screensaver engine", "xcode",
	"simulator", "system events", "applescript runner", "osascript",
	// Bộ gõ có sẵn của macOS
	"vietnamese", "abc", "kotoeri", "pinyin - simplified", "zhuyin - traditional",
)

// macAnywhereApps: cho phép theo tên dù là app của ai.
var macAnywhereApps = toSet(
	// Bộ gõ (tiếng Việt, tiếng Trung, tiếng Nhật)
	"evkey", "gotiengviet", "openkey", "laban key", "squirrel", "hiragana kakomi input", "kinput2",
	"scim", "ibus",
	// Diệt virus / tường lửa
	"avast", "avast security", "bitdefender", "norton", "sophos", "malwarebytes", "eset",
	"little snitch", "lulu",
	// Terminal & shell
	"iterm", "iterm2", "wezterm", "kitty", "alacritty", "hyper", "bash", "zsh", "sh", "fish",
	// Git & Docker
	"git", "git-credential-manager", "git-credential-osxkeychain", "github desktop", "sourcetree",
	"fork", "docker", "docker desktop",
	// Chính app giám sát
	"client", "simple_care", "simple_care_v1.0", "simple_care_v1.1", "simple_care_v1.2",
	"simple_care_v1.3", "wails",
	// Công cụ lập trình
	"code", "visual studio code", "cursor", "windsurf", "goland", "idea", "intellij idea", "clion",
	"webstorm", "pycharm", "rider", "android studio", "studio", "eclipse", "sublime text", "rescide",
)

// isMacSystemApp: tiến trình (tên hiển thị + bundle ID nếu có) có được tự cho phép không.
func isMacSystemApp(name, bundleID string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	b := strings.ToLower(strings.TrimSpace(bundleID))
	if b != "" {
		if strings.HasPrefix(b, appleBundlePrefix) {
			return !isMacNotAutoAllowedBundle(b)
		}
		return macAnywhereApps[n]
	}
	return macAnywhereApps[n] || macAppleNames[n]
}

// isMacNotAutoAllowedBundle: khớp đúng bundle hoặc bundle con của nó, vd web app tạo từ Safari
// ("com.apple.Safari.WebApp.<id>") vẫn tính là Safari.
func isMacNotAutoAllowedBundle(bundleLower string) bool {
	for denied := range macNotAutoAllowedBundles {
		if bundleLower == denied || strings.HasPrefix(bundleLower, denied+".") {
			return true
		}
	}
	return false
}
