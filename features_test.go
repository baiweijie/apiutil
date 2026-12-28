package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/go-git/go-git/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server-sent events are read as they arrive, one event per blank line.
func TestStreamEvents(t *testing.T) {
	body := ": ping\n" +
		"event: message\n" +
		"id: 1\n" +
		"data: {\"a\": 1}\n" +
		"\n" +
		"data: line one\n" +
		"data: line two\n" +
		"\n" +
		"data: last\n"

	var raw strings.Builder
	var events []streamEvent
	size, truncated, err := readEvents(strings.NewReader(body), time.Now(),
		func(chunk string, evs []streamEvent, _ int) {
			raw.WriteString(chunk)
			events = append(events, evs...)
		})
	if err != nil || truncated {
		t.Fatalf("read: %v truncated %v", err, truncated)
	}
	if size != len(body) || raw.String() != body {
		t.Errorf("raw text: %d bytes, %q", size, raw.String())
	}
	if len(events) != 3 {
		t.Fatalf("%d events: %+v", len(events), events)
	}
	if events[0].Event != "message" || events[0].ID != "1" || events[0].Data != `{"a": 1}` {
		t.Errorf("first event: %+v", events[0])
	}
	if events[1].Data != "line one\nline two" {
		t.Errorf("multi-line data: %q", events[1].Data)
	}
	if events[2].Index != 3 || events[2].Data != "last" {
		t.Errorf("last event: %+v", events[2])
	}
}

// A stream is recognised by its content type, read over HTTP and cut off at
// the size limit.
func TestStreamResponse(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		flusher, _ := w.(http.Flusher)
		for i := 1; i <= 3; i++ {
			fmt.Fprintf(w, "data: event %d\n\n", i)
			flusher.Flush()
		}
	}))
	defer ts.Close()

	resp, err := streamClient.Get(ts.URL + "/json")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if isStream(resp.Header) {
		t.Error("a JSON response was taken for a stream")
	}

	resp, err = streamClient.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !isStream(resp.Header) {
		t.Fatal("the event stream was not recognised")
	}
	var events []streamEvent
	if _, _, err := readEvents(resp.Body, time.Now(), func(_ string, evs []streamEvent, _ int) {
		events = append(events, evs...)
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Data != "event 3" {
		t.Errorf("events: %+v", events)
	}

	// The limit still holds for a stream that never ends.
	var count int
	_, truncated, err := readEvents(strings.NewReader(strings.Repeat("data: x\n\n", maxBody/9+2)), time.Now(),
		func(_ string, evs []streamEvent, _ int) { count += len(evs) })
	if err != nil || !truncated {
		t.Errorf("a long stream: %v truncated %v", err, truncated)
	}
	if count == 0 {
		t.Error("no event before the limit")
	}
}

// Chunks of a stream build up one response, replacing the one before it.
func TestApplyStream(t *testing.T) {
	head := &response{Status: "200 OK", Stream: true}
	r := applyStream(&response{Status: "200 OK", Body: "old"}, streamChunk{start: true, head: head})
	if r != head || r.Body != "" {
		t.Fatalf("the first chunk did not start a new response: %+v", r)
	}
	r = applyStream(r, streamChunk{raw: "data: a\n\n", events: []streamEvent{{Index: 1, Data: "a"}}, size: 9})
	r = applyStream(r, streamChunk{raw: "data: b\n\n", events: []streamEvent{{Index: 2, Data: "b"}}, size: 18, done: true})
	if r.Body != "data: a\n\ndata: b\n\n" || len(r.Events) != 2 || r.Size != 18 {
		t.Errorf("after two chunks: %+v", r)
	}
}

// freePort returns a port nothing is listening on.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// Tree operations: rename, move, delete and closing a tab.
func TestTreeOps(t *testing.T) {
	a := testApp(t)
	folder := a.addFolderTo(nil)
	req := a.addRequestTo(folder)
	a.activate(req)
	stray := a.addRequestTo(nil)

	if folder.count() != 1 || len(folder.Kids) != 1 {
		t.Fatalf("folder holds %d requests and %d items", folder.count(), len(folder.Kids))
	}

	a.startRename(req)
	a.renameText = "改名后的接口"
	a.commitRename()
	if req.Req.name != "改名后的接口" || a.name != "改名后的接口" {
		t.Errorf("rename: %q / editor %q", req.Req.name, a.name)
	}

	other := a.addFolderTo(nil)
	a.moveItem(req, other)
	if len(folder.Kids) != 0 || len(other.Kids) != 1 {
		t.Errorf("after moving: folder %d, other %d", len(folder.Kids), len(other.Kids))
	}

	// A folder cannot move into itself or a descendant.
	before := len(other.Kids)
	a.moveItem(other, other)
	if len(other.Kids) != before {
		t.Error("a folder moved into itself")
	}
	a.moveItem(stray, req) // a request is not a folder
	if len(req.Kids) != 0 {
		t.Error("an item moved into a request")
	}

	// Closing a tab opens a neighbour.
	a.activate(other.Kids[0])
	a.closeTab()
	if a.sel == nil {
		t.Error("closeTab left no selection")
	}

	// Deleting the item being edited blanks the editor.
	a.activate(other.Kids[0])
	a.deleteItem(other.Kids[0])
	if a.sel != nil {
		t.Error("the deleted request is still selected")
	}
	if other.count() != 0 {
		t.Errorf("other holds %d requests after the deletion", other.count())
	}
}

// Hand-written documents saved by older versions are dropped on load.
func TestStripLegacyDocs(t *testing.T) {
	configDirOverride = t.TempDir()
	t.Cleanup(func() { configDirOverride = "" })
	w := workspace{
		Version: 1,
		Roots: []*item{
			{ID: "n1", Name: "文件夹", Folder: true, Kids: []*item{
				{ID: "n2", Name: "旧文档", Doc: true, Content: "# 旧"},
			}},
			{ID: "n3", Req: &request{name: "保留接口", method: "GET"}},
		},
	}
	data, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	path, err := workspacePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	if findItem(a.roots, "n2") != nil {
		t.Error("legacy document survived the load")
	}
	if findItem(a.roots, "n3") == nil {
		t.Error("the interface was dropped")
	}
	reloaded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(reloaded), `"doc"`) {
		t.Error("legacy document was not persisted away")
	}
}

// The workspace saved on disk is the workspace loaded next time.
func TestPersistRoundTrip(t *testing.T) {
	a := testApp(t)
	it := a.addRequestTo(a.myFolder())
	a.activate(it)
	a.method, a.rawURL = "POST", "https://example.com/x"
	a.bodyType, a.body = "json", `{"a": 1}`
	a.headers = []param{{On: true, Key: "Authorization", Value: "Bearer t"}}
	a.bodyNotes = []fieldNote{{Path: "a", Note: "甲的注释"}}
	a.respNotes = []fieldNote{{Path: "id", Note: "编号"}}
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}

	b := newApp()
	if b.sel == nil {
		t.Fatal("nothing selected after loading")
	}
	r := b.sel.Req
	if r.method != "POST" || r.url != "https://example.com/x" ||
		r.bodyType != "json" || r.body != `{"a": 1}` ||
		len(r.headers) != 1 || r.headers[0].Key != "Authorization" || r.headers[0].Value != "Bearer t" {
		t.Errorf("loaded request: %+v", r)
	}
	if noteOf(r.bodyNotes, "a") != "甲的注释" || noteOf(r.respNotes, "id") != "编号" {
		t.Errorf("field notes were not kept: %+v %+v", r.bodyNotes, r.respNotes)
	}
	if len(b.environments) == 0 || b.currentEnv == "" {
		t.Error("environments were not kept")
	}
}

