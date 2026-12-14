package blocker

import (
	"sort"
	"testing"
)

const testHome = "/home/sv"

func sysProc(comm string) linuxProc { return linuxProc{Comm: comm, Exe: "/usr/bin/" + comm} }

// Tiến trình thật của các phiên desktop X11 và Wayland (tên như /proc/<pid>/comm, đã cắt 15 ký tự).
// Thiếu một tên ở đây là tiến trình đó bị đóng mỗi 3 giây.
func TestLinuxPhienDesktopX11VaWayland(t *testing.T) {
	sessions := map[string][]string{
		"GNOME Wayland": {
			"gnome-shell", "Xwayland", "mutter-x11-fram", "gnome-session-b", "gsd-xsettings",
			"gsd-media-keys", "ibus-daemon", "ibus-x11", "ibus-extension-", "ibus-engine-bam",
			"xdg-desktop-por", "gnome-shell-cal", "gnome-shell-por", "org.gnome.Shell", "org.gnome.Scree",
			"gjs", "evolution-alarm", "goa-daemon", "at-spi-bus-laun", "at-spi2-registr",
			"snapd-desktop-i", "tracker-miner-f", "localsearch-3", "gcr-prompter", "gnome-keyring-d",
			"nautilus", "gnome-text-edit", "gnome-calculato", "loupe", "evince", "papers", "ptyxis",
			"ptyxis-agent", "kgx", "gnome-control-c", "gnome-system-mo", "update-notifier", "snap-store",
			"gsd-color", "gsd-wacom", "gsd-wwan", "evolution-sourc", "tracker-extract", "eog",
		},
		"GNOME X11 (Xorg), máy ảo": {
			"Xorg", "gnome-shell", "gnome-session-b", "gsd-xsettings", "ibus-x11", "xbrlapi",
			"canberra-gtk-pl", "gnome-terminal-", "VBoxClient", "spice-vdagent", "vmtoolsd",
		},
		"KDE Plasma Wayland": {
			"kwin_wayland", "kwin_wayland_wr", "Xwayland", "plasmashell", "ksmserver", "kded6",
			"kglobalacceld", "kactivitymanage", "xdg-desktop-por", "polkit-kde-auth", "org_kde_powerde",
			"kaccess", "ksecretd", "kwalletd6", "baloorunner", "baloo_file", "DiscoverNotifie",
			"xembedsniproxy", "gmenudbusmenupr", "xwaylandvideobr", "kdeconnectd", "ksystemstats",
			"kiod6", "kioworker", "startplasma-way", "plasma_session", "akonadi_control",
			"kscreen_backend", "kcminit_startup", "kdeinit5", "klauncher", "kioslave5", "plasma_session",
			"ksplashqml", "dolphin", "konsole", "kate", "okular", "gwenview",
			"spectacle", "kcalc", "ark", "systemsettings",
		},
		"KDE Plasma X11": {
			"Xorg", "kwin_x11", "plasmashell", "kded5", "kglobalaccel5", "kwalletd5", "kioslave5",
			"klauncher", "kdeinit5", "ksplashqml", "startplasma-x11",
		},
		"Xfce (X11)": {
			"Xorg", "xfwm4", "xfce4-panel", "xfdesktop", "xfsettingsd", "xfconfd", "xfce4-session",
			"xfce4-power-man", "xfce4-notifyd", "panel-6-systray", "panel-8-pulseau", "panel-10-notifi",
			"panel-14-action", "Thunar", "tumblerd", "mousepad",
			"ristretto", "xfce4-terminal", "light-locker", "nm-applet", "blueman-applet",
		},
		"Cinnamon / Linux Mint": {
			"cinnamon", "cinnamon-sessio", "csd-media-keys", "nemo", "nemo-desktop", "xapp-sn-watcher",
			"xed", "xviewer", "xreader", "pix", "mintupdate", "mintreport-tray",
		},
		"MATE": {
			"marco", "mate-panel", "mate-session", "mate-settings-d", "caja", "pluma", "eom", "atril",
			"engrampa", "mate-terminal", "wnck-applet", "clock-applet", "notification-ar", "mate-calc",
			"ayatana-indicat",
		},
		"LXQt / LXDE": {
			"lxqt-panel", "lxqt-session", "lxqt-policykit-", "pcmanfm-qt", "featherpad", "qterminal",
			"openbox", "lxpanel", "lxsession", "pcmanfm", "lxterminal", "lxpolkit",
		},
		"Sway / Hyprland / niri (Wayland)": {
			"sway", "swaybg", "swayidle", "swaylock", "swaync", "Hyprland", "hyprpaper", "hypridle",
			"hyprlock", "niri", "waybar", "wofi", "fuzzel", "mako", "xdg-desktop-por", "wl-paste",
			"grim", "slurp", "foot", "nwg-panel",
		},
		"i3 / bspwm (X11)": {
			"i3", "i3bar", "bspwm", "sxhkd", "polybar", "picom", "dunst", "rofi", "feh", "xss-lock",
			"i3lock", "setxkbmap", "xrandr", "urxvt", "st",
		},
		"COSMIC / elementary / Budgie / Deepin": {
			"cosmic-comp", "cosmic-panel", "cosmic-files", "gala", "wingpanel", "plank",
			"io.elementary.f", "budgie-panel", "budgie-wm", "dde-dock", "dde-file-manage", "startdde",
			"deepin-terminal",
		},
	}
	names := make([]string, 0, len(sessions))
	for s := range sessions {
		names = append(names, s)
	}
	sort.Strings(names)
	for _, session := range names {
		for _, comm := range sessions[session] {
			if len(comm) > linuxCommMaxLen {
				t.Errorf("[%s] %q dài hơn 15 ký tự, /proc không bao giờ trả tên này", session, comm)
			}
			if !isLinuxSystemApp(sysProc(comm), testHome) {
				t.Errorf("[%s] %q bị coi là app lạ (sẽ bị đóng mỗi 3 giây)", session, comm)
			}
		}
	}
}

