package main

import (
	"context"
	_ "embed"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/gin-gonic/gin"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// docMarkdown renders the generated Markdown, with the GFM tables of the
// parameter lists.
var docMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// markdownCSS is github-markdown-css 5.9.0, which styles the generated
// Markdown and carries the light and dark colours of the pages.
//
//go:embed resources/github-markdown.css
var markdownCSS string

// docBasePath is the URL path of the project's document index, named by the
// project's pinyin slug.
func (a *app) docBasePath() string {
	if a.currentProject == "" {
		return "/docs"
	}
	return "/p/" + a.projectSlugOf(a.currentProject) + "/docs"
}

// docPath is the URL path of an interface's document, or of the index when
// id is empty.
func (a *app) docPath(id string) string {
	base := a.docBasePath()
	if id == "" {
		return base
	}
	return base + "/" + id
}

// docsAPIURL is the address of the document API list of the open project.
func (a *app) docsAPIURL() string {
	if a.currentProject == "" {
		return a.lanBaseURL() + "/api/documents"
	}
	return a.lanBaseURL() + "/p/" + a.projectSlugOf(a.currentProject) + "/api/documents"
}

// docAPIURL is the address of an interface's document API.
func (a *app) docAPIURL(it *item) string {
	port := a.docService.Port
	if port == 0 {
		port = 8080
	}
	return fmt.Sprintf("http://localhost:%d/p/%s/api/documents/%s", port, a.projectSlugOf(a.currentProject), it.ID)
}

// lanIP is the machine's LAN address: a 10.x address when one is present,
// otherwise the first non-loopback IPv4 address.
func lanIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "localhost"
	}
	fallback := ""
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ip, _, err := net.ParseCIDR(addr.String()); err == nil && ip.To4() != nil && !ip.IsLoopback() {
				s := ip.String()
				if strings.HasPrefix(s, "10.") {
					return s
				}
				if fallback == "" {
					fallback = s
				}
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return "localhost"
}

// lanBaseURL is the base address others on the network use.
func (a *app) lanBaseURL() string {
	port := a.docService.Port
	if port == 0 {
		port = 8080
	}
	return fmt.Sprintf("http://%s:%d", lanIP(), port)
}

// shareURL is the online link of an interface's generated document, or the
// index when it is nil.
func (a *app) shareURL(it *item) string {
	if it == nil || it.Req == nil {
		return a.lanBaseURL() + a.docBasePath()
	}
	return a.lanBaseURL() + a.docPath(it.ID)
}

// ensureDocService starts the document service if it is stopped, so a share
// link is reachable when it is copied.
func (a *app) ensureDocService(c *ui.Context) bool {
	if a.server != nil {
		return true
	}
	if err := a.setDocService(true); err != nil {
		c.Toast("在线文档服务启动失败：" + err.Error())
		return false
	}
	return true
}

// commitForShare writes what the window is editing back into the tree, so an
// online link never opens a stale copy.
func (a *app) commitForShare(_ *item) {
	_ = a.persist()
}

// shareLink starts the document service when needed and copies the online
// link of an interface's generated document, or of the index.
func (a *app) shareLink(c *ui.Context, it *item) {
	if !a.ensureDocService(c) {
		return
	}
	a.commitForShare(it)
	url := a.shareURL(it)
	c.WriteClipboard(url)
	if it == nil || it.Req == nil {
		c.Toast("已复制接口文档索引链接：" + url)
	} else {
		c.Toast("已复制接口文档链接：" + url)
	}
}

// snapshotFor returns the workspace from any goroutine: on the main thread
// directly, and through it otherwise.
func (a *app) snapshotFor() workspace {
	if a.win == nil {
		return a.snapshot()
	}
	ch := make(chan workspace, 1)
	mygo.RunOnMain(func() { ch <- a.snapshot() })
	return <-ch
}

// docEntry is an interface in the service's list.
type docEntry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Method string `json:"method"`
	Folder string `json:"folder"`
}

