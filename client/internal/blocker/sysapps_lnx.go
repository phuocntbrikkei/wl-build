package blocker

import (
	"path"
	"strings"
)

// Ứng dụng / tiến trình của Linux luôn được phép (GV không cần thêm vào danh sách).
//
// Client Linux không liệt kê cửa sổ (Wayland không cho app thường làm việc này) mà quét
// /proc: tiến trình nào nạp thư viện giao diện (GTK, QtGui, X11, Wayland) là "app có giao
// diện" (blocker_linux.go). Cách này chạy giống nhau trên phiên X11 và Wayland, nên danh sách
// dưới đây gồm thành phần của cả hai loại phiên: Xorg / Xwayland, compositor Wayland
// (gnome-shell, kwin_wayland, sway, Hyprland...), WM X11 (xfwm4, marco, openbox, i3...).
//
// Tên tiến trình đọc ở /proc/<pid>/comm: tối đa 15 ký tự (vd "gnome-calculator" ->
// "gnome-calculato"), nên mọi tên được cắt còn 15 ký tự trước khi so.
//
// Luật (isLinuxSystemApp):
//  1. Tên có trong linuxAnywhereApps (app giám sát, công cụ lập trình, terminal bên thứ ba):
//     cho phép dù cài ở đâu (thường nằm trong thư mục home hoặc là AppImage).
//  2. Tên có trong linuxSystemNames hoặc bắt đầu bằng một tiền tố trong linuxSystemPrefixes
//     (thành phần của hệ điều hành / môi trường desktop, ứng dụng mặc định): chỉ cho phép khi
//     file chạy là của hệ thống (linuxExeTrusted). Chép một game vào thư mục home rồi đặt tên
//     "nautilus", hay chạy game Windows qua Wine với tên "nautilus.exe", đều không lọt.
//
// Không tự cho phép: trình duyệt (Firefox, Chromium, GNOME Web), chat / email, điều khiển máy
// từ xa (TeamViewer, AnyDesk, RustDesk, Remmina, GNOME Connections), trợ lý AI, trò chơi,
// nghe nhạc / xem phim -> GV tự quyết.
//
// Phần giải thích cho GV ở lms-admin: UI_TEXT.monitorLists.osAppsGroups.

const linuxCommMaxLen = 15