func TestLinuxKhongTuChoPhep(t *testing.T) {
	for _, comm := range []string{
		// trình duyệt, chat, email
		"firefox", "Isolated Web Co", "chrome", "chromium", "epiphany", "thunderbird", "evolution",
		"geary", "discord", "telegram-deskto", "zoom", "kdeconnect-app",
		// điều khiển từ xa
		"anydesk", "teamviewer", "rustdesk", "remmina", "krdc", "krfb", "gnome-connectio",
		// game, nhạc, phim
		"steam", "steamwebhelper", "java", "Unity", "unityhub", "hyperrogue", "supertuxkart",
		"gnome-mines", "gnome-chess", "sol", "totem", "showtime", "parole", "vlc", "mpv",
		"rhythmbox", "elisa", "spotify", "stremio", "obs",
		// trước đây lọt vì tên ngắn bị dùng làm tiền tố
		"shutter", "soffice.bin", "",
	} {
		if isLinuxSystemApp(sysProc(comm), testHome) {
			t.Errorf("%q không được tự cho phép", comm)
		}
	}
}

func TestLinuxKhongLotKhiDoiTen(t *testing.T) {
	cases := []struct {
		p    linuxProc
		want bool
		why  string
	}{
		{linuxProc{Comm: "nautilus", Exe: "/usr/bin/nautilus"}, true, "file của hệ thống"},
		{linuxProc{Comm: "nautilus", Exe: "/usr/bin/nautilus (deleted)"}, true, "file vừa được cập nhật"},
		{linuxProc{Comm: "nautilus", Exe: ""}, true, "không đọc được đường dẫn: tin theo tên"},
		{linuxProc{Comm: "nautilus", Exe: "/snap/nautilus/12/usr/bin/nautilus"}, true, "snap"},
		{linuxProc{Comm: "gnome-calculato", Exe: "/app/bin/gnome-calculator"}, true, "flatpak"},
		{linuxProc{Comm: "nautilus", Exe: "/nix/store/abc-nautilus-47/bin/nautilus"}, true, "NixOS"},

		{linuxProc{Comm: "nautilus", Exe: "/home/sv/Downloads/nautilus"}, false, "game chép vào home rồi đổi tên"},
		{linuxProc{Comm: "gnome-shell", Exe: "/home/sv/.local/share/Steam/steamapps/common/x/gnome-shell"}, false, "như trên"},
		{linuxProc{Comm: "nautilus", Exe: "/data/sv/nautilus"}, true, "thư mục /data không phải của người dùng thường"},
		{linuxProc{Comm: "nautilus", Exe: "/var/home/sv/nautilus"}, false, "Fedora Silverblue: home nằm ở /var/home"},
		{linuxProc{Comm: "nautilus", Exe: "/tmp/.mount_GameX/nautilus"}, false, "AppImage đổi tên"},
		{linuxProc{Comm: "nautilus", Exe: "/media/sv/USB/nautilus"}, false, "chạy từ USB"},
		{linuxProc{Comm: "nautilus", Exe: "/memfd:x (deleted)"}, false, "chạy từ bộ nhớ"},
		{linuxProc{Comm: "nautilus", Exe: "/usr/bin/wine64-preloader"}, false, "game Windows đổi tên chạy qua Wine"},
		{linuxProc{Comm: "panel-6-systray", Exe: "/usr/lib/x86_64-linux-gnu/xfce4/panel/wrapper-2.0"}, true, "plugin panel Xfce"},
		{linuxProc{Comm: "panel-1-game", Exe: "/home/sv/panel-1-game"}, false, "đặt tên giống plugin panel nhưng nằm trong home"},
		{linuxProc{Comm: "panel-game", Exe: "/usr/games/panel-game"}, false, "không đúng mẫu panel-<số>-"},
		{linuxProc{Comm: "nautilus", Exe: "/usr/lib/x86_64-linux-gnu/ld-linux-x86-64.so.2"}, false, "chạy qua trình nạp ELF"},

		// Script chạy qua trình thông dịch
		{linuxProc{Comm: "blueman-applet", Exe: "/usr/bin/python3.12", Args: []string{"/usr/bin/python3", "/usr/bin/blueman-applet"}}, true, "applet Bluetooth viết bằng Python"},
		{linuxProc{Comm: "check-new-relea", Exe: "/usr/bin/python3.12", Args: []string{"/usr/bin/python3", "-tt", "/usr/lib/ubuntu-release-upgrader/check-new-release-gtk"}}, true, "Ubuntu báo có bản mới (thấy trên phiên GNOME thật)"},
		{linuxProc{Comm: "mintUpdate", Exe: "/usr/bin/python3.12", Args: []string{"/usr/bin/python3", "-E", "/usr/lib/linuxmint/mintUpdate/mintUpdate.py"}}, true, "app tự đổi tên tiến trình"},
		{linuxProc{Comm: "org.gnome.Shell", Exe: "/usr/bin/gjs-console", Args: []string{"/usr/bin/gjs", "-m", "/usr/share/gnome-shell/org.gnome.Shell.Notifications"}}, true, "thông báo GNOME"},
		{linuxProc{Comm: "gjs", Exe: "/usr/bin/gjs-console", Args: []string{"/usr/bin/gjs", "/home/sv/.local/share/gnome-shell/extensions/ding@rastersoft.com/app/ding.js"}}, true, "tiện ích GNOME cài trong home"},
		{linuxProc{Comm: "nautilus", Exe: "/usr/bin/python3.12", Args: []string{"/home/sv/nautilus", "/home/sv/game.py"}, Cwd: "/home/sv"}, false, "python đổi tên chạy game trong home"},
		{linuxProc{Comm: "nautilus", Exe: "/usr/bin/python3.12", Args: []string{"nautilus", "game.py"}, Cwd: "/home/sv/pygame"}, false, "như trên, đường dẫn tương đối"},
		{linuxProc{Comm: "nautilus", Exe: "/usr/bin/python3.12", Args: []string{"nautilus", "-c", "import game"}}, false, "không xác định được script"},

		// Công cụ lập trình: cài ở đâu cũng được
		{linuxProc{Comm: "code", Exe: "/home/sv/.local/share/vscode/code"}, true, "VS Code bản tar trong home"},
		{linuxProc{Comm: "cursor", Exe: "/tmp/.mount_CursorAb/cursor"}, true, "Cursor AppImage"},
		{linuxProc{Comm: "idea", Exe: "/home/sv/.local/share/JetBrains/Toolbox/apps/intellij-idea/bin/idea"}, true, "IntelliJ cài qua Toolbox"},
	}
	for _, c := range cases {
		if got := isLinuxSystemApp(c.p, testHome); got != c.want {
			t.Errorf("%q (%s) [%s] = %v, muốn %v", c.p.Comm, c.p.Exe, c.why, got, c.want)
		}
	}
	// home do biến môi trường HOME quyết định, có thể nằm ngoài /home
	if isLinuxSystemApp(linuxProc{Comm: "nautilus", Exe: "/srv/home2/sv/nautilus"}, "/srv/home2/sv") {
		t.Error("file trong home (đặt ở /srv/home2) không được tin")
	}
}

