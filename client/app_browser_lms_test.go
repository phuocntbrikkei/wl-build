package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"client/internal/browser"
)

type seedRecorder struct {
	mu      sync.Mutex
	fetches int
	sent    []browser.LmsSession
	gens    []uint64
	done    chan struct{}
}

func setupSeedTest(t *testing.T, gen uint64, fetchErr error) (*App, *seedRecorder) {
	t.Helper()
	rec := &seedRecorder{done: make(chan struct{}, 10)}
	oldF, oldS, oldG := fetchLmsSessionFn, sendLmsSessionFn, browserGenFn
	fetchLmsSessionFn = func() (*browser.LmsSession, error) {
		rec.mu.Lock()
		rec.fetches++
		rec.mu.Unlock()
		defer func() { rec.done <- struct{}{} }()
		if fetchErr != nil {
			return nil, fetchErr
		}
		return &browser.LmsSession{AccessToken: "at", RefreshToken: "rt", User: json.RawMessage(`{"id":"u1"}`)}, nil
	}
	sendLmsSessionFn = func(_ *App, g uint64, s browser.LmsSession) error {
		rec.mu.Lock()
		rec.sent = append(rec.sent, s)
		rec.gens = append(rec.gens, g)
		rec.mu.Unlock()
		return nil
	}
	browserGenFn = func(*App) uint64 { return gen }
	t.Cleanup(func() { fetchLmsSessionFn, sendLmsSessionFn, browserGenFn = oldF, oldS, oldG })
	return &App{student: &StudentData{StudentID: 1}}, rec
}

func waitFetch(t *testing.T, rec *seedRecorder) {
	t.Helper()
	select {
	case <-rec.done:
		time.Sleep(20 * time.Millisecond) // cho goroutine gửi xong
	case <-time.After(2 * time.Second):
		t.Fatal("không xin phiên")
	}
}

func TestSeedBrowserLmsOncePerProcess(t *testing.T) {
	a, rec := setupSeedTest(t, 3, nil)
	a.maybeSeedBrowserLms("https://www.google.com/")
	a.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/login")
	waitFetch(t, rec)
	a.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/dashboard")
	time.Sleep(50 * time.Millisecond)
	if rec.fetches != 1 || len(rec.sent) != 1 || rec.gens[0] != 3 {
		t.Fatalf("fetch %d, gửi %d, gen %v", rec.fetches, len(rec.sent), rec.gens)
	}
	if rec.sent[0].Host != "lms-student.rikkei.edu.vn" {
		t.Fatalf("host %q", rec.sent[0].Host)
	}
}

func TestSeedBrowserLmsSkips(t *testing.T) {
	a, rec := setupSeedTest(t, 1, nil)
	a.student.IdentitySource = "KHAOTHI"
	a.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	a.student = nil
	a.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	b, rec2 := setupSeedTest(t, 0, nil) // trình duyệt chưa mở lần nào
	b.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	time.Sleep(50 * time.Millisecond)
	if rec.fetches+rec2.fetches != 0 {
		t.Fatal("thí sinh khảo thí / chưa đăng nhập / không có trình duyệt thì không xin phiên")
	}
}

func TestSeedBrowserLmsRetryOnlyOnTransientError(t *testing.T) {
	a, rec := setupSeedTest(t, 2, errors.New("timeout"))
	a.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	waitFetch(t, rec)
	a.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	waitFetch(t, rec)
	if rec.fetches != 2 {
		t.Fatalf("lỗi tạm phải cho thử lại, fetch %d", rec.fetches)
	}

	b, rec2 := setupSeedTest(t, 2, errNoLmsSession)
	b.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	waitFetch(t, rec2)
	b.maybeSeedBrowserLms("https://lms-student.rikkei.edu.vn/")
	time.Sleep(50 * time.Millisecond)
	if rec2.fetches != 1 {
		t.Fatalf("SC chưa có phiên (404) thì không hỏi lại, fetch %d", rec2.fetches)
	}
}

func TestFetchLmsBrowserSession(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != lmsSessionPath {
			t.Errorf("sai request %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = w.Write([]byte(`{"accessToken":"at","refreshToken":"rt","user":{"id":"u1","userProfile":"STUDENT"}}`))
		} else {
			_, _ = w.Write([]byte(`{"code":"LMS_SESSION_NONE"}`))
		}
	}))
	defer srv.Close()
	old := API_BASE
	API_BASE = srv.URL
	defer func() { API_BASE = old }()

	s, err := fetchLmsBrowserSession()
	if err != nil || s.AccessToken != "at" || s.RefreshToken != "rt" || string(s.User) == "" {
		t.Fatalf("%+v %v", s, err)
	}
	status = http.StatusNotFound
	if _, err := fetchLmsBrowserSession(); !errors.Is(err, errNoLmsSession) {
		t.Fatalf("404 phải là errNoLmsSession, nhận %v", err)
	}
	status = http.StatusBadGateway
	if _, err := fetchLmsBrowserSession(); err == nil || errors.Is(err, errNoLmsSession) {
		t.Fatalf("502 là lỗi tạm, nhận %v", err)
	}
}
