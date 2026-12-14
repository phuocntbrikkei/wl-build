package khaothilogin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Vector chuẩn RFC 7636 Appendix B.
func TestChallengeRFC7636Vector(t *testing.T) {
	got := Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("challenge sai: %s", got)
	}
}

func TestBeginBuildsLoginURL(t *testing.T) {
	f := NewFlow()
	raw, err := f.Begin("https://khaothi.rikkei.edu.vn/", "lmsconnect")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "khaothi.rikkei.edu.vn" || u.Path != "/app-login" {
		t.Fatalf("URL sai: %s", raw)
	}
	q := u.Query()
	if q.Get("client") != "lmsconnect" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("query sai: %v", q)
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(q.Get("state")) {
		t.Fatalf("state sai định dạng: %q", q.Get("state"))
	}
	verifier, ok := f.Consume(q.Get("state"))
	if !ok {
		t.Fatal("state vừa sinh phải dùng được")
	}
	if len(verifier) < 43 || len(verifier) > 128 {
		t.Fatalf("verifier dài %d, RFC 7636 đòi 43–128", len(verifier))
	}
	if Challenge(verifier) != q.Get("code_challenge") {
		t.Fatal("code_challenge phải = S256(verifier)")
	}
}

func TestConsumeIsSingleUse(t *testing.T) {
	f := NewFlow()
	raw, _ := f.Begin("https://k.example", "lmsconnect")
	state := mustQuery(t, raw).Get("state")
	if _, ok := f.Consume(state); !ok {
		t.Fatal("lần đầu phải được")
	}
	if _, ok := f.Consume(state); ok {
		t.Fatal("dùng lại state phải bị từ chối")
	}
}

func TestConsumeWrongStateClearsPending(t *testing.T) {
	f := NewFlow()
	raw, _ := f.Begin("https://k.example", "lmsconnect")
	state := mustQuery(t, raw).Get("state")
	if _, ok := f.Consume("sai-state-sai-state-sai"); ok {
		t.Fatal("state lệch phải bị từ chối")
	}
	if _, ok := f.Consume(state); ok {
		t.Fatal("sau một lần lệch, phiên chờ phải bị huỷ")
	}
}

func TestNewBeginReplacesOld(t *testing.T) {
	// Consume nào cũng huỷ phiên chờ, nên kiểm hai ý trên hai Flow riêng.
	a := NewFlow()
	first, _ := a.Begin("https://k.example", "lmsconnect")
	_, _ = a.Begin("https://k.example", "lmsconnect")
	if _, ok := a.Consume(mustQuery(t, first).Get("state")); ok {
		t.Fatal("state cũ phải hết hiệu lực khi bắt đầu phiên mới")
	}

	b := NewFlow()
	_, _ = b.Begin("https://k.example", "lmsconnect")
	second, _ := b.Begin("https://k.example", "lmsconnect")
	if _, ok := b.Consume(mustQuery(t, second).Get("state")); !ok {
		t.Fatal("state mới phải dùng được")
	}
}

func TestConsumeExpired(t *testing.T) {
	f := NewFlow()
	now := time.Now()
	f.now = func() time.Time { return now }
	raw, _ := f.Begin("https://k.example", "lmsconnect")
	f.now = func() time.Time { return now.Add(PendingTTL + time.Second) }
	if _, ok := f.Consume(mustQuery(t, raw).Get("state")); ok {
		t.Fatal("quá 10 phút phải hết hạn")
	}
}

func TestCancel(t *testing.T) {
	f := NewFlow()
	raw, _ := f.Begin("https://k.example", "lmsconnect")
	f.Cancel()
	if _, ok := f.Consume(mustQuery(t, raw).Get("state")); ok {
		t.Fatal("đã huỷ thì không dùng được")
	}
}

func TestIsLoopbackHost(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:34115":   true,
		"localhost:34115":   true,
		"LOCALHOST:34115":   true,
		"127.0.0.1":         false,
		"127.0.0.1:34116":   false,
		"evil.com:34115":    false,
		"attacker.rebind.x": false,
		"":                  false,
	}
	for host, want := range cases {
		if got := IsLoopbackHost(host, 34115); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, muốn %v", host, got, want)
		}
	}
}

func TestExchangeSuccess(t *testing.T) {
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/student/login/khaothi" {
			t.Errorf("gọi sai: %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"studentId":      9000000000001,
			"fullName":       "Thí Sinh Ngoài",
			"email":          "ts@ngoai.vn",
			"studentCode":    "KT001",
			"clientToken":    "tok",
			"clientTokenExp": "2026-12-16T00:00:00Z",
			"identitySource": "KHAOTHI",
			"chatEnabled":    false,
		})
	}))
	defer srv.Close()

	res, err := Exchange(srv.Client(), srv.URL, "c0de", "verif")
	if err != nil {
		t.Fatal(err)
	}
	if gotBody["code"] != "c0de" || gotBody["codeVerifier"] != "verif" {
		t.Fatalf("body sai: %v", gotBody)
	}
	if res.StudentID != 9000000000001 || res.IdentitySource != "KHAOTHI" || res.ChatEnabled == nil || *res.ChatEnabled {
		t.Fatalf("kết quả sai: %+v", res)
	}
}

func TestExchangeErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusBadRequest, `{"code":"KHAOTHI_CODE_INVALID"}`, ErrCodeInvalid},
		{http.StatusForbidden, `{"code":"ACCOUNT_INACTIVE"}`, ErrAccountInactive},
		{http.StatusNotFound, `{"code":"NO_EXAM_ACCESS"}`, ErrNoExamAccess},
		{http.StatusBadGateway, `oops`, ErrNetwork},
		{http.StatusOK, `{"studentId":0}`, ErrCodeInvalid}, // thiếu danh tính = không dùng được
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
		}))
		_, err := Exchange(srv.Client(), srv.URL, "c", "v")
		srv.Close()
		if err == nil || err.Error() != c.want {
			t.Errorf("status %d body %s: lỗi %v, muốn %s", c.status, c.body, err, c.want)
		}
	}
}

func TestExchangeNetworkError(t *testing.T) {
	_, err := Exchange(&http.Client{Timeout: time.Second}, "http://127.0.0.1:1", "c", "v")
	if err == nil || err.Error() != ErrNetwork {
		t.Fatalf("muốn %s, được %v", ErrNetwork, err)
	}
}

func mustQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil || !strings.Contains(raw, "?") {
		t.Fatalf("URL hỏng: %s", raw)
	}
	return u.Query()
}
