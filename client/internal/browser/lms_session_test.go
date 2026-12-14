package browser

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

type fakeEngine struct{ evals []string }

func (f *fakeEngine) Navigate(string)       {}
func (f *fakeEngine) LoadHTML(string)       {}
func (f *fakeEngine) Back()                 {}
func (f *fakeEngine) Forward()              {}
func (f *fakeEngine) Reload()               {}
func (f *fakeEngine) Stop()                 {}
func (f *fakeEngine) ToolbarEval(string)    {}
func (f *fakeEngine) ContentEval(js string) { f.evals = append(f.evals, js) }
func (f *fakeEngine) SetWindowTitle(string) {}
func (f *fakeEngine) Focus()                {}
func (f *fakeEngine) Quit()                 {}
func (f *fakeEngine) Dispatch(fn func())    { fn() }

func newSeedCore() (*Core, *fakeEngine) {
	c := newCore(io.Discard)
	e := &fakeEngine{}
	c.attach(e)
	c.applyPolicy(Policy{Mode: ModeFree, AlwaysHosts: DefaultAlwaysHosts})
	return c, e
}

func testSession() LmsSession {
	return LmsSession{Host: "LMS-Student.rikkei.edu.vn", AccessToken: "at1", RefreshToken: "rt1",
		User: json.RawMessage(`{"id":"u1","userProfile":"STUDENT","permissions":[]}`)}
}

func TestLmsSeedWhenPageLoadsAfterSession(t *testing.T) {
	c, e := newSeedCore()
	c.setLmsSession(testSession())
	if len(e.evals) != 0 {
		t.Fatal("chưa mở lms-student thì chưa nạp")
	}
	c.Loaded("https://other.rikkei.edu.vn/")
	if len(e.evals) != 0 {
		t.Fatal("tên miền khác (kể cả cùng rikkei.edu.vn) không được nạp")
	}
	c.Loaded("https://lms-student.rikkei.edu.vn/login")
	if len(e.evals) != 1 || !strings.Contains(e.evals[0], `"accessToken":"at1"`) {
		t.Fatalf("phải nạp đúng 1 lần vào lms-student: %v", e.evals)
	}
	c.Loaded("https://lms-student.rikkei.edu.vn/dashboard")
	c.setLmsSession(testSession())
	c.Loaded("https://lms-student.rikkei.edu.vn/login")
	if len(e.evals) != 1 {
		t.Fatalf("mỗi tiến trình chỉ nạp 1 lần (SV tự đăng xuất thì không nạp lại), nạp %d", len(e.evals))
	}
}

func TestLmsSeedWhenSessionArrivesAfterPage(t *testing.T) {
	c, e := newSeedCore()
	c.Committed("https://lms-student.rikkei.edu.vn/login")
	c.Loaded("https://lms-student.rikkei.edu.vn/login")
	c.setLmsSession(testSession())
	if len(e.evals) != 1 {
		t.Fatalf("trang đang mở là lms-student: phải nạp ngay, nạp %d", len(e.evals))
	}
}

func TestLmsSeedRejectsIncompleteSession(t *testing.T) {
	c, e := newSeedCore()
	s := testSession()
	s.User = json.RawMessage(`{}`)
	c.setLmsSession(s)
	c.Loaded("https://lms-student.rikkei.edu.vn/")
	if len(e.evals) != 0 {
		t.Fatal("thiếu id người dùng thì không nạp")
	}
}

func TestLmsSeedJSEmbedsJSONSafely(t *testing.T) {
	s := testSession()
	s.AccessToken = `</script>"`
	js := lmsSeedJS(s)
	if strings.Contains(js, "</script>") {
		t.Fatal("chuỗi nhúng phải được escape")
	}
	start := strings.Index(js, "var S=") + len("var S=")
	end := strings.Index(js[start:], ";\n") + start
	var back map[string]any
	if err := json.Unmarshal([]byte(js[start:end]), &back); err != nil {
		t.Fatalf("phiên nhúng không phải JSON hợp lệ: %v", err)
	}
	if back["accessToken"] != s.AccessToken || back["refreshToken"] != "rt1" {
		t.Fatalf("phiên nhúng sai: %v", back)
	}
}
