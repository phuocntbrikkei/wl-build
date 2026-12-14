//go:build windows

package blocker

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetWindowLongW           = user32.NewProc("GetWindowLongW")
	procGetAncestor              = user32.NewProc("GetAncestor")
	procEnumChildWindows         = user32.NewProc("EnumChildWindows")

	dwmapi                    = syscall.NewLazyDLL("dwmapi.dll")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")

	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

const (
	GW_OWNER         = 4
	WS_EX_TOOLWINDOW = 0x00000080
	DWMWA_CLOAKED    = 14
)

func isRealGUIWindow(hwnd uintptr) bool {
	// 1. Phải đang hiển thị
	ret, _, _ := procIsWindowVisible.Call(hwnd)
	if ret == 0 {
		return false
	}

	// 2. Không được có chủ sở hữu (phải là cửa sổ chính - top-level)
	owner, _, _ := procGetWindow.Call(hwnd, GW_OWNER)
	if owner != 0 {
		return false
	}

	// 3. Không phải là tool window (WS_EX_TOOLWINDOW)
	gwlExStyle := int32(-20) // GWL_EXSTYLE = -20
	style, _, _ := procGetWindowLongW.Call(hwnd, uintptr(gwlExStyle))
	if (style & WS_EX_TOOLWINDOW) != 0 {
		return false
	}

	// 4. Không bị cloaked bởi DWM (ví dụ: app UWP bị treo/chạy ngầm, màn hình ảo)
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, DWMWA_CLOAKED, uintptr(unsafe.Pointer(&cloaked)), 4)
	if hr == 0 && cloaked != 0 {
		return false
	}

	return true
}

func getProcessMap() (map[uint32]string, map[uint32]uint32, error) {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil, err
	}
	defer syscall.CloseHandle(snapshot)

	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))

	err = syscall.Process32First(snapshot, &pe)
	if err != nil {
		return nil, nil, err
	}

	pm := make(map[uint32]string)
	parents := make(map[uint32]uint32)
	for {
		name := syscall.UTF16ToString(pe.ExeFile[:])
		pm[pe.ProcessID] = name
		parents[pe.ProcessID] = pe.ParentProcessID

		err = syscall.Process32Next(snapshot, &pe)
		if err != nil {
			break
		}
	}
	return pm, parents, nil
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), length+1)
	return syscall.UTF16ToString(buf)
}

var (
	enumWindowsMutex sync.Mutex
	enumWindowsList  []WindowInfo
	enumProcessMap   map[uint32]string
	enumParentMap    map[uint32]uint32
)

var enumWindowsCallback = syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[BLOCKER] Callback panic recovered: %v", r)
		}
	}()

	if !isRealGUIWindow(hwnd) {
		return 1
	}

	// Kiểm tra xem chủ sở hữu gốc (root owner) của cửa sổ này có thuộc về app ta hay không
	rootHwnd, _, _ := procGetAncestor.Call(hwnd, 3) // GA_ROOTOWNER = 3
	if rootHwnd != 0 {
		var rootPid uint32
		procGetWindowThreadProcessId.Call(rootHwnd, uintptr(unsafe.Pointer(&rootPid)))
		if rootPid == uint32(os.Getpid()) {
			return 1 // Cửa sổ thuộc về WebView2 / app của ta, bỏ qua không quét
		}
	}

	title := getWindowText(hwnd)
	if title == "" {
		return 1
	}

	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))

	procName := enumProcessMap[pid]
	// Ứng dụng Store (UWP) vẽ trong khung cửa sổ của ApplicationFrameHost.exe: xét đúng tiến trình
	// app bên trong, nếu không mọi app Store (WhatsApp, Messenger...) đều lọt vì khung là của Windows.
	if strings.EqualFold(procName, applicationFrameHost) {
		if hosted := hostedAppPID(hwnd, pid); hosted != 0 {
			if name := enumProcessMap[hosted]; name != "" {
				pid, procName = hosted, name
			}
		}
	}
	if procName == "" {
		procName = "Unknown"
	}

	enumWindowsList = append(enumWindowsList, WindowInfo{
		PID:         pid,
		Title:       title,
		ProcessName: procName,
	})

	return 1
})