// docEntries lists the interfaces of a snapshot with their folder paths.
func docEntries(w workspace) []docEntry {
	var out []docEntry
	var walk func(items []*item, path string)
	walk = func(items []*item, path string) {
		for _, it := range items {
			if it.Req != nil {
				out = append(out, docEntry{
					ID: it.ID, Name: it.Req.name, Method: it.Req.method, Folder: path,
				})
			}
			if it.Folder {
				next := it.Name
				if path != "" {
					next = path + " / " + it.Name
				}
				walk(it.Kids, next)
			}
		}
	}
	walk(w.Roots, "")
	return out
}

// docView is an interface's generated document and where it lives.
type docView struct {
	Found   bool
	Name    string
	Method  string
	Folder  string
	Content string

	Query     []param     // the Query table
	Body      string      // the saved request body
	BodyNotes []fieldNote // its field comments
	Example   *response   // the saved response example
	RespBody  string      // the saved example's body
	RespNotes []fieldNote // the example's field comments
}

// docViewOf generates the document of one interface from its saved request,
// including the edits the window has not saved yet.
func (a *app) docViewOf(id string) docView {
	w := a.snapshot()
	it := findItem(w.Roots, id)
	if it == nil || it.Req == nil {
		return docView{}
	}
	var names []string
	for _, f := range ancestorFolders(w.Roots, it.ID) {
		names = append(names, f.Name)
	}
	v := docView{
		Found: true, Name: it.Req.name, Method: it.Req.method,
		Folder: strings.Join(names, " / "), Content: a.docMarkdown(it),
		Query: it.Req.query, Body: it.Req.body, BodyNotes: it.Req.bodyNotes,
		Example: it.Req.example, RespNotes: it.Req.respNotes,
	}
	if it.Req.example != nil {
		v.RespBody = it.Req.example.Body
	}
	return v
}

// docViewOnMain generates a document on the main thread, where the tree and
// the environments live.
func (a *app) docViewOnMain(id string) docView {
	return onMainValue(a, func() docView { return a.docViewOf(id) })
}

// docEntriesOnMain lists the interfaces on the main thread.
func (a *app) docEntriesOnMain() []docEntry {
	return onMainValue(a, func() []docEntry { return docEntries(a.snapshot()) })
}

// projectDocOnMain runs fn against a project: the live app for the open
// project, or a copy of another project's saved file. The results of other
// projects are read under the project file lock.
func projectDocOnMain[T any](a *app, project string, fn func(pa *app) T) T {
	current := onMainValue(a, func() bool {
		if project == "" {
			return true
		}
		_, ok := findProject(a.projects, project)
		return ok && project == a.currentProject
	})
	if current {
		return onMainValue(a, func() T { return fn(a) })
	}
	projectFileMu.Lock()
	defer projectFileMu.Unlock()
	res := onMainValue(a, func() projectAppResult {
		if _, ok := findProject(a.projects, project); !ok {
			return projectAppResult{err: fmt.Errorf("项目不存在：%s", project)}
		}
		pa, err := a.virtualProject(project)
		return projectAppResult{app: pa, err: err}
	})
	if res.err != nil {
		var zero T
		return zero
	}
	return fn(res.app)
}

// projectAppResult is a virtual app and its error, carried out of onMainValue.
type projectAppResult struct {
	app *app
	err error
}

// masked is what a secret's value reads as in a shared document.
const masked = "••••••"

// sensitiveName reports whether a parameter or header name carries a secret.
func sensitiveName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	for _, part := range []string{"token", "secret", "password", "passwd", "api_key", "api-key", "apikey", "credential"} {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

// mdCell makes a value safe inside a Markdown table cell.
func mdCell(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "—"
	}
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n", "<br>")
	return s
}

// fenced writes a fenced code block of the body, indented as JSON when it is.
func fenced(b *strings.Builder, lang, body string) {
	b.WriteString("```" + lang + "\n")
	if lang == "json" {
		b.WriteString(prettyText(body))
	} else {
		b.WriteString(strings.TrimSuffix(body, "\n"))
	}
	b.WriteString("\n```\n\n")
}

