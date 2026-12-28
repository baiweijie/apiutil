// ApiUtil is an API request tool in the manner of Apipost, drawn by MyGo's
// native UI: no web page, no JavaScript. A tree of folders and saved
// requests sits on the left; the request editor and its response fill the
// rest. Type a method, a URL and its parameters, press Send, and the Go side
// makes the request and shows the response below.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	requestTimeout = 30 * time.Second
	maxBody        = 4 << 20 // 4 MiB kept of a response
)

var (
	bodyTypeLabels = []string{"无", "JSON", "文本", "form-data", "x-www-form-urlencoded"}
	bodyTypeValues = []string{"none", "json", "text", "form", "urlencoded"}
)

// param is a query parameter, a path parameter, a header or a form field.
type param struct {
	On    bool
	Key   string
	Value string
	Desc  string
	Type  string `json:",omitempty"` // "file" for a form-data file field
	File  string `json:",omitempty"` // the path of the file to upload
}

// sentRequest is the request exactly as it went out, for the Actual Request
// tab.
type sentRequest struct {
	Method  string
	URL     string
	Headers [][2]string
	Body    string
}

// response is what the last request returned.
type response struct {
	Code      int
	Status    string
	Proto     string
	Elapsed   time.Duration
	Size      int
	Headers   [][2]string
	Body      string
	JSON      bool
	Truncated bool
	Request   *sentRequest

	Stream  bool          `json:",omitempty"`
	Events  []streamEvent `json:"-"`
	Stopped bool          `json:"-"`
	Err     string        `json:"-"`
}

// request is what the editor holds and what the tree keeps for an item.
type request struct {
	name   string
	method string
	url    string

	query   []param
	path    []param
	headers []param

	bodyType string // none, json, text, form, urlencoded
	body     string // the text of json and text bodies
	form     []param

	bodyNotes []fieldNote // comments on the JSON paths of the body
	respNotes []fieldNote // comments on the JSON paths of the response

	resp    *response
	example *response // a response saved as an example
	sent    *sentRequest
	err     string
}

// load makes the editor show the request. Its URL's query and its Query
// table are brought into step, so both show the same parameters.
func (r *request) load(a *app) {
	r.query = queryRowsFromURL(r.url, r.query)
	if strings.TrimSpace(r.url) != "" {
		r.url = setURLQuery(r.url, buildQueryString(r.query))
	}
	a.name, a.method, a.rawURL = r.name, r.method, r.url
	a.syncedURL = r.url
	a.query, a.path, a.headers = r.query, r.path, r.headers
	a.bodyType, a.body, a.form = r.bodyType, r.body, r.form
	a.bodyNotes, a.respNotes = r.bodyNotes, r.respNotes
	a.resp, a.example, a.sent = r.resp, r.example, r.sent
	a.exampleDraft = nil
	a.err = r.err
	a.bodyNoteRows, a.respNoteRows = nil, nil
	a.bodyNoteBody, a.exampleNoteBody = "", ""
}

// store keeps the editor's request back in the tree.
func (r *request) store(a *app) {
	r.name, r.method, r.url = a.name, a.method, a.rawURL
	r.query, r.path, r.headers = a.query, a.path, a.headers
	r.bodyType, r.body, r.form = a.bodyType, a.body, a.form
	r.bodyNotes, r.respNotes = a.bodyNotes, a.respNotes
	r.resp, r.example, r.sent = a.resp, a.example, a.sent
	r.err = a.err
}

// item is a folder or a request in the tree. Doc and Content are legacy
// fields: hand-written documents are removed when a workspace is loaded.
type item struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Folder  bool     `json:"folder,omitempty"`
	Doc     bool     `json:"doc,omitempty"`
	Open    bool     `json:"open,omitempty"`
	Content string   `json:"content,omitempty"`
	Headers []param  `json:"headers,omitempty"` // inherited by every descendant
	Req     *request `json:"req,omitempty"`
	Kids    []*item  `json:"kids,omitempty"`
}

