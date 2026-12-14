package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// Callback đăng nhập bằng tài khoản khảo thí (app_khaothi_login.go): chỉ Host loopback,
// state dùng 1 lần, đổi code qua SC rồi lưu phiên.

func setupKhaothiCallbackTest(t *testing.T, sc http.HandlerFunc) (*App, *int) {
	t.Helper()
	dir := t.TempDir()
	a := &App{sessionPath: filepath.Join(dir, "session.json")}

	reloads := 0
	oldReload, oldRefresh, oldBase := reloadAppFn, refreshAfterLoginFn, API_BASE
	reloadAppFn = func(context.Context) { reloads++ }
	refreshAfterLoginFn = func(*App) {}
	if sc != nil {
		srv := httptest.NewServer(sc)
		API_BASE = srv.URL
		t.Cleanup(srv.Close)
	}
	t.Cleanup(func() {
		reloadAppFn, refreshAfterLoginFn, API_BASE = oldReload, oldRefresh, oldBase
		khaothiFlow.Cancel()
		setClientToken("", "")
		_ = (&App{}).GetLoginError()
	})
	return a, &reloads
}

func beginState(t *testing.T) string {
	t.Helper()
	raw, err := khaothiFlow.Begin("https://khaothi.example", khaothiLoginClient)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	return u.Query().Get("state")
}

func callCallback(a *App, host, rawQuery string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/auth/khaothi/callback?"+rawQuery, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	a.handleKhaothiCallback(rec, req)
	return rec
}

func TestKhaothiCallbackRejectsForeignHost(t *testing.T) {
	a, reloads := setupKhaothiCallbackTest(t, nil)
	state := beginState(t)

	rec := callCallback(a, "evil.example:34115", "code="+strings.Repeat("a", 32)+"&state="+state)

	if rec.Code != http.StatusForbidden || *reloads != 0 {
		t.Fatalf("Host lạ phải 403, được %d (reload %d)", rec.Code, *reloads)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("không được bật CORS")
	}
}

func TestKhaothiCallbackRejectsPost(t *testing.T) {
	a, _ := setupKhaothiCallbackTest(t, nil)
	req := httptest.NewRequest(http.MethodPost, "/auth/khaothi/callback", nil)
	req.Host = "127.0.0.1:34115"
	rec := httptest.NewRecorder()
	a.handleKhaothiCallback(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST phải 405, được %d", rec.Code)
	}
}

func TestKhaothiCallbackCancelled(t *testing.T) {
	a, reloads := setupKhaothiCallbackTest(t, nil)
	state := beginState(t)

	callCallback(a, "127.0.0.1:34115", "error=cancelled&state="+state)

	if *reloads != 1 || a.GetLoginError() != "" {
		t.Fatal("huỷ: nạp lại app, không báo lỗi")
	}
	if _, ok := khaothiFlow.Consume(state); ok {
		t.Fatal("huỷ xong phiên chờ phải mất")
	}
}

func TestKhaothiCallbackWrongState(t *testing.T) {
	scCalled := false
	a, _ := setupKhaothiCallbackTest(t, func(w http.ResponseWriter, r *http.Request) { scCalled = true })
	beginState(t)

	callCallback(a, "127.0.0.1:34115", "code="+strings.Repeat("a", 32)+"&state=sai")

	if got := a.GetLoginError(); got != "LOGIN_EXPIRED" {
		t.Fatalf("muốn LOGIN_EXPIRED, được %q", got)
	}
	if scCalled || a.CheckLoginStatus() {
		t.Fatal("state sai thì không được gọi SC, không có phiên")
	}
}

func TestKhaothiCallbackBadCode(t *testing.T) {
	a, _ := setupKhaothiCallbackTest(t, nil)
	state := beginState(t)

	callCallback(a, "localhost:34115", "code=not-hex&state="+state)

	if got := a.GetLoginError(); got != "KHAOTHI_CODE_INVALID" {
		t.Fatalf("muốn KHAOTHI_CODE_INVALID, được %q", got)
	}
}

func TestKhaothiCallbackSuccessSavesSession(t *testing.T) {
	var body map[string]string
	a, reloads := setupKhaothiCallbackTest(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"studentId": 9000000000001, "fullName": "Thí Sinh Ngoài", "email": "ts@ngoai.vn",
			"studentCode": "KT001", "clientToken": "tok-1", "clientTokenExp": "2099-01-01T00:00:00Z",
			"identitySource": "KHAOTHI", "chatEnabled": false,
		})
	})
	state := beginState(t)
	code := strings.Repeat("b", 32)

	callCallback(a, "127.0.0.1:34115", "code="+code+"&state="+state)

	if body["code"] != code || body["codeVerifier"] == "" {
		t.Fatalf("SC phải nhận code + verifier, body=%v", body)
	}
	info := a.GetStudentInfo()
	if info == nil || info["studentId"] != int64(9000000000001) || info["identitySource"] != "KHAOTHI" || info["chatEnabled"] != false {
		t.Fatalf("phiên sai: %v", info)
	}
	if currentClientToken() != "tok-1" || *reloads != 1 || a.GetLoginError() != "" {
		t.Fatal("phải đặt token, nạp lại app, không lỗi")
	}
	// Dùng lại cùng URL callback: state đã tiêu → hết hạn, không tạo phiên mới.
	callCallback(a, "127.0.0.1:34115", "code="+code+"&state="+state)
	if got := a.GetLoginError(); got != "LOGIN_EXPIRED" {
		t.Fatalf("gọi lại phải LOGIN_EXPIRED, được %q", got)
	}
}

func TestKhaothiCallbackScRejects(t *testing.T) {
	a, _ := setupKhaothiCallbackTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"NO_EXAM_ACCESS"}`))
	})
	state := beginState(t)

	callCallback(a, "127.0.0.1:34115", "code="+strings.Repeat("c", 32)+"&state="+state)

	if got := a.GetLoginError(); got != "NO_EXAM_ACCESS" {
		t.Fatalf("muốn NO_EXAM_ACCESS, được %q", got)
	}
	if a.CheckLoginStatus() {
		t.Fatal("SC từ chối thì không có phiên")
	}
}

func TestNavigateToKhaothiLoginNeedsFeatureFlag(t *testing.T) {
	a := &App{}
	if err := a.NavigateToKhaothiLogin(); err == nil {
		t.Fatal("chưa bật tính năng thì phải từ chối")
	}
}
