package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests, which click and type as a user
// would.
func TestView(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	for _, want := range []string{
		"全部接口", "示例接口", "创建用户", "获取用户信息",
		"Header", "Query", "Path", "Body",
		"实时响应", "响应头", "响应示例", "实际请求",
		"http://localhost:8080", // the environment's base URL, in front of the URL
	} {
		if !tt.HasText(want) {
			t.Fatalf("%q missing from the first frame: %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"控制台", "预执行操作", "后执行操作", "Cookie", "一键压测", "接口用例", "登录", "全局搜索", "全局参数", "精简模式", "帮助与客服"} {
		if tt.HasText(gone) {
			t.Errorf("%q should not be in the window: %q", gone, tt.Texts())
		}
	}

	// The first example opens in the editor.
	if a.method != "GET" || !strings.Contains(a.rawURL, "get") {
		t.Fatalf("first request: %s %s", a.method, a.rawURL)
	}

	// Choosing another request in the tree loads it.
	if err := tt.Click("创建用户"); err != nil {
		t.Fatal(err)
	}
	if a.method != "POST" || !strings.Contains(a.rawURL, "post") {
		t.Errorf("after choosing 创建用户: %s %s", a.method, a.rawURL)
	}

	// The body tab offers the body types.
	if err := tt.Click("Body"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("form-data") || !tt.HasText("x-www-form-urlencoded") {
		t.Errorf("body types missing: %q", tt.Texts())
	}

	// A new request joins 我的接口 and opens blank.
	if err := tt.Click("新建"); err != nil {
		t.Fatal(err)
	}
	if a.name != "未命名接口" || a.rawURL != "" {
		t.Errorf("new request: %q %q", a.name, a.rawURL)
	}
	if !tt.HasText("我的接口") {
		t.Errorf("my folder missing: %q", tt.Texts())
	}

	// Its parameter table starts with one row, and more can be added.
	if err := tt.Click("Query"); err != nil {
		t.Fatal(err)
	}
	if len(a.query) != 1 {
		t.Fatalf("%d query rows in a new request", len(a.query))
	}
	if err := tt.Click("添加参数"); err != nil {
		t.Fatal(err)
	}
	if len(a.query) != 2 {
		t.Errorf("%d query rows after adding one", len(a.query))
	}

	// Sending without a URL reports it below.
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.err, "URL") || !tt.HasText(a.err) {
		t.Errorf("error %q, texts %q", a.err, tt.Texts())
	}
}

// The URL carries the path and query parameters, and the headers chosen.
func TestBuildRequest(t *testing.T) {
	a := testApp(t)
	a.method = "POST"
	a.rawURL = "https://example.com/users/:id/detail"
	a.path = []param{{On: true, Key: "id", Value: "42"}}
	a.query = []param{{On: true, Key: "q", Value: "go lang"}}
	a.bodyType = "json"
	a.body = `{"a": 1}`
	a.headers = []param{{On: true, Key: "Authorization", Value: "Bearer t"}}

	method, target, headers, body, err := a.buildRequest()
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" {
		t.Errorf("method %q", method)
	}
	if !strings.Contains(target, "/users/42/detail") || !strings.Contains(target, "q=go+lang") {
		t.Errorf("url %q", target)
	}
	if headers["Authorization"] != "Bearer t" {
		t.Errorf("authorization %q", headers["Authorization"])
	}
	if headers["Content-Type"] != "application/json; charset=utf-8" {
		t.Errorf("content type %q", headers["Content-Type"])
	}
	if string(body) != `{"a": 1}` {
		t.Errorf("body %q", body)
	}

	// A header value resolves the environment's variables.
	a.headers = []param{{On: true, Key: "Authorization", Value: "Bearer {{token}}"}}
	a.environments[0].Vars = append(a.environments[0].Vars, envVar{Name: "token", Value: "abc"})
	_, _, headers, _, _ = a.buildRequest()
	if headers["Authorization"] != "Bearer abc" {
		t.Errorf("substituted authorization %q", headers["Authorization"])
	}

	// A form body is multipart, and URL-encoded fields are encoded.
	a.bodyType = "form"
	a.form = []param{{On: true, Key: "name", Value: "mygo"}}
	_, _, headers, body, _ = a.buildRequest()
	if !strings.HasPrefix(headers["Content-Type"], "multipart/form-data; boundary=") {
		t.Errorf("form content type %q", headers["Content-Type"])
	}
	if !strings.Contains(string(body), "name") || !strings.Contains(string(body), "mygo") {
		t.Errorf("form body %q", body)
	}

	a.bodyType = "urlencoded"
	_, _, headers, body, _ = a.buildRequest()
	if headers["Content-Type"] != "application/x-www-form-urlencoded" ||
		string(body) != "name=mygo" {
		t.Errorf("urlencoded body %q, content type %q", body, headers["Content-Type"])
	}
}

// The search and the method filter hide what does not match.
func TestSearch(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	a.search = "创建"
	tt.Frame()
	if tt.HasText("删除用户") || !tt.HasText("创建用户") {
		t.Errorf("texts after searching 创建: %q", tt.Texts())
	}
	a.search = ""
	a.methodFilter = "DELETE"
	tt.Frame()
	if tt.HasText("创建用户") || !tt.HasText("删除用户") {
		t.Errorf("texts with the DELETE filter: %q", tt.Texts())
	}
}

// A request is dirty until it is stored, and examples are kept per request.
func TestExampleAndDirty(t *testing.T) {
	a := testApp(t)
	if a.dirty() {
		t.Error("a fresh request should not be dirty")
	}
	a.name = "改名"
	if !a.dirty() {
		t.Error("a renamed request should be dirty")
	}
	a.sel.Req.store(a)
	if a.dirty() {
		t.Error("a stored request should be clean again")
	}

	a.resp = &response{Status: "200 OK", Body: `{"ok": true}`, Size: 12}
	a.saveExample()
	if a.example == nil || a.sel.Req.example == nil {
		t.Error("the example was not kept")
	}
	a.clearExample()
	if a.example != nil || a.sel.Req.example != nil {
		t.Error("the example was not cleared")
	}
}

// testApp builds the app with its files in a temporary directory.
func testApp(t *testing.T) *app {
	t.Helper()
	configDirOverride = t.TempDir()
	t.Cleanup(func() { configDirOverride = "" })
	return newApp()
}
