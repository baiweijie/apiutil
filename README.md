# ApiUtil

English | [简体中文](README.zh-CN.md)

An API request tool drawn by [MyGo](https://github.com/egoist/mygo)'s native
UI: no web page, no JavaScript, no frontend build. The window is Go code
(`package ui`), the requests are made by Go's `net/http`, interface documents
are generated from the requests and served by Gin, and the workspace is
synced to Gitee with go-git.

A tree of folders and saved requests sits on the left, the request editor in
the middle, and the response viewer under it. The AI assistant of the
reference page is left out, and so is the bottom status bar.

## Features

### Projects

- The pill in the top bar shows the open project; its menu switches between
  projects and has 新建项目…, 重命名当前项目… and 删除当前项目… (with a
  confirmation; the last project cannot be deleted).
- Every project keeps its **own** folder/interface tree, environments and
  current environment, in its own file. Creating a project starts it with the
  sample tree and the default environments; switching saves the open project
  and opens the other, unsaved editor edits included.
- The document service, the MCP tools and the generated documents follow the
  open project; its file holds its interfaces only.
- The shared settings (document service, Gitee sync, fonts) are kept apart
  from the projects and stay the same whichever one is open.

### Tree and context menus

- Folders and requests, with their methods, counts and selection.
- **Drag rows** to change their level and order: drop one on a folder to move
  it inside, drop it on a request to place it before or after that row.
- Search and a method filter; expand or collapse all. The plus button to the
  right of the search box opens a menu to create an interface or a folder.
- **Right-click**:
  - Folder: new request / folder, folder headers, expand or collapse, rename,
    move to…, delete (with a confirmation and cascade).
  - Request: open, copy URL, share its generated document, rename, move to…,
    delete.
  - Empty area: new request / folder, expand or collapse all.
- Rename inline (F2), delete with confirmation (Delete), new request
  (Ctrl+T); closing a request's tab opens a neighbour instead of creating a
  new one.

### Requests

- Header, Query and Path parameters in tables with check boxes, a select-all
  box and rows added or removed in place; path parameters replace `:name`
  and `{name}` in the URL.
- **URL ↔ Query sync**: typing or pasting a URL with `?a=1&b=2` fills the
  query parameters into the Query table; editing values, adding or removing
  rows, or toggling check boxes in the table rewrites the URL's query string.
  Unchecked rows stay in the table but are left out of the URL, and duplicate
  keys and `{{variables}}` are kept as written. Opening an existing request
  fills the Query table from its URL; rows with the same key keep their value
  and description, and the URL is rewritten to match the enabled rows.
- Body types: none, JSON, text, `form-data` (multipart) and
  `x-www-form-urlencoded`; JSON has a Format button and syntax highlighting
  for keys, strings, numbers and literals. Each `form-data` field can switch
  between 文本 and 文件; a file field has a 选择文件 button that picks a local
  file, sent as a multipart file part, and the path is saved with the
  interface.
- **JSON field comments**: a JSON body shows the editor on the left and a
  **字段注释** column on the right, with a divider line between them that
  drags to resize; the editor wraps its text at the column width. Each
  field is one row with an editable 字段名 (dotted path), a 类型 drop-down
  (the body's type by default, and a chosen one is saved with the
  comment) and an editable 注释; the list scrolls when there are many
  fields. **提取注释** re-reads the JSON and refreshes the column, comments
  are saved with the interface, and AI tools can set them through
  `update_interface` and read them back with `get_interface`.
- Authentication is set with headers (`Authorization: Bearer {{token}}`
  and the like); there is no separate authentication tab.
- **Environment variables**: each project has its own set of environments.
  Clicking the environment pill drops down every environment (name + baseUrl
  address); choosing one switches the current environment, and 管理环境… opens
  the global settings page where environments are created, renamed, deleted
  and edited. `{{name}}` in the URL, parameters, headers and body is
  substituted before sending. Each environment can also give every request a
  set of **headers**, which a folder or a request overrides by name. Secret
  variables stay local and are not synced.
- **Base URL**: every environment has a `baseUrl` variable, which is put in
  front of every request URL, with one slash between them. It is shown in
  grey before the URL field, cannot be typed there, and follows the current
  environment, so switching the environment switches the host. The name is
  fixed and the variable cannot be deleted; only its value is edited. A URL
  that is empty is still asked for. A URL that names its own scheme
  (`http://` or `https://`) is used as it is, without the base URL in front.
- **Folder headers** (folder right-click → 设置请求头) apply to every request
  under that folder; the closest folder wins, and the request's own headers
  win over both folders and the environment.
- Send (Ctrl+Enter) calls the URL on a goroutine and shows the status,
  protocol, time, size, the JSON body indented, highlighted and copyable, the
  response headers, the **actual request** that went out, and a **response
  example** saved on demand. A blank example can be typed straight into
  the 响应示例 tab, with no live response needed, and the first keystroke
  saves it on the interface; 保存当前响应 still overwrites it. Its JSON is
  editable, a JSON example has a 格式化 button to indent it, and it sits
  beside its own **字段注释** column, refreshed with 提取注释; both columns'
  dividers drag across a wide range, the editors wrap at their width, and
  the comments list scrolls. Errors show below.
  There is no browser CORS restriction, so `http://localhost` APIs work.
- **Streaming (SSE)**: a response whose `Content-Type` is
  `text/event-stream` is read as it arrives instead of waiting for the end.
  The 实时响应 pane lists every event with its number, the time since the
  request started, the event name and its data, and has a 原始文本 tab with
  the stream as it came. While a request is in flight the send button
  becomes 停止, which ends it and keeps what was read. A stream has no total
  timeout, only the 30 second limit on connecting and on the response
  headers, and it is still cut off at 4 MiB. Ordinary responses keep the
  30 second total limit.
- Save (Ctrl+S) writes the request to the open project's file.

### Sharing

- Interface documents are generated from the saved requests, so they never
  drift from the parameters. A request's 分享接口文档链接 copies its online
  page; the top bar's 分享 copies the index (`/p/<project pinyin>/docs`) listing
  every interface. The document service is started first when it is stopped.
  Before sharing, the window's current edits are written back, so the page is
  never empty or stale.
- The settings page copies the online document links and the MCP address,
  starting the service when needed.

### Generated interface documents

- Every interface gets a Markdown document generated from its parameters:
  name, method, URL, Path / Query / Header / Form / JSON parameters, the
  request body's **field table** (path, type, example, comment), the saved
  response example with its **field table**, and the response status. Secret
  values (tokens, passwords, cookies, API keys) are masked, field examples
  included.
- Documents are viewed online only; the app has no in-window document editor.
- **Gin document service**: 启动文档服务 starts a server on `0.0.0.0:8080`
  (LAN-accessible) with:
  | Method | Path | What it returns |
  | --- | --- | --- |
  | GET | `/api/health` | health check |
  | GET | `/api/documents` | the interface list with methods and folders |
  | GET | `/api/documents/:id` | generated metadata and Markdown |
  | GET | `/api/documents/:id/raw` | `text/markdown` |
  | GET | `/docs/:id` | HTML preview, rendered with goldmark (GFM tables) |
  | GET | `/docs` | HTML index: the folder tree, collapsed by default |
  | GET | `/assets/github-markdown.css` | the vendored stylesheet, public |
- **Per-project paths**: the same document API and MCP are also served under
  `/p/:project/docs`, `/p/:project/docs/:id`, `/p/:project/api/documents`,
  `/p/:project/api/documents/:id`, `/p/:project/api/documents/:id/raw` and
  `/p/:project/mcp`, where `:project` is the pinyin of the project name (e.g.
  `hainanhaikong`; a project name also works). The old paths
  without `/p/:project` keep serving the open project. Another project is read
  from its own file without switching the window's project, and MCP edits to
  it are written to its own file. The index lists every project at the top as
  links to switch between them.
- `/share/:id` still works, forwarding to `/docs/:id`; `/p/:project/share/:id`
  forwards to that project's document page.
- An optional read-only token guards every endpoint; it is stored locally.
- The pages are plain server-rendered HTML (no JavaScript) styled with the
  vendored `resources/github-markdown.css` (github-markdown-css 5.9.0, MIT),
  so they follow the light and dark colour scheme of the browser and work on
  the LAN without a CDN. Folders on the index use native `<details>`.

### Global settings

设置 opens one page with the common switches (开机自启动, 自动启动在线文档与
MCP 服务), **per-region fonts** (接口树 / 请求区 / 响应区 / 界面, each a font
family and a size), Gitee sync, the online document links, the MCP endpoint,
and the environments with their variables and headers. The family fields are
typing to search: what is typed filters the installed families, fuzzy
(letters in order with gaps allowed), and Enter takes the first match. A
region's size scales its texts from the 13 default; an empty family follows
the system's. 应用 saves everything and closes; 取消, the X, the backdrop and
Escape put the settings back the way they were.

### MCP for AI tools

The same service exposes **MCP over streamable HTTP** at `/mcp`, so AI tools
(Cursor, Claude Code, OpenCode, …) can manage the interfaces and the
projects. Every project has its own address `/p/<project pinyin>/mcp` (e.g.
`/p/hainanhaikong/mcp`; a project name works too), so several projects can be
connected at once without switching the open one; `/mcp` without a project
path still acts on the open project. The service listens on `0.0.0.0` and
prefers a `10.` NIC address, so the address the settings page shows and copies
is the LAN one (`http://10.x.x.x:8080/p/<project pinyin>/mcp`) and AI tools on
other machines can reach it too. The top bar has a 分享 MCP 地址 button, and
the project menu and online docs page offer 复制本项目 MCP 地址 and
复制本项目在线文档地址. The read-only token guards `/mcp` as well: with a
token, tools send `Authorization: Bearer <token>` or `?token=<token>`; without
one, anyone on the network can read and write the workspace.

| Tool | What it does |
| --- | --- |
| `list_interfaces` | lists every interface with its method and folder |
| `get_interface` | reads an interface's Query parameters with descriptions, response example, JSON field comments and generated Markdown |
| `create_interface` | creates an interface, optionally in a folder, with Query parameters and a response example |
| `update_interface` | updates its name, method, URL, headers, Query parameters with descriptions, body, JSON field comments or response example |
| `delete_interface` | deletes an interface |
| `search_interfaces` | searches names, URLs, parameters and bodies |
| `list_folders` | lists every folder with its path and immediate counts |
| `create_folder` | creates a folder, optionally inside another |
| `update_folder` | renames or moves a folder, replacing its headers |
| `delete_folder` | deletes a folder with its subfolders and interfaces |
| `list_environments` | lists every environment with its variables and headers |
| `create_environment` | creates an environment with variables and headers |
| `update_environment` | renames an environment, replacing its variables or headers |
| `delete_environment` | deletes an environment |
| `set_current_environment` | selects the environment `{{name}}` resolves against |
| `list_projects` | lists every project with its file and the open one |
| `create_project` | creates a project and opens it, with the sample tree and the default environments |
| `update_project` | renames a project, leaving its interfaces, environments and file as they are |
| `delete_project` | deletes a project and its file (the last project cannot be deleted) |
| `set_current_project` | opens a project; the interface and environment tools act on it |

The settings page has the MCP address. The interface, folder and environment
tools read and write the target project's local file in the background,
independent of which project the window has open; when the target is the open
project, the window's edits are saved first and the window is reloaded after
the write so the two do not drift apart. The generated document follows the
parameters automatically. `query` replaces the Query
table and rewrites the URL's query string when given (`disabled: true` rows
stay in the table but out of the URL); when omitted it is filled from the
URL's query, keeping the descriptions of rows with the same key.
`responseExample` sets the response example from `status` and `body` (JSON
bodies are recognised and their fields extracted), and
`clearResponseExample: true` removes it. Environment values come back
as they are, secrets included, so an AI tool can set the `baseUrl` prefix and
debug with it; a replaced variable list without `baseUrl` keeps its value.
The project-management tools (`list_projects`, `create_project`,
`set_current_project`, …) still manage the global project list and the open
project; interface tools on a project path always act on that path's project.