// count is how many requests the item holds, itself included.
func (it *item) count() int {
	if it.Req != nil {
		return 1
	}
	n := 0
	for _, k := range it.Kids {
		n += k.count()
	}
	return n
}

// app is the state the window shows, read and changed on the main thread.
type app struct {
	win   *mygo.Window
	theme *ui.Theme

	// The tree and what it shows.
	roots        []*item
	sel          *item
	search       string
	methodFilter string

	// The projects, the one open, and the dialog naming one.
	projects       []projectInfo
	currentProject string
	projOpen       bool
	projRename     bool
	projName       string

	// A virtual app serves one project's saved file for an online request
	// naming a project other than the open one; it writes only that file.
	virtual      bool
	keepSelected string
	wrote        bool // a virtual app saved its project file

	// The request the editor edits: the selected item's, live.
	name   string
	method string
	rawURL string
	proto  string

	// syncedURL is the URL field as the Query table was last kept in step
	// with it.
	syncedURL string

	query   []param
	path    []param
	headers []param

	bodyType string
	body     string
	form     []param

	// Comments on the JSON paths of the body and the response example, and
	// the rows the notes columns show.
	bodyNotes       []fieldNote
	respNotes       []fieldNote
	bodyNoteRows    []noteRow
	respNoteRows    []noteRow
	bodyNoteBody    string // the body the request rows were extracted from
	exampleNoteBody string // the example body the response rows were extracted from

	// The width of the notes columns beside the JSON editors.
	bodyNotesWidth    float32
	exampleNotesWidth float32

	// The highlight of the JSON bodies, kept until the text changes.
	bodyHL    jsonHL
	respHL    jsonHL
	exampleHL jsonHL

	// The last exchange.
	resp         *response
	example      *response // the response saved as an example
	exampleDraft *response // an example being typed before it is saved
	sent         *sentRequest
	err          string
	sending      bool
	stopSend     func() // ends the request in flight

	// The tabs of the workspace.
	reqTab  int // Header Query Path Body
	respTab int // 实时响应 响应头 响应示例 实际请求

	streamRaw bool // 实时响应 shows a stream's raw text instead of its events

	splitPercent float32 // the share of the workspace the request pane takes

	// The tree's identity and inline renaming.
	nextID     int
	renaming   *item
	renameText string

	// Environment variables and the services' configuration.
	environments []environment
	currentEnv   string
	docService   docServiceConfig
	sync         syncConfig
	syncStatus   string
	syncSeq      int32
	creds        credentials

	// The confirmation dialog for destructive actions.
	confirmOpen   bool
	confirmTitle  string
	confirmText   string
	confirmRun    func()
	menuPending   func()
	searchFocus   ui.Handle
	server        *http.Server
	tray          *mygo.Tray
	lastTrayClick time.Time
	// Quitting is set by the tray's 退出: the window's close handler lets the
	// app end instead of hiding the window.
	quitting     bool
	checkResults []string

	// The global settings page.
	settingsOpen   bool
	settingsTab    int
	settingsBackup *settingsSnapshot
	autoStart      bool

	// The fonts of the window's regions, the families the settings page
	// offers, and what its font fields are typing.
	fonts       fontsConfig
	familyNames []string
	fontFields  [4]fontField

	// The folder whose headers are being edited.
	folderHeaderEdit  *item
	folderHeadersOpen bool
}

var methods = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"}

