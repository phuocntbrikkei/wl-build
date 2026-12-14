//go:build linux

package blocker

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func getPPID(pid uint32) uint32 {
	statusBytes, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	lines := strings.Split(string(statusBytes), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "PPid:") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				if ppid, err := strconv.ParseUint(parts[1], 10, 32); err == nil {
					return uint32(ppid)
				}
			}
		}
	}
	return 0
}

func isDescendantOf(pid, targetPid uint32) bool {
	curr := pid
	for i := 0; i < 10; i++ { // limits lookup to 10 ancestor levels
		ppid := getPPID(curr)
		if ppid == 0 {
			return false
		}
		if ppid == targetPid {
			return true
		}
		curr = ppid
	}
	return false
}

type ProcessInfo struct {
	PID  uint32
	PPID uint32
	Name string // /proc/<pid>/comm
	Exe  string // readlink /proc/<pid>/exe
}

func readComm(pid uint32) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readExe(pid uint32) string {
	exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	return exe
}

// readParent: tiến trình cha và file chạy của pid (dùng khi đi ngược lên cây tiến trình).
func readParent(pid uint32) (ppid uint32, exe string) {
	return getPPID(pid), readExe(pid)
}

func readCmdline(pid uint32) []string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil
	}
	parts := strings.Split(string(bytes.TrimRight(b, "\x00")), "\x00")
	return parts
}

// getVisibleProcesses: tiến trình có giao diện của người dùng hiện tại (đọc được /proc/<pid>/maps
// và nạp thư viện giao diện). Chạy giống nhau trên phiên X11 và Wayland.
func getVisibleProcesses() (map[uint32]ProcessInfo, error) {
	files, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	procs := make(map[uint32]ProcessInfo)
	for _, f := range files {
		if !f.IsDir() {
			continue
		}
		pid64, err := strconv.ParseUint(f.Name(), 10, 32)
		if err != nil {
			continue
		}
		pid := uint32(pid64)

		mapsBytes, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
		if err != nil {
			// Skip processes we don't own (permission denied)
			continue
		}
		if !linuxMapsHasGUI(string(mapsBytes)) {
			continue
		}

		procName := readComm(pid)
		if procName == "" {
			continue
		}
		procs[pid] = ProcessInfo{PID: pid, PPID: getPPID(pid), Name: procName, Exe: readExe(pid)}
	}

	return procs, nil
}

const procCacheTTL = 2 * time.Second

var (
	procCacheMu  sync.Mutex
	procCacheAt  time.Time
	procCacheMap map[uint32]ProcessInfo
	procCacheErr error
)

// cachedGetVisibleProcesses — như getVisibleProcesses nhưng dùng chung kết quả trong procCacheTTL
// giữa checkAndReport (chu kỳ 3s) và SnapshotOpenApps (chu kỳ 20s), tránh quét /proc 2 lần.
func cachedGetVisibleProcesses() (map[uint32]ProcessInfo, error) {
	procCacheMu.Lock()
	defer procCacheMu.Unlock()
	if time.Since(procCacheAt) < procCacheTTL {
		return procCacheMap, procCacheErr
	}
	procs, err := getVisibleProcesses()
	procCacheMap, procCacheErr = procs, err
	procCacheAt = time.Now()
	return procs, err
}

// linuxApp: 1 ứng dụng đang mở (gộp các tiến trình con chạy cùng file, vd tab Firefox, renderer Chrome).
type linuxApp struct {
	PID    uint32 // tiến trình gốc của ứng dụng
	Name   string // tên tiến trình gốc
	System bool   // ứng dụng của hệ điều hành (sysapps_lnx.go)
}

// openLinuxApps: các ứng dụng có giao diện đang mở, trừ chính app này (kể cả tiến trình con của nó).
func openLinuxApps() ([]linuxApp, error) {
	procs, err := cachedGetVisibleProcesses()
	if err != nil {
		return nil, err
	}

	ownExec := ""
	if execPath, err := os.Executable(); err == nil {
		ownExec = linuxCommKey(filepath.Base(execPath))
	}
	home, _ := os.UserHomeDir()
	myPid := uint32(os.Getpid())

	seen := make(map[uint32]bool, len(procs))
	apps := make([]linuxApp, 0, len(procs))
	for pid, info := range procs {
		if pid == myPid || isDescendantOf(pid, myPid) {
			continue
		}
		// Tiến trình con chạy cùng file với cha (tab Firefox "Isolated Web Co", renderer Chrome...)
		// được xét theo tiến trình gốc: cho phép "firefox" thì tab không bị diệt, chặn thì chỉ báo 1 lần.
		root := linuxSameExeRoot(pid, info.PPID, info.Exe, readParent)
		if root != pid {
			if _, ok := procs[root]; ok {
				continue // tiến trình gốc cũng có giao diện, sẽ được xét ở lượt của nó
			}
		}
		if seen[root] {
			continue
		}
		seen[root] = true

		name := info.Name
		if root != pid {
			if c := readComm(root); c != "" {
				name = c
			}
		}
		if ownExec != "" && linuxCommKey(name) == ownExec {
			continue
		}

		p := linuxProc{Comm: name, Exe: info.Exe}
		if linuxInterpreterFamily(strings.ToLower(filepath.Base(info.Exe))) != "" {
			p.Args = readCmdline(root)
			p.Cwd, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", root))
		}
		apps = append(apps, linuxApp{PID: root, Name: name, System: isLinuxSystemApp(p, home)})
	}
	return apps, nil
}

// SnapshotOpenApps trả về danh sách ứng dụng đang mở có giao diện (loại trừ chính app này và các process hệ thống).
func (b *Blocker) SnapshotOpenApps() []WindowInfo {
	apps, err := openLinuxApps()
	if err != nil {
		log.Printf("[BLOCKER] SnapshotOpenApps failed: %v", err)
		return nil
	}
	out := make([]WindowInfo, 0, len(apps))
	for _, app := range apps {
		if !app.System {
			out = append(out, WindowInfo{PID: app.PID, Title: app.Name, ProcessName: app.Name})
		}
	}
	return out
}

func (b *Blocker) checkAndReport() {
	b.mu.Lock()
	keywords := make([]string, len(b.allowedKeywords))
	copy(keywords, b.allowedKeywords)
	b.mu.Unlock()

	if len(keywords) == 0 {
		return
	}

	apps, err := openLinuxApps()
	if err != nil {
		log.Printf("[BLOCKER] Failed to get visible processes: %v", err)
		return
	}

	for _, app := range apps {
		// 1. Luôn cho phép ứng dụng của hệ điều hành (sysapps_lnx.go)
		if app.System {
			continue
		}

		// 2. Check if the process name contains any allowed keywords
		nameLower := strings.ToLower(app.Name)
		allowed := false
		for _, kw := range keywords {
			if matchesAllowedKeyword(kw, nameLower, nameLower) {
				allowed = true
				break
			}
		}

		// 3. Không được phép: báo vi phạm và (nếu bật) buộc đóng cả ứng dụng
		if !allowed {
			if b.OnBlocked != nil {
				b.OnBlocked(app.Name, app.Name)
			}
			if b.KillOnBlock {
				terminateProcess(app.PID)
			}
			log.Printf("[BLOCKER] Unauthorized application blocked: %s (PID: %d)", app.Name, app.PID)
		}
	}
}

// terminateProcess buộc đóng 1 tiến trình theo PID (ứng dụng không cho phép).
func terminateProcess(pid uint32) {
	_ = syscall.Kill(int(pid), syscall.SIGKILL)
}
