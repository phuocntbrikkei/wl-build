package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Đăng nhập bằng phiên LMS sẵn có (app_lms_login.go): /login-lms chỉ nhận Host loopback +
// nonce của lượt hiện tại (dùng 1 lần), đổi token qua SC rồi lưu phiên; lỗi thì về trang SC.

func setupLmsLoginTest(t *testing.T, sc http.HandlerFunc) (*App, *int, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	a := &App{sessionPath: filepath.Join(dir, "session.json")}

	reloads := 0
	var scCalls atomic.Int32
	oldReload, oldRefresh, oldBase, oldExec := reloadAppFn, refreshAfterLoginFn, API_BASE, execJSFn
	reloadAppFn = func(context.Context) { reloads++ }
	refreshAfterLoginFn = func(*App) {}
	execJSFn = func(context.Context, string) {}
	if sc != nil {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scCalls.Add(1)
			sc(w, r)
		}))
		API_BASE = srv.URL
		t.Cleanup(srv.Close)
	}
	t.Cleanup(func() {
		reloadAppFn, refreshAfterLoginFn, API_BASE, execJSFn = oldReload, oldRefresh, oldBase, oldExec
		setClientToken("", "")
		_ = (&App{}).GetLoginError()
	})
	return a, &reloads, &scCalls
}

func resolveOK(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/student/resolve" || r.Method != http.MethodPost {
			t.Errorf("SC nhận sai request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			AccessToken string `json:"accessToken"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.AccessToken != "lms-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"studentId": 42, "studentRkId": 42, "studentCode": "SV042", "fullName": "Nguyen Van A",
			"email": "a@rikkei.edu.vn", "clientToken": "ct-42", "clientTokenExp": time.Now().Add(time.Hour).Format(time.RFC3339),
		})
	}
}

func callLoginLMS(a *App, method, host, rawQuery string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, lmsCallbackPath+"?"+rawQuery, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	a.handleLoginLMS(rec, req)
	return rec
}

const loopback = "127.0.0.1:34115"

func TestLoginLMSRejectsForeignHostAndMethod(t *testing.T) {
	a, _, calls := setupLmsLoginTest(t, resolveOK(t))
	a.beginLmsLogin(false)
	q := "token=lms-token&n=" + a.lmsNonce

	if rec := callLoginLMS(a, http.MethodGet, "evil.example:34115", q); rec.Code != http.StatusForbidden {
		t.Fatalf("Host lạ: mã %d, muốn 403", rec.Code)
	}
	if rec := callLoginLMS(a, http.MethodPost, loopback, q); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: mã %d, muốn 405", rec.Code)
	}
	if calls.Load() != 0 {
		t.Fatal("không được gọi SC")
	}
	if a.lmsNonce == "" {
		t.Fatal("request bị từ chối không được tiêu nonce")
	}
}

func TestLoginLMSIgnoredWhenNotExpecting(t *testing.T) {
	a, reloads, calls := setupLmsLoginTest(t, resolveOK(t))
	rec := callLoginLMS(a, http.MethodGet, loopback, "token=lms-token&n=whatever")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ignored") {
		t.Fatalf("muốn ignored, nhận %d %q", rec.Code, rec.Body.String())
	}
	if calls.Load() != 0 || *reloads != 0 || a.student != nil {
		t.Fatal("không chờ đăng nhập thì không được làm gì")
	}
}

func TestLoginLMSWrongNonceGoesToPasswordLogin(t *testing.T) {
	a, _, calls := setupLmsLoginTest(t, resolveOK(t))
	a.beginLmsLogin(false)
	for _, q := range []string{"token=lms-token&n=sai", "token=lms-token", "n=" + a.lmsNonce} {
		rec := callLoginLMS(a, http.MethodGet, loopback, q)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != STUDENT_PORTAL_URL {
			t.Fatalf("%s: mã %d -> %q, muốn 303 tới trang đăng nhập SC", q, rec.Code, rec.Header().Get("Location"))
		}
	}
	if calls.Load() != 0 || a.student != nil {
		t.Fatal("nonce sai / thiếu token thì không được đổi token")
	}
}