// The Gin service generates an interface's document from its parameters.
func TestDocService(t *testing.T) {
	a := testApp(t)
	folder := a.addFolderTo(nil)
	folder.Name = "用户"
	it := a.addRequestTo(folder)
	a.activate(it)
	a.name, a.method, a.rawURL = "获取用户", "GET", "https://api.example.com/users/:id"
	a.path = []param{{On: true, Key: "id", Value: "42", Desc: "用户 ID"}}
	a.query = []param{{On: true, Key: "token", Value: "secret-token"}}
	a.headers = []param{{On: true, Key: "Authorization", Value: "Bearer abc"}}
	a.bodyType, a.body = "json", `{"name": "张三"}`
	a.bodyNotes = []fieldNote{{Path: "name", Note: "用户名"}}
	a.respNotes = []fieldNote{{Path: "id", Note: "用户编号"}}
	a.example = &response{Status: "200 OK", Body: `{"id": 42}`, JSON: true}
	r := a.docRouter()

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	if w := get("/api/health"); w.Code != 200 || !strings.Contains(w.Body.String(), "ok") {
		t.Errorf("health: %d %s", w.Code, w.Body.String())
	}
	if w := get("/api/documents"); w.Code != 200 || !strings.Contains(w.Body.String(), it.ID) ||
		!strings.Contains(w.Body.String(), "获取用户") {
		t.Errorf("list: %d %s", w.Code, w.Body.String())
	}
	detail := get("/api/documents/" + it.ID).Body.String()
	for _, want := range []string{
		"获取用户", "/users/42", "用户 ID", "200 OK", "响应示例", "用户",
		"请求体字段", "响应字段", "用户名", "用户编号",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail missing %q: %s", want, detail)
		}
	}
	for _, secret := range []string{"secret-token", "Bearer abc"} {
		if strings.Contains(detail, secret) {
			t.Errorf("detail leaks %q: %s", secret, detail)
		}
	}
	if !strings.Contains(detail, masked) {
		t.Errorf("detail does not mask secrets: %s", detail)
	}
	w := get("/api/documents/" + it.ID + "/raw")
	if ct := w.Header().Get("Content-Type"); ct != "text/markdown; charset=utf-8" {
		t.Errorf("raw content type %q", ct)
	}
	w = get("/docs/" + it.ID)
	if !strings.Contains(w.Body.String(), "<h1>") || !strings.Contains(w.Body.String(), "获取用户") {
		t.Errorf("html preview: %s", w.Body.String())
	}
	for _, want := range []string{`class="markdown-body page"`, `/assets/github-markdown.css`, `class="crumbs"`, "<table>", "<th>"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("page shell missing %q: %s", want, w.Body.String())
		}
	}
	if w := get("/assets/github-markdown.css"); w.Code != 200 ||
		!strings.Contains(w.Header().Get("Content-Type"), "text/css") ||
		!strings.Contains(w.Body.String(), ".markdown-body") {
		t.Errorf("stylesheet: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	index := get("/docs").Body.String()
	for _, want := range []string{`class="folder"`, `class="iface"`, "<details>", "<summary>", "个接口"} {
		if !strings.Contains(index, want) {
			t.Errorf("index does not keep the folder tree, missing %q: %s", want, index)
		}
	}
	if strings.Contains(index, "<details open") {
		t.Error("folders should start collapsed")
	}
	if w := get("/api/documents/nope"); w.Code != http.StatusNotFound {
		t.Errorf("missing interface: %d", w.Code)
	}

	// A token, once configured, is required.
	a.creds.DocToken = "secret"
	if w := get("/api/documents"); w.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", w.Code)
	}
	if w := get("/assets/github-markdown.css"); w.Code != 200 {
		t.Errorf("stylesheet behind the token: %d", w.Code)
	}
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/documents", nil)
	req.Header.Set("Authorization", "Bearer secret")
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Errorf("with token: %d", w.Code)
	}
}

// A sync to a local bare repository is a full clone/commit/push round trip.
func TestSyncWorkspace(t *testing.T) {
	a := testApp(t)
	remote := t.TempDir()
	if _, err := git.PlainInit(remote, true); err != nil {
		t.Fatal(err)
	}
	a.sync.RepoURL = remote
	a.sync.Name, a.sync.Email = "Test", "test@example.com"
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}
	src, err := a.projectPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := syncWorkspace(src, a.sync, ""); err != nil {
		t.Fatal(err)
	}

	repo, err := git.PlainOpen(remote)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		t.Fatal(err)
	}
	tree, err := commit.Tree()
	if err != nil {
		t.Fatal(err)
	}
	f, err := tree.File("workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	content, err := f.Contents()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "示例接口") {
		t.Errorf("synced file does not hold the project: %.80s", content)
	}

	// A second sync with no changes is fine too.
	if err := syncWorkspace(src, a.sync, ""); err != nil {
		t.Fatal(err)
	}
}

// The current environment's base URL goes in front of every request URL, and
// its variables are still substituted.
func TestBaseURL(t *testing.T) {
	a := testApp(t)
	a.environments = []environment{
		{Name: "本地环境", Vars: []envVar{
			{Name: baseURLKey, Value: "http://localhost:8080/"},
			{Name: "token", Value: "abc"},
		}},
		{Name: "生产环境", Vars: []envVar{{Name: baseURLKey, Value: "https://api.example.com"}}},
	}
	a.currentEnv = "本地环境"
	a.path = []param{{On: true, Key: "id", Value: "42"}}
	a.query = []param{{On: true, Key: "token", Value: "{{token}}"}}

	for _, raw := range []string{"/users/:id", "users/:id"} {
		a.rawURL = raw
		u, err := a.requestURL()
		if err != nil {
			t.Fatal(err)
		}
		if u != "http://localhost:8080/users/42?token=abc" {
			t.Errorf("%q gave %q", raw, u)
		}
	}

	// Switching the environment changes the prefix, and an undefined
	// variable stays as it is.
	a.currentEnv = "生产环境"
	u, err := a.requestURL()
	if err != nil {
		t.Fatal(err)
	}
	if u != "https://api.example.com/users/42?token=%7B%7Btoken%7D%7D" {
		t.Errorf("after switching: %q", u)
	}

	// An empty URL is still asked for.
	a.rawURL = ""
	if _, err := a.requestURL(); err == nil {
		t.Error("an empty URL was accepted")
	}

	// A URL that carries its own scheme is used as it is, without the base URL.
	a.rawURL = "https://other.example.com/x?page=2"
	a.query = nil
	if u, err := a.requestURL(); err != nil || u != "https://other.example.com/x?page=2" {
		t.Errorf("absolute URL: %q %v", u, err)
	}
}