func EnumerateGUIWindows() ([]WindowInfo, map[uint32]uint32, error) {
	pMap, parentMap, err := getProcessMap()
	if err != nil {
		return nil, nil, err
	}

	enumWindowsMutex.Lock()
	defer enumWindowsMutex.Unlock()

	enumWindowsList = make([]WindowInfo, 0, 100)
	enumProcessMap = pMap
	enumParentMap = parentMap

	procEnumWindows.Call(enumWindowsCallback, 0)

	// Clean up map reference so GC can reclaim it
	enumProcessMap = nil
	enumParentMap = nil

	// Copy to a new slice to return safely
	res := make([]WindowInfo, len(enumWindowsList))
	copy(res, enumWindowsList)
	return res, parentMap, nil
}

const applicationFrameHost = "ApplicationFrameHost.exe"

var (
	childScanOwnerPID  uint32
	childScanHostedPID uint32
)

// Chạy trong EnumWindows (đã giữ enumWindowsMutex) nên dùng biến chung an toàn.
var enumChildCallback = syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 && pid != childScanOwnerPID {
		childScanHostedPID = pid
		return 0 // dừng
	}
	return 1
})

// hostedAppPID: PID của app Store nằm trong khung ApplicationFrameHost; 0 nếu không tìm thấy
// (app đang thu nhỏ / tạm dừng — khi đó giữ nguyên khung, coi như của Windows).
func hostedAppPID(frameHwnd uintptr, framePID uint32) uint32 {
	childScanOwnerPID, childScanHostedPID = framePID, 0
	procEnumChildWindows.Call(frameHwnd, enumChildCallback, 0)
	return childScanHostedPID
}

// ── Đường dẫn file của tiến trình (để nhận diện thành phần của Windows theo thư mục) ──

const processQueryLimitedInformation = 0x1000

var systemRoots = windowsRootsFromEnv()

type exePathEntry struct {
	name string
	path string
}

var (
	exePathMu    sync.Mutex
	exePathCache = map[uint32]exePathEntry{}
)

// processExePath: đường dẫn đầy đủ của file chạy; "" nếu không đọc được (tiến trình được bảo vệ).
// Nhớ theo PID + tên (PID có thể bị dùng lại cho tiến trình khác).
func processExePath(pid uint32, name string) string {
	exePathMu.Lock()
	if e, ok := exePathCache[pid]; ok && e.name == name {
		exePathMu.Unlock()
		return e.path
	}
	exePathMu.Unlock()

	path := ""
	if h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid); err == nil {
		buf := make([]uint16, syscall.MAX_LONG_PATH)
		size := uint32(len(buf))
		r, _, _ := procQueryFullProcessImageNameW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if r != 0 {
			path = syscall.UTF16ToString(buf[:size])
		}
		syscall.CloseHandle(h)
	}

	exePathMu.Lock()
	if len(exePathCache) > 512 {
		exePathCache = map[uint32]exePathEntry{}
	}
	exePathCache[pid] = exePathEntry{name: name, path: path}
	exePathMu.Unlock()
	return path
}

// isSystemWindow: cửa sổ thuộc ứng dụng / thành phần của Windows (luôn cho phép, xem sysapps_win.go).
func isSystemWindow(w WindowInfo) bool {
	return isWindowsSystemApp(w.ProcessName, processExePath(w.PID, w.ProcessName), systemRoots)
}

const enumCacheTTL = 2 * time.Second

var (
	enumCacheMu      sync.Mutex
	enumCacheAt      time.Time
	enumCacheWindows []WindowInfo
	enumCacheParents map[uint32]uint32
	enumCacheErr     error
)