// linuxSystemNames: thành phần hệ điều hành và ứng dụng mặc định (chỉ tin khi chạy từ thư mục hệ thống).
var linuxSystemNames = toCommSet(
	// --- Display server: X11 (Xorg chạy dưới quyền user khi đăng nhập bằng GDM) và Xwayland
	"xorg", "x", "xwayland",

	// --- GNOME (Wayland & X11), GNOME Flashback
	"gnome-shell", "mutter", "mutter-x11-frames", "gnome-session", "gnome-session-binary",
	"gnome-flashback", "gnome-panel", "metacity", "gjs", "goa-daemon", "goa-identity-service",
	"gnome-keyring-daemon", "gnome-keyring", "gnome-settings-daemon", "gvfsd", "tracker3",
	"localsearch-3", "zeitgeist", "gnome-initial-setup", "gnome-tour", "gnome-extensions-app",
	"gnome-software", "gnome-firmware", "snap-store", "firmware-updater", "update-manager",
	"update-notifier", "software-properties-gtk", "deja-dup", "deja-dup-monitor",
	"check-new-release-gtk", "do-release-upgrade", // Ubuntu báo / nâng cấp lên bản mới

	// --- KDE Plasma (Wayland & X11)
	"kwin_wayland", "kwin_x11", "plasmashell", "ksmserver", "kded5", "kded6", "kglobalaccel",
	"kglobalaccel5", "kglobalacceld", "kaccess", "kactivitymanagerd", "krunner", "baloorunner",
	"ksystemstats", "xembedsniproxy", "gmenudbusmenuproxy", "discovernotifier",
	"xwaylandvideobridge", "kwalletd", "kwalletd5", "kwalletd6", "ksecretd", "kiod5", "kiod6",
	"kioworker", "kioslave5", "kioexec", "kio-fuse", "klauncher", "kdeinit5", "ksplashqml",
	"kuiserver", "kuiserver5", "kded", "kmix", "kalendarac", "korgac", "kclockd", "drkonqi",
	"kdeconnectd", "kdeconnect-indicator", "kdesu", "khelpcenter", "kmenuedit", "kcharselect",
	"filelight",

	// --- Xfce
	"xfwm4", "xfdesktop", "xfsettingsd", "xfconfd", "tumblerd", "light-locker",
	"xiccd", "catfish",

	// --- Cinnamon / Linux Mint
	"cinnamon", "muffin", "nemo-desktop", "pix", "mintupdate", "mintinstall", "mintreport",
	"mintreport-tray", "mintwelcome", "mintsources", "mintdrivers", "mintbackup",

	// --- MATE
	"marco", "wnck-applet", "clock-applet", "notification-area-applet",

	// --- LXQt / LXDE
	"lxpanel", "lxpolkit", "lxsession", "lxappearance", "lxrandr", "lxtask", "screengrab",

	// --- elementary OS (Pantheon), Deepin, Budgie
	"gala", "wingpanel", "plank", "startdde", "magpie",

	// --- Compositor Wayland (wlroots...) và WM X11
	"river", "wayfire", "labwc", "niri", "weston", "openbox", "fluxbox", "jwm", "dwm", "qtile",
	"herbstluftwm", "spectrwm", "leftwm", "i3", "i3bar", "awesome", "bspwm", "compiz", "picom",
	"compton", "xcompmgr",

	// --- Thanh trạng thái, trình mở ứng dụng, hình nền, khoá màn hình, phím tắt (X11 & Wayland)
	"waybar", "eww", "ags", "quickshell", "yambar", "sfwbar", "ironbar", "polybar", "tint2",
	"lemonbar", "xmobar", "conky", "rofi", "wofi", "fuzzel", "tofi", "dmenu", "bemenu", "wmenu",
	"anyrun", "walker", "ulauncher", "albert", "swww", "swww-daemon", "wpaperd", "feh",
	"nitrogen", "xwallpaper", "wlogout", "avizo", "wob", "i3lock", "xss-lock", "xautolock",
	"xscreensaver", "xlock", "gnome-screensaver", "sxhkd", "xbindkeys", "unclutter",
	"redshift", "redshift-gtk", "wlsunset", "gammastep", "gammastep-indicator", "kanshi",

	// --- Lệnh X11 / Wayland chạy lúc đăng nhập (đặt màn hình, bàn phím, clipboard...)
	"xrandr", "xset", "xsetroot", "xrdb", "xmodmap", "setxkbmap", "xinput", "xprop", "xdotool",
	"xwininfo", "xhost", "xsettingsd", "wlr-randr", "wl-paste", "wl-copy", "cliphist", "grim",
	"slurp", "swappy",

	// --- Đăng nhập / phiên
	"gdm", "gdm3", "sddm", "lightdm", "lxdm", "slim", "greetd", "startx", "xinit",
	"dbus-daemon", "dbus-launch", "systemd",

	// --- Terminal mặc định của các môi trường desktop
	"xterm", "uxterm", "gnome-terminal", "gnome-terminal-server", "gnome-console", "kgx",
	"ptyxis", "ptyxis-agent", "konsole", "lxterminal", "qterminal", "tilix", "terminator",
	"deepin-terminal", "urxvt", "urxvtd", "rxvt", "sakura", "st", "foot", "footclient",
	"blackbox",

	// --- Bộ gõ (tắt là không gõ được tiếng Việt)
	"ibus-daemon", "ibus-x11", "fcitx", "fcitx5", "uim", "scim", "sogou-qimpanel", "gcin",
	"kimpanel", "im-config",

	// --- Âm thanh, mạng, Bluetooth, pin, ổ đĩa trên khay hệ thống
	"pipewire", "wireplumber", "pulseaudio", "pavucontrol", "pavucontrol-qt", "pwvucontrol",
	"pasystray", "volumeicon", "nm-applet", "nm-tray", "nm-connection-editor", "iwgtk",
	"cbatticon", "udiskie", "snixembed", "stalonetray", "trayer",

	// --- Thông báo, xác thực quyền, mật khẩu keyring / SSH / GPG, clipboard, hộp thoại
	"dunst", "mako", "fnott", "notify-osd", "notification-daemon", "xfce-polkit", "soteria",
	"pkttyagent", "pkexec", "ssh-askpass", "ksshaskpass", "x11-ssh-askpass", "copyq", "clipit",
	"parcellite", "diodon", "xclip", "xsel", "clipman", "greenclip", "glycin", "zenity", "yad",
	"kdialog", "canberra-gtk-play", "gtk-launch",

	// --- Hỗ trợ tiếp cận (đọc màn hình, bàn phím ảo)
	"orca", "onboard", "xbrlapi",

	// --- Máy ảo: VirtualBox, VMware, QEMU/SPICE (copy-paste, đổi kích thước màn hình)
	"vboxclient", "spice-vdagent", "vmtoolsd",

	// --- Driver, máy in
	"nvidia-settings", "hp-systray", "system-config-printer",

	// --- Ứng dụng mặc định: quản lý file
	"nautilus", "nemo", "caja", "thunar", "dolphin", "pcmanfm", "pcmanfm-qt",
	// Soạn thảo văn bản
	"gnome-text-editor", "gedit", "kate", "kwrite", "mousepad", "xed", "pluma", "featherpad",
	"leafpad", "deepin-editor",
	// Máy tính
	"gnome-calculator", "kcalc", "galculator", "qalculate-gtk", "deepin-calculator",
	// Xem ảnh / PDF, chụp màn hình, máy quét, camera, ghi âm
	"eog", "eom", "loupe", "gwenview", "ristretto", "xviewer", "shotwell", "lximage-qt",
	"gpicview", "deepin-image-viewer", "evince", "okular", "papers", "atril", "xreader",
	"deepin-reader", "gnome-screenshot", "spectacle", "deepin-screen-recorder", "simple-scan",
	"snapshot", "cheese", "gnome-sound-recorder",
	// Nén file
	"file-roller", "ark", "engrampa", "xarchiver", "deepin-compressor",
	// Cài đặt, theo dõi hệ thống, ổ đĩa, phần mềm, trợ giúp, lịch, đồng hồ...
	"gnome-control-center", "systemsettings", "systemsettings5", "kcmshell5", "kcmshell6",
	"kinfocenter", "gnome-system-monitor", "ksysguard", "deepin-system-monitor", "qps",
	"gnome-disks", "baobab", "partitionmanager", "synaptic", "dnfdragora", "apport-gtk",
	"abrt-applet", "seapplet", "gnome-tweaks", "gnome-logs", "gnome-power-statistics",
	"gnome-characters", "gnome-font-viewer", "gnome-clocks", "gnome-calendar", "gnome-contacts",
	"gnome-weather", "gnome-maps", "yelp", "seahorse", "kgpg", "kwalletmanager5", "qt5ct",
	"qt6ct",

	// --- Diệt virus / tường lửa
	"clamtk", "clamav", "gufw", "firewalld", "firewall-applet", "firewall-config",

	// --- WebKit dùng chung cho nhiều app GTK (Trợ giúp, Lịch...): app mẹ vẫn bị xét riêng
	"webkit2gtk", "webkitwebprocess", "webkitnetworkprocess",
)

