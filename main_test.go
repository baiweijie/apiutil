package main

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"path/filepath"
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

	// A new request joins 我的接口 and opens blank. The sidebar's plus button
	// offers a choice of interface or folder.
	tt.ClickAt(248, 78) // the plus button at the right of the search row
	tt.Frame()
	if err := tt.ChooseMenuItem("新建接口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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

// The Query table and the URL's query stay in step, in both directions.
func TestQueryURLSync(t *testing.T) {
	a := testApp(t)
	a.rawURL = "/api/user/list?page=1&pageSize=10&status=&username="
	a.query = []param{{On: true}}
	a.syncedURL = ""

	// A pasted URL with a query fills the table.
	a.syncQueryFromURL()
	if len(a.query) != 4 || a.query[0].Key != "page" || a.query[0].Value != "1" ||
		a.query[1].Key != "pageSize" || a.query[1].Value != "10" ||
		a.query[2].Key != "status" || a.query[2].Value != "" ||
		a.query[3].Key != "username" || a.query[3].Value != "" {
		t.Fatalf("rows from the URL: %+v", a.query)
	}

	// Editing the rows writes them into the URL's query.
	a.query[1].Value = "20"
	a.query = append(a.query, param{On: true, Key: "kw", Value: "张三"})
	a.syncURLFromQuery()
	if a.rawURL != "/api/user/list?page=1&pageSize=20&status=&username=&kw=%E5%BC%A0%E4%B8%89" {
		t.Errorf("url from the rows: %q", a.rawURL)
	}

	// Editing the URL again keeps descriptions with their keys, follows the
	// URL's values and drops what the URL no longer asks for.
	a.query[0].Desc = "页码"
	a.rawURL = "/api/user/list?page=2&pageSize=20#top"
	a.syncQueryFromURL()
	if len(a.query) != 2 || a.query[0].Key != "page" || a.query[0].Value != "2" ||
		a.query[0].Desc != "页码" || a.query[1].Key != "pageSize" {
		t.Errorf("rows after editing the URL: %+v", a.query)
	}
	a.syncURLFromQuery()
	if a.rawURL != "/api/user/list?page=2&pageSize=20#top" {
		t.Errorf("url with a fragment: %q", a.rawURL)
	}

	// An unchecked row is kept in the table and left out of the URL.
	a.query = append(a.query, param{On: false, Key: "debug", Value: "1"})
	a.syncURLFromQuery()
	if a.rawURL != "/api/user/list?page=2&pageSize=20#top" {
		t.Errorf("unchecked row in the url: %q", a.rawURL)
	}
	a.query[2].On = true
	a.syncURLFromQuery()
	if a.rawURL != "/api/user/list?page=2&pageSize=20&debug=1#top" {
		t.Errorf("checked row in the url: %q", a.rawURL)
	}

	// {{variables}} stay readable, and duplicate keys survive both ways.
	a.query = []param{
		{On: true, Key: "token", Value: "{{token}}"},
		{On: true, Key: "tag", Value: "a"},
		{On: true, Key: "tag", Value: "b"},
	}
	a.syncURLFromQuery()
	if a.rawURL != "/api/user/list?token={{token}}&tag=a&tag=b#top" {
		t.Errorf("variables or duplicates: %q", a.rawURL)
	}
	a.syncQueryFromURL()
	if len(a.query) != 3 || a.query[0].Value != "{{token}}" ||
		a.query[1].Value != "a" || a.query[2].Value != "b" {
		t.Errorf("parsed back: %+v", a.query)
	}

	// Taking the query out of the URL empties the enabled rows; a path typed
	// into an empty URL keeps the rows waiting in the table.
	a.rawURL = "/api/user/list"
	a.syncQueryFromURL()
	if len(a.query) != 0 {
		t.Errorf("rows after clearing the query: %+v", a.query)
	}
	a.rawURL = ""
	a.syncedURL = ""
	a.query = []param{{On: true, Key: "a", Value: "1"}}
	a.syncURLFromQuery()
	if a.rawURL != "" {
		t.Errorf("an empty URL was given a query: %q", a.rawURL)
	}
	a.rawURL = "/users"
	a.syncQueryFromURL()
	if len(a.query) != 1 || a.query[0].Key != "a" {
		t.Errorf("the rows were dropped when the path was typed: %+v", a.query)
	}
	a.query[0].Value = "2"
	a.syncURLFromQuery()
	if a.rawURL != "/users?a=2" {
		t.Errorf("url after the table edit: %q", a.rawURL)
	}
}

// Opening a request fills its Query table from the URL's query without
// making it dirty, and keeps rows that were already there.
func TestQueryRowsOnLoad(t *testing.T) {
	a := testApp(t)
	a.roots = []*item{{ID: "n1", Req: &request{
		name: "用户列表", method: "GET", url: "/api/user/list?page=1&status=",
		query: []param{{On: true}},
	}}}
	a.sel = a.roots[0]
	a.sel.Req.load(a)
	if a.dirty() {
		t.Error("opening a request with a URL query made it dirty")
	}
	if len(a.query) != 2 || a.query[0].Key != "page" || a.query[1].Key != "status" || a.query[1].Value != "" {
		t.Errorf("rows from the saved URL: %+v", a.query)
	}
	if a.sel.Req.query[0].Key != "page" {
		t.Errorf("the stored query was not brought in step: %+v", a.sel.Req.query)
	}

	// Matching rows keep their value and description; extra enabled rows and
	// unchecked rows stay, and the URL is rewritten to name every enabled row.
	rows := queryRowsFromURL("/list?page=1&tag=a&tag=b", []param{
		{On: true, Key: "page", Value: "9", Desc: "页码"},
		{On: true, Key: "extra", Value: "e"},
		{On: false, Key: "off", Value: "o"},
		{On: true},
	})
	if len(rows) != 5 ||
		rows[0].Key != "page" || rows[0].Value != "9" || rows[0].Desc != "页码" ||
		rows[1].Key != "tag" || rows[1].Value != "a" ||
		rows[2].Key != "tag" || rows[2].Value != "b" ||
		rows[3].Key != "extra" || rows[3].Value != "e" ||
		rows[4].Key != "off" || rows[4].On {
		t.Errorf("merged rows: %+v", rows)
	}
	if got := setURLQuery("/list?page=1&tag=a&tag=b", buildQueryString(rows)); got != "/list?page=9&tag=a&tag=b&extra=e" {
		t.Errorf("merged url: %q", got)
	}
}

// Duplicate query rows all go out, replacing the URL's own value for the key.
func TestBuildURLDuplicates(t *testing.T) {
	got, err := buildURL("http://h.test/tags?tag=old&keep=1",
		[]param{{On: true, Key: "tag", Value: "a"}, {On: true, Key: "tag", Value: "b"}},
		nil, func(s string) string { return s })
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://h.test/tags?keep=1&tag=a&tag=b" {
		t.Errorf("url: %q", got)
	}
}

