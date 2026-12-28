package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpURL is the address AI tools use to reach the interfaces of the open
// project, from this machine or from elsewhere on the network. Changing the
// project's pinyin slug in the path reaches another project.
func (a *app) mcpURL() string {
	if a.currentProject == "" {
		return a.lanBaseURL() + "/mcp"
	}
	return a.lanBaseURL() + "/p/" + a.projectSlugOf(a.currentProject) + "/mcp"
}

// mcpProjectKey carries the project resolved from a /p/:project/mcp path
// into the streamable HTTP handler.
type mcpProjectKey struct{}

// withMCPProject runs fn against a project's saved file, in the background,
// whichever project the window has open. When the project is the open one,
// the window's edits are saved first and the window is reloaded afterwards,
// so the file and the window do not drift apart.
func (a *app) withMCPProject(project string, fn func(pa *app) (*mcp.CallToolResult, any, error)) (*mcp.CallToolResult, any, error) {
	info := onMainValue(a, func() mcpTargetInfo {
		id := project
		if id == "" {
			id = a.currentProject
		}
		if _, ok := findProject(a.projects, id); !ok {
			return mcpTargetInfo{err: fmt.Errorf("项目不存在：%s", id)}
		}
		open := id == a.currentProject
		if open {
			_ = a.persist() // keep the window's edits in the file first
		}
		return mcpTargetInfo{id: id, open: open}
	})
	if info.err != nil {
		return mcpError("%v", info.err)
	}
	projectFileMu.Lock()
	defer projectFileMu.Unlock()
	res := onMainValue(a, func() projectAppResult {
		pa, err := a.virtualProject(info.id)
		return projectAppResult{app: pa, err: err}
	})
	if res.err != nil {
		return mcpError("%v", res.err)
	}
	out, extra, err := fn(res.app)
	if res.app.wrote && info.open {
		onMainValue(a, func() struct{} {
			if w, err := a.loadCurrentProject(); err == nil {
				a.applyWorkspace(w)
			}
			return struct{}{}
		})
	}
	return out, extra, err
}

// mcpTargetInfo is the project an MCP call acts on, carried out of onMainValue.
type mcpTargetInfo struct {
	id   string
	open bool
	err  error
}

// onMainTool runs a tool's work on the main thread and waits for it, so MCP
// handlers never touch the tree from an HTTP goroutine.
func onMainTool(a *app, fn func() (*mcp.CallToolResult, any, error)) (*mcp.CallToolResult, any, error) {
	if a.win == nil {
		return fn() // tests and startup
	}
	type outcome struct {
		res *mcp.CallToolResult
		out any
		err error
	}
	ch := make(chan outcome, 1)
	mygo.RunOnMain(func() {
		r, out, err := fn()
		ch <- outcome{r, out, err}
	})
	o := <-ch
	return o.res, o.out, o.err
}

// onMainValue runs fn on the main thread and waits for its value.
func onMainValue[T any](a *app, fn func() T) T {
	if a.win == nil {
		return fn() // tests and startup
	}
	ch := make(chan T, 1)
	mygo.RunOnMain(func() { ch <- fn() })
	return <-ch
}

// mcpText is a tool's JSON answer.
func mcpText(v any) (*mcp.CallToolResult, any, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}, nil, nil
}

func mcpError(format string, args ...any) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, args...)}},
		IsError: true,
	}, nil, nil
}

type ifaceIDArgs struct {
	ID string `json:"id" jsonschema:"接口 ID"`
}

type ifaceHeader struct {
	Key   string `json:"key" jsonschema:"请求头名称"`
	Value string `json:"value" jsonschema:"请求头的值"`
}

type ifaceParam struct {
	Key         string `json:"key" jsonschema:"Query 参数名"`
	Value       string `json:"value,omitempty" jsonschema:"参数值，可含 {{变量}}"`
	Description string `json:"description,omitempty" jsonschema:"参数说明"`
	Disabled    bool   `json:"disabled,omitempty" jsonschema:"为 true 时保留在参数表中但不写入 URL，也不随请求发送"`
}

type ifaceResponseExample struct {
	Status string `json:"status,omitempty" jsonschema:"状态行，例如 200 OK"`
	Body   string `json:"body,omitempty" jsonschema:"响应体示例；JSON 会被识别并高亮，并生成响应字段"`
}

