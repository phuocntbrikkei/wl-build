package browser

import (
	"encoding/json"
	"log"
	"net/url"
	"strings"
)

// NẠP PHIÊN LMS VÀO TRÌNH DUYỆT. lms-student giữ phiên ở cookie lms_access_token (cookie phiên:
// đóng trình duyệt là mất) + localStorage lms_auth_session ({user, refreshToken}); thiếu một
// trong hai là trang coi như chưa đăng nhập. Khi trang lms-student tải xong, Client xin SC một
// phiên LMS riêng cho trình duyệt (xem app_browser_lms.go) và gửi xuống; trình duyệt ghi phiên
// đúng định dạng của lms-student rồi tải lại trang -> vào thẳng, không đăng nhập lại.
//
// Mỗi tiến trình trình duyệt nạp tối đa MỘT lần: sau đó trang tự làm mới token, và nếu sinh viên
// chủ động đăng xuất lms-student trong trình duyệt thì không bị nạp lại.

// LmsSession: phiên Client gửi xuống. Host = tên miền lms-student (chỉ nạp vào đúng tên miền này).
type LmsSession struct {
	Host         string          `json:"host"`
	AccessToken  string          `json:"accessToken"`
	RefreshToken string          `json:"refreshToken"`
	User         json.RawMessage `json:"user"`
}

func (s LmsSession) valid() bool {
	return s.Host != "" && s.AccessToken != "" && s.RefreshToken != "" && lmsUserID(s.User) != ""
}

func lmsUserID(raw json.RawMessage) string {
	var u struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &u)
	return u.ID
}

func hostname(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// setLmsSession: nhận phiên từ Client (luồng giao diện). Trang lms-student đang mở thì nạp ngay.
func (c *Core) setLmsSession(s LmsSession) {
	s.Host = strings.ToLower(strings.TrimSpace(s.Host))
	if !s.valid() {
		return
	}
	c.mu.Lock()
	if c.lmsUsed {
		c.mu.Unlock()
		return
	}
	c.lms = &s
	cur := c.shownURL
	c.mu.Unlock()
	c.seedLms(cur)
}

// seedLms: trang raw vừa tải xong; đúng tên miền lms-student và còn phiên chưa dùng -> nạp.
func (c *Core) seedLms(raw string) {
	h := hostname(raw)
	c.mu.Lock()
	s := c.lms
	if s == nil || c.lmsUsed || h == "" || h != s.Host {
		c.mu.Unlock()
		return
	}
	c.lmsUsed = true
	c.lms = nil
	c.mu.Unlock()
	log.Printf("[BROWSER] nạp phiên LMS vào %s", h)
	c.eng.ContentEval(lmsSeedJS(*s))
}

// lmsSeedJS: đã đăng nhập đúng người (còn cookie + phiên cùng id) thì giữ nguyên; ngược lại ghi
// phiên mới như lms-student (src/lib/auth-session.ts) rồi tải lại để trang đọc phiên.
func lmsSeedJS(s LmsSession) string {
	payload, _ := json.Marshal(map[string]any{
		"accessToken":  s.AccessToken,
		"refreshToken": s.RefreshToken,
		"user":         s.User,
	})
	return `(function(){try{
var S=` + string(payload) + `;
var KEY="lms_auth_session",CK="lms_access_token";
var cur=null;try{cur=JSON.parse(localStorage.getItem(KEY)||"null");}catch(e){}
var has=new RegExp("(?:^|;\\s*)"+CK+"=[^;]+").test(document.cookie);
if(has&&cur&&cur.refreshToken&&cur.user&&cur.user.id===S.user.id)return;
document.cookie=CK+"="+encodeURIComponent(S.accessToken)+"; path=/; SameSite=Lax"+(location.protocol==="https:"?"; Secure":"");
localStorage.setItem(KEY,JSON.stringify({user:S.user,refreshToken:S.refreshToken}));
if(location.pathname.indexOf("/login")===0){location.replace("/dashboard");}else{location.reload();}
}catch(e){}})();`
}