// Right-click menus of folders and requests.
func TestContextMenus(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)

	if err := tt.RightClick("示例接口"); err != nil {
		t.Fatal(err)
	}
	items := tt.Menu()
	for _, want := range []string{"新建接口", "新建文件夹", "全部展开", "全部折叠", "重命名", "移动到…", "删除"} {
		found := false
		for _, it := range items {
			if it == want {
				found = true
			}
		}
		if !found {
			t.Errorf("folder menu missing %q: %v", want, items)
		}
	}
	tt.CloseMenu()

	// A request's menu shares its online page, starting the service first.
	a.docService.Port = freePort(t)
	t.Cleanup(func() {
		if a.server != nil {
			_ = a.setDocService(false)
		}
	})
	if err := tt.RightClick("创建用户"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("分享接口文档链接"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "/docs/") {
		t.Errorf("clipboard: %q", tt.Clipboard())
	}
	if a.server == nil {
		t.Error("sharing did not start the document service")
	}

	// Deleting asks first, then removes the request.
	if err := tt.RightClick("创建用户"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("删除"); err != nil {
		t.Fatal(err)
	}
	if !a.confirmOpen {
		t.Fatal("delete did not ask for confirmation")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("创建用户") {
		t.Error("the request was not deleted")
	}

	// Renaming starts the inline editor.
	if err := tt.RightClick("获取用户信息"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("重命名"); err != nil {
		t.Fatal(err)
	}
	if a.renaming == nil {
		t.Error("rename did not start the inline editor")
	}

	// Clicking a request opens it in the editor.
	a.cancelRename()
	tt.Frame()
	if err := tt.Click("获取用户信息"); err != nil {
		t.Fatal(err)
	}
	if a.sel == nil || a.sel.Req.name != "获取用户信息" {
		t.Error("clicking a request did not open it")
	}
}

// The document service actually listens on the configured port.
func TestDocServiceStart(t *testing.T) {
	a := testApp(t)
	port := freePort(t)
	a.docService.Port = port
	if err := a.setDocService(true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.setDocService(false) }()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("health: %d", resp.StatusCode)
	}
	if a.docServiceAddr() != fmt.Sprintf("0.0.0.0:%d", port) {
		t.Errorf("addr %q", a.docServiceAddr())
	}
}

// AI tools manage the interfaces through MCP.
func TestMCPTools(t *testing.T) {
	a := testApp(t)

	ts := httptest.NewServer(a.mcpHandler())
	defer ts.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	for _, want := range []string{
		"list_interfaces", "get_interface", "create_interface",
		"update_interface", "delete_interface", "search_interfaces",
		"list_projects", "create_project", "update_project",
		"delete_project", "set_current_project",
	} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Errorf("tool %q missing: %v", want, names)
		}
	}

	textOf := func(res *mcp.CallToolResult) string {
		return res.Content[0].(*mcp.TextContent).Text
	}
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}

	if res := call("list_interfaces", nil); !strings.Contains(textOf(res), "创建用户") {
		t.Errorf("list: %s", textOf(res))
	}

	res := call("create_interface", map[string]any{
		"name": "AI 创建", "method": "POST", "url": "https://ai.example.com/items",
		"headers": []map[string]any{{"key": "X-Token", "value": "abc"}},
	})
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(textOf(res)), &created); err != nil || created.ID == "" {
		t.Fatalf("create: %v %s", err, textOf(res))
	}
	doc := textOf(call("get_interface", map[string]any{"id": created.ID}))
	for _, want := range []string{"AI 创建", "POST", "https://ai.example.com/items", "X-Token"} {
		if !strings.Contains(doc, want) {
			t.Errorf("generated doc missing %q: %s", want, doc)
		}
	}
	if !strings.Contains(doc, masked) || strings.Contains(doc, "abc") {
		t.Errorf("generated doc does not mask the token: %s", doc)
	}

	call("update_interface", map[string]any{
		"id": created.ID, "name": "AI 更新", "url": "https://ai.example.com/updated",
		"bodyType": "json", "body": `{"name": "张三", "items": [{"id": 1}]}`,
		"bodyNotes":     []map[string]any{{"path": "name", "note": "用户名"}},
		"responseNotes": []map[string]any{{"path": "id", "note": "编号"}},
	})
	doc = textOf(call("get_interface", map[string]any{"id": created.ID}))
	if !strings.Contains(doc, "AI 更新") || !strings.Contains(doc, "/updated") {
		t.Errorf("after update: %s", doc)
	}
	if !strings.Contains(doc, "用户名") {
		t.Errorf("field notes missing from the doc: %s", doc)
	}
	var detail struct {
		BodyFields     []map[string]any `json:"bodyFields"`
		ResponseFields []map[string]any `json:"responseFields"`
	}
	if err := json.Unmarshal([]byte(doc), &detail); err != nil {
		t.Fatalf("get: %v %s", err, doc)
	}
	byPath := map[string]map[string]any{}
	for _, f := range detail.BodyFields {
		byPath[f["path"].(string)] = f
	}
	if f := byPath["name"]; f == nil || f["note"] != "用户名" || f["stale"] != false {
		t.Errorf("body field: %+v", detail.BodyFields)
	}
	if f := byPath["items[].id"]; f == nil || f["type"] != "number" {
		t.Errorf("array field: %+v", detail.BodyFields)
	}
	if len(detail.ResponseFields) != 1 || detail.ResponseFields[0]["stale"] != true ||
		detail.ResponseFields[0]["note"] != "编号" {
		t.Errorf("response field notes: %+v", detail.ResponseFields)
	}

	if res := call("search_interfaces", map[string]any{"query": "AI 更新"}); !strings.Contains(textOf(res), created.ID) {
		t.Errorf("search: %s", textOf(res))
	}

	call("delete_interface", map[string]any{"id": created.ID})
	if res := call("get_interface", map[string]any{"id": created.ID}); !res.IsError {
		t.Error("a deleted interface should not be found")
	}
}