func newApp() *app {
	a := &app{
		theme:        appTheme(),
		methodFilter: "全部",
		proto:        "HTTP/1.1",
		name:         "未命名接口",
		method:       "GET",
		bodyType:     "none",
		reqTab:       1, // Query
		splitPercent: 58,
		currentEnv:   "本地环境",
		docService:   docServiceConfig{Port: 8080},
		sync:         syncConfig{Branch: "main", FilePath: "workspace.json"},
		creds:        loadCredentials(),

		bodyNotesWidth:    320,
		exampleNotesWidth: 320,
	}
	var savedSel string
	pf, changed := loadProjects()
	a.projects, a.currentProject = pf.Projects, pf.Current
	if changed {
		_ = saveProjects(pf)
	}
	if w, err := a.loadCurrentProject(); err == nil && len(w.Roots) > 0 {
		a.roots = w.Roots
		a.environments = w.Environments
		if w.CurrentEnv != "" {
			a.currentEnv = w.CurrentEnv
		}
		savedSel = w.Selected
		if s, ok := loadSettings(); ok {
			a.applySharedSettings(s)
		} else {
			// The settings lived in the workspace before projects existed.
			a.applySharedSettings(settings{DocService: w.DocService, Sync: w.Sync, Fonts: w.Fonts})
		}
	}
	if a.roots == nil {
		a.roots = sampleTree()
	}
	if roots, removed := stripDocs(a.roots); removed {
		a.roots = roots
		_ = a.persist()
	}
	if len(a.environments) == 0 {
		a.environments = defaultEnvironments()
	}
	ensureBaseURL(a.environments)
	if a.currentEnvironment() == nil {
		a.currentEnv = a.environments[0].Name
	}
	ensureIDs(a, a.roots)
	if savedSel != "" {
		if it := findItem(a.roots, savedSel); it != nil && it.Req != nil {
			a.sel = it
		}
	}
	if a.sel == nil {
		a.sel = firstRequest(a.roots)
	}
	if a.sel != nil {
		a.sel.Req.load(a)
	}
	return a
}

// sampleTree is the content the workspace starts with: a folder of examples.
func sampleTree() []*item {
	examples := &item{Name: "示例接口", Folder: true, Open: true, Kids: []*item{
		{Req: &request{name: "获取用户信息", method: "GET", url: "https://httpbin.org/get",
			bodyType: "none",
			query:    []param{{On: true}}}},
		{Req: &request{name: "创建用户", method: "POST", url: "https://httpbin.org/post",
			bodyType: "json",
			body:     "{\n  \"name\": \"mygo\",\n  \"role\": \"admin\"\n}"}},
		{Req: &request{name: "更新用户", method: "PUT", url: "https://httpbin.org/put:id",
			bodyType: "json",
			path:     []param{{On: true, Key: "id", Value: "1"}},
			body:     "{\n  \"name\": \"mygo\"\n}"}},
		{Req: &request{name: "删除用户", method: "DELETE", url: "https://httpbin.org/delete",
			bodyType: "none"}},
		{Req: &request{name: "带认证的请求", method: "GET", url: "https://httpbin.org/bearer",
			bodyType: "none",
			headers:  []param{{On: true, Key: "Authorization", Value: "Bearer demo-token"}}}},
	}}
	return []*item{examples}
}

func firstRequest(items []*item) *item {
	for _, it := range items {
		if it.Req != nil {
			return it
		}
		if k := firstRequest(it.Kids); k != nil {
			return k
		}
	}
	return nil
}

// activate selects a request in the tree, or opens and closes a folder.
func (a *app) activate(it *item) {
	if it.Folder {
		it.Open = !it.Open
		return
	}
	if it.Req == nil {
		return // a document
	}
	if a.sel != nil && a.sel.Req != nil {
		a.sel.Req.store(a)
	}
	a.sel = it
	it.Req.load(a)
}

// myFolder is the folder new requests join, made on first use.
func (a *app) myFolder() *item {
	for _, it := range a.roots {
		if it.Folder && it.Name == "我的接口" {
			return it
		}
	}
	f := &item{Name: "我的接口", Folder: true, Open: true}
	a.roots = append([]*item{f}, a.roots...)
	return f
}

// newRequest starts a blank request in the tree and opens it.
func (a *app) newRequest(c *ui.Context) {
	a.newRequestSilent()
	c.Toast("已新建接口")
}

// save keeps the editor's request in the tree and on disk.
func (a *app) save(c *ui.Context) {
	if a.sel != nil && a.sel.Req != nil {
		a.sel.Req.store(a)
	}
	_ = a.persist()
	c.Toast("已保存「" + a.name + "」")
}