func TestLoginLMSSuccessSavesSessionAndConsumesNonce(t *testing.T) {
	a, reloads, calls := setupLmsLoginTest(t, resolveOK(t))
	a.beginLmsLogin(false)
	nonce := a.lmsNonce
	if len(nonce) != 32 {
		t.Fatalf("nonce %q", nonce)
	}

	rec := callLoginLMS(a, http.MethodGet, loopback, "token=lms-token&n="+nonce)
	if rec.Code != http.StatusOK || *reloads != 1 {
		t.Fatalf("mã %d, reload %d", rec.Code, *reloads)
	}
	if a.student == nil || a.student.StudentID != 42 || a.student.StudentCode != "SV042" {
		t.Fatalf("phiên sai: %+v", a.student)
	}
	if currentClientToken() != "ct-42" {
		t.Fatalf("token phiên client = %q", currentClientToken())
	}
	if a.expectingLogin || a.lmsHandoffBusy || !a.lmsProbeUntil.IsZero() {
		t.Fatal("xong đăng nhập phải tắt trạng thái chờ")
	}

	// Dùng lại nonce cũ (vd trang khác bắn lại URL) không đăng nhập lần nữa.
	a.mu.Lock()
	a.expectingLogin = true
	a.mu.Unlock()
	if rec := callLoginLMS(a, http.MethodGet, loopback, "token=lms-token&n="+nonce); rec.Code != http.StatusSeeOther {
		t.Fatalf("nonce dùng lại: mã %d, muốn 303", rec.Code)
	}
	if calls.Load() != 1 {
		t.Fatalf("SC bị gọi %d lần, muốn 1", calls.Load())
	}
}

func TestLoginLMSResolveFailureGoesToPasswordLogin(t *testing.T) {
	a, reloads, _ := setupLmsLoginTest(t, resolveOK(t))
	a.beginLmsLogin(false)
	rec := callLoginLMS(a, http.MethodGet, loopback, "token=het-han&n="+a.lmsNonce)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != STUDENT_PORTAL_URL {
		t.Fatalf("mã %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	if a.student != nil || *reloads != 0 {
		t.Fatal("SC từ chối token thì không được lưu phiên")
	}
	if !a.expectingLogin || a.lmsHandoffBusy || !a.lmsProbeUntil.IsZero() {
		t.Fatal("vẫn chờ đăng nhập bằng mật khẩu, không còn hẹn giờ kiểm tra phiên LMS")
	}
}

func TestBeginLmsLoginOpensProbePage(t *testing.T) {
	a, _, _ := setupLmsLoginTest(t, nil)
	var got string
	execJSFn = func(_ context.Context, js string) { got = js }

	a.beginLmsLogin(true)
	want := `window.location.href = "https://lms-student.rikkei.edu.vn/privacy-policy"`
	if got != want {
		t.Fatalf("điều hướng %q, muốn %q", got, want)
	}
	if !a.expectingLogin || !a.lmsClearSession || a.lmsProbeUntil.IsZero() {
		t.Fatal("đăng xuất chủ động phải chờ đăng nhập + xoá phiên web")
	}
}

func TestLmsLoginScanJSConfig(t *testing.T) {
	cfg := lmsScanConfig{
		LmsHost:  "lms-student.rikkei.edu.vn",
		Fallback: "https://sc.rikkeiedu.com/login",
		Callback: localCallbackURL(lmsCallbackPath),
		DoneURL:  localCallbackURL("/login-done"),
		Nonce:    `</script>"`,
	}
	js := lmsLoginScanJS(cfg)
	start := strings.Index(js, "var C=") + len("var C=")
	end := strings.Index(js[start:], ";\n") + start
	var back lmsScanConfig
	if err := json.Unmarshal([]byte(js[start:end]), &back); err != nil {
		t.Fatalf("cấu hình nhúng không phải JSON hợp lệ: %v", err)
	}
	if back != cfg {
		t.Fatalf("cấu hình nhúng %+v, muốn %+v", back, cfg)
	}
	if strings.Contains(js, "</script>") {
		t.Fatal("chuỗi nhúng phải được escape")
	}
	if !strings.Contains(js, `"lms_auth_session"`) || !strings.Contains(js, `"lms_access_token"`) {
		t.Fatal("thiếu khoá phiên lms-student")
	}
	if cb, _ := url.Parse(cfg.Callback); cb.Host != loopback {
		t.Fatalf("callback %q", cfg.Callback)
	}
}