// linuxSystemPrefixes: họ tiến trình của cùng một thành phần hệ thống (so theo tiền tố,
// cũng chỉ tin khi chạy từ thư mục hệ thống).
var linuxSystemPrefixes = []string{
	// GNOME
	"gnome-shell-", "gnome-session-", "gnome-terminal-", "gsd-", "gvfsd-", "gvfs-",
	"tracker-miner-", "tracker-extract", "localsearch-", "zeitgeist-", "evolution-", "org.gnome.",
	"gcr-", "gcr4-",
	// KDE
	"plasma", "startplasma", "kwin_", "kscreen", "org_kde_", "akonadi", "baloo", "kcminit",
	// Xfce, Cinnamon / Mint, MATE, LXQt, Budgie, COSMIC, elementary, Deepin, Unity
	"xfce4-", "cinnamon-", "csd-", "xapp", "mate-", "lxqt-", "budgie-", "cosmic-",
	"io.elementary.", "pantheon-", "dde-", "unity-", "indicator-", "ayatana-",
	// Hệ sinh thái Hyprland / Sway / nwg, WM X11 gồm nhiều tiến trình
	"hypr", "sway", "nwg-", "icewm", "fvwm", "xmonad", "enlightenment",
	// Chung cho mọi môi trường
	"xdg-", "at-spi", "systemd-", "snapd-", "network-manager-", "power-profiles-", "polkit-",
	"ibus-", "fcitx-", "fcitx5-", "blueman-", "pinentry", "vmware-user", "pamac", "gpk-",
	"webkit",
}