// AI tools can set Query parameters with descriptions and response examples.
func TestMCPQueryAndExample(t *testing.T) {
	a := testApp(t)
	ts := httptest.NewServer(a.mcpHandler())
	defer ts.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	textOf := func(res *mcp.CallToolResult) string {
		return res.Content[0].(*mcp.TextContent).Text
	}
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}
	idOf := func(res *mcp.CallToolResult) string {
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(textOf(res)), &out); err != nil || out.ID == "" {
			t.Fatalf("no id: %v %s", err, textOf(res))
		}
		return out.ID
	}

	// Creating with query rows writes them into the URL and keeps their
	// descriptions; a response example is saved and its fields extracted.
	id := idOf(call("create_interface", map[string]any{
		"name": "用户列表", "method": "GET", "url": "https://ai.example.com/users?page=1",
		"query": []map[string]any{
			{"key": "page", "value": "1", "description": "页码"},
			{"key": "size", "value": "20", "description": "每页条数"},
		},
		"responseExample": map[string]any{
			"status": "200 OK", "body": `{"id": 1, "name": "张三"}`,
		},
	}))
	it := findItem(a.roots, id)
	if it == nil || it.Req == nil {
		t.Fatalf("created interface %q not in the tree", id)
	}
	if it.Req.url != "https://ai.example.com/users?page=1&size=20" {
		t.Errorf("url after creating with query: %q", it.Req.url)
	}
	if len(it.Req.query) != 2 || it.Req.query[0].Desc != "页码" ||
		it.Req.query[1].Key != "size" || it.Req.query[1].Desc != "每页条数" {
		t.Errorf("query rows: %+v", it.Req.query)
	}
	if it.Req.example == nil || it.Req.example.Status != "200 OK" ||
		!it.Req.example.JSON || it.Req.example.Body != `{"id": 1, "name": "张三"}` {
		t.Errorf("response example: %+v", it.Req.example)
	}

	var detail struct {
		Content         string           `json:"content"`
		QueryParams     []map[string]any `json:"queryParams"`
		ResponseFields  []map[string]any `json:"responseFields"`
		ResponseExample map[string]any   `json:"responseExample"`
	}
	text := textOf(call("get_interface", map[string]any{"id": id}))
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatalf("get: %v %s", err, text)
	}
	if len(detail.QueryParams) != 2 ||
		detail.QueryParams[0]["key"] != "page" || detail.QueryParams[0]["description"] != "页码" ||
		detail.QueryParams[1]["value"] != "20" || detail.QueryParams[1]["enabled"] != true {
		t.Errorf("query params from get: %+v", detail.QueryParams)
	}
	if detail.ResponseExample == nil || detail.ResponseExample["status"] != "200 OK" ||
		detail.ResponseExample["body"] != `{"id": 1, "name": "张三"}` || detail.ResponseExample["json"] != true {
		t.Errorf("response example from get: %+v", detail.ResponseExample)
	}
	if len(detail.ResponseFields) != 2 || detail.ResponseFields[0]["path"] != "id" {
		t.Errorf("response fields from the example: %+v", detail.ResponseFields)
	}
	for _, want := range []string{"页码", "每页条数", "200 OK"} {
		if !strings.Contains(detail.Content, want) {
			t.Errorf("generated doc missing %q: %s", want, detail.Content)
		}
	}

	// Updating replaces the Query rows and the example; a disabled row stays
	// in the table but out of the URL.
	call("update_interface", map[string]any{
		"id": id,
		"query": []map[string]any{
			{"key": "page", "value": "2", "description": "页码（新）"},
			{"key": "debug", "value": "1", "description": "调试模式", "disabled": true},
		},
		"responseExample": map[string]any{"status": "201 Created", "body": `{"ok": true}`},
		"responseNotes":   []map[string]any{{"path": "ok", "note": "成功"}},
	})
	it = findItem(a.roots, id)
	if it.Req.url != "https://ai.example.com/users?page=2" {
		t.Errorf("url after update: %q", it.Req.url)
	}
	if len(it.Req.query) != 2 || it.Req.query[0].Desc != "页码（新）" ||
		it.Req.query[1].On || it.Req.query[1].Desc != "调试模式" {
		t.Errorf("query rows after update: %+v", it.Req.query)
	}
	if it.Req.example == nil || it.Req.example.Status != "201 Created" ||
		it.Req.example.Body != `{"ok": true}` || !it.Req.example.JSON {
		t.Errorf("example after update: %+v", it.Req.example)
	}
	text = textOf(call("get_interface", map[string]any{"id": id}))
	detail.QueryParams, detail.ResponseFields, detail.ResponseExample = nil, nil, nil
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatalf("get again: %v %s", err, text)
	}
	if len(detail.QueryParams) != 2 || detail.QueryParams[1]["key"] != "debug" ||
		detail.QueryParams[1]["enabled"] != false || detail.QueryParams[1]["description"] != "调试模式" {
		t.Errorf("query params after update: %+v", detail.QueryParams)
	}
	if detail.ResponseExample["status"] != "201 Created" ||
		len(detail.ResponseFields) != 1 || detail.ResponseFields[0]["note"] != "成功" {
		t.Errorf("example after update from get: %+v %+v", detail.ResponseExample, detail.ResponseFields)
	}

	// Setting only the URL takes the URL's query as the rows, keeping the
	// descriptions of the keys it still has.
	call("update_interface", map[string]any{
		"id": id, "url": "https://ai.example.com/users?page=3&keyword=张",
	})
	it = findItem(a.roots, id)
	if len(it.Req.query) != 3 ||
		it.Req.query[0].Key != "page" || it.Req.query[0].Value != "3" || it.Req.query[0].Desc != "页码（新）" ||
		it.Req.query[1].Key != "keyword" || it.Req.query[1].Value != "张" ||
		it.Req.query[2].Key != "debug" || it.Req.query[2].On {
		t.Errorf("query rows after url update: %+v", it.Req.query)
	}
	if it.Req.url != "https://ai.example.com/users?page=3&keyword=%E5%BC%A0" {
		t.Errorf("url after url update: %q", it.Req.url)
	}

	// A URL's query fills the Query table when no table is given.
	plain := idOf(call("create_interface", map[string]any{
		"name": "直接 URL", "url": "https://ai.example.com/list?page=1&status=",
	}))
	if r := findItem(a.roots, plain).Req; len(r.query) != 2 || r.query[0].Key != "page" ||
		r.query[1].Key != "status" || r.query[1].Value != "" {
		t.Errorf("query rows from the URL: %+v", r.query)
	}

	// Clearing the example leaves nothing behind.
	call("update_interface", map[string]any{"id": id, "clearResponseExample": true})
	it = findItem(a.roots, id)
	if it.Req.example != nil {
		t.Errorf("the example was not cleared: %+v", it.Req.example)
	}
	text = textOf(call("get_interface", map[string]any{"id": id}))
	if strings.Contains(text, `"responseExample": {`) || !strings.Contains(text, `"responseExample": null`) {
		t.Errorf("cleared example still returned: %s", text)
	}
}

// AI tools also manage the folder tree through MCP.
func TestMCPFolderTools(t *testing.T) {
	a := testApp(t)
	ts := httptest.NewServer(a.mcpHandler())
	defer ts.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	textOf := func(res *mcp.CallToolResult) string {
		return res.Content[0].(*mcp.TextContent).Text
	}
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}
	idOf := func(res *mcp.CallToolResult) string {
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(textOf(res)), &out); err != nil || out.ID == "" {
			t.Fatalf("no id: %v %s", err, textOf(res))
		}
		return out.ID
	}

	if res := call("list_folders", nil); !strings.Contains(textOf(res), "示例接口") {
		t.Errorf("list: %s", textOf(res))
	}

	parent := idOf(call("create_folder", map[string]any{"name": "AI 文件夹"}))
	child := idOf(call("create_folder", map[string]any{"name": "子文件夹", "parent": parent}))

	call("update_folder", map[string]any{"id": child, "name": "子文件夹改"})
	if res := call("list_folders", nil); !strings.Contains(textOf(res), "子文件夹改") {
		t.Errorf("rename: %s", textOf(res))
	}

	iface := idOf(call("create_interface", map[string]any{
		"name": "文件夹接口", "url": "https://f.example.com", "folder": parent,
	}))
	call("update_folder", map[string]any{
		"id": parent, "headers": []map[string]any{{"key": "X-Folder", "value": "yes"}},
	})
	if doc := textOf(call("get_interface", map[string]any{"id": iface})); !strings.Contains(doc, "X-Folder") {
		t.Errorf("folder header did not reach the generated doc: %s", doc)
	}

	if res := call("update_folder", map[string]any{"id": parent, "parent": child}); !res.IsError {
		t.Error("a folder moved into its own child")
	}
	call("update_folder", map[string]any{"id": child, "parent": ""})

	call("delete_folder", map[string]any{"id": parent})
	if res := call("list_folders", nil); strings.Contains(textOf(res), parent) {
		t.Errorf("the deleted folder is still listed: %s", textOf(res))
	}
	if res := call("get_interface", map[string]any{"id": iface}); !res.IsError {
		t.Error("an interface of the deleted folder survived")
	}
}

