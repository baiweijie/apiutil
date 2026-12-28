package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/mozillazg/go-pinyin"
)

// projectFileMu serializes online reads and writes of projects other than
// the open one, which go through their saved files rather than the window.
var projectFileMu sync.Mutex

// findProject returns the project with the given identity.
func findProject(list []projectInfo, id string) (projectInfo, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return projectInfo{}, false
}

// projectSlug converts a project name to the pinyin used in online URL
// paths: Chinese characters become their toneless pinyin, letters and digits
// stay, and anything else becomes a dash.
func projectSlug(name string) string {
	args := pinyin.NewArgs()
	args.Separator = ""
	args.Fallback = func(r rune, _ pinyin.Args) []string {
		switch {
		case r >= 'A' && r <= 'Z':
			return []string{strings.ToLower(string(r))}
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return []string{string(r)}
		default:
			return []string{"-"}
		}
	}
	s := strings.Join(pinyin.LazyPinyin(name, args), "")
	var b strings.Builder
	dash := false
	for _, r := range s {
		if r == '-' {
			if !dash {
				b.WriteRune('-')
			}
			dash = true
			continue
		}
		dash = false
		b.WriteRune(r)
	}
	s = strings.Trim(b.String(), "-")
	if s == "" {
		s = "project"
	}
	return s
}