// linuxAnywhereApps: cho phép theo tên dù cài ở đâu (thường nằm trong thư mục home / AppImage).
var linuxAnywhereApps = toCommSet(
	// Chính app giám sát
	"client", "simple_care", "simple_care_v1.0", "simple_care_v1.1", "simple_care_v1.2",
	"simple_care_v1.3", "wails",
	// Công cụ lập trình (lớp học lập trình)
	"code", "code-insiders", "cursor", "windsurf", "goland", "idea", "pycharm", "webstorm",
	"clion", "rider", "studio", "eclipse", "sublime_text", "rescide", "docker desktop",
	"docker-desktop", "github-desktop", "gitkraken",
	// Terminal bên thứ ba
	"kitty", "alacritty", "wezterm", "wezterm-gui", "ghostty", "hyper",
)

// linuxUserWritableDirs: nơi người dùng thường tự chép file vào được (không cần quyền root).
var linuxUserWritableDirs = []string{
	"/home/", "/var/home/", "/root/", "/tmp/", "/var/tmp/", "/dev/shm/", "/run/user/",
	"/media/", "/run/media/", "/mnt/",
}

// linuxLoaders: Wine / Proton, trình nạp ELF, giả lập CPU — tên tiến trình do chương trình được
// chạy quyết định (vd game Windows "nautilus.exe"), không bao giờ là thành phần hệ thống.
var linuxLoaders = []string{"wine", "ld-linux", "ld-musl", "ld.so", "box64", "box86", "qemu-", "fexinterpreter", "fexloader"}

// linuxInterpreters: chạy hộ một script, tên tiến trình lấy theo tên script.
var linuxInterpreters = []string{"python", "perl", "ruby", "node", "gjs", "java", "lua", "php", "tclsh", "wish"}

// linuxProc: thông tin 1 tiến trình đọc từ /proc.
type linuxProc struct {
	Comm string   // /proc/<pid>/comm
	Exe  string   // readlink /proc/<pid>/exe ("" nếu không đọc được)
	Args []string // /proc/<pid>/cmdline, chỉ cần khi Exe là trình thông dịch
	Cwd  string   // readlink /proc/<pid>/cwd, chỉ cần khi Exe là trình thông dịch
}

// toCommSet: chuẩn hoá về chữ thường, cắt còn 15 ký tự như /proc/<pid>/comm.
func toCommSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[linuxCommKey(it)] = true
	}
	return m
}

func linuxCommKey(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if len(n) > linuxCommMaxLen {
		n = n[:linuxCommMaxLen]
	}
	return n
}

// isLinuxSystemApp: tiến trình có được tự cho phép không. home = thư mục home của người dùng.
func isLinuxSystemApp(p linuxProc, home string) bool {
	n := linuxCommKey(p.Comm)
	if n == "" {
		return false
	}
	if linuxAnywhereApps[n] {
		return true
	}
	if !linuxSystemNames[n] && !hasAnyPrefix(n, linuxSystemPrefixes) && !isXfcePanelPlugin(n) {
		return false
	}
	return linuxExeTrusted(p, home)
}