### Persistence and Gitee sync

- `os.UserConfigDir()/ApiUtil/projects.json` lists the projects and the open
  one. Each project saves its tree, environments and current environment to
  its own file in the same directory: the default project keeps
  `workspace.json`, new ones use `project-<id>.json`. Every tree change and
  save persists the open project.
- The settings every project shares (document service, Gitee sync, fonts,
  auto-start) live in `settings.json`; a workspace file written before
  projects existed hands them over on the first start.
- **Gitee sync** with go-git: configure the repository URL, branch, file
  path, committer name/email and a personal access token (stored locally in
  `credentials.json`, never committed). Sync clones or opens the local git
  worktree, pulls, writes the open project's file to the configured path,
  commits and pushes.
- **Conflict handling**: local-first; a differing remote file is backed up
  as `workspace.conflict-<timestamp>.json` before being overwritten.
- **Auto-sync** after saves, debounced 5 seconds, off by default.
- **Connectivity check** for the document service and Gitee, with results in
  the sync dialog.

### Windows tray

- Closing the window hides it to the notification area; the process keeps
  running and the document service stays up. **Double-clicking the tray icon**
  opens the main window again; right-click shows the menu.
- Tray menu: 显示主窗口 / 新建接口 / 同步配置 / 文档服务开关 / 退出.
- Single instance: launching again activates the running instance.

## Run

```sh
go tool mygo dev     # live reload
go test              # the view runs headless in a ui.Tester
go tool mygo build   # package the app
```

Window state (size and position) is kept under the `main` state key, as the
native template does.

## Files

| File | What it holds |
| --- | --- |
| `main.go` | the app state, the request builder, the HTTP call, the window |
| `view.go` | the view: top bar, sidebar tree, workspace, response, dialogs |
| `treeops.go` | tree operations: find, rename, move, delete, close tab |
| `menus.go` | the context menus and the confirmation dialog |
| `projects.go` | the projects: switching, creating, renaming, deleting, their pill and dialog |
| `store.go` | the project files, the projects index, the settings, the credentials file |
| `docsvc.go` | the Gin document service and the generated interface documents |
| `resources/` | the embedded window icon and github-markdown-css |
| `sync.go` | Gitee sync with go-git, its dialog and the connectivity check |
| `stream.go` | server-sent events: the reader, the chunks and their publishing |
| `env.go` | the environment manager and variable substitution |
| `tray.go` | the Windows tray and its menu |
| `theme.go` | the light palette and the theme of the window |
| `icons.go` | the Lucide-style SVGs of the icons |
| `*_test.go` | view, tree, drag, persistence, service, sync and MCP tests |
