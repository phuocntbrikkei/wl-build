package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"client/internal/guard"
	"client/internal/khaothilogin"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Đăng nhập Rikkei LMS Connect bằng PHIÊN LMS SẴN CÓ — không phải nhập lại mật khẩu, không
// qua reCAPTCHA của lms-student.
//
// Luồng (NavigateToLogin):
//  1. WebView chính mở {LmsStudentURL}/privacy-policy — trang công khai cùng origin với
//     lms-student, không gọi API cần đăng nhập nên không tranh refresh token với chính trang.
//  2. Bộ quét (authStorageScanner) tiêm lmsLoginScanJS vào trang, đọc phiên lms-student
//     (cookie lms_access_token + localStorage lms_auth_session):
//     - access token còn hạn -> chuyển tới http://127.0.0.1:34115/login-lms?token=&n=
//     - hết hạn nhưng còn refresh token -> làm mới cùng origin (/v1/auth/refresh-token),
//     ghi lại phiên đúng định dạng của lms-student rồi chuyển như trên
//     - không có phiên / không phải sinh viên / làm mới thất bại -> sang trang đăng nhập
//     của SC (STUDENT_PORTAL_URL: email + mật khẩu, SC gọi auth-service kênh internal nên
//     không có reCAPTCHA).
//  3. /login-lms đổi token qua SC /api/student/resolve (SC tự kiểm chứng token với LMS) lấy
//     studentRkId + token phiên client, lưu phiên rồi nạp lại giao diện app.
//
// Quá lmsProbeTimeout mà chưa quyết được (trang không tải được, mạng treo) thì app tự chuyển
// sang trang đăng nhập SC.
//
// Phiên đọc ở đây là phiên lms-student TRONG WEBVIEW CỦA APP (hồ sơ SimpleCare/WebView2),
// không phải phiên trong Chrome/Edge của sinh viên — trình duyệt không cho đọc chéo hồ sơ.

// LmsStudentURL: địa chỉ lms-student. CỐ ĐỊNH lúc build
// (-ldflags "-X main.LmsStudentURL=https://..."), không đọc biến môi trường: token đọc từ
// origin này được đem đi đổi lấy phiên app, không để trỏ sang trang giả.
var LmsStudentURL = "https://lms-student.rikkei.edu.vn"

const (
	lmsProbePath      = "/privacy-policy"
	lmsProbeTimeout   = 20 * time.Second
	lmsCallbackPath   = "/login-lms"
	lmsSessionKey     = "lms_auth_session" // lms-student: src/constants/auth.constants.ts
	lmsAccessTokenKey = "lms_access_token" // lms-student: src/constants/app.constants.ts
)

// Tách lời gọi runtime Wails để test được (không có cửa sổ thật).
var execJSFn = runtime.WindowExecJS

func localCallbackURL(path string) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", localServerPort, path)
}

func lmsStudentBase() string {
	return strings.TrimRight(strings.TrimSpace(LmsStudentURL), "/")
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func newLoginNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Không có nguồn ngẫu nhiên: để rỗng -> /login-lms từ chối, sinh viên đăng nhập bằng mật khẩu.
		return ""
	}
	return hex.EncodeToString(b)
}

// jsString trả chuỗi JS an toàn để nhúng vào script (JSON escape cả < > & và U+2028/2029).
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// NavigateToLogin: thử dùng phiên lms-student sẵn có, không có thì sang trang đăng nhập SC.
func (a *App) NavigateToLogin() {
	a.beginLmsLogin(false)
}

// beginLmsLogin bắt đầu một lượt đăng nhập LMS. clearWebSession: xoá phiên lms-student trong
// WebView trước (đăng xuất chủ động — nếu không, lượt sau sẽ tự đăng nhập lại đúng tài khoản cũ).
func (a *App) beginLmsLogin(clearWebSession bool) {
	a.setLocalBrowserActive(false)
	a.mu.Lock()
	a.expectingLogin = true
	a.lmsNonce = newLoginNonce()
	a.lmsClearSession = clearWebSession
	a.lmsProbeUntil = time.Now().Add(lmsProbeTimeout)
	a.lmsHandoffBusy = false
	a.mu.Unlock()
	guard.SuppressFor(5 * time.Second)
	execJSFn(a.ctx, "window.location.href = "+jsString(lmsStudentBase()+lmsProbePath))
}

