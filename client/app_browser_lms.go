package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"client/internal/browser"
)

// Trình duyệt tích hợp vào lms-student không phải đăng nhập lại: khi trình duyệt báo đã mở một
// trang lms-student (lượt truy cập), Client xin SC một phiên LMS riêng cho trình duyệt
// (POST /api/student/lms-session, xác thực bằng token phiên client) rồi gửi xuống; trình duyệt
// nạp phiên vào trang (internal/browser/lms_session.go). Mỗi tiến trình trình duyệt xin 1 lần.
//
// SC chỉ có phiên LMS của SV đăng nhập app bằng tài khoản LMS (trang đăng nhập SC hoặc phiên
// lms-student); thí sinh khảo thí và phiên đăng nhập từ trước khi có tính năng thì SC trả 404 ->
// trình duyệt để SV tự đăng nhập như cũ.

const lmsSessionPath = "/api/student/lms-session"

var errNoLmsSession = errors.New("SC chưa có phiên LMS cho sinh viên này")

// Tách để test (không có tiến trình trình duyệt thật). Gán trong init: gán trực tiếp tạo vòng
// khởi tạo (browserLauncher -> handleBrowserVisit -> maybeSeedBrowserLms -> biến này).
var (
	fetchLmsSessionFn func() (*browser.LmsSession, error)
	sendLmsSessionFn  func(a *App, gen uint64, s browser.LmsSession) error
	browserGenFn      func(a *App) uint64
)

func init() {
	fetchLmsSessionFn = fetchLmsBrowserSession
	sendLmsSessionFn = func(a *App, gen uint64, s browser.LmsSession) error {
		return a.browserLauncher().SendLmsSession(gen, s)
	}
	browserGenFn = func(a *App) uint64 { return a.browserLauncher().Generation() }
}

// maybeSeedBrowserLms: gọi cho mỗi lượt truy cập (không bị chặn) của trình duyệt.
func (a *App) maybeSeedBrowserLms(rawURL string) {
	lmsHost := hostOf(lmsStudentBase())
	if lmsHost == "" || hostOf(rawURL) != lmsHost {
		return
	}
	gen := browserGenFn(a)
	a.mu.Lock()
	st := a.student
	if st == nil || st.IdentitySource == "KHAOTHI" || gen == 0 || a.lmsSeedGen == gen {
		a.mu.Unlock()
		return
	}
	a.lmsSeedGen = gen // giữ chỗ: lượt truy cập kế tiếp không xin trùng
	a.mu.Unlock()

	go func() {
		s, err := fetchLmsSessionFn()
		if err != nil {
			if !errors.Is(err, errNoLmsSession) {
				// Lỗi tạm (mạng, SC/auth-service bận): cho phép thử lại ở lượt truy cập sau.
				a.mu.Lock()
				if a.lmsSeedGen == gen {
					a.lmsSeedGen = 0
				}
				a.mu.Unlock()
			}
			log.Printf("[BROWSER-LMS] không lấy được phiên LMS: %v", err)
			return
		}
		s.Host = lmsHost
		if err := sendLmsSessionFn(a, gen, *s); err != nil {
			log.Printf("[BROWSER-LMS] không gửi được phiên xuống trình duyệt: %v", err)
			return
		}
		log.Printf("[BROWSER-LMS] đã gửi phiên LMS cho trình duyệt")
	}()
}

// fetchLmsBrowserSession: X-Client-Token do scAuthTransport gắn. SC trả 404 khi chưa có phiên.
func fetchLmsBrowserSession() (*browser.LmsSession, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := scPostJSON(client, API_BASE+lmsSessionPath, []byte("{}"))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNoLmsSession
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var s browser.LmsSession
	if err := json.Unmarshal(body, &s); err != nil {
		return nil, err
	}
	if s.AccessToken == "" || s.RefreshToken == "" || len(s.User) == 0 {
		return nil, errors.New("phiên LMS thiếu dữ liệu")
	}
	return &s, nil
}

// dropLmsBrowserSession: SV đăng xuất app -> báo SC bỏ phiên LMS đang giữ. tok là token phiên
// client lấy TRƯỚC khi xoá (logout xoá token ngay đầu). Lỗi chỉ ghi log.
func dropLmsBrowserSession(tok string) {
	if strings.TrimSpace(tok) == "" {
		return
	}
	req, err := http.NewRequest(http.MethodDelete, API_BASE+lmsSessionPath, nil)
	if err != nil {
		return
	}
	req.Header.Set(clientTokenHeaderName, tok)
	// Không đi qua scAuthTransport: token cũ bị SC từ chối (401) không được kích đăng xuất lần nữa.
	var rt http.RoundTripper = http.DefaultTransport
	if t, ok := rt.(*scAuthTransport); ok {
		rt = t.base
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: rt}).Do(req)
	if err != nil {
		log.Printf("[BROWSER-LMS] báo SC bỏ phiên LMS thất bại: %v", err)
		return
	}
	_ = resp.Body.Close()
}