// cachedEnumerateGUIWindows — như EnumerateGUIWindows nhưng dùng chung kết quả trong enumCacheTTL
// giữa checkAndReport (chu kỳ 3s) và SnapshotOpenApps (chu kỳ 20s) để tránh quét tiến trình/cửa sổ 2 lần.
func cachedEnumerateGUIWindows() ([]WindowInfo, map[uint32]uint32, error) {
	enumCacheMu.Lock()
	defer enumCacheMu.Unlock()
	if time.Since(enumCacheAt) < enumCacheTTL {
		return enumCacheWindows, enumCacheParents, enumCacheErr
	}
	windows, parents, err := EnumerateGUIWindows()
	enumCacheWindows, enumCacheParents, enumCacheErr = windows, parents, err
	enumCacheAt = time.Now()
	return windows, parents, err
}

// SnapshotOpenApps trả về danh sách ứng dụng đang mở có giao diện (loại trừ chính app này và các app/tiến trình hệ thống).
func (b *Blocker) SnapshotOpenApps() []WindowInfo {
	windows, parentMap, err := cachedEnumerateGUIWindows()
	if err != nil {
		log.Printf("[BLOCKER] SnapshotOpenApps failed: %v", err)
		return nil
	}

	currentExec := ""
	if execPath, err := os.Executable(); err == nil {
		currentExec = strings.ToLower(filepath.Base(execPath))
	}

	myPid := uint32(os.Getpid())
	out := make([]WindowInfo, 0, len(windows))
	for _, w := range windows {
		pNameLower := strings.ToLower(w.ProcessName)
		isOurApp := w.PID == myPid || isDescendant(w.PID, myPid, parentMap)
		if isOurApp || (currentExec != "" && pNameLower == currentExec) || isSystemWindow(w) {
			continue
		}
		out = append(out, w)
	}
	return out
}

func isDescendant(pid, targetPid uint32, parentMap map[uint32]uint32) bool {
	curr := pid
	for i := 0; i < 16; i++ {
		parent, ok := parentMap[curr]
		if !ok || parent == 0 {
			return false
		}
		if parent == targetPid {
			return true
		}
		curr = parent
	}
	return false
}

func (b *Blocker) checkAndReport() {
	b.mu.Lock()
	keywords := make([]string, len(b.allowedKeywords))
	copy(keywords, b.allowedKeywords)
	b.mu.Unlock()

	// Nếu không cấu hình keyword thì không chặn gì cả
	if len(keywords) == 0 {
		return
	}

	currentExec := ""
	if execPath, err := os.Executable(); err == nil {
		currentExec = strings.ToLower(filepath.Base(execPath))
	}

	windows, parentMap, err := cachedEnumerateGUIWindows()
	if err != nil {
		return
	}

	myPid := uint32(os.Getpid())
	for _, w := range windows {
		pNameLower := strings.ToLower(w.ProcessName)
		wTitleLower := strings.ToLower(w.Title)

		// 1. Luôn cho phép chính tiến trình này (kể cả tiến trình con/cháu, đổi tên) và ứng dụng của Windows (sysapps_win.go)
		isOurApp := w.PID == myPid || isDescendant(w.PID, myPid, parentMap)
		if isOurApp || (currentExec != "" && pNameLower == currentExec) || isSystemWindow(w) {
			continue
		}

		// 2. Kiểm tra xem có chứa bất kỳ từ khóa nào được cho phép không
		allowed := false
		for _, kw := range keywords {
			if matchesAllowedKeyword(kw, pNameLower, wTitleLower) {
				allowed = true
				break
			}
		}

		// 3. Không nằm trong whitelist: chụp+ghi vi phạm (throttle trong OnBlocked)
		//    rồi TỰ TẮT ứng dụng.
		if !allowed {
			if b.OnBlocked != nil {
				b.OnBlocked(w.ProcessName, w.Title)
			}
			if b.KillOnBlock {
				terminateProcess(w.PID)
			}
			log.Printf("[BLOCKER] Unauthorized application blocked: %s (PID: %d, Title: %s)", w.ProcessName, w.PID, w.Title)
		}
	}
}

// terminateProcess buộc đóng 1 tiến trình theo PID (ứng dụng không cho phép).
func terminateProcess(pid uint32) {
	const processTerminate = 0x0001
	h, err := syscall.OpenProcess(processTerminate, false, pid)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	_ = syscall.TerminateProcess(h, 1)
}