type lmsScanConfig struct {
	LmsHost  string `json:"lmsHost"`
	Fallback string `json:"fallback"`
	Callback string `json:"callback"`
	DoneURL  string `json:"doneUrl"`
	Nonce    string `json:"nonce"`
	Clear    bool   `json:"clear"`
}

func (a *App) lmsScanConfigLocked() lmsScanConfig {
	return lmsScanConfig{
		LmsHost:  hostOf(lmsStudentBase()),
		Fallback: STUDENT_PORTAL_URL,
		Callback: localCallbackURL(lmsCallbackPath),
		DoneURL:  localCallbackURL("/login-done"),
		Nonce:    a.lmsNonce,
		Clear:    a.lmsClearSession,
	}
}

// lmsLoginScanJS: script tiêm vào WebView mỗi giây khi đang chờ đăng nhập. Chạy lặp lại được:
// window.__rkLmsc đánh dấu trang đã quyết định (đang chuyển đi) để không chạy lần hai.
func lmsLoginScanJS(cfg lmsScanConfig) string {
	c, _ := json.Marshal(cfg)
	return `(function(){try{
var C=` + string(c) + `;
if(window.__rkLmsc)return;
var host=location.host.toLowerCase();
// Trang đăng nhập của SC: xong thì chuyển tới {sc}/login/done?studentRkId=... -> đẩy về app.
if(host!==C.lmsHost&&location.pathname.indexOf("/login/done")!==-1){
  window.__rkLmsc=1;location.replace(C.doneUrl+location.search);return;
}
if(host!==C.lmsHost)return;
var KEY=` + jsString(lmsSessionKey) + `,CK=` + jsString(lmsAccessTokenKey) + `;
function go(u){window.__rkLmsc=1;location.replace(u);}
function fallback(){if(location.href.indexOf(C.fallback)===0)return;go(C.fallback);}
function clearSession(){try{localStorage.removeItem(KEY);}catch(e){}document.cookie=CK+"=; Max-Age=0; path=/";}
if(C.clear){clearSession();fallback();return;}
if(document.body&&!document.getElementById("__rk_lmsc")){
  var d=document.createElement("div");d.id="__rk_lmsc";
  d.style.cssText="position:fixed;inset:0;z-index:2147483647;display:flex;align-items:center;justify-content:center;background:#f1f5f9;color:#334155;font:600 15px 'Segoe UI',system-ui,sans-serif";
  d.textContent="Đang kiểm tra phiên đăng nhập LMS…";document.body.appendChild(d);
}
function handoff(t){go(C.callback+"?token="+encodeURIComponent(t)+"&n="+encodeURIComponent(C.nonce));}
function fresh(t){try{var p=t.split(".")[1].replace(/-/g,"+").replace(/_/g,"/");
  var e=JSON.parse(atob(p+"===".slice((p.length+3)%4))).exp;
  return typeof e!=="number"||e*1000>Date.now()+60000;}catch(e){return true;}}
var s=null;try{s=JSON.parse(localStorage.getItem(KEY)||"null");}catch(e){}
var u=s&&s.user;
// Giống isStudentUser của lms-student: chỉ hồ sơ STUDENT còn hoạt động.
if(!u||u.userProfile!=="STUDENT"||u.isBlocked===true||u.isActive===false){fallback();return;}
var m=document.cookie.match(new RegExp("(?:^|;\\s*)"+CK+"=([^;]+)"));
var tok="";try{tok=m?decodeURIComponent(m[1]):"";}catch(e){}
if(tok&&fresh(tok)){handoff(tok);return;}
if(!s.refreshToken){fallback();return;}
if(window.__rkLmscRefreshing)return;
window.__rkLmscRefreshing=1;
fetch("/v1/auth/refresh-token",{method:"POST",headers:{"Content-Type":"application/json"},credentials:"include",body:JSON.stringify({refreshToken:s.refreshToken})})
.then(function(r){if(!r.ok){if(r.status===401||r.status===403)clearSession();throw 0;}return r.json();})
.then(function(p){var t=p&&p.data;if(!t||!t.accessToken||!t.refreshToken)throw 0;
  // Ghi lại đúng như lms-student (auth-session.ts): refresh token đã xoay, giữ phiên web dùng tiếp được.
  document.cookie=CK+"="+encodeURIComponent(t.accessToken)+"; path=/; SameSite=Lax"+(location.protocol==="https:"?"; Secure":"");
  localStorage.setItem(KEY,JSON.stringify({user:u,refreshToken:t.refreshToken}));
  handoff(t.accessToken);})
.catch(function(){fallback();});
}catch(e){}})();`
}