// docMarkdown renders an interface's parameters as a Markdown document. The
// whole parameter set is listed, but secret values are masked.
func (a *app) docMarkdown(it *item) string {
	r := it.Req
	var b strings.Builder
	b.WriteString("# " + r.name + "\n\n")

	target, err := a.requestURLFor(r)
	if err != nil {
		target = r.url
	}
	if target != "" {
		b.WriteString("`" + strings.ToUpper(r.method) + "` " + maskURLSecrets(target) + "\n\n")
	}

	b.WriteString("| 项目 | 值 |\n| --- | --- |\n")
	b.WriteString("| 名称 | " + mdCell(r.name) + " |\n")
	b.WriteString("| 方法 | " + mdCell(r.method) + " |\n")
	b.WriteString("| 地址 | " + mdCell(maskURLSecrets(target)) + " |\n")
	if folder := strings.Join(folderNames(a.roots, it.ID), " / "); folder != "" {
		b.WriteString("| 所在文件夹 | " + mdCell(folder) + " |\n")
	}
	b.WriteString("\n")

	paramTable := func(title string, params []param) {
		var rows []param
		for _, p := range params {
			if strings.TrimSpace(p.Key) != "" {
				rows = append(rows, p)
			}
		}
		if len(rows) == 0 {
			return
		}
		b.WriteString("## " + title + "\n\n| 名称 | 值 | 说明 | 启用 |\n| --- | --- | --- | --- |\n")
		for _, p := range rows {
			v := a.substitute(p.Value)
			if sensitiveName(p.Key) {
				v = masked
			}
			on := "否"
			if p.On {
				on = "是"
			}
			b.WriteString("| " + mdCell(p.Key) + " | " + mdCell(v) + " | " + mdCell(p.Desc) + " | " + on + " |\n")
		}
		b.WriteString("\n")
	}
	paramTable("Path 参数", r.path)
	paramTable("Query 参数", r.query)

	headers := a.inheritedHeaders(it)
	b.WriteString("## 请求头\n\n")
	if len(headers) == 0 && len(r.headers) == 0 {
		b.WriteString("无。\n\n")
	} else {
		b.WriteString("| 名称 | 值 | 来源 |\n| --- | --- | --- |\n")
		overridden := map[string]bool{}
		for _, h := range r.headers {
			if strings.TrimSpace(h.Key) != "" {
				overridden[strings.ToLower(h.Key)] = true
			}
		}
		keys := make([]string, 0, len(headers))
		for k := range headers {
			if !overridden[strings.ToLower(k)] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := headers[k]
			if sensitiveName(k) {
				v = masked
			}
			b.WriteString("| " + mdCell(k) + " | " + mdCell(v) + " | 环境 / 文件夹 |\n")
		}
		for _, h := range r.headers {
			if strings.TrimSpace(h.Key) == "" {
				continue
			}
			v := a.substitute(h.Value)
			if sensitiveName(h.Key) {
				v = masked
			}
			if !h.On {
				b.WriteString("| " + mdCell(h.Key) + " | " + mdCell(v) + " | 接口（未启用） |\n")
				continue
			}
			b.WriteString("| " + mdCell(h.Key) + " | " + mdCell(v) + " | 接口 |\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## 请求体\n\n")
	switch r.bodyType {
	case "json":
		b.WriteString("类型：JSON\n\n")
		if strings.TrimSpace(r.body) != "" {
			sub := a.substitute(r.body)
			fenced(&b, "json", sub)
			fieldsSection(&b, "请求体字段", sub, r.bodyNotes)
		}
	case "text":
		b.WriteString("类型：文本\n\n")
		if r.body != "" {
			fenced(&b, "text", a.substitute(r.body))
		}
	case "form":
		b.WriteString("类型：form-data\n\n")
		formTable(&b, r.form, a.substitute)
	case "urlencoded":
		b.WriteString("类型：x-www-form-urlencoded\n\n")
		formTable(&b, r.form, a.substitute)
	default:
		b.WriteString("无。\n\n")
	}

	b.WriteString("## 响应示例\n\n")
	if r.example != nil {
		if r.example.Status != "" {
			b.WriteString("状态：" + r.example.Status + "\n\n")
		}
		if r.example.Body != "" {
			lang := "text"
			if r.example.JSON {
				lang = "json"
			}
			fenced(&b, lang, r.example.Body)
			fieldsSection(&b, "响应字段", r.example.Body, r.respNotes)
		}
	} else {
		b.WriteString("暂无。\n\n")
	}

	return b.String()
}

// fieldsSection writes a JSON body's fields with their notes: path, type,
// example and comment, with sensitive examples masked. It writes nothing
// for a body without fields or notes.
func fieldsSection(b *strings.Builder, title, body string, notes []fieldNote) {
	fields, _ := jsonFields([]byte(body))
	rows := mergeNoteRows(fields, notes)
	if len(rows) == 0 {
		return
	}
	b.WriteString("## " + title + "\n\n| 字段 | 类型 | 示例值 | 说明 |\n| --- | --- | --- | --- |\n")
	for _, r := range rows {
		typ, value := r.Type, r.Value
		if r.Stale {
			typ, value = "—", "—"
		} else if sensitiveName(lastPathKey(r.Path)) {
			value = masked
		}
		b.WriteString("| " + mdCell(r.Path) + " | " + mdCell(typ) + " | " +
			mdCell(value) + " | " + mdCell(r.Note) + " |\n")
	}
	b.WriteString("\n")
}

// lastPathKey is the field name at the end of a dotted path.
func lastPathKey(path string) string {
	path = strings.TrimSuffix(path, "[]")
	if i := strings.LastIndexAny(path, ".[]"); i >= 0 {
		return path[i+1:]
	}
	return path
}

// formTable lists form fields with their values, masked when sensitive.
func formTable(b *strings.Builder, form []param, substitute func(string) string) {
	var rows []param
	for _, f := range form {
		if strings.TrimSpace(f.Key) != "" {
			rows = append(rows, f)
		}
	}
	if len(rows) == 0 {
		b.WriteString("无。\n\n")
		return
	}
	b.WriteString("| 名称 | 类型 | 值 | 说明 | 启用 |\n| --- | --- | --- | --- | --- |\n")
	for _, f := range rows {
		typ, v := "文本", substitute(f.Value)
		if f.Type == "file" {
			typ = "文件"
			v = f.File
			if v == "" {
				v = "（未选择文件）"
			}
		}
		if sensitiveName(f.Key) {
			v = masked
		}
		on := "否"
		if f.On {
			on = "是"
		}
		b.WriteString("| " + mdCell(f.Key) + " | " + typ + " | " + mdCell(v) + " | " + mdCell(f.Desc) + " | " + on + " |\n")
	}
	b.WriteString("\n")
}

// folderNames is the chain of folder names containing the item, root first.
func folderNames(items []*item, id string) []string {
	var names []string
	for _, f := range ancestorFolders(items, id) {
		names = append(names, f.Name)
	}
	return names
}

// maskURLSecrets hides sensitive query values.
func maskURLSecrets(target string) string {
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	q := u.Query()
	changed := false
	for k := range q {
		if sensitiveName(k) {
			q.Set(k, masked)
			changed = true
		}
	}
	if !changed {
		return target
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// docRouter is the HTTP API and HTML preview of the generated documents.
func (a *app) docRouter() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	// The stylesheet is public so the pages stay readable behind the token.
	r.GET("/assets/github-markdown.css", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/css; charset=utf-8", []byte(markdownCSS))
	})
	r.Use(func(c *gin.Context) {
		token := a.creds.DocToken
		if token != "" &&
			c.GetHeader("Authorization") != "Bearer "+token &&
			c.Query("token") != token {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Next()
	})

	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "ApiUtil", "time": timeNow().Format(time.RFC3339)})
	})

	serveList := func(c *gin.Context, project string) {
		entries := projectDocOnMain(a, project, func(pa *app) []docEntry {
			return docEntries(pa.snapshot())
		})
		c.JSON(http.StatusOK, gin.H{"documents": entries})
	}
	serveDetail := func(c *gin.Context, project, id string) {
		doc := projectDocOnMain(a, project, func(pa *app) docView { return pa.docViewOf(id) })
		if !doc.Found {
			c.JSON(http.StatusNotFound, gin.H{"error": "interface not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"id": id, "name": doc.Name, "method": doc.Method,
			"folder": doc.Folder, "content": doc.Content,
		})
	}
	serveRaw := func(c *gin.Context, project, id string) {
		doc := projectDocOnMain(a, project, func(pa *app) docView { return pa.docViewOf(id) })
		if !doc.Found {
			c.String(http.StatusNotFound, "interface not found")
			return
		}
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(doc.Content))
	}
	docBase := func(project string) string {
		if project == "" {
			return "/docs"
		}
		return "/p/" + a.projectSlugOf(project) + "/docs"
	}
	servePage := func(c *gin.Context, project, id string) {
		doc := projectDocOnMain(a, project, func(pa *app) docView { return pa.docViewOf(id) })
		if !doc.Found {
			c.String(http.StatusNotFound, "interface not found")
			return
		}
		var b strings.Builder
		if err := docMarkdown.Convert([]byte(doc.Content), &b); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		base := docBase(project)
		crumbs := `<nav class="crumbs"><a href="` + base + `">全部接口</a>`
		if doc.Folder != "" {
			crumbs += `<span class="sep">/</span><span>` + html.EscapeString(doc.Folder) + `</span>`
		}
		crumbs += `<span class="sep">/</span><span>` + html.EscapeString(doc.Name) + `</span></nav>`
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(docHTML(doc.Name, crumbs+b.String(), base)))
	}
	serveIndex := func(c *gin.Context, project string) {
		base := docBase(project)
		body := projectDocOnMain(a, project, func(pa *app) string {
			roots := pa.snapshot().Roots
			var b strings.Builder
			if firstRequest(roots) == nil {
				b.WriteString(`<p>暂无接口。</p>`)
			} else {
				b.WriteString(docIndexHTML(roots, base))
			}
			return b.String()
		})
		if nav := a.docProjectNav(project); nav != "" {
			body = nav + body
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(docHTML("接口文档", body, base)))
	}

	r.GET("/api/documents", func(c *gin.Context) { serveList(c, "") })
	r.GET("/api/documents/:id", func(c *gin.Context) { serveDetail(c, "", c.Param("id")) })
	r.GET("/api/documents/:id/raw", func(c *gin.Context) { serveRaw(c, "", c.Param("id")) })
	r.GET("/docs/:id", func(c *gin.Context) { servePage(c, "", c.Param("id")) })
	r.GET("/docs", func(c *gin.Context) { serveIndex(c, "") })
	r.GET("/share/:id", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/docs/"+c.Param("id"))
	})

	// The same document API, previews and MCP for a project named in the
	// path, so several projects can be served at once and bookmarked.
	scoped := r.Group("/p/:project", func(c *gin.Context) {
		res := onMainValue(a, func() projectRefResult {
			id, ok := a.projectRefID(c.Param("project"))
			return projectRefResult{id: id, ok: ok}
		})
		if !res.ok {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "project not found"})
			return
		}
		c.Set("apiutilProject", res.id)
		c.Next()
	})
	scoped.GET("/api/documents", func(c *gin.Context) { serveList(c, c.GetString("apiutilProject")) })
	scoped.GET("/api/documents/:id", func(c *gin.Context) {
		serveDetail(c, c.GetString("apiutilProject"), c.Param("id"))
	})
	scoped.GET("/api/documents/:id/raw", func(c *gin.Context) {
		serveRaw(c, c.GetString("apiutilProject"), c.Param("id"))
	})
	scoped.GET("/docs/:id", func(c *gin.Context) {
		servePage(c, c.GetString("apiutilProject"), c.Param("id"))
	})
	scoped.GET("/docs", func(c *gin.Context) { serveIndex(c, c.GetString("apiutilProject")) })
	scoped.GET("/share/:id", func(c *gin.Context) {
		c.Redirect(http.StatusFound, docBase(c.GetString("apiutilProject"))+"/"+c.Param("id"))
	})

	// The MCP endpoint lets AI tools read and edit the interfaces.
	mcp := a.mcpHandler()
	serveMCP := func(c *gin.Context) {
		req := c.Request.WithContext(context.WithValue(c.Request.Context(), mcpProjectKey{}, c.GetString("apiutilProject")))
		mcp.ServeHTTP(c.Writer, req)
	}
	r.Any("/mcp", serveMCP)
	r.Any("/mcp/*path", serveMCP)
	scoped.Any("/mcp", serveMCP)
	scoped.Any("/mcp/*path", serveMCP)
	return r
}