type createIfaceArgs struct {
	Name            string                `json:"name" jsonschema:"接口名称"`
	Method          string                `json:"method,omitempty" jsonschema:"HTTP 方法，默认 GET"`
	URL             string                `json:"url,omitempty" jsonschema:"接口地址，可含 {{变量}} 和查询参数"`
	Folder          string                `json:"folder,omitempty" jsonschema:"目标文件夹 ID，省略则放在根目录"`
	Headers         []ifaceHeader         `json:"headers,omitempty" jsonschema:"请求头"`
	Query           []ifaceParam          `json:"query,omitempty" jsonschema:"Query 参数及说明；提供时写入 URL 的查询串，省略则从 URL 中的查询参数生成"`
	ResponseExample *ifaceResponseExample `json:"responseExample,omitempty" jsonschema:"响应示例"`
}

type ifaceField struct {
	Path string `json:"path" jsonschema:"字段路径，例如 data.items[].name"`
	Type string `json:"type,omitempty" jsonschema:"字段类型，省略则取 JSON 中的类型"`
	Note string `json:"note,omitempty" jsonschema:"字段注释"`
}

type updateIfaceArgs struct {
	ID                   string                `json:"id" jsonschema:"接口 ID"`
	Name                 string                `json:"name,omitempty" jsonschema:"新的名称"`
	Method               string                `json:"method,omitempty" jsonschema:"新的 HTTP 方法"`
	URL                  string                `json:"url,omitempty" jsonschema:"新的接口地址"`
	Headers              []ifaceHeader         `json:"headers,omitempty" jsonschema:"新的请求头，提供时整体替换"`
	Query                []ifaceParam          `json:"query,omitempty" jsonschema:"Query 参数及说明，提供时整体替换并同步改写 URL 的查询串；省略时保留表格，改 URL 则按其查询参数更新表格"`
	BodyType             string                `json:"bodyType,omitempty" jsonschema:"none、json、text、form 或 urlencoded"`
	Body                 string                `json:"body,omitempty" jsonschema:"json 或 text 请求体"`
	BodyNotes            []ifaceField          `json:"bodyNotes,omitempty" jsonschema:"请求体 JSON 字段注释，提供时整体替换"`
	ResponseNotes        []ifaceField          `json:"responseNotes,omitempty" jsonschema:"响应 JSON 字段注释，提供时整体替换"`
	ResponseExample      *ifaceResponseExample `json:"responseExample,omitempty" jsonschema:"响应示例，提供时整体替换"`
	ClearResponseExample bool                  `json:"clearResponseExample,omitempty" jsonschema:"为 true 时清除响应示例"`
}

type searchIfaceArgs struct {
	Query string `json:"query" jsonschema:"按名称、地址、参数或请求体搜索的关键字"`
}

type createFolderArgs struct {
	Name   string `json:"name" jsonschema:"文件夹名称"`
	Parent string `json:"parent,omitempty" jsonschema:"父文件夹 ID，省略则放在根目录"`
}

type updateFolderArgs struct {
	ID      string        `json:"id" jsonschema:"文件夹 ID"`
	Name    string        `json:"name,omitempty" jsonschema:"新的名称"`
	Parent  *string       `json:"parent,omitempty" jsonschema:"新的父文件夹 ID，空字符串表示根目录；省略则不移动"`
	Headers []ifaceHeader `json:"headers,omitempty" jsonschema:"文件夹请求头，提供时整体替换"`
}

type envVarArg struct {
	Name   string `json:"name" jsonschema:"变量名，例如 baseUrl"`
	Value  string `json:"value" jsonschema:"变量的值"`
	Secret bool   `json:"secret,omitempty" jsonschema:"敏感变量只存本地，不同步到 Gitee"`
}

type createEnvArgs struct {
	Name    string        `json:"name" jsonschema:"环境名称"`
	Vars    []envVarArg   `json:"vars,omitempty" jsonschema:"环境变量"`
	Headers []ifaceHeader `json:"headers,omitempty" jsonschema:"该环境对所有请求生效的请求头"`
}