// saveExample keeps the response showing as the request's example.
func (a *app) saveExample() {
	if a.resp == nil {
		return
	}
	a.example, a.exampleDraft = a.resp, nil
	if a.sel != nil && a.sel.Req != nil {
		a.sel.Req.example = a.example
	}
	a.respNoteRows, a.exampleNoteBody = nil, ""
	_ = a.persist()
}

// commitExampleDraft saves a hand-typed example as the request's.
func (a *app) commitExampleDraft() {
	if a.example != nil || a.exampleDraft == nil {
		return
	}
	a.example, a.exampleDraft = a.exampleDraft, nil
	if a.sel != nil && a.sel.Req != nil {
		a.sel.Req.example = a.example
	}
}

// clearExample forgets the saved example.
func (a *app) clearExample() {
	a.example, a.exampleDraft = nil, nil
	if a.sel != nil && a.sel.Req != nil {
		a.sel.Req.example = nil
	}
	a.respNoteRows, a.exampleNoteBody = nil, ""
	_ = a.persist()
}

// dirty reports whether the editor differs from the request saved in the
// tree, which shows a dot on the request's tab.
func (a *app) dirty() bool {
	if a.sel == nil || a.sel.Req == nil {
		return false
	}
	r := a.sel.Req
	return a.name != r.name || a.method != r.method || a.rawURL != r.url ||
		a.bodyType != r.bodyType || a.body != r.body ||
		!sameNotes(a.bodyNotes, r.bodyNotes) || !sameNotes(a.respNotes, r.respNotes) ||
		!sameParams(a.query, r.query) || !sameParams(a.path, r.path) ||
		!sameParams(a.headers, r.headers) || !sameParams(a.form, r.form)
}

func sameParams(a, b []param) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// formatBody indents the JSON of the request body.
func (a *app) formatBody(c *ui.Context) {
	trimmed := bytes.TrimSpace([]byte(a.body))
	if len(trimmed) == 0 {
		return
	}
	var out bytes.Buffer
	if err := json.Indent(&out, trimmed, "", "  "); err != nil {
		c.Toast("请求体不是合法的 JSON")
		return
	}
	a.body = out.String()
}

// formatExample indents the JSON of the response example, saved or draft.
func (a *app) formatExample(c *ui.Context) {
	e := a.example
	if e == nil {
		e = a.exampleDraft
	}
	if e == nil {
		return
	}
	trimmed := bytes.TrimSpace([]byte(e.Body))
	if len(trimmed) == 0 {
		return
	}
	var out bytes.Buffer
	if err := json.Indent(&out, trimmed, "", "  "); err != nil {
		c.Toast("响应示例不是合法的 JSON")
		return
	}
	e.Body = out.String()
	e.JSON = true
	a.commitExampleDraft()
}

// requestURL is the URL to call: the environment's base URL in front of the
// typed one, the path parameters replaced and the query parameters enabled.
func (a *app) requestURL() (string, error) {
	return buildURL(a.substitute(joinBaseURL(a.baseURL(), a.rawURL)), a.query, a.path, a.substitute)
}

// joinBaseURL puts an environment's base URL in front of a request's own
// URL, with exactly one slash between them. A URL that names its own scheme
// is used as it is.
func joinBaseURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if base == "" || raw == "" || strings.Contains(raw, "://") {
		return raw
	}
	if strings.HasPrefix(raw, "/") {
		return base + raw
	}
	return base + "/" + raw
}