// docProjectNav lists the projects on the online index, so another project's
// documents can be opened by switching the path.
func (a *app) docProjectNav(project string) string {
	info := onMainValue(a, func() docNavInfo {
		id := project
		if id == "" {
			id = a.currentProject
		}
		return docNavInfo{list: append([]projectInfo(nil), a.projects...), cur: id}
	})
	if len(info.list) <= 1 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<nav class="projects">项目：`)
	for _, p := range info.list {
		slug := p.Slug
		if slug == "" {
			slug = p.ID
		}
		if p.ID == info.cur {
			b.WriteString(`<span class="current">` + html.EscapeString(p.Name) + `</span>`)
		} else {
			b.WriteString(`<a href="/p/` + slug + `/docs">` + html.EscapeString(p.Name) + `</a>`)
		}
	}
	b.WriteString(`</nav>`)
	return b.String()
}

// projectRefResult is a resolved project reference, carried out of onMainValue.
type projectRefResult struct {
	id string
	ok bool
}

// docNavInfo is the project list and the current one for the index links.
type docNavInfo struct {
	list []projectInfo
	cur  string
}

// docIndexHTML renders the folder tree with its interface links under base.
func docIndexHTML(items []*item, base string) string {
	var b strings.Builder
	b.WriteString(`<ul class="tree">`)
	for _, it := range items {
		switch {
		case it.Folder:
			b.WriteString(`<li class="folder"><details>`)
			b.WriteString(`<summary><span class="folder-name">` + html.EscapeString(it.Name) + `</span>`)
			b.WriteString(`<span class="count">` + fmt.Sprintf("%d 个接口", it.count()) + `</span></summary>`)
			if len(it.Kids) == 0 {
				b.WriteString(`<ul class="tree"><li class="empty">（空文件夹）</li></ul>`)
			} else {
				b.WriteString(docIndexHTML(it.Kids, base))
			}
			b.WriteString(`</details></li>`)
		case it.Req != nil:
			b.WriteString(`<li class="iface"><code>` + html.EscapeString(it.Req.method) + `</code> ` +
				`<a href="` + base + `/` + it.ID + `">` + html.EscapeString(it.Req.name) + `</a></li>`)
		}
	}
	b.WriteString(`</ul>`)
	return b.String()
}

// pageCSS lays the page out around github-markdown-css: a top bar, a centred
// body and the folder tree of the index.
const pageCSS = `body{margin:0}` +
	`.markdown-body.page{min-height:100vh;padding:0 16px 48px;box-sizing:border-box}` +
	`.page-head,.page-body,.page-foot{max-width:1012px;margin-left:auto;margin-right:auto}` +
	`.page-head{display:flex;align-items:center;gap:8px;padding:16px 0;border-bottom:1px solid var(--borderColor-default)}` +
	`.page-title{font-weight:600;font-size:16px}` +
	`.page-body{margin-top:24px}` +
	`.crumbs{color:var(--fgColor-muted);font-size:14px;margin-bottom:16px}` +
	`.crumbs .sep{margin:0 6px}` +
	`.projects{display:flex;flex-wrap:wrap;align-items:center;gap:10px;margin-bottom:18px;font-size:13px;color:var(--fgColor-muted)}` +
	`.projects a{text-decoration:none}` +
	`.projects .current{font-weight:600;color:var(--fgColor-default)}` +
	`.page-foot{margin-top:40px;padding-top:16px;border-top:1px solid var(--borderColor-default);color:var(--fgColor-muted);font-size:12px}` +
	`ul.tree{list-style:none;padding-left:0;margin:8px 0}` +
	`ul.tree ul.tree{padding-left:20px;margin:4px 0 4px 6px;border-left:1px solid var(--borderColor-default)}` +
	`ul.tree li{margin:5px 0}` +
	`summary{cursor:pointer;list-style:none;padding:2px 0}` +
	`summary::-webkit-details-marker{display:none}` +
	`summary::before{content:"▸";display:inline-block;width:14px;color:var(--fgColor-muted)}` +
	`details[open]>summary::before{content:"▾"}` +
	`.folder-name{font-weight:600}` +
	`.count{color:var(--fgColor-muted);font-size:12px;margin-left:6px}` +
	`li.empty{color:var(--fgColor-muted)}`

// docHTML wraps a page in the shell of the online preview: the stylesheet, a
// top bar and the body, which sits in .markdown-body for the GitHub look.
func docHTML(title, body, home string) string {
	return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width, initial-scale=1">` +
		`<title>` + html.EscapeString(title) + ` · ApiUtil</title>` +
		`<link rel="stylesheet" href="/assets/github-markdown.css">` +
		`<style>` + pageCSS + `</style></head><body>` +
		`<div class="markdown-body page">` +
		`<header class="page-head"><a class="page-title" href="` + home + `">ApiUtil 接口文档</a></header>` +
		`<main class="page-body">` + body + `</main>` +
		`<footer class="page-foot">由 ApiUtil 文档服务提供 · ` + timeNow().Format("2006-01-02 15:04") + `</footer>` +
		`</div></body></html>`
}