type updateEnvArgs struct {
	Name    string        `json:"name" jsonschema:"要修改的环境名称"`
	NewName string        `json:"newName,omitempty" jsonschema:"新的名称"`
	Vars    []envVarArg   `json:"vars,omitempty" jsonschema:"环境变量，提供时整体替换"`
	Headers []ifaceHeader `json:"headers,omitempty" jsonschema:"环境请求头，提供时整体替换"`
}

type envNameArgs struct {
	Name string `json:"name" jsonschema:"环境名称"`
}

type createProjectArgs struct {
	Name string `json:"name" jsonschema:"项目名称"`
}

type updateProjectArgs struct {
	ID   string `json:"id,omitempty" jsonschema:"项目 ID，省略则重命名当前项目"`
	Name string `json:"name" jsonschema:"新的名称"`
}

type deleteProjectArgs struct {
	ID string `json:"id,omitempty" jsonschema:"项目 ID，省略则删除当前项目"`
}

type projectIDArgs struct {
	ID string `json:"id" jsonschema:"项目 ID"`
}

// projectRef is a project as the tools see it.
func projectRef(a *app, p projectInfo) map[string]any {
	return map[string]any{
		"id": p.ID, "name": p.Name, "file": p.File, "current": p.ID == a.currentProject,
	}
}

// folderEntry is a folder in the service's list.
type folderEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Parent     string `json:"parent,omitempty"`
	Interfaces int    `json:"interfaces"`
	Folders    int    `json:"folders"`
}

// folderEntries lists the folders under a path, with their immediate counts.
func folderEntries(items []*item, parentPath string) []folderEntry {
	out := []folderEntry{}
	for _, it := range items {
		if !it.Folder {
			continue
		}
		path := it.Name
		if parentPath != "" {
			path = parentPath + " / " + it.Name
		}
		e := folderEntry{ID: it.ID, Name: it.Name, Path: path, Parent: parentPath}
		for _, k := range it.Kids {
			switch {
			case k.Req != nil:
				e.Interfaces++
			case k.Folder:
				e.Folders++
			}
		}
		out = append(out, e)
		out = append(out, folderEntries(it.Kids, path)...)
	}
	return out
}

// folderRef is a folder's identity and place after a write.
func folderRef(roots []*item, it *item) map[string]any {
	names := folderNames(roots, it.ID)
	parent := ""
	if len(names) > 1 {
		parent = strings.Join(names[:len(names)-1], " / ")
	}
	return map[string]any{
		"id": it.ID, "name": it.Name, "path": strings.Join(names, " / "), "parent": parent,
	}
}

// headerParams turns tool headers into request parameters.
func headerParams(in []ifaceHeader) []param {
	out := make([]param, 0, len(in))
	for _, h := range in {
		if strings.TrimSpace(h.Key) == "" {
			continue
		}
		out = append(out, param{On: true, Key: h.Key, Value: h.Value})
	}
	return out
}

// queryParams turns tool query parameters into saved parameter rows.
func queryParams(in []ifaceParam) []param {
	out := make([]param, 0, len(in))
	for _, q := range in {
		if strings.TrimSpace(q.Key) == "" {
			continue
		}
		out = append(out, param{On: !q.Disabled, Key: q.Key, Value: q.Value, Desc: q.Description})
	}
	return out
}

// queryEntries lists a Query table for tools: names, values, descriptions
// and whether each row is enabled.
func queryEntries(params []param) []map[string]any {
	out := make([]map[string]any, 0, len(params))
	for _, p := range params {
		if strings.TrimSpace(p.Key) == "" {
			continue
		}
		out = append(out, map[string]any{
			"key": p.Key, "value": p.Value, "description": p.Desc, "enabled": p.On,
		})
	}
	return out
}

// responseExampleFrom makes a saved response example out of a tool's input.
func responseExampleFrom(in ifaceResponseExample) *response {
	return &response{
		Status: in.Status,
		Body:   in.Body,
		JSON:   isJSONBody([]byte(in.Body)),
		Size:   len(in.Body),
	}
}

// responseExampleRef is a saved response example as tools see it.
func responseExampleRef(e *response) any {
	if e == nil {
		return nil
	}
	return map[string]any{"status": e.Status, "body": e.Body, "json": e.JSON}
}

// syncRequestQuery writes a request's enabled Query rows into its URL's query.
func syncRequestQuery(r *request) {
	if strings.TrimSpace(r.url) != "" {
		r.url = setURLQuery(r.url, buildQueryString(r.query))
	}
}