// buildURL composes a URL from a raw URL and the parameters of a request.
func buildURL(raw string, query, path []param, substitute func(string) string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("请输入 URL")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	for _, p := range path {
		if !p.On || strings.TrimSpace(p.Key) == "" {
			continue
		}
		v := url.PathEscape(p.Value)
		u.Path = strings.ReplaceAll(u.Path, ":"+p.Key, v)
		u.Path = strings.ReplaceAll(u.Path, "{"+p.Key+"}", v)
	}
	q := u.Query()
	replaced := map[string]bool{}
	for _, p := range query {
		if p.On && strings.TrimSpace(p.Key) != "" {
			if !replaced[p.Key] {
				q.Del(p.Key) // the table's rows replace the URL's for that key
				replaced[p.Key] = true
			}
			q.Add(p.Key, substitute(p.Value))
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// splitURLQuery splits a typed URL at its query and fragment: base is the
// URL before "?", query the text between "?" and "#", fragment "#" and the
// text after it.
func splitURLQuery(raw string) (base, query, fragment string) {
	base, fragment = raw, ""
	if i := strings.IndexByte(base, '#'); i >= 0 {
		base, fragment = base[:i], base[i:]
	}
	if i := strings.IndexByte(base, '?'); i >= 0 {
		base, query = base[:i], base[i+1:]
	}
	return base, query, fragment
}

// urlHasQuery reports whether the typed URL carries a "?" before its fragment.
func urlHasQuery(raw string) bool {
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	return strings.IndexByte(raw, '?') >= 0
}

// parseQueryParams reads the text after a URL's "?" as parameter rows, in
// order, duplicates kept.
func parseQueryParams(raw string) []param {
	var rows []param
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		if decoded, err := url.QueryUnescape(key); err == nil {
			key = decoded
		}
		if decoded, err := url.QueryUnescape(value); err == nil {
			value = decoded
		}
		if strings.TrimSpace(key) == "" {
			continue
		}
		rows = append(rows, param{On: true, Key: key, Value: value})
	}
	return rows
}

// encodeQueryPart escapes one query name or value. The braces of {{variables}}
// stay readable so they are still substituted before the request goes out.
func encodeQueryPart(s string) string {
	return strings.NewReplacer("%7B", "{", "%7D", "}").Replace(url.QueryEscape(s))
}

// buildQueryString writes the enabled parameters as the text of a URL's query.
func buildQueryString(params []param) string {
	parts := make([]string, 0, len(params))
	for _, p := range params {
		if !p.On || strings.TrimSpace(p.Key) == "" {
			continue
		}
		parts = append(parts, encodeQueryPart(p.Key)+"="+encodeQueryPart(p.Value))
	}
	return strings.Join(parts, "&")
}

// setURLQuery replaces the query of the typed URL, keeping its path and
// fragment.
func setURLQuery(rawURL, raw string) string {
	base, _, fragment := splitURLQuery(rawURL)
	if raw == "" {
		return base + fragment
	}
	return base + "?" + raw + fragment
}

// syncQueryFromURL fills the Query table from the query in the URL field,
// keeping the descriptions of the rows already there. Rows whose check box is
// clear stay: they are not part of the URL.
func (a *app) syncQueryFromURL() {
	old := a.syncedURL
	a.syncedURL = a.rawURL
	_, raw, _ := splitURLQuery(a.rawURL)
	parsed := parseQueryParams(raw)
	// A URL that never had a query leaves the table as written there;
	// one whose query was taken out loses its enabled rows.
	if len(parsed) == 0 {
		if urlHasQuery(a.rawURL) || urlHasQuery(old) {
			var off []param
			for _, p := range a.query {
				if !p.On {
					off = append(off, p)
				}
			}
			a.query = off
		}
		return
	}
	a.query = parsedQueryRows(a.rawURL, a.query)
}

// parsedQueryRows turns the URL's query into rows and carries descriptions
// over from the rows already in the table, matching them by key in order.
// Unchecked old rows stay last.
func parsedQueryRows(rawURL string, old []param) []param {
	_, raw, _ := splitURLQuery(rawURL)
	parsed := parseQueryParams(raw)
	descs := map[string][]string{}
	var off []param
	for _, p := range old {
		if !p.On {
			off = append(off, p)
			continue
		}
		if strings.TrimSpace(p.Key) != "" {
			descs[p.Key] = append(descs[p.Key], p.Desc)
		}
	}
	rows := make([]param, 0, len(parsed)+len(off))
	for _, p := range parsed {
		if ds := descs[p.Key]; len(ds) > 0 {
			p.Desc = ds[0]
			descs[p.Key] = ds[1:]
		}
		rows = append(rows, p)
	}
	return append(rows, off...)
}

// queryRowsFromToolURL is the Query table after a tool sets a request's URL:
// the URL's query is authoritative for names and values, descriptions of
// matching keys stay, and enabled rows the URL no longer names are dropped.
func queryRowsFromToolURL(rawURL string, old []param) []param {
	_, raw, _ := splitURLQuery(rawURL)
	if len(parseQueryParams(raw)) == 0 {
		var off []param
		for _, p := range old {
			if !p.On {
				off = append(off, p)
			}
		}
		return off
	}
	return parsedQueryRows(rawURL, old)
}

// syncURLFromQuery writes the enabled Query rows into the query of the URL
// field. An empty URL stays empty: the rows wait for the address.
func (a *app) syncURLFromQuery() {
	if strings.TrimSpace(a.rawURL) == "" {
		return
	}
	a.rawURL = setURLQuery(a.rawURL, buildQueryString(a.query))
	a.syncedURL = a.rawURL
}

// queryRowsFromURL is the Query table a request opens with: the parameters
// in its URL's query come in, matching rows keep their values and
// descriptions, and enabled rows the URL does not name stay after them.
// Unchecked rows stay last.
func queryRowsFromURL(rawURL string, rows []param) []param {
	_, raw, _ := splitURLQuery(rawURL)
	parsed := parseQueryParams(raw)
	if len(parsed) == 0 {
		return rows
	}
	byKey := map[string][]int{}
	for i, p := range rows {
		if p.On && strings.TrimSpace(p.Key) != "" {
			byKey[p.Key] = append(byKey[p.Key], i)
		}
	}
	claimed := make([]bool, len(rows))
	out := make([]param, 0, len(rows)+len(parsed))
	for _, p := range parsed {
		if idxs := byKey[p.Key]; len(idxs) > 0 {
			i := idxs[0]
			byKey[p.Key] = idxs[1:]
			claimed[i] = true
			row := rows[i]
			row.On = true
			out = append(out, row)
			continue
		}
		out = append(out, p)
	}
	var enabled, off []param
	for i, p := range rows {
		if claimed[i] || strings.TrimSpace(p.Key) == "" {
			continue
		}
		if p.On {
			enabled = append(enabled, p)
		} else {
			off = append(off, p)
		}
	}
	out = append(out, enabled...)
	return append(out, off...)
}

// currentRequest is the editor's request as a value, for building or sharing.
func (a *app) currentRequest() *request {
	return &request{
		name: a.name, method: a.method, url: a.rawURL,
		query: a.query, path: a.path, headers: a.headers,
		bodyType: a.bodyType, body: a.body, form: a.form,
	}
}

// headerMapFor is the headers enabled, by name.
func headerMapFor(headers []param, substitute func(string) string) map[string]string {
	m := make(map[string]string, len(headers))
	for _, h := range headers {
		if h.On && strings.TrimSpace(h.Key) != "" {
			m[h.Key] = substitute(h.Value)
		}
	}
	return m
}

// buildFrom is the request described: its method, URL, headers and body bytes.
func buildFrom(r *request, base string, substitute func(string) string, inherited map[string]string) (method, target string, headers map[string]string, body []byte, err error) {
	method = r.method
	headers = map[string]string{}
	for k, v := range inherited {
		headers[k] = v
	}
	for k, v := range headerMapFor(r.headers, substitute) {
		headers[k] = v // the request's own headers override the inherited ones
	}
	target, err = buildURL(substitute(joinBaseURL(base, r.url)), r.query, r.path, substitute)
	if err != nil {
		return
	}

	contentType := ""
	switch r.bodyType {
	case "json":
		if strings.TrimSpace(r.body) != "" {
			body = []byte(substitute(r.body))
			contentType = "application/json; charset=utf-8"
		}
	case "text":
		if r.body != "" {
			body = []byte(substitute(r.body))
			contentType = "text/plain; charset=utf-8"
		}
	case "form":
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		n := 0
		for _, f := range r.form {
			if !f.On || strings.TrimSpace(f.Key) == "" {
				continue
			}
			if f.Type == "file" {
				if strings.TrimSpace(f.File) == "" {
					err = fmt.Errorf("form-data 字段 %q 未选择文件", f.Key)
					return
				}
				file, e := os.Open(f.File)
				if e != nil {
					err = fmt.Errorf("打开文件失败：%w", e)
					return
				}
				part, e := w.CreateFormFile(f.Key, filepath.Base(f.File))
				if e != nil {
					file.Close()
					err = e
					return
				}
				_, e = io.Copy(part, file)
				file.Close()
				if e != nil {
					err = e
					return
				}
			} else {
				_ = w.WriteField(f.Key, substitute(f.Value))
			}
			n++
		}
		w.Close()
		if n > 0 {
			body = buf.Bytes()
			contentType = w.FormDataContentType()
		}
	case "urlencoded":
		v := url.Values{}
		for _, f := range r.form {
			if !f.On || strings.TrimSpace(f.Key) == "" {
				continue
			}
			if f.Type == "file" {
				err = fmt.Errorf("x-www-form-urlencoded 不支持文件字段 %q", f.Key)
				return
			}
			v.Set(f.Key, substitute(f.Value))
		}
		if len(v) > 0 {
			body = []byte(v.Encode())
			contentType = "application/x-www-form-urlencoded"
		}
	}
	if contentType != "" {
		// The body type owns Content-Type: a multipart body must carry the
		// boundary this writer generated, not a header typed or inherited.
		headers["Content-Type"] = contentType
	}
	return
}

// buildRequest is the request the editor describes: its method, URL,
// headers and body bytes.
func (a *app) buildRequest() (method, target string, headers map[string]string, body []byte, err error) {
	return buildFrom(a.currentRequest(), a.baseURL(), a.substitute, a.inheritedHeaders(a.sel))
}

// inheritedHeaders are the headers a request gets from its environment and
// its ancestor folders; the request's own headers override them.
func (a *app) inheritedHeaders(it *item) map[string]string {
	m := map[string]string{}
	if env := a.currentEnvironment(); env != nil {
		for _, h := range env.Headers {
			if h.On && strings.TrimSpace(h.Key) != "" {
				m[h.Key] = a.substitute(h.Value)
			}
		}
	}
	if it != nil {
		for _, f := range ancestorFolders(a.roots, it.ID) {
			for _, h := range f.Headers {
				if h.On && strings.TrimSpace(h.Key) != "" {
					m[h.Key] = a.substitute(h.Value)
				}
			}
		}
	}
	return m
}

// send calls the request on a goroutine and publishes the outcome through
// Window.Update, so the view thread never waits on the network.
func (a *app) send() {
	if a.sending {
		return
	}
	method, target, headers, body, err := a.buildRequest()
	if err != nil {
		a.sending = false
		a.resp = nil
		a.err = err.Error()
		return
	}
	if a.win == nil {
		return // no window to publish to, as in a test
	}
	a.sending, a.err = true, ""
	a.resp = nil
	at := a.sel

	ctx, cancel := context.WithCancel(context.Background())
	var stopped, timedOut atomic.Bool
	a.stopSend = func() {
		stopped.Store(true)
		cancel()
	}
	// The total limit holds until the response turns out to be a stream,
	// which only the stop button ends.
	limit := time.AfterFunc(requestTimeout, func() {
		timedOut.Store(true)
		cancel()
	})
	fail := func(err error) error {
		switch {
		case stopped.Load():
			return errors.New("已停止")
		case timedOut.Load():
			return fmt.Errorf("请求超时（%d 秒）", int(requestTimeout/time.Second))
		}
		return err
	}

	win := a.win
	go func() {
		defer cancel()
		start := time.Now()
		var reader io.Reader
		if len(body) > 0 {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, target, reader)
		if err != nil {
			a.publish(win, at, nil, err)
			return
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if req.Header.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", "ApiUtil/0.1 (MyGo)")
		}
		sent := &sentRequest{Method: method, URL: target, Body: string(body)}
		sent.Headers = append(sent.Headers, [2]string{"Host", req.URL.Host})
		for k, vs := range req.Header {
			for _, v := range vs {
				sent.Headers = append(sent.Headers, [2]string{k, v})
			}
		}
		sort.Slice(sent.Headers, func(i, j int) bool {
			if sent.Headers[i][0] != sent.Headers[j][0] {
				return sent.Headers[i][0] < sent.Headers[j][0]
			}
			return sent.Headers[i][1] < sent.Headers[j][1]
		})
		a.publishSent(win, at, sent)

		resp, err := streamClient.Do(req)
		if err != nil {
			a.publish(win, at, nil, fail(err))
			return
		}
		defer resp.Body.Close()
		if isStream(resp.Header) {
			limit.Stop()
			a.streamResponse(win, at, resp, sent, start, &stopped)
			return
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		if readErr != nil {
			a.publish(win, at, nil, fail(readErr))
			return
		}
		truncated := len(data) > maxBody
		if truncated {
			data = data[:maxBody]
		}
		r := &response{
			Code:      resp.StatusCode,
			Status:    resp.Status,
			Proto:     resp.Proto,
			Elapsed:   time.Since(start),
			Size:      len(data),
			Truncated: truncated,
			Request:   sent,
		}
		r.Headers = headerPairs(resp.Header)
		r.Body, r.JSON = prettyBody(data)
		a.publish(win, at, r, nil)
	}()
}

// stop ends the request in flight.
func (a *app) stop() {
	if a.stopSend != nil {
		a.stopSend()
	}
}

// publishSent shows the outgoing request before its response arrives.
func (a *app) publishSent(win *mygo.Window, at *item, sent *sentRequest) {
	win.Update(func() {
		if at != nil && at.Req != nil {
			at.Req.sent = sent
			if at == a.sel {
				a.sent = sent
			}
			return
		}
		a.sent = sent
	})
}

// publish hands the outcome of a request to the view thread, to the item
// that sent it and to the editor when it still shows it.
func (a *app) publish(win *mygo.Window, at *item, r *response, err error) {
	win.Update(func() {
		a.sending = false
		if at != nil && at.Req != nil {
			if err != nil {
				at.Req.resp, at.Req.err = nil, err.Error()
			} else {
				at.Req.resp, at.Req.err = r, ""
			}
			if at == a.sel {
				a.resp, a.err = at.Req.resp, at.Req.err
				if err == nil {
					a.respTab = 0
					if r != nil {
						a.proto = r.Proto
					}
				}
			}
			return
		}
		if err != nil {
			a.resp, a.err = nil, err.Error()
		} else {
			a.resp, a.err = r, ""
		}
	})
}

// isJSONBody reports whether the data is a JSON object or array.
func isJSONBody(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid(trimmed)
}

// prettyBody is a response body indented when it is JSON.
func prettyBody(data []byte) (string, bool) {
	if !isJSONBody(data) {
		return string(data), false
	}
	var out bytes.Buffer
	if err := json.Indent(&out, bytes.TrimSpace(data), "", "  "); err != nil {
		return string(data), false
	}
	return out.String(), true
}

// humanSize writes a count of bytes shortly.
func humanSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

// humanTime writes a duration of a request shortly.
func humanTime(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return "<1 ms"
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	default:
		return fmt.Sprintf("%.2f s", d.Seconds())
	}
}

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return // the running instance shows its window
	}
	a := newApp()
	mygo.App.SetName("ApiUtil")
	mygo.App.WhenReady(func() {
		a.autoStart = mygo.App.OpenAtLogin()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "ApiUtil — 接口调试",
			Width:     1400,
			Height:    900,
			MinWidth:  1000,
			MinHeight: 640,
			// Opens where the user left it last time.
			StateKey: "main",
			// The window shows the interface MyGo draws, not a web page.
			Content: ui.View(a.view),
		})
		if a.docService.Enabled {
			if err := a.setDocService(true); err != nil {
				log.Print("doc service: ", err)
			}
		}
		a.setupTray(a.win)
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		_ = a.persist()
		if a.server != nil {
			_ = a.setDocService(false)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