// A form-data file field uploads the chosen file as a multipart file part.
func TestFormFileUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(path, []byte("hello file"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &request{method: "POST", url: "https://example.com/upload", bodyType: "form",
		headers: []param{{On: true, Key: "Content-Type", Value: "multipart/form-data"}},
		form: []param{
			{On: true, Key: "file", Type: "file", File: path},
			{On: true, Key: "name", Value: "mygo"},
		}}
	_, _, headers, body, err := buildFrom(r, "", func(s string) string { return s },
		map[string]string{"Content-Type": "multipart/form-data"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(headers["Content-Type"], "boundary=") {
		t.Fatalf("Content-Type lost the boundary: %q", headers["Content-Type"])
	}
	_, params, err := mime.ParseMediaType(headers["Content-Type"])
	if err != nil {
		t.Fatalf("content type %q: %v", headers["Content-Type"], err)
	}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	file, field := false, false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(part)
		switch part.FormName() {
		case "file":
			if part.FileName() != "upload.txt" || string(data) != "hello file" {
				t.Errorf("file part: %q %q", part.FileName(), data)
			}
			file = true
		case "name":
			if string(data) != "mygo" {
				t.Errorf("field part: %q", data)
			}
			field = true
		}
	}
	if !file || !field {
		t.Errorf("missing parts: file=%v field=%v", file, field)
	}

	// A file field without a chosen file is an error, not an empty upload.
	r.form[0].File = ""
	if _, _, _, _, err := buildFrom(r, "", func(s string) string { return s }, nil); err == nil {
		t.Error("a file field without a file should fail")
	}
}

// testApp builds the app with its files in a temporary directory.
func testApp(t *testing.T) *app {
	t.Helper()
	configDirOverride = t.TempDir()
	t.Cleanup(func() { configDirOverride = "" })
	return newApp()
}