func validBodyType(t string) bool {
	for _, v := range bodyTypeValues {
		if v == t {
			return true
		}
	}
	return false
}

// fieldNotes turns tool fields into saved notes, dropping the blank rows.
func fieldNotes(in []ifaceField) []fieldNote {
	out := make([]fieldNote, 0, len(in))
	for _, f := range in {
		path := strings.TrimSpace(f.Path)
		if path == "" {
			continue
		}
		out = append(out, fieldNote{Path: path, Type: strings.TrimSpace(f.Type), Note: f.Note})
	}
	return out
}

// noteEntries lists a body's fields with their notes, its stale notes last.
func noteEntries(body string, notes []fieldNote) []map[string]any {
	_, rows := fieldRows(body, notes)
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		e := map[string]any{"path": r.Path, "note": r.Note, "stale": r.Stale}
		if r.Type != "" {
			e["type"] = r.Type
		}
		if !r.Stale {
			e["example"] = r.Value
		}
		out = append(out, e)
	}
	return out
}

// findEnvironment is the environment with this name, or nil.
func findEnvironment(envs []environment, name string) *environment {
	for i := range envs {
		if envs[i].Name == name {
			return &envs[i]
		}
	}
	return nil
}

// envVars turns tool variables into environment variables, dropping the
// blank rows.
func envVars(in []envVarArg) []envVar {
	out := make([]envVar, 0, len(in))
	for _, v := range in {
		if strings.TrimSpace(v.Name) == "" {
			continue
		}
		out = append(out, envVar{Name: v.Name, Value: v.Value, Secret: v.Secret})
	}
	return out
}

// envRef is an environment as the tools see it, values included.
func envRef(e environment, current bool) map[string]any {
	return map[string]any{
		"name": e.Name, "current": current, "vars": e.Vars, "headers": e.Headers,
	}
}

