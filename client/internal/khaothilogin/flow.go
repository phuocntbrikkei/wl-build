// Package khaothilogin: đăng nhập LMS Connect bằng tài khoản khảo thí (thí sinh ngoài).
//
// App mở trang /app-login của khaothi-student trong WebView chính, khảo thí chuyển về
// loopback của app (http://127.0.0.1:34115/auth/khaothi/callback?code=&state=), app đổi
// code + PKCE verifier qua SC lấy phiên. state chống login-CSRF; verifier chỉ nằm trong
// RAM nên tiến trình khác bắt được code cũng không đổi được (RFC 7636 / RFC 8252).
//
// Spec: re-khaothi-api docs/superpowers/specs/2026-11-16-lms-connect-dang-nhap-thi-sinh-khao-thi-design.md §3.3
package khaothilogin

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PendingTTL: thời gian chờ thí sinh đăng nhập trên trang khảo thí.
const PendingTTL = 10 * time.Minute

// Mã lỗi trả cho giao diện (khớp bảng §4 của spec).
const (
	ErrExpired         = "LOGIN_EXPIRED"
	ErrCodeInvalid     = "KHAOTHI_CODE_INVALID"
	ErrAccountInactive = "ACCOUNT_INACTIVE"
	ErrNoExamAccess    = "NO_EXAM_ACCESS"
	ErrNetwork         = "NETWORK"
)

type pending struct {
	state     string
	verifier  string
	createdAt time.Time
}

// Flow giữ đúng MỘT phiên đăng nhập đang chờ (bắt đầu phiên mới thì huỷ phiên cũ).
type Flow struct {
	mu      sync.Mutex
	pending *pending
	now     func() time.Time
}

func NewFlow() *Flow { return &Flow{now: time.Now} }

func randomB64(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Challenge = BASE64URL(SHA256(verifier)) không padding (RFC 7636 §4.2).
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Begin sinh state + verifier mới (huỷ phiên cũ) và trả URL trang /app-login.
func (f *Flow) Begin(khaothiStudentURL, client string) (string, error) {
	state, err := randomB64(32) // 43 ký tự
	if err != nil {
		return "", err
	}
	verifier, err := randomB64(48) // 64 ký tự
	if err != nil {
		return "", err
	}
	base, err := url.Parse(strings.TrimRight(khaothiStudentURL, "/") + "/app-login")
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("client", client)
	q.Set("state", state)
	q.Set("code_challenge", Challenge(verifier))
	q.Set("code_challenge_method", "S256")
	base.RawQuery = q.Encode()

	f.mu.Lock()
	f.pending = &pending{state: state, verifier: verifier, createdAt: f.now()}
	f.mu.Unlock()
	return base.String(), nil
}

// Consume kiểm state và trả verifier. Mọi lần gọi đều huỷ phiên chờ (dùng 1 lần, lệch
// state cũng huỷ để không đoán thử được).
func (f *Flow) Consume(state string) (string, bool) {
	f.mu.Lock()
	p := f.pending
	f.pending = nil
	f.mu.Unlock()
	if p == nil || state == "" || f.now().Sub(p.createdAt) > PendingTTL {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(p.state), []byte(state)) != 1 {
		return "", false
	}
	return p.verifier, true
}

// Cancel huỷ phiên đang chờ (đăng xuất / thí sinh bấm Quay lại).
func (f *Flow) Cancel() {
	f.mu.Lock()
	f.pending = nil
	f.mu.Unlock()
}

// IsLoopbackHost: header Host phải đúng 127.0.0.1:<port> hoặc localhost:<port> - chặn
// DNS rebinding (trang lạ trỏ tên miền của nó về 127.0.0.1).
func IsLoopbackHost(host string, port int) bool {
	h, p, err := net.SplitHostPort(strings.TrimSpace(host))
	if err != nil || p != strconv.Itoa(port) {
		return false
	}
	h = strings.ToLower(h)
	return h == "127.0.0.1" || h == "localhost"
}

// Result: phiên SC trả về sau khi đổi code (cùng cấu trúc /login/done + nguồn danh tính).
type Result struct {
	StudentID      int64  `json:"studentId"`
	FullName       string `json:"fullName"`
	Email          string `json:"email"`
	StudentCode    string `json:"studentCode"`
	ClientToken    string `json:"clientToken"`
	ClientTokenExp string `json:"clientTokenExp"`
	IdentitySource string `json:"identitySource"`
	ChatEnabled    *bool  `json:"chatEnabled,omitempty"`
}

// Exchange gửi code + verifier lên SC (SC đổi với khảo thí server-to-server).
// Lỗi trả về là một trong các mã Err*.
func Exchange(client *http.Client, scBase, code, verifier string) (*Result, error) {
	body, _ := json.Marshal(map[string]string{"code": code, "codeVerifier": verifier})
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(scBase, "/")+"/api/student/login/khaothi", bytes.NewReader(body))
	if err != nil {
		return nil, errors.New(ErrNetwork)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New(ErrNetwork)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	if resp.StatusCode != http.StatusOK {
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &e)
		switch e.Code {
		case ErrCodeInvalid, ErrAccountInactive, ErrNoExamAccess:
			return nil, errors.New(e.Code)
		}
		if resp.StatusCode >= 500 {
			return nil, errors.New(ErrNetwork)
		}
		return nil, errors.New(ErrCodeInvalid)
	}
	var res Result
	if err := json.Unmarshal(raw, &res); err != nil || res.StudentID <= 0 || strings.TrimSpace(res.ClientToken) == "" {
		return nil, errors.New(ErrCodeInvalid)
	}
	return &res, nil
}