// AI tools also manage the environments, whose variables replace {{name}} in
// the requests.
func TestMCPEnvTools(t *testing.T) {
	a := testApp(t)
	ts := httptest.NewServer(a.mcpHandler())
	defer ts.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	textOf := func(res *mcp.CallToolResult) string {
		return res.Content[0].(*mcp.TextContent).Text
	}
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}

	list := textOf(call("list_environments", nil))
	for _, want := range []string{"本地环境", "开发环境", "http://localhost:8080", `"current": true`} {
		if !strings.Contains(list, want) {
			t.Errorf("list missing %q: %s", want, list)
		}
	}

	call("create_environment", map[string]any{
		"name": "AI 环境",
		"vars": []map[string]any{
			{"name": "baseUrl", "value": "https://ai.example.com"},
			{"name": "token", "value": "secret-value", "secret": true},
		},
		"headers": []map[string]any{{"key": "X-Env", "value": "yes"}},
	})
	if res := call("create_environment", map[string]any{"name": "AI 环境"}); !res.IsError {
		t.Error("an environment was created twice")
	}

	// Values come back as they are, secrets included.
	list = textOf(call("list_environments", nil))
	for _, want := range []string{"AI 环境", "https://ai.example.com", "secret-value", "X-Env"} {
		if !strings.Contains(list, want) {
			t.Errorf("created environment missing %q: %s", want, list)
		}
	}

	call("set_current_environment", map[string]any{"name": "AI 环境"})
	if a.currentEnv != "AI 环境" {
		t.Errorf("current environment %q", a.currentEnv)
	}
	if res := call("set_current_environment", map[string]any{"name": "没有这个环境"}); !res.IsError {
		t.Error("an unknown environment was selected")
	}

	// The current environment keeps its place when it is renamed.
	call("update_environment", map[string]any{"name": "AI 环境", "newName": "AI 环境改"})
	if a.currentEnv != "AI 环境改" {
		t.Errorf("current environment after rename %q", a.currentEnv)
	}
	call("update_environment", map[string]any{
		"name": "AI 环境改",
		"vars": []map[string]any{{"name": "baseUrl", "value": "https://ai2.example.com"}},
	})
	// baseUrl stays when the variables are replaced without it.
	call("update_environment", map[string]any{
		"name": "AI 环境改",
		"vars": []map[string]any{{"name": "token", "value": "other"}},
	})
	list = textOf(call("list_environments", nil))
	if strings.Contains(list, "secret-value") || !strings.Contains(list, "https://ai2.example.com") {
		t.Errorf("variables were not replaced: %s", list)
	}

	call("delete_environment", map[string]any{"name": "AI 环境改"})
	if res := call("delete_environment", map[string]any{"name": "AI 环境改"}); !res.IsError {
		t.Error("a deleted environment was deleted again")
	}
	if res := call("list_environments", nil); strings.Contains(textOf(res), "AI 环境改") {
		t.Errorf("the deleted environment is still listed: %s", textOf(res))
	}
}

// The project tools list, create, switch, rename and delete projects, and
// the interface tools follow the open one.
func TestMCPProjectTools(t *testing.T) {
	a := testApp(t)
	ts := httptest.NewServer(a.mcpHandler())
	defer ts.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	textOf := func(res *mcp.CallToolResult) string {
		return res.Content[0].(*mcp.TextContent).Text
	}
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}

	list := textOf(call("list_projects", nil))
	for _, want := range []string{"默认项目", "workspace.json", `"current": true`} {
		if !strings.Contains(list, want) {
			t.Errorf("list missing %q: %s", want, list)
		}
	}

	// A new project opens at once, with its own tree.
	var created struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		File    string `json:"file"`
		Current bool   `json:"current"`
	}
	res := call("create_project", map[string]any{"name": "AI 项目"})
	if err := json.Unmarshal([]byte(textOf(res)), &created); err != nil ||
		created.ID == "" || created.Name != "AI 项目" || !created.Current {
		t.Fatalf("create: %v %s", err, textOf(res))
	}
	if created.File != "project-"+created.ID+".json" {
		t.Errorf("project file %q", created.File)
	}
	if a.projectName() != "AI 项目" {
		t.Errorf("the created project is not open: %q", a.projectName())
	}
	call("create_interface", map[string]any{"name": "只属于二", "method": "GET", "url": "/two"})

	// Switching projects switches the tree the interface tools see.
	if res := call("set_current_project", map[string]any{"id": "p1"}); res.IsError {
		t.Fatalf("switch back: %s", textOf(res))
	}
	if list := textOf(call("list_interfaces", nil)); strings.Contains(list, "只属于二") {
		t.Errorf("the other project's interface is visible: %s", list)
	}
	call("set_current_project", map[string]any{"id": created.ID})
	if list := textOf(call("list_interfaces", nil)); !strings.Contains(list, "只属于二") {
		t.Errorf("the project's own interface is missing: %s", list)
	}

	// Renaming keeps the interface and the file.
	call("update_project", map[string]any{"id": created.ID, "name": "AI 项目改"})
	if a.projectName() != "AI 项目改" {
		t.Errorf("rename: %q", a.projectName())
	}
	if list := textOf(call("list_interfaces", nil)); !strings.Contains(list, "只属于二") {
		t.Errorf("rename lost the interfaces: %s", list)
	}

	// Deleting the open project opens the first that remains; the last
	// project cannot be deleted.
	call("delete_project", nil)
	if a.projectName() != "默认项目" {
		t.Errorf("after delete: %q", a.projectName())
	}
	if res := call("delete_project", nil); !res.IsError {
		t.Error("the last project was deleted")
	}
	if res := call("set_current_project", map[string]any{"id": created.ID}); !res.IsError {
		t.Error("a deleted project was opened")
	}
}

