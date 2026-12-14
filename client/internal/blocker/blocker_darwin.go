//go:build darwin

package blocker

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type ProcessInfo struct {
	Name     string
	BundleID string
}

func getVisibleProcesses() (map[uint32]ProcessInfo, error) {
	script := `tell application "System Events"
  set out to ""
  set procList to every process whose visible is true
  repeat with p in procList
    try
      set nameStr to name of p
      set pidVal to unix id of p
      set bid to bundle identifier of p
      if bid is missing value then
        set bid to ""
      end if
      set out to out & nameStr & "|" & pidVal & "|" & bid & "\n"
    on error
      -- ignore
    end try
  end repeat
  return out
end tell`
	cmd := exec.Command("osascript", "-e", script)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	procs := make(map[uint32]ProcessInfo)
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 2 {
			continue
		}
		pName := parts[0]
		pIdStr := parts[1]
		bundleID := ""
		if len(parts) >= 3 {
			bundleID = parts[2]
		}
		var pid uint32
		if _, err := fmt.Sscanf(pIdStr, "%d", &pid); err == nil {
			procs[pid] = ProcessInfo{
				Name:     pName,
				BundleID: bundleID,
			}
		}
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
// giữa checkAndReport (chu kỳ 3s) và SnapshotOpenApps (chu kỳ 20s), tránh gọi osascript 2 lần.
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

// SnapshotOpenApps trả về danh sách ứng dụng đang mở có giao diện (loại trừ chính app này và các process hệ thống).
func (b *Blocker) SnapshotOpenApps() []WindowInfo {
	procs, err := cachedGetVisibleProcesses()
	if err != nil {
		log.Printf("[BLOCKER] SnapshotOpenApps failed: %v", err)
		return nil
	}

	currentExec := ""
	if execPath, err := os.Executable(); err == nil {
		currentExec = strings.ToLower(filepath.Base(execPath))
	}

	myPid := uint32(os.Getpid())
	out := make([]WindowInfo, 0, len(procs))
	for pid, info := range procs {
		pNameLower := strings.ToLower(info.Name)
		if pid == myPid || (currentExec != "" && pNameLower == currentExec) || isMacSystemApp(info.Name, info.BundleID) {
			continue
		}
		out = append(out, WindowInfo{PID: pid, Title: info.Name, ProcessName: info.Name})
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

	currentExec := ""
	if execPath, err := os.Executable(); err == nil {
		currentExec = strings.ToLower(filepath.Base(execPath))
	}

	procs, err := cachedGetVisibleProcesses()
	if err != nil {
		log.Printf("[BLOCKER] Failed to get visible processes: %v", err)
		return
	}

	myPid := uint32(os.Getpid())
	for pid, info := range procs {
		pNameLower := strings.ToLower(info.Name)

		// 1. Luôn cho phép chính app này và ứng dụng của hệ điều hành (sysapps_mac.go)
		if pid == myPid || (currentExec != "" && pNameLower == currentExec) || isMacSystemApp(info.Name, info.BundleID) {
			continue
		}

		// 2. Check if the process name contains any allowed keywords
		allowed := false
		for _, kw := range keywords {
			if matchesAllowedKeyword(kw, pNameLower, pNameLower) {
				allowed = true
				break
			}
		}

		// 3. If not allowed, flag the violation (does not close the application)
		if !allowed {
			if b.OnBlocked != nil {
				b.OnBlocked(info.Name, info.Name)
			}
			if b.KillOnBlock {
				terminateProcess(pid)
			}
			log.Printf("[BLOCKER] Unauthorized application blocked: %s (PID: %d)", info.Name, pid)
		}
	}
}

// terminateProcess buộc đóng 1 tiến trình theo PID (ứng dụng không cho phép).
func terminateProcess(pid uint32) {
	_ = syscall.Kill(int(pid), syscall.SIGKILL)
}