// mcpServer exposes the interfaces of a project to AI tools; an empty
// project means the open one.
func (a *app) mcpServer(project string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name: "apiutil", Title: "ApiUtil 接口", Version: "0.3.0",
	}, nil)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_interfaces",
		Description: "列出全部接口，返回 id、名称、方法、所在文件夹和文档链接路径。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			entries := a.docEntriesOnMain()
			out := make([]map[string]any, 0, len(entries))
			for _, e := range entries {
				out = append(out, map[string]any{
					"id": e.ID, "name": e.Name, "method": e.Method,
					"folder": e.Folder, "doc": a.docPath(e.ID),
				})
			}
			return mcpText(out)
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_interface",
		Description: "按 ID 读取接口的 Query 参数（含说明）、响应示例、请求体与响应示例的 JSON 字段注释，以及根据参数生成的 Markdown 文档。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args ifaceIDArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			doc := a.docViewOnMain(args.ID)
			if !doc.Found {
				return mcpError("接口不存在：%s", args.ID)
			}
			return mcpText(map[string]any{
				"id": args.ID, "name": doc.Name, "method": doc.Method,
				"folder": doc.Folder, "content": doc.Content,
				"queryParams":     queryEntries(doc.Query),
				"bodyFields":      noteEntries(doc.Body, doc.BodyNotes),
				"responseFields":  noteEntries(doc.RespBody, doc.RespNotes),
				"responseExample": responseExampleRef(doc.Example),
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_interfaces",
		Description: "按名称、地址、参数或请求体搜索接口，返回匹配的接口。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args searchIfaceArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			q := strings.ToLower(strings.TrimSpace(args.Query))
			if q == "" {
				return mcpError("query 不能为空")
			}
			w := a.snapshotFor()
			var hits []map[string]any
			var walk func(items []*item, path string)
			walk = func(items []*item, path string) {
				for _, it := range items {
					if r := it.Req; r != nil {
						text := strings.ToLower(r.name + "\n" + r.method + "\n" + r.url + "\n" + r.body)
						for _, list := range [][]param{r.query, r.path, r.headers, r.form} {
							for _, p := range list {
								text += "\n" + strings.ToLower(p.Key+"="+p.Value+" "+p.Desc)
							}
						}
						if strings.Contains(text, q) {
							hits = append(hits, map[string]any{
								"id": it.ID, "name": r.name, "method": r.method,
								"folder": path, "doc": a.docPath(it.ID),
							})
						}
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
			return mcpText(map[string]any{"query": args.Query, "hits": hits})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_interface",
		Description: "新建接口；folder 省略时放在根目录。可设置 Query 参数及说明（同步写入 URL 的查询串）和响应示例。文档会自动从参数生成。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args createIfaceArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				if strings.TrimSpace(args.Name) == "" {
					return mcpError("name 不能为空")
				}
				var folder *item
				if args.Folder != "" {
					folder = findItem(a.roots, args.Folder)
					if folder == nil || !folder.Folder {
						return mcpError("文件夹不存在：%s", args.Folder)
					}
				}
				it := a.addRequestTo(folder)
				it.Req.name = args.Name
				if m := strings.ToUpper(strings.TrimSpace(args.Method)); m != "" {
					it.Req.method = m
				}
				it.Req.url = args.URL
				if len(args.Headers) > 0 {
					it.Req.headers = headerParams(args.Headers)
				}
				if args.Query != nil {
					it.Req.query = queryParams(args.Query)
				} else {
					it.Req.query = queryRowsFromToolURL(it.Req.url, it.Req.query)
				}
				syncRequestQuery(it.Req)
				if args.ResponseExample != nil {
					it.Req.example = responseExampleFrom(*args.ResponseExample)
				}
				_ = a.persist()
				return mcpText(map[string]any{
					"id": it.ID, "name": it.Req.name, "method": it.Req.method, "url": it.Req.url, "doc": a.docPath(it.ID),
				})
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_interface",
		Description: "更新接口的名称、方法、地址、请求头、Query 参数及说明、请求体、JSON 字段注释或响应示例；未提供的字段保持不变，提供的列表与注释整体替换。文档随之重新生成。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args updateIfaceArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				it := findItem(a.roots, args.ID)
				if it == nil || it.Req == nil {
					return mcpError("接口不存在：%s", args.ID)
				}
				r := it.Req
				if args.Name != "" {
					r.name = args.Name
				}
				if args.Method != "" {
					r.method = strings.ToUpper(strings.TrimSpace(args.Method))
				}
				if args.URL != "" {
					r.url = args.URL
				}
				if args.Headers != nil {
					r.headers = headerParams(args.Headers)
				}
				if args.Query != nil {
					r.query = queryParams(args.Query)
					syncRequestQuery(r)
				} else if args.URL != "" {
					r.query = queryRowsFromToolURL(r.url, r.query)
					syncRequestQuery(r)
				}
				if args.BodyType != "" {
					if !validBodyType(args.BodyType) {
						return mcpError("bodyType 无效：%s", args.BodyType)
					}
					r.bodyType = args.BodyType
				}
				if args.Body != "" {
					r.body = args.Body
				}
				if args.BodyNotes != nil {
					r.bodyNotes = fieldNotes(args.BodyNotes)
				}
				if args.ResponseNotes != nil {
					r.respNotes = fieldNotes(args.ResponseNotes)
				}
				if args.ClearResponseExample {
					r.example = nil
				}
				if args.ResponseExample != nil {
					r.example = responseExampleFrom(*args.ResponseExample)
				}
				if a.sel == it {
					r.load(a)
				}
				_ = a.persist()
				return mcpText(map[string]any{
					"id": it.ID, "name": r.name, "method": r.method, "url": r.url, "doc": a.docPath(it.ID),
				})
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_interface",
		Description: "删除一个接口及其生成的文档，不可恢复。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args ifaceIDArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				it := findItem(a.roots, args.ID)
				if it == nil || it.Req == nil {
					return mcpError("接口不存在：%s", args.ID)
				}
				a.deleteItem(it)
				return mcpText(map[string]any{"deleted": args.ID})
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_folders",
		Description: "列出全部文件夹，返回 id、名称、完整路径、父路径和直接子项数量。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return mcpText(folderEntries(a.snapshotFor().Roots, ""))
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_folder",
		Description: "新建文件夹；parent 省略时放在根目录。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args createFolderArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return mcpError("name 不能为空")
				}
				var parent *item
				if args.Parent != "" {
					parent = findItem(a.roots, args.Parent)
					if parent == nil || !parent.Folder {
						return mcpError("文件夹不存在：%s", args.Parent)
					}
				}
				it := &item{ID: a.newID(), Name: name, Folder: true, Open: true}
				if parent == nil {
					a.roots = append(a.roots, it)
				} else {
					parent.Kids = append(parent.Kids, it)
					parent.Open = true
				}
				_ = a.persist()
				return mcpText(folderRef(a.roots, it))
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_folder",
		Description: "重命名文件夹、移动它（parent 用空字符串表示根目录）或整体替换它的请求头；未提供的字段保持不变。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args updateFolderArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				f := findItem(a.roots, args.ID)
				if f == nil || !f.Folder {
					return mcpError("文件夹不存在：%s", args.ID)
				}
				if name := strings.TrimSpace(args.Name); name != "" {
					f.Name = name
				}
				if args.Headers != nil {
					f.Headers = headerParams(args.Headers)
				}
				if args.Parent != nil {
					var target *item
					if *args.Parent != "" {
						target = findItem(a.roots, *args.Parent)
						if target == nil || !target.Folder {
							return mcpError("父文件夹不存在：%s", *args.Parent)
						}
					}
					if target != nil && (target.ID == f.ID || contains(f, target.ID)) {
						return mcpError("不能移动到自身或其子文件夹")
					}
					a.moveItem(f, target)
				}
				_ = a.persist()
				return mcpText(folderRef(a.roots, f))
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_folder",
		Description: "删除一个文件夹及其全部子文件夹、接口和生成的文档，不可恢复。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args ifaceIDArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				it := findItem(a.roots, args.ID)
				if it == nil || !it.Folder {
					return mcpError("文件夹不存在：%s", args.ID)
				}
				n := it.count()
				a.deleteItem(it)
				return mcpText(map[string]any{"deleted": args.ID, "interfaces": n})
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_environments",
		Description: "列出全部环境及其变量和请求头，标出当前环境；变量值原样返回，包括敏感变量。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return mcpText(onMainValue(a, func() []map[string]any {
				out := make([]map[string]any, 0, len(a.environments))
				for _, e := range a.environments {
					out = append(out, envRef(e, e.Name == a.currentEnv))
				}
				return out
			}))
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_environment",
		Description: "新建环境，可同时给出变量和请求头；每个环境都有固定的 baseUrl 变量，它会拼在每个请求地址前面；请求中的 {{变量名}} 在发送和生成文档时替换为当前环境的值。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args createEnvArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return mcpError("name 不能为空")
				}
				if findEnvironment(a.environments, name) != nil {
					return mcpError("环境已存在：%s", name)
				}
				e := environment{Name: name, Vars: envVars(args.Vars), Headers: headerParams(args.Headers)}
				if baseURLVar(&e) == nil {
					e.Vars = append([]envVar{{Name: baseURLKey}}, e.Vars...)
				}
				a.environments = append(a.environments, e)
				if a.currentEnv == "" {
					a.currentEnv = name
				}
				_ = a.persist()
				return mcpText(envRef(e, a.currentEnv == name))
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_environment",
		Description: "重命名环境，或整体替换它的变量、请求头；未提供的字段保持不变。变量里没有 baseUrl 时保留原来的值。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args updateEnvArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				e := findEnvironment(a.environments, args.Name)
				if e == nil {
					return mcpError("环境不存在：%s", args.Name)
				}
				if name := strings.TrimSpace(args.NewName); name != "" && name != e.Name {
					if findEnvironment(a.environments, name) != nil {
						return mcpError("环境已存在：%s", name)
					}
					if a.currentEnv == e.Name {
						a.currentEnv = name
					}
					e.Name = name
				}
				if args.Vars != nil {
					base := ""
					if v := baseURLVar(e); v != nil {
						base = v.Value
					}
					e.Vars = envVars(args.Vars)
					if baseURLVar(e) == nil {
						e.Vars = append([]envVar{{Name: baseURLKey, Value: base}}, e.Vars...)
					}
				}
				if args.Headers != nil {
					e.Headers = headerParams(args.Headers)
				}
				_ = a.persist()
				return mcpText(envRef(*e, a.currentEnv == e.Name))
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_environment",
		Description: "删除一个环境及其变量和请求头，不可恢复。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args envNameArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				if findEnvironment(a.environments, args.Name) == nil {
					return mcpError("环境不存在：%s", args.Name)
				}
				a.deleteEnvironment(args.Name)
				return mcpText(map[string]any{"deleted": args.Name, "current": a.currentEnv})
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "set_current_environment",
		Description: "切换当前环境；空字符串表示不选中任何环境。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args envNameArgs) (*mcp.CallToolResult, any, error) {
		return a.withMCPProject(project, func(a *app) (*mcp.CallToolResult, any, error) {
			return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
				if args.Name != "" && findEnvironment(a.environments, args.Name) == nil {
					return mcpError("环境不存在：%s", args.Name)
				}
				a.currentEnv = args.Name
				_ = a.persist()
				return mcpText(map[string]any{"current": a.currentEnv})
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_projects",
		Description: "列出全部项目及其本地文件，标出当前项目；每个项目有独立的接口树、环境变量和目录。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return mcpText(onMainValue(a, func() []map[string]any {
			out := make([]map[string]any, 0, len(a.projects))
			for _, p := range a.projects {
				out = append(out, projectRef(a, p))
			}
			return out
		}))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_project",
		Description: "新建项目并切换过去；新项目以示例接口和默认环境开始，之后的接口与环境工具都作用于它。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args createProjectArgs) (*mcp.CallToolResult, any, error) {
		return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
			name := strings.TrimSpace(args.Name)
			if name == "" {
				return mcpError("name 不能为空")
			}
			if err := a.createProject(name); err != nil {
				return mcpError("创建项目失败：%v", err)
			}
			p, _ := a.currentProjectInfo()
			return mcpText(projectRef(a, p))
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_project",
		Description: "重命名项目；id 省略时重命名当前项目。接口树、环境变量和文件保持不变。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args updateProjectArgs) (*mcp.CallToolResult, any, error) {
		return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
			id := args.ID
			if id == "" {
				id = a.currentProject
			}
			name := strings.TrimSpace(args.Name)
			if name == "" {
				return mcpError("name 不能为空")
			}
			if !a.renameProjectID(id, name) {
				return mcpError("项目不存在：%s", id)
			}
			p, _ := findProject(a.projects, id)
			return mcpText(projectRef(a, p))
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_project",
		Description: "删除项目及其全部接口、环境变量和本地文件，不可恢复；id 省略时删除当前项目，最后一个项目不能删除。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args deleteProjectArgs) (*mcp.CallToolResult, any, error) {
		return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
			id := args.ID
			if id == "" {
				id = a.currentProject
			}
			if _, ok := findProject(a.projects, id); !ok {
				return mcpError("项目不存在：%s", id)
			}
			if len(a.projects) <= 1 {
				return mcpError("不能删除最后一个项目")
			}
			a.deleteProject(id)
			return mcpText(map[string]any{
				"deleted": id, "current": a.currentProject, "projects": len(a.projects),
			})
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "set_current_project",
		Description: "切换当前项目；切换会先保存当前项目的编辑，之后的接口与环境工具都作用于新项目。",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args projectIDArgs) (*mcp.CallToolResult, any, error) {
		return onMainTool(a, func() (*mcp.CallToolResult, any, error) {
			if _, ok := findProject(a.projects, args.ID); !ok {
				return mcpError("项目不存在：%s", args.ID)
			}
			a.switchProject(args.ID)
			p, _ := a.currentProjectInfo()
			return mcpText(projectRef(a, p))
		})
	})

	return s
}

// mcpHandler serves the MCP streamable HTTP endpoint of the document service.
// Each project named in the path gets its own server, and the plain /mcp
// endpoint serves whichever project is open.
func (a *app) mcpHandler() http.Handler {
	var mu sync.Mutex
	servers := map[string]*mcp.Server{}
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		project, _ := r.Context().Value(mcpProjectKey{}).(string)
		mu.Lock()
		defer mu.Unlock()
		if s, ok := servers[project]; ok {
			return s
		}
		s := a.mcpServer(project)
		servers[project] = s
		return s
	}, nil)
}

// copyMCPURL puts the MCP address on the clipboard, starting the service if
// it is stopped.
func (a *app) copyMCPURL(c *ui.Context) {
	if !a.ensureDocService(c) {
		return
	}
	c.WriteClipboard(a.mcpURL())
	c.Toast("已复制 MCP 地址：" + a.mcpURL())
}
