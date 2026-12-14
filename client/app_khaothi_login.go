package main

import (
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"regexp"
	"sync"
	"time"

	"client/internal/guard"
	"client/internal/khaothilogin"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Đăng nhập Rikkei LMS Connect bằng TÀI KHOẢN KHẢO THÍ (thí sinh ngoài, không có tài
// khoản LMS). Spec: re-khaothi-api docs/superpowers/specs/
// 2026-11-16-lms-connect-dang-nhap-thi-sinh-khao-thi-design.md §3.3.
//
// Luồng: NavigateToKhaothiLogin → WebView chính mở {KhaothiStudentURL}/app-login (state +
// PKCE) → khảo thí chuyển về http://127.0.0.1:34115/auth/khaothi/callback?code=&state= →
// app đổi code + verifier qua SC (/api/student/login/khaothi) → lưu phiên → nạp lại app.

// KhaothiStudentURL: địa chỉ khaothi-student. CỐ ĐỊNH lúc build
// (-ldflags "-X main.KhaothiStudentURL=https://..."), cố ý KHÔNG đọc biến môi trường để
// sinh viên không trỏ được app sang trang đăng nhập giả.
var KhaothiStudentURL = "https://khaothi.rikkei.edu.vn"

const (
	khaothiLoginClient = "lmsconnect"
	localServerPort    = 34115
)

var (
	khaothiFlow = khaothilogin.NewFlow()

	loginErrorMu   sync.Mutex
	loginErrorCode string

	khaothiCodePattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

	// Tách lời gọi runtime Wails để test được handler (không có cửa sổ thật).
	reloadAppFn         = runtime.WindowReloadApp
	refreshAfterLoginFn = func(a *App) { go a.refreshStudentData() }
)

func setLoginError(code string) {
	loginErrorMu.Lock()
	loginErrorCode = code
	loginErrorMu.Unlock()
}

// GetLoginError trả (rồi xoá) mã lỗi đăng nhập gần nhất để màn đăng nhập báo cho thí sinh.
func (a *App) GetLoginError() string {
	loginErrorMu.Lock()
	defer loginErrorMu.Unlock()
	code := loginErrorCode
	loginErrorCode = ""
	return code
}

func (a *App) khaothiLoginEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.version.Features.KhaothiLogin
}

// NavigateToKhaothiLogin mở trang đăng nhập thí sinh của khảo thí trong WebView chính.
func (a *App) NavigateToKhaothiLogin() error {
	if !a.khaothiLoginEnabled() {
		return errors.New("Đăng nhập bằng tài khoản khảo thí chưa được bật")
	}
	loginURL, err := khaothiFlow.Begin(KhaothiStudentURL, khaothiLoginClient)
	if err != nil {
		return err
	}
	a.setLocalBrowserActive(false)
	// Không để bộ quét đăng nhập LMS tiêm JS vào trang khảo thí.
	a.mu.Lock()
	a.expectingLogin = false
	a.mu.Unlock()
	guard.SuppressFor(5 * time.Second)
	runtime.WindowExecJS(a.ctx, fmt.Sprintf("window.location.href = %q", loginURL))
	return nil
}

// handleKhaothiCallback: GET /auth/khaothi/callback?code=&state= | ?error=cancelled&state=
// Chỉ nhận Host loopback (chặn DNS rebinding), không bật CORS.
func (a *App) handleKhaothiCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !khaothilogin.IsLoopbackHost(r.Host, localServerPort) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	q := r.URL.Query()

	if q.Get("error") == "cancelled" {
		khaothiFlow.Cancel()
		a.finishLoginCallback(w, "")
		return
	}

	verifier, ok := khaothiFlow.Consume(q.Get("state"))
	if !ok {
		a.finishLoginCallback(w, khaothilogin.ErrExpired)
		return
	}
	code := q.Get("code")
	if !khaothiCodePattern.MatchString(code) {
		a.finishLoginCallback(w, khaothilogin.ErrCodeInvalid)
		return
	}

	res, err := khaothilogin.Exchange(&http.Client{Timeout: 12 * time.Second}, API_BASE, code, verifier)
	if err != nil {
		log.Printf("[KHAOTHI-LOGIN] đổi code thất bại: %v", err)
		a.finishLoginCallback(w, err.Error())
		return
	}
	st := &StudentData{
		StudentID:      res.StudentID,
		FullName:       res.FullName,
		Email:          res.Email,
		StudentCode:    res.StudentCode,
		ClientToken:    res.ClientToken,
		ClientTokenExp: res.ClientTokenExp,
		IdentitySource: res.IdentitySource,
		ChatEnabled:    res.ChatEnabled,
	}
	a.saveSession(st)
	log.Printf("[KHAOTHI-LOGIN] %s (rk=%d, %s) đăng nhập", st.StudentCode, st.StudentID, st.IdentitySource)
	refreshAfterLoginFn(a)
	a.finishLoginCallback(w, "")
}

// finishLoginCallback (dùng chung khảo thí + phiên LMS) ghi mã lỗi (nếu có) rồi đưa WebView về giao diện app.
func (a *App) finishLoginCallback(w http.ResponseWriter, errCode string) {
	setLoginError(errCode)
	guard.SuppressFor(5 * time.Second)
	reloadAppFn(a.ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html lang="vi"><head><meta charset="utf-8"><title>%s</title></head>`+
		`<body style="font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;height:100vh;color:#334155">%s</body></html>`,
		html.EscapeString("Rikkei Lms Connect"), html.EscapeString("Đang vào ứng dụng…"))
}