// uniqueProjectSlug is the pinyin slug of a project, suffixed when another
// project already uses it.
func uniqueProjectSlug(list []projectInfo, name, id string) string {
	base := projectSlug(name)
	slug := base
	for n := 2; ; n++ {
		clash := false
		for _, p := range list {
			if p.ID != id && p.Slug == slug {
				clash = true
				break
			}
		}
		if !clash {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
}

// projectSlugOf is the URL slug of a project ID, falling back to the ID for
// a project saved before slugs existed.
func (a *app) projectSlugOf(id string) string {
	if p, ok := findProject(a.projects, id); ok && p.Slug != "" {
		return p.Slug
	}
	return id
}

// projectRefID resolves a project reference from a URL path: its pinyin slug,
// its name, or "current" and the empty string for the open project.
func (a *app) projectRefID(ref string) (string, bool) {
	if ref == "" || ref == "current" {
		if p, ok := a.currentProjectInfo(); ok {
			return p.ID, true
		}
		return "", false
	}
	for _, p := range a.projects {
		if p.Slug == ref {
			return p.ID, true
		}
	}
	for _, p := range a.projects {
		if p.Name == ref {
			return p.ID, true
		}
	}
	return "", false
}

// virtualProject builds an app over a project's saved file, for a request
// that names a project other than the open one. It shares the project list
// and the settings to read them like the window does, but saves only that
// project's own file. Call it on the main thread.
func (a *app) virtualProject(id string) (*app, error) {
	p, ok := findProject(a.projects, id)
	if !ok {
		return nil, fmt.Errorf("项目不存在：%s", id)
	}
	pa := &app{
		projects:       append([]projectInfo(nil), a.projects...),
		currentProject: id,
		docService:     a.docService,
		sync:           a.sync,
		fonts:          a.fonts,
		creds:          a.creds,
		virtual:        true,
		methodFilter:   "全部",
		bodyType:       "none",
		reqTab:         1,
	}
	path, err := projectFilePath(p.File)
	if err != nil {
		return nil, err
	}
	if w, err := loadWorkspaceFile(path); err == nil {
		pa.roots = w.Roots
		pa.environments = w.Environments
		pa.currentEnv = w.CurrentEnv
		pa.keepSelected = w.Selected
	}
	if len(pa.roots) == 0 {
		fw := freshWorkspace()
		pa.roots = fw.Roots
	}
	if roots, removed := stripDocs(pa.roots); removed {
		pa.roots = roots
	}
	if len(pa.environments) == 0 {
		pa.environments = defaultEnvironments()
	}
	ensureBaseURL(pa.environments)
	if pa.currentEnv == "" || findEnvironment(pa.environments, pa.currentEnv) == nil {
		pa.currentEnv = pa.environments[0].Name
	}
	ensureIDs(pa, pa.roots)
	return pa, nil
}

// currentProjectInfo is the open project.
func (a *app) currentProjectInfo() (projectInfo, bool) {
	return findProject(a.projects, a.currentProject)
}

// projectName is the open project's name for the interface.
func (a *app) projectName() string {
	if p, ok := a.currentProjectInfo(); ok {
		return p.Name
	}
	return "默认项目"
}

// projectPath is the file of the open project.
func (a *app) projectPath() (string, error) {
	p, ok := a.currentProjectInfo()
	if !ok {
		return workspacePath()
	}
	return projectFilePath(p.File)
}

// projectsIndex is projects.json's content as it should be written now.
func (a *app) projectsIndex() projectsFile {
	return projectsFile{Version: 1, Current: a.currentProject, Projects: a.projects}
}

// nextProjectID is the identity the next project gets.
func (a *app) nextProjectID() string {
	n := 0
	for _, p := range a.projects {
		if v, err := strconv.Atoi(strings.TrimPrefix(p.ID, "p")); err == nil && v > n {
			n = v
		}
	}
	return fmt.Sprintf("p%d", n+1)
}

// freshWorkspace is what a new project starts with: the sample tree and
// the default environments.
func freshWorkspace() *workspace {
	return &workspace{Roots: sampleTree(), Environments: defaultEnvironments(), CurrentEnv: "本地环境"}
}

// applyWorkspace makes w the open project's content: its tree, its
// environments and its selection. The services' settings stay as they are.
func (a *app) applyWorkspace(w *workspace) {
	a.roots = w.Roots
	if len(a.roots) == 0 {
		a.roots = sampleTree()
	}
	if roots, removed := stripDocs(a.roots); removed {
		a.roots = roots
	}
	if len(w.Environments) > 0 {
		a.environments = w.Environments
	} else {
		a.environments = defaultEnvironments()
	}
	ensureBaseURL(a.environments)
	a.currentEnv = w.CurrentEnv
	if a.currentEnvironment() == nil {
		a.currentEnv = a.environments[0].Name
	}
	ensureIDs(a, a.roots)
	a.renaming = nil
	a.search, a.methodFilter = "", "全部"
	a.reqTab, a.respTab = 1, 0
	a.streamRaw = false
	if a.sending && a.stopSend != nil {
		a.stopSend() // the exchange belonged to the project that was open
	}
	a.sending, a.stopSend = false, nil

	var sel *item
	if w.Selected != "" {
		if it := findItem(a.roots, w.Selected); it != nil && it.Req != nil {
			sel = it
		}
	}
	if sel == nil {
		sel = firstRequest(a.roots)
	}
	if sel == nil {
		a.blankEditor()
	} else {
		a.sel = sel
		sel.Req.load(a)
	}
}

// applySharedSettings makes the settings the projects share the app's own.
func (a *app) applySharedSettings(s settings) {
	if s.DocService.Port != 0 {
		a.docService = s.DocService
	}
	if s.Sync.Branch != "" {
		a.sync = s.Sync
	}
	a.fonts = s.Fonts
}

// switchProject saves the open project to its file and opens another one.
func (a *app) switchProject(id string) {
	if id == a.currentProject {
		return
	}
	if _, ok := findProject(a.projects, id); !ok {
		return
	}
	_ = a.persist() // the open project keeps its edits, in its own file
	a.currentProject = id
	if w, err := a.loadCurrentProject(); err == nil {
		a.applyWorkspace(w)
	} else {
		a.applyWorkspace(freshWorkspace())
	}
	_ = saveProjects(a.projectsIndex())
	_ = a.persist() // a project without a file has one from now on
}

// createProject adds a project with a fresh workspace and opens it.
func (a *app) createProject(name string) error {
	id := a.nextProjectID()
	p := projectInfo{ID: id, Name: name, File: "project-" + id + ".json",
		Slug: uniqueProjectSlug(a.projects, name, id)}
	a.projects = append(a.projects, p)
	if err := saveProjects(a.projectsIndex()); err != nil {
		return err
	}
	a.switchProject(id)
	return nil
}

// renameProject renames the open project, leaving its file as it is.
func (a *app) renameProject(name string) {
	a.renameProjectID(a.currentProject, name)
}

// renameProjectID renames the project with the given identity.
func (a *app) renameProjectID(id, name string) bool {
	for i := range a.projects {
		if a.projects[i].ID == id {
			a.projects[i].Name = name
			a.projects[i].Slug = uniqueProjectSlug(a.projects, name, id)
			_ = saveProjects(a.projectsIndex())
			return true
		}
	}
	return false
}

// deleteProject removes a project and its file. The last project stays;
// deleting the open one opens the first that remains.
func (a *app) deleteProject(id string) {
	if len(a.projects) <= 1 {
		return
	}
	p, ok := findProject(a.projects, id)
	if !ok {
		return
	}
	_ = a.persist()
	out := make([]projectInfo, 0, len(a.projects)-1)
	for _, q := range a.projects {
		if q.ID != id {
			out = append(out, q)
		}
	}
	a.projects = out
	if path, err := projectFilePath(p.File); err == nil {
		_ = os.Remove(path)
	}
	if a.currentProject == id {
		a.currentProject = a.projects[0].ID
		if w, err := a.loadCurrentProject(); err == nil {
			a.applyWorkspace(w)
		} else {
			a.applyWorkspace(freshWorkspace())
		}
	}
	_ = saveProjects(a.projectsIndex())
}

// projectSwitcher is the top bar's pill showing the open project; its menu
// switches projects and creates, renames or deletes one.
func (a *app) projectSwitcher(c *ui.Context) {
	pill := ui.ButtonBase(c).Height(32).Padding(0, 11).Gap(6).Radius(16).
		Background(bgInput).Border(1, borderColor).Cursor(ui.CursorPointer)
	pill.Children(func() {
		ui.Icon(c, iconFolder).Size(13, 13).TextColor(accent)
		ui.Text(c, a.projectName()).FontSize(fs(12)).FontWeight(600).
			TextColor(textPrimary).SingleLine()
		ui.Icon(c, iconChevron).Size(10, 10).TextColor(textMuted)
	})
	if pill.Hovered() {
		pill.Background(bgHover)
	}
	pill.Menu(func(m *ui.Menu) {
		for _, p := range a.projects {
			p := p
			if m.Item(p.Name).Checked(p.ID == a.currentProject).Chosen() {
				a.deferMenu(func() { a.switchProject(p.ID) })
			}
		}
		m.Separator()
		if m.Item("复制本项目 MCP 地址").Chosen() {
			a.deferMenu(func() { a.copyMCPURL(c) })
		}
		if m.Item("复制本项目在线文档地址").Chosen() {
			a.deferMenu(func() { a.shareLink(c, nil) })
		}
		m.Separator()
		if m.Item("新建项目…").Chosen() {
			a.deferMenu(func() { a.openProjectDialog(false) })
		}
		if m.Item("重命名当前项目…").Chosen() {
			a.deferMenu(func() { a.openProjectDialog(true) })
		}
		if len(a.projects) > 1 && m.Item("删除当前项目…").Chosen() {
			a.deferMenu(func() { a.askDeleteProject() })
		}
	})
}

// askDeleteProject asks before deleting the open project and its file.
func (a *app) askDeleteProject() {
	p, ok := a.currentProjectInfo()
	if !ok || len(a.projects) <= 1 {
		return
	}
	a.confirmTitle = "删除项目「" + p.Name + "」"
	a.confirmText = "将删除该项目及其全部文件夹、接口和环境变量，本地文件也会一并删除，且不可恢复。确定删除吗？"
	a.confirmRun = func() { a.deleteProject(p.ID) }
	a.confirmOpen = true
}

// openProjectDialog names a new project, or renames the open one.
func (a *app) openProjectDialog(rename bool) {
	a.projRename = rename
	if rename {
		a.projName = a.projectName()
	} else {
		a.projName = fmt.Sprintf("项目 %d", len(a.projects)+1)
	}
	a.projOpen = true
}

// commitProjectDialog creates the named project, or renames the open one.
func (a *app) commitProjectDialog() {
	name := strings.TrimSpace(a.projName)
	if name == "" {
		return
	}
	if a.projRename {
		a.renameProject(name)
	} else if err := a.createProject(name); err != nil {
		return // stay open: the project could not be written
	}
	a.projOpen = false
}

// projectDialog names a new project, or renames the open one.
func (a *app) projectDialog(c *ui.Context) {
	if !a.projOpen {
		return
	}
	a.useFont(a.fonts.UI)
	title, hint := "新建项目", "新项目有独立的接口树、环境变量和本地文件。"
	if a.projRename {
		title, hint = "重命名项目", "只改名称，接口、环境变量和文件都保持不变。"
	}
	ui.DialogBase(c, &a.projOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.35))
		panel.Width(400).Radius(12).Background(bgCard).Border(1, borderColor)
		ui.Column(c).Padding(20).Gap(14).Children(func() {
			ui.Text(c, title).FontSize(fs(15)).FontWeight(600)
			ui.Text(c, hint).FontSize(fs(11)).TextColor(textMuted)
			in := ui.TextInputBase(c.Key("project-name"), &a.projName).
				Height(fs(34)).FontSize(fs(13)).Padding(0, 10).Radius(5).
				Background(bgInput).Border(1, borderColor).AutoFocus()
			if in.Submitted() {
				a.commitProjectDialog()
			}
			if c.Shortcut(0, ui.KeyEscape) {
				a.projOpen = false
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if smallButton(c, "取消").Clicked() {
					a.projOpen = false
				}
				ok := ui.Box(c).Height(30).Padding(0, 16).Radius(5).
					Background(accent).Justify(ui.Center).Cursor(ui.CursorPointer)
				ok.Children(func() {
					ui.Text(c, "确定").FontSize(fs(12)).FontWeight(600).TextColor(white)
				})
				if ok.Hovered() {
					ok.Background(accentHover)
				}
				if ok.Clicked() {
					a.commitProjectDialog()
				}
			})
		})
	})
}