func TestLinuxMapsHasGUI(t *testing.T) {
	cases := []struct {
		lib  string
		want bool
		why  string
	}{
		{"/usr/lib/x86_64-linux-gnu/libgtk-4.so.1.1400.2", true, "GTK4 (Wayland hoặc X11)"},
		{"/usr/lib/x86_64-linux-gnu/libgtk-3.so.0.2409.32", true, "GTK3"},
		{"/usr/lib/x86_64-linux-gnu/libQt6Gui.so.6.6.2", true, "Qt6"},
		{"/usr/lib/x86_64-linux-gnu/libQt5Gui.so.5.15.13", true, "Qt5"},
		{"/usr/lib/x86_64-linux-gnu/libX11.so.6.4.0", true, "app X11 / Xwayland, Electron, Java, Wine"},
		{"/usr/lib/x86_64-linux-gnu/libwayland-client.so.0.22.0", true, "app chạy thẳng trên Wayland (SDL, GLFW, winit...)"},
		{"/usr/lib/x86_64-linux-gnu/libQt6Core.so.6.6.2", false, "dịch vụ nền KDE chỉ dùng QtCore"},
		{"/usr/lib/x86_64-linux-gnu/libglib-2.0.so.0.8000.0", false, "dịch vụ nền GLib"},
	}
	for _, c := range cases {
		maps := "7f1c2a400000-7f1c2a428000 r--p 00000000 103:02 1234567 " + c.lib + "\n"
		if got := linuxMapsHasGUI(maps); got != c.want {
			t.Errorf("%s [%s] = %v, muốn %v", c.lib, c.why, got, c.want)
		}
	}
}