// setDocService starts or stops the document service.
func (a *app) setDocService(on bool) error {
	if on && a.server == nil {
		port := a.docService.Port
		if port == 0 {
			port = 8080
		}
		addr := fmt.Sprintf("0.0.0.0:%d", port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		a.server = &http.Server{Addr: addr, Handler: a.docRouter()}
		go a.server.Serve(ln)
	} else if !on && a.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err := a.server.Shutdown(ctx)
		a.server = nil
		return err
	}
	a.docService.Enabled = on
	return a.persist()
}

// docServiceAddr is the address others use to reach the service.
func (a *app) docServiceAddr() string {
	port := a.docService.Port
	if port == 0 {
		port = 8080
	}
	return fmt.Sprintf("0.0.0.0:%d", port)
}

// checkConnectivity checks the document service and Gitee over HTTP.
func (a *app) checkConnectivity() {
	a.checkResults = []string{"正在检查…"}
	client := &http.Client{Timeout: 8 * time.Second}
	docURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", a.docService.Port)
	if a.docService.Port == 0 {
		docURL = "http://127.0.0.1:8080/api/health"
	}
	win := a.win
	go func() {
		var results []string
		for _, target := range []struct{ name, url string }{
			{"文档服务", docURL},
			{"Gitee", "https://gitee.com"},
		} {
			start := time.Now()
			resp, err := client.Get(target.url)
			if err != nil {
				results = append(results, fmt.Sprintf("%s：不可达（%v）", target.name, err))
				continue
			}
			resp.Body.Close()
			results = append(results, fmt.Sprintf("%s：HTTP %d，%d ms", target.name, resp.StatusCode, time.Since(start).Milliseconds()))
		}
		win.Update(func() { a.checkResults = results })
	}()
}
