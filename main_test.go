package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewServer((&App{db: db}).routes())
	t.Cleanup(srv.Close)
	return srv
}

type client struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
}

func newClient(t *testing.T, srv *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t, srv, &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, form url.Values) (int, string) {
	c.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

var itemRe = regexp.MustCompile(`data-id="(\d+)"`)

func TestFlow(t *testing.T) {
	srv := newServer(t)
	alice := newClient(t, srv)

	// 未ログインはログイン画面へ
	if _, body := alice.do("GET", "/", nil); !strings.Contains(body, `action="/login"`) {
		t.Fatal("expected login page")
	}

	// サインアップ（短いパスワードは拒否）
	if code, _ := alice.do("POST", "/signup", url.Values{"name": {"alice"}, "password": {"short"}}); code != 400 {
		t.Fatalf("short password: got %d", code)
	}
	if code, _ := alice.do("POST", "/signup", url.Values{"name": {"alice"}, "password": {"password1"}}); code != 200 {
		t.Fatalf("signup: got %d", code)
	}
	if code, _ := alice.do("POST", "/signup", url.Values{"name": {"alice"}, "password": {"password1"}}); code != 400 {
		t.Fatalf("duplicate signup: got %d", code)
	}

	// 追加すると「買う」列に入る
	_, body := alice.do("POST", "/items", url.Values{"name": {"<牛乳>"}})
	if !strings.Contains(body, "&lt;牛乳&gt;") {
		t.Fatal("item not shown or not escaped")
	}
	m := itemRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no item id")
	}
	id := m[1]
	need := func(body string) string {
		return body[strings.Index(body, `data-zone="1"`):strings.Index(body, `data-zone="0"`)]
	}
	if !strings.Contains(need(body), "牛乳") {
		t.Fatal("new item should be in need column")
	}

	// 別ユーザからは見えず、操作もできない
	bob := newClient(t, srv)
	bob.do("POST", "/signup", url.Values{"name": {"bob"}, "password": {"password2"}})
	if _, body := bob.do("GET", "/", nil); strings.Contains(body, "牛乳") {
		t.Fatal("bob sees alice's item")
	}
	if code, _ := bob.do("PATCH", "/items/"+id, url.Values{"needed": {"0"}}); code != 404 {
		t.Fatalf("bob patch: got %d", code)
	}
	if code, _ := bob.do("DELETE", "/items/"+id, nil); code != 404 {
		t.Fatalf("bob delete: got %d", code)
	}

	// 状態の切り替え
	if code, _ := alice.do("PATCH", "/items/"+id, url.Values{"needed": {"2"}}); code != 400 {
		t.Fatalf("invalid state: got %d", code)
	}
	if code, _ := alice.do("PATCH", "/items/"+id, url.Values{"needed": {"0"}}); code != 204 {
		t.Fatalf("patch: got %d", code)
	}
	if _, body := alice.do("GET", "/", nil); strings.Contains(need(body), "牛乳") || !strings.Contains(body, "牛乳") {
		t.Fatal("item should be in no-need column")
	}

	// 削除
	if code, _ := alice.do("DELETE", "/items/"+id, nil); code != 204 {
		t.Fatalf("delete: got %d", code)
	}
	if _, body := alice.do("GET", "/", nil); strings.Contains(body, "牛乳") {
		t.Fatal("item not deleted")
	}

	// ログアウト後は fetch 系が 401、ログインし直せる
	alice.do("POST", "/logout", nil)
	if code, _ := alice.do("DELETE", "/items/"+id, nil); code != 401 {
		t.Fatalf("after logout: got %d", code)
	}
	if code, _ := alice.do("POST", "/login", url.Values{"name": {"alice"}, "password": {"wrong-pass"}}); code != 401 {
		t.Fatalf("wrong password: got %d", code)
	}
	if _, body := alice.do("POST", "/login", url.Values{"name": {"alice"}, "password": {"password1"}}); !strings.Contains(body, `id="trash"`) {
		t.Fatal("login failed")
	}
}

func TestCrossOriginRejected(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest("POST", srv.URL+"/signup", strings.NewReader("name=x&password=password1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("got %d", res.StatusCode)
	}
}

func TestBackup(t *testing.T) {
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.createUser("alice", "hash"); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := db.backup(&buf); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "dst.db")
	if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := openDB(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if _, _, err := restored.userByName("alice"); err != nil {
		t.Fatalf("user not found in backup: %v", err)
	}
}