func TestLinuxSameExeRoot(t *testing.T) {
	type node struct {
		ppid uint32
		exe  string
	}
	firefox := "/snap/firefox/5000/usr/lib/firefox/firefox"
	chrome := "/opt/google/chrome/chrome"
	tree := map[uint32]node{
		1000: {1, "/usr/lib/systemd/systemd"},
		1100: {1000, "/usr/bin/gnome-shell"},
		2000: {1100, firefox}, // firefox
		2001: {2000, firefox}, // forkserver
		2002: {2001, firefox}, // tab "Isolated Web Co"
		3000: {1100, chrome},  // chrome
		3001: {3000, chrome},  // zygote
		3002: {3001, chrome},  // renderer
		4000: {1100, "/usr/share/code/code"},
		4001: {4000, "/usr/bin/bash"},                           // terminal trong VS Code
		4002: {4001, "/home/sv/.steam/steam/ubuntu12_32/steam"}, // steam chạy từ terminal đó
		5000: {1100, "/usr/lib/firefox/firefox (deleted)"},      // firefox trước khi cập nhật
		5001: {5000, "/usr/lib/firefox/firefox"},
	}
	parentOf := func(pid uint32) (uint32, string) {
		n, ok := tree[pid]
		if !ok {
			return 0, ""
		}
		return n.ppid, n.exe
	}
	cases := []struct {
		pid, want uint32
		why       string
	}{
		{2002, 2000, "tab Firefox xét theo firefox"},
		{3002, 3000, "renderer Chrome xét theo chrome"},
		{4002, 4002, "steam chạy từ terminal của VS Code không ăn theo VS Code"},
		{4000, 4000, "app gốc"},
		{5001, 5000, "file cũ đã bị thay khi cập nhật"},
	}
	for _, c := range cases {
		n := tree[c.pid]
		if got := linuxSameExeRoot(c.pid, n.ppid, n.exe, parentOf); got != c.want {
			t.Errorf("%d [%s] = %d, muốn %d", c.pid, c.why, got, c.want)
		}
	}
	if got := linuxSameExeRoot(42, 1100, "", parentOf); got != 42 {
		t.Errorf("không đọc được file chạy: = %d, muốn 42", got)
	}
}