// isXfcePanelPlugin: plugin của thanh panel Xfce (khay hệ thống, âm lượng, thông báo...) chạy bằng
// wrapper-2.0 nhưng tự đổi tên thành "panel-<số>-<plugin>", vd "panel-6-systray" (thấy trên phiên Xfce thật).
func isXfcePanelPlugin(n string) bool {
	rest, ok := strings.CutPrefix(n, "panel-")
	return ok && rest != "" && rest[0] >= '0' && rest[0] <= '9'
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// linuxExeTrusted: file chạy là của hệ thống (/usr, /opt, snap, flatpak...), không phải file
// người dùng tự chép vào home / tmp / USB, và không phải Wine / trình nạp chạy hộ chương trình khác.
func linuxExeTrusted(p linuxProc, home string) bool {
	if p.Exe == "" {
		return true // không đọc được đường dẫn: tin theo tên
	}
	exe := strings.TrimSuffix(p.Exe, " (deleted)")
	if isLinuxUserPath(exe, home) {
		return false
	}
	base := strings.ToLower(path.Base(exe))
	if hasAnyPrefix(base, linuxLoaders) {
		return false
	}
	// Script chạy qua trình thông dịch (vd blueman-applet chạy bằng python3): file script cũng
	// phải là của hệ thống. Bỏ qua khi tiến trình mang chính tên trình thông dịch (vd "gjs").
	if family := linuxInterpreterFamily(base); family != "" && !strings.HasPrefix(linuxCommKey(p.Comm), family) {
		script := linuxScriptArg(p.Args, p.Cwd)
		return script != "" && !isLinuxUserPath(script, home)
	}
	return true
}

func isLinuxUserPath(p, home string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "/memfd:") {
		return true
	}
	home = strings.TrimSuffix(home, "/")
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return true
	}
	return hasAnyPrefix(p, linuxUserWritableDirs)
}

func linuxInterpreterFamily(base string) string {
	for _, family := range linuxInterpreters {
		if strings.HasPrefix(base, family) {
			return family
		}
	}
	return ""
}

// linuxGUILibs: tiến trình nạp một trong các thư viện này (đọc ở /proc/<pid>/maps) là app có
// giao diện. X11 và Wayland đều có mặt: app chạy thẳng trên Wayland nạp libwayland-client, app
// X11 (kể cả qua Xwayland) nạp libX11; GTK / Qt nạp cả hai tuỳ phiên. Qt chỉ tính QtGui: dịch
// vụ nền của KDE chỉ dùng QtCore không phải app có giao diện.
var linuxGUILibs = []string{"libgtk", "libQt5Gui", "libQt6Gui", "libQtGui", "libX11", "libwayland-client"}

func linuxMapsHasGUI(maps string) bool {
	for _, lib := range linuxGUILibs {
		if strings.Contains(maps, lib) {
			return true
		}
	}
	return false
}

// linuxSameExeRoot: đi ngược lên cây tiến trình khi cha chạy cùng file với pid, trả về tiến trình
// trên cùng còn cùng file (chính pid nếu cha khác file hoặc không đọc được file chạy).
// parentOf(x) trả về cha của x và file chạy của x.
func linuxSameExeRoot(pid, ppid uint32, exe string, parentOf func(pid uint32) (ppid uint32, exe string)) uint32 {
	exe = strings.TrimSuffix(exe, " (deleted)")
	if exe == "" {
		return pid
	}
	root := pid
	for i := 0; i < 16 && ppid > 1; i++ {
		grand, parentExe := parentOf(ppid)
		if strings.TrimSuffix(parentExe, " (deleted)") != exe {
			break
		}
		root, ppid = ppid, grand
	}
	return root
}

// linuxScriptArg: đường dẫn script = tham số đầu tiên không bắt đầu bằng "-" (sau argv[0]).
func linuxScriptArg(args []string, cwd string) string {
	for _, a := range args[min(1, len(args)):] {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if path.IsAbs(a) {
			return path.Clean(a)
		}
		if cwd == "" {
			return ""
		}
		return path.Join(cwd, a)
	}
	return ""
}