// The live response lists a stream's events, and its raw text on demand.
func TestStreamPane(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	a.resp = &response{
		Status: "200 OK", Proto: "HTTP/1.1", Stream: true, Body: "data: hi\n\n",
		Events: []streamEvent{{Index: 1, At: 120 * time.Millisecond, Event: "message", Data: "hi"}},
	}
	tt.Frame()
	for _, want := range []string{"流式", "事件 1", "#1", "message", "hi"} {
		if !tt.HasText(want) {
			t.Errorf("stream pane missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("原始文本"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("#1") {
		t.Errorf("the events are still listed in the raw text: %q", tt.Texts())
	}
}

// The Body and 响应示例 panes put the JSON editor and the comments column
// side by side, and 提取注释 refreshes the column.
func TestJSONFieldNotesUI(t *testing.T) {
	a := testApp(t)
	a.bodyType, a.body = "json", `{"name": "x", "items": [{"id": 1}]}`
	a.bodyNotes = []fieldNote{{Path: "name", Note: "用户名"}}
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("Body"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"字段注释", "字段名", "类型", "注释", "格式化", "提取注释"} {
		if !tt.HasText(want) {
			t.Errorf("body pane missing %q: %q", want, tt.Texts())
		}
	}
	if a.bodyNoteBody != a.body || len(a.bodyNoteRows) != 2 {
		t.Fatalf("body rows: %q %+v", a.bodyNoteBody, a.bodyNoteRows)
	}
	if a.bodyNoteRows[0].Path != "items[].id" || a.bodyNoteRows[0].Type != "number" ||
		a.bodyNoteRows[1].Type != "string" {
		t.Errorf("body row types: %+v", a.bodyNoteRows)
	}
	if err := tt.Click("string"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("boolean"); err != nil {
		t.Fatal(err)
	}
	if noteTypeOf(a.bodyNotes, "name") != "boolean" {
		t.Errorf("the picked type was not saved: %+v", a.bodyNotes)
	}
	if a.bodyNotesWidth != 320 {
		t.Errorf("notes column width %v", a.bodyNotesWidth)
	}

	// Editing the JSON and extracting lists the new fields.
	a.body = `{"name": "x", "extra": true}`
	if err := tt.Click("提取注释"); err != nil {
		t.Fatal(err)
	}
	if len(a.bodyNoteRows) != 2 || a.bodyNoteRows[0].Path != "extra" || a.bodyNoteRows[1].Path != "name" {
		t.Errorf("the rows were not re-extracted: %+v", a.bodyNoteRows)
	}

	// The example has the same two columns, and its JSON is editable.
	a.resp = &response{Status: "200 OK", Body: `{"id": 42}`, JSON: true}
	a.example = a.resp
	a.respNotes = []fieldNote{{Path: "id", Note: "编号"}}
	if err := tt.Click("响应示例"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"格式化", "提取注释", "清除示例"} {
		if !tt.HasText(want) {
			t.Errorf("example pane missing %q: %q", want, tt.Texts())
		}
	}
	if len(a.respNoteRows) != 1 || a.exampleNoteBody != `{"id": 42}` {
		t.Errorf("example rows: %q %+v", a.exampleNoteBody, a.respNoteRows)
	}
	a.example.Body = `{"id": 42, "title": "t"}`
	a.refreshExampleNotes()
	tt.Frame()
	if len(a.respNoteRows) != 2 || a.respNoteRows[1].Path != "title" || a.respNoteRows[1].Type != "string" {
		t.Errorf("the example rows were not re-extracted: %+v", a.respNoteRows)
	}

	// 格式化 indents the saved example's JSON. The request body leaves the
	// JSON view so its own 格式化 button is not the one clicked.
	a.bodyType = "none"
	tt.Frame()
	if err := tt.Click("格式化"); err != nil {
		t.Fatal(err)
	}
	if a.example.Body != "{\n  \"id\": 42,\n  \"title\": \"t\"\n}" {
		t.Errorf("formatted example: %q", a.example.Body)
	}
}

// The 响应示例 pane takes a hand-typed example without a live response.
func TestExampleHandEdit(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("响应示例"); err != nil {
		t.Fatal(err)
	}
	if a.resp != nil || a.exampleDraft == nil {
		t.Fatalf("no draft without a response: resp %v, draft %v", a.resp, a.exampleDraft)
	}
	for _, want := range []string{"字段注释", "字段名"} {
		if !tt.HasText(want) {
			t.Errorf("example pane missing %q: %q", want, tt.Texts())
		}
	}

	a.exampleDraft.Body = `{"id": 1}`
	a.exampleDraft.JSON = isJSONBody([]byte(a.exampleDraft.Body))
	a.commitExampleDraft()
	a.refreshExampleNotes()
	tt.Frame()
	if a.example == nil || a.sel.Req.example != a.example || !a.example.JSON {
		t.Fatalf("the typed example was not saved: %+v", a.example)
	}
	if len(a.respNoteRows) != 1 || a.respNoteRows[0].Path != "id" || a.respNoteRows[0].Type != "number" {
		t.Errorf("the example fields were not extracted: %+v", a.respNoteRows)
	}
	if err := tt.Click("格式化"); err != nil {
		t.Fatal(err)
	}
	if a.example.Body != "{\n  \"id\": 1\n}" {
		t.Errorf("formatted example: %q", a.example.Body)
	}
	if err := tt.Click("清除示例"); err != nil {
		t.Fatal(err)
	}
	if a.example != nil || a.sel.Req.example != nil {
		t.Error("the example was not cleared")
	}
}

// Dragging a row above a sibling changes its order in the folder.
func TestDragReorder(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	from, ok := tt.Find("创建用户")
	if !ok {
		t.Fatal("no 创建用户 row")
	}
	to, ok := tt.Find("获取用户信息")
	if !ok {
		t.Fatal("no 获取用户信息 row")
	}
	tt.Press(from.X+10, from.Y)
	tt.Move(from.X+20, from.Y-10)
	tt.Move(to.X+20, to.Y-6)
	tt.Release(to.X+20, to.Y-6)
	tt.Frame()
	kids := a.roots[0].Kids
	if kids[0].Req.name != "创建用户" || kids[1].Req.name != "获取用户信息" {
		t.Errorf("order after drag: %q, %q", kids[0].Req.name, kids[1].Req.name)
	}
}

// The settings dialog applies its edits, or puts them back when cancelled.
func TestSettingsApplyCancel(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"应用", "取消"} {
		if !tt.HasText(want) {
			t.Errorf("settings dialog has no %q", want)
		}
	}

	orig := a.environments[0].Vars[0].Value
	a.environments[0].Vars[0].Value = "http://changed"
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.settingsOpen {
		t.Error("cancel left the dialog open")
	}
	if a.environments[0].Vars[0].Value != orig {
		t.Errorf("cancel kept %q, want %q", a.environments[0].Vars[0].Value, orig)
	}

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关闭设置"); err != nil {
		t.Fatal(err)
	}
	if a.settingsOpen {
		t.Error("the close button left the dialog open")
	}

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	a.environments[0].Vars[0].Value = "http://applied"
	if err := tt.Click("应用"); err != nil {
		t.Fatal(err)
	}
	if a.settingsOpen {
		t.Error("apply left the dialog open")
	}
	b := newApp()
	if b.environments[0].Vars[0].Value != "http://applied" {
		t.Errorf("apply did not save: %q", b.environments[0].Vars[0].Value)
	}
}

// A share link opens what the window is editing, even before saving.
func TestShareUsesLiveEdits(t *testing.T) {
	a := testApp(t)
	req := a.sel
	if req == nil {
		t.Fatal("no selection")
	}
	a.name, a.method, a.rawURL = "实时分享", "PATCH", "https://example.com/live"
	a.bodyType, a.body = "json", `{"live": true}`
	a.commitForShare(req)

	r := a.docRouter()
	page := func(path string) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Body.String()
	}
	doc := page("/docs/" + req.ID)
	for _, want := range []string{"实时分享", "PATCH", "https://example.com/live", "live"} {
		if !strings.Contains(doc, want) {
			t.Errorf("share page missing %q: %.300s", want, doc)
		}
	}

	// Old share links forward to the generated interface document.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/share/"+req.ID, nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/docs/"+req.ID {
		t.Errorf("share redirect: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// The top bar's Share copies the link of the whole interface index.
func TestTopBarSharesAllDocs(t *testing.T) {
	a := testApp(t)
	a.name, a.method = "顶栏分享", "GET"
	a.docService.Port = freePort(t)
	t.Cleanup(func() {
		if a.server != nil {
			_ = a.setDocService(false)
		}
	})

	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("分享"); err != nil {
		t.Fatal(err)
	}
	url := tt.Clipboard()
	if !strings.HasSuffix(url, "/docs") || strings.Contains(url, "/share/") {
		t.Errorf("top-bar share copied %q", url)
	}
	if a.server == nil {
		t.Error("sharing did not start the document service")
	}

	// The editor's unsaved name is committed, so the index page is up to date.
	w := httptest.NewRecorder()
	a.docRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/docs/"+a.sel.ID, nil))
	if !strings.Contains(w.Body.String(), "顶栏分享") {
		t.Errorf("shared document is stale: %.300s", w.Body.String())
	}
}

// The top bar also shares the current project's MCP address.
func TestTopBarSharesMCP(t *testing.T) {
	a := testApp(t)
	a.docService.Port = freePort(t)
	t.Cleanup(func() {
		if a.server != nil {
			_ = a.setDocService(false)
		}
	})
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("分享 MCP 地址"); err != nil {
		t.Fatal(err)
	}
	if url := tt.Clipboard(); !strings.HasSuffix(url, "/p/morenxiangmu/mcp") {
		t.Errorf("top-bar MCP share copied %q", url)
	}
	if a.server == nil {
		t.Error("sharing MCP did not start the document service")
	}
}

// Folder headers reach descendants, and the closer folder or the request
// itself wins.
func TestInheritedHeaders(t *testing.T) {
	a := testApp(t)
	a.environments = []environment{{
		Name: "本地环境",
		Headers: []param{
			{On: true, Key: "X-Env", Value: "env"},
			{On: true, Key: "X-Rank", Value: "env"},
		},
	}}
	a.currentEnv = "本地环境"
	req := &item{ID: "r", Req: &request{method: "GET", url: "https://example.com"}}
	child := &item{ID: "c", Name: "子", Folder: true, Kids: []*item{req},
		Headers: []param{
			{On: true, Key: "X-Rank", Value: "child"},
			{On: true, Key: "X-Child", Value: "child"},
		}}
	parent := &item{ID: "p", Name: "父", Folder: true, Kids: []*item{child},
		Headers: []param{
			{On: true, Key: "X-Parent", Value: "parent"},
			{On: true, Key: "X-Rank", Value: "parent"},
		}}
	a.roots = []*item{parent}

	headers := a.inheritedHeaders(req)
	for k, want := range map[string]string{
		"X-Env": "env", "X-Parent": "parent", "X-Child": "child", "X-Rank": "child",
	} {
		if headers[k] != want {
			t.Errorf("header %s = %q, want %q", k, headers[k], want)
		}
	}

	// The request's own header overrides every folder and the environment.
	req.Req.headers = []param{{On: true, Key: "X-Rank", Value: "request"}}
	_, _, sent, _, err := buildFrom(req.Req, a.baseURL(), a.substitute, a.inheritedHeaders(req))
	if err != nil {
		t.Fatal(err)
	}
	if sent["X-Rank"] != "request" {
		t.Errorf("request header did not win: %q", sent["X-Rank"])
	}
}

// The global settings page carries the sync, online document, MCP, start-up
// and environment settings, with the links to view.
func TestSettingsPage(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"全局设置", "通用", "同步", "在线文档", "MCP", "环境", "开机自启动"} {
		if !tt.HasText(want) {
			t.Errorf("settings page missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("在线文档"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"接口文档索引（浏览器查看）：", "/docs", "/api/documents"} {
		if !tt.HasText(want) {
			t.Errorf("online docs missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("MCP"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("MCP 地址（局域网内其他机器的 AI 工具也能访问）：") ||
		!tt.HasText("/mcp") || !tt.HasText("list_interfaces") {
		t.Errorf("MCP page missing its link: %q", tt.Texts())
	}
}

// The online docs page copies this project's MCP and document addresses.
func TestSettingsCopyProjectURLs(t *testing.T) {
	a := testApp(t)
	a.docService.Port = freePort(t)
	t.Cleanup(func() {
		if a.server != nil {
			_ = a.setDocService(false)
		}
	})
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("在线文档"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"复制本项目 MCP 地址", "复制本项目在线文档地址"} {
		if !tt.HasText(want) {
			t.Errorf("copy button missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("复制本项目在线文档地址"); err != nil {
		t.Fatal(err)
	}
	if url := tt.Clipboard(); !strings.HasSuffix(url, "/p/morenxiangmu/docs") {
		t.Errorf("copied docs address %q", url)
	}
	if err := tt.Click("复制本项目 MCP 地址"); err != nil {
		t.Fatal(err)
	}
	if url := tt.Clipboard(); !strings.HasSuffix(url, "/p/morenxiangmu/mcp") {
		t.Errorf("copied MCP address %q", url)
	}
}

// The general page sets each region's font size, and cancel and apply
// respect it.
func TestFontSettings(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"字体", "接口树", "请求区", "响应区", "界面", "默认（13）"} {
		if !tt.HasText(want) {
			t.Errorf("general settings missing %q: %q", want, tt.Texts())
		}
	}
	a.fonts.Tree.Size = "16"
	a.fonts.Request.Size = "15"
	if err := tt.Click("应用"); err != nil {
		t.Fatal(err)
	}
	b := newApp()
	if b.fonts.Tree.Size != "16" || b.fonts.Request.Size != "15" {
		t.Errorf("apply did not save fonts: %+v", b.fonts)
	}

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	a.fonts.Tree.Size = "18"
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.fonts.Tree.Size != "16" {
		t.Errorf("cancel kept %q, want %q", a.fonts.Tree.Size, "16")
	}
}

// The family field filters the families as the user types, fuzzy, and
// Enter takes the first match.
func TestFontSearch(t *testing.T) {
	a := testApp(t)
	hasArial := false
	for _, name := range a.fontFamilies() {
		if name == "Arial" {
			hasArial = true
		}
	}
	if !hasArial {
		t.Skip("no Arial on this machine")
	}
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	size, ok := tt.Find("默认（13）")
	if !ok {
		t.Fatal("no size field to line up the family field by")
	}
	tt.ClickAt(size.X-200, size.Y+size.H/2)
	tt.Frame()
	if !tt.HasText("Consolas") {
		t.Fatalf("the click did not show every family: %q", tt.Texts())
	}
	tt.Type("aral") // spells Arial with the i skipped
	tt.Frame()
	for _, want := range []string{"Arial"} {
		if !tt.HasText(want) {
			t.Errorf("search for aral does not show %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Consolas") {
		t.Errorf("search for aral still shows Consolas: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.fonts.Tree.Family != "Arial" {
		t.Errorf("Enter chose %q, want Arial", a.fonts.Tree.Family)
	}

	tt.Type("zzzz")
	tt.Frame()
	if !tt.HasText("没有匹配的字体") {
		t.Errorf("no match hint missing: %q", tt.Texts())
	}
}

// A region's size scales its texts, and an empty family falls back to the
// interface's.
func TestFontScaling(t *testing.T) {
	defer func() { fontFamily, codeFont, fontScale = "", "", 1 }()
	a := &app{fonts: fontsConfig{UI: regionFont{Family: "Segoe UI", Size: "16"}}}
	a.useFont(regionFont{Size: "40"})
	if fontScale != 1 || fs(13) != 13 {
		t.Errorf("out-of-range size scaled: %v %v", fontScale, fs(13))
	}
	a.useFont(regionFont{})
	if fontFamily != "Segoe UI" || fs(13) != 13 {
		t.Errorf("region follows the interface family only: %q %v", fontFamily, fs(13))
	}
	if mono() != "monospace" {
		t.Errorf("code font without one of its own: %q", mono())
	}
	a.useFont(regionFont{Family: "Consolas", Size: "13"})
	if mono() != "Consolas" || fs(12) != 12 {
		t.Errorf("region font: %q %v", mono(), fs(12))
	}
}

// IDs stay unique when a saved workspace is loaded and new items are added.
func TestIDsAfterReload(t *testing.T) {
	a := testApp(t)
	folder := a.addFolderTo(nil)
	req := a.addRequestTo(folder)
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}
	b := newApp()
	added := b.addRequestTo(folder)
	for _, it := range []*item{folder, req} {
		if added.ID == it.ID {
			t.Errorf("new item reused ID %q", added.ID)
		}
	}
}

// Online docs and MCP take the project from the URL path, reading and
// editing that project's file while the window keeps its own project open.
func TestProjectScopedOnline(t *testing.T) {
	a := testApp(t)
	a.renameProject("项目一")
	s1, s2 := "xiangmuyi", "xiangmuer"
	if a.projectSlugOf("p1") != s1 {
		t.Fatalf("p1 slug %q", a.projectSlugOf("p1"))
	}
	p1Req := a.addRequestTo(nil)
	p1Req.Req.name, p1Req.Req.url = "项目一接口", "https://one.example.com/ping"
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}
	if err := a.createProject("项目二"); err != nil {
		t.Fatal(err)
	}
	if a.projectSlugOf("p2") != s2 {
		t.Fatalf("p2 slug %q", a.projectSlugOf("p2"))
	}
	p2Req := a.addRequestTo(nil)
	p2Req.Req.name, p2Req.Req.method, p2Req.Req.url = "项目二接口", "POST", "https://two.example.com/items"
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}
	a.switchProject("p1")
	if a.currentProject != "p1" {
		t.Fatalf("current project %q", a.currentProject)
	}

	r := a.docRouter()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	if w := get("/p/" + s2 + "/api/documents"); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "项目二接口") || strings.Contains(w.Body.String(), "项目一接口") {
		t.Errorf("p2 list: %d %s", w.Code, w.Body.String())
	}
	if w := get("/p/" + s1 + "/api/documents"); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "项目一接口") || strings.Contains(w.Body.String(), "项目二接口") {
		t.Errorf("p1 list: %d %s", w.Code, w.Body.String())
	}
	if w := get("/api/documents"); w.Code != 200 || !strings.Contains(w.Body.String(), "项目一接口") {
		t.Errorf("current list: %d %s", w.Code, w.Body.String())
	}
	if w := get("/p/" + s2 + "/docs/" + p2Req.ID); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "项目二接口") || !strings.Contains(w.Body.String(), `href="/p/`+s2+`/docs"`) {
		t.Errorf("p2 page: %d %.300s", w.Code, w.Body.String())
	}
	if w := get("/p/nope/docs"); w.Code != http.StatusNotFound {
		t.Errorf("unknown project page: %d", w.Code)
	}
	index := get("/p/" + s2 + "/docs").Body.String()
	for _, want := range []string{`href="/p/` + s2 + `/docs/` + p2Req.ID + `"`, `href="/p/` + s1 + `/docs"`, "项目二接口"} {
		if !strings.Contains(index, want) {
			t.Errorf("p2 index missing %q: %.400s", want, index)
		}
	}
	if w := get("/p/nope/api/documents"); w.Code != http.StatusNotFound {
		t.Errorf("unknown project: %d", w.Code)
	}
	if w := get("/p/p1/docs"); w.Code != http.StatusNotFound {
		t.Errorf("the old p1 path should no longer resolve: %d", w.Code)
	}

	ts := httptest.NewServer(r)
	defer ts.Close()
	connect := func(endpoint string) *mcp.ClientSession {
		client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
		cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: endpoint}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cs
	}
	call := func(cs *mcp.ClientSession, name string, args map[string]any) string {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res.Content[0].(*mcp.TextContent).Text
	}

	cs2 := connect(ts.URL + "/p/" + s2 + "/mcp")
	defer cs2.Close()
	list2 := call(cs2, "list_interfaces", nil)
	if !strings.Contains(list2, "项目二接口") || strings.Contains(list2, "项目一接口") ||
		!strings.Contains(list2, "/p/"+s2+"/docs/"+p2Req.ID) {
		t.Errorf("p2 MCP list: %s", list2)
	}
	call(cs2, "create_interface", map[string]any{
		"name": "AI 写入项目二", "method": "POST", "url": "https://two.example.com/new",
	})
	if a.currentProject != "p1" {
		t.Errorf("the scoped MCP switched the open project to %q", a.currentProject)
	}
	for _, it := range allRequests(a.roots) {
		if it.Req.name == "AI 写入项目二" {
			t.Error("the p1 tree was changed by a p2 MCP call")
		}
	}
	if !strings.Contains(call(cs2, "list_interfaces", nil), "AI 写入项目二") {
		t.Error("the p2 MCP did not see its own edit")
	}
	if w := get("/p/" + s2 + "/api/documents"); !strings.Contains(w.Body.String(), "AI 写入项目二") {
		t.Errorf("the p2 document API did not see the MCP edit: %s", w.Body.String())
	}
	cs1 := connect(ts.URL + "/p/" + s1 + "/mcp")
	defer cs1.Close()
	list1 := call(cs1, "list_interfaces", nil)
	if !strings.Contains(list1, "项目一接口") || strings.Contains(list1, "AI 写入项目二") ||
		strings.Contains(list1, "项目二接口") {
		t.Errorf("p1 MCP list: %s", list1)
	}

	// The edit lives in the second project's file, which the window loads
	// when it switches to it.
	a.switchProject("p2")
	found := false
	for _, it := range allRequests(a.roots) {
		if it.Req.name == "AI 写入项目二" {
			found = true
		}
	}
	if !found {
		t.Error("the MCP edit to the other project was not saved")
	}
}

// The environment pill drops down every environment with its base URL, and
// choosing one switches the current project's environment.
func TestEnvDropdown(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("本地环境"); err != nil {
		t.Fatal(err)
	}
	items := tt.Menu()
	var dev, prod string
	for _, it := range items {
		if strings.HasPrefix(it, "开发环境") && strings.Contains(it, "https://dev.example.com") {
			dev = it
		}
		if strings.HasPrefix(it, "生产环境") && strings.Contains(it, "https://api.example.com") {
			prod = it
		}
	}
	if dev == "" || prod == "" {
		t.Fatalf("environment menu missing name+address: %v", items)
	}
	if err := tt.ChooseMenuItem(prod); err != nil {
		t.Fatal(err)
	}
	if a.currentEnv != "生产环境" {
		t.Errorf("current environment %q", a.currentEnv)
	}
}

// The sidebar plus button can create a folder as well as an interface.
func TestSidebarNewFolder(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	tt.ClickAt(248, 78) // the plus button at the right of the search row
	tt.Frame()
	if err := tt.ChooseMenuItem("新建文件夹"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	found := false
	for _, it := range a.roots {
		if it.Folder && it.Name == "新建文件夹" {
			found = true
		}
	}
	if !found {
		t.Errorf("no new folder: %+v", a.roots)
	}
	if a.renaming == nil {
		t.Error("the new folder should start renaming")
	}
}

// The form-data table lets a field switch to a file and pick one.
func TestFormFileTypeUI(t *testing.T) {
	a := testApp(t)
	a.bodyType = "form"
	a.form = []param{{On: true, Key: "avatar"}}
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click("Body"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"类型", "文本"} {
		if !tt.HasText(want) {
			t.Errorf("form table missing %q: %q", want, tt.Texts())
		}
	}
	// The body-type chips also include 文本, so click the row's type select
	// by its place under the 类型 column header.
	typeHead, ok := tt.Find("类型")
	if !ok {
		t.Fatal("no 类型 column")
	}
	tt.ClickAt(typeHead.X+typeHead.W/2, typeHead.Y+typeHead.H+20)
	tt.Frame()
	if err := tt.Click("文件"); err != nil {
		t.Fatal(err)
	}
	if a.form[0].Type != "file" {
		t.Errorf("field type %q", a.form[0].Type)
	}
	for _, want := range []string{"选择文件", "未选择文件"} {
		if !tt.HasText(want) {
			t.Errorf("file field missing %q: %q", want, tt.Texts())
		}
	}
}

// Typing a URL with a query in the URL field fills the Query table, and
// editing the table writes the query back into the URL.
func TestQueryURLSyncUI(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)
	a.newRequestSilent()
	tt.Frame()

	base, ok := tt.Find("http://localhost:8080")
	if !ok {
		t.Fatal("no base URL prefix to line the URL field up by")
	}
	tt.ClickAt(base.X+base.W+120, base.Y+base.H/2)
	tt.Frame()
	tt.Type("/api/user/list?page=1&size=10")
	tt.Frame()
	if len(a.query) != 2 || a.query[0].Key != "page" || a.query[0].Value != "1" ||
		a.query[1].Key != "size" || a.query[1].Value != "10" {
		t.Fatalf("rows after typing the URL: %+v", a.query)
	}

	// Editing the first row's value rewrites the URL's query.
	keyHead, ok := tt.Find("参数名")
	if !ok {
		t.Fatal("no parameter table header")
	}
	valueHead, ok := tt.Find("参数值")
	if !ok {
		t.Fatal("no value column")
	}
	rowY := keyHead.Y + keyHead.H/2 + 36
	tt.ClickAt(valueHead.X+valueHead.W/2, rowY)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2")
	tt.Frame()
	if a.query[0].Value != "2" || a.rawURL != "/api/user/list?page=2&size=10" {
		t.Errorf("after editing the value: %q %+v", a.rawURL, a.query)
	}

	// Unchecking the first row takes it out of the URL.
	tt.ClickAt(keyHead.X-16, rowY)
	tt.Frame()
	if a.query[0].On || a.rawURL != "/api/user/list?size=10" {
		t.Errorf("after unchecking the row: %q %+v", a.rawURL, a.query)
	}
	tt.ClickAt(keyHead.X-16, rowY)
	tt.Frame()
	if !a.query[0].On || a.rawURL != "/api/user/list?page=2&size=10" {
		t.Errorf("after checking the row again: %q %+v", a.rawURL, a.query)
	}
}