// lmsProbeTimeoutJS: hết hạn chờ mà WebView vẫn ở lms-student / trang lỗi -> sang trang SC.
func lmsProbeTimeoutJS(cfg lmsScanConfig) string {
	return `(function(){try{
if(location.host.toLowerCase()===` + jsString(cfg.LmsHost) + `||!/^https?:$/.test(location.protocol)){
  window.__rkLmsc=1;location.replace(` + jsString(cfg.Fallback) + `);
}}catch(e){}})();`
}

// authStorageScanner: khi chưa đăng nhập và đang chờ, mỗi giây tiêm bộ quét vào WebView.
func (a *App) authStorageScanner() {
	for {
		a.mu.Lock()
		waiting := a.expectingLogin && a.student == nil
		cfg := a.lmsScanConfigLocked()
		timedOut := waiting && !a.lmsProbeUntil.IsZero() && time.Now().After(a.lmsProbeUntil) && !a.lmsHandoffBusy
		if timedOut {
			a.lmsProbeUntil = time.Time{}
			a.lmsClearSession = false
		}
		a.mu.Unlock()

		if waiting {
			if timedOut {
				log.Printf("[LOGIN-LMS] quá %s chưa xác định được phiên LMS -> trang đăng nhập SC", lmsProbeTimeout)
				execJSFn(a.ctx, lmsProbeTimeoutJS(cfg))
			}
			execJSFn(a.ctx, lmsLoginScanJS(cfg))
		}
		time.Sleep(1 * time.Second)
	}
}

// handleLoginLMS: GET /login-lms?token=&n= — bộ quét chuyển WebView tới đây khi thấy phiên
// lms-student. Chỉ nhận Host loopback, nonce của lượt đăng nhập hiện tại (dùng 1 lần), không
// bật CORS: trang khác (kể cả mở trong trình duyệt ngoài) không tự đăng nhập app được.
func (a *App) handleLoginLMS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !khaothilogin.IsLoopbackHost(r.Host, localServerPort) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	q := r.URL.Query()
	token := strings.TrimSpace(q.Get("token"))
	nonce := q.Get("n")

	a.mu.Lock()
	expecting := a.expectingLogin
	nonceOK := a.lmsNonce != "" && subtle.ConstantTimeCompare([]byte(nonce), []byte(a.lmsNonce)) == 1
	if expecting && nonceOK {
		a.lmsNonce = "" // dùng 1 lần
		a.lmsHandoffBusy = true
	}
	a.mu.Unlock()

	if !expecting {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ignored"))
		return
	}
	if !nonceOK || token == "" {
		log.Printf("[LOGIN-LMS] từ chối: nonce không hợp lệ hoặc thiếu token")
		a.redirectToPasswordLogin(w, r)
		return
	}

	st, err := a.resolveStudentViaSC(token)
	a.mu.Lock()
	a.lmsHandoffBusy = false
	a.mu.Unlock()
	if err != nil || st == nil || st.StudentID <= 0 {
		log.Printf("[LOGIN-LMS] resolve thất bại: %v", err)
		a.redirectToPasswordLogin(w, r)
		return
	}

	a.saveSession(st)
	log.Printf("[LOGIN-LMS] %s (%s / rk=%d) đăng nhập bằng phiên LMS", st.FullName, st.StudentCode, st.StudentID)
	a.mu.Lock()
	a.expectingLogin = false
	a.lmsProbeUntil = time.Time{}
	a.mu.Unlock()
	refreshAfterLoginFn(a)
	a.finishLoginCallback(w, "")
}

// redirectToPasswordLogin: không dùng được phiên LMS -> trang đăng nhập SC (email + mật khẩu).
func (a *App) redirectToPasswordLogin(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.lmsProbeUntil = time.Time{}
	a.lmsClearSession = false
	a.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, STUDENT_PORTAL_URL, http.StatusSeeOther)
}
