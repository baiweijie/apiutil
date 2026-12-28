package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Projects keep their trees and environments in their own files; creating,
// switching, renaming and deleting them saves and restores those files.
func TestProjects(t *testing.T) {
	a := testApp(t)
	if len(a.projects) != 1 || a.projectName() != "默认项目" {
		t.Fatalf("default project: %+v", a.projects)
	}

	// Give the default project a request of its own.
	a.roots = []*item{{ID: "n1", Req: &request{name: "默认接口", method: "GET", bodyType: "none"}}}
	a.sel = a.roots[0]
	a.sel.Req.load(a)
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}

	// A new project starts fresh and writes its own file.
	if err := a.createProject("项目二"); err != nil {
		t.Fatal(err)
	}
	if a.currentProject != "p2" || a.projectName() != "项目二" {
		t.Fatalf("created project not open: %q %q", a.currentProject, a.projectName())
	}
	if len(a.roots) == 0 || a.roots[0].Name != "示例接口" {
		t.Errorf("new project did not start fresh: %+v", a.roots)
	}
	a.environments[0].Vars[0].Value = "http://two.example"
	if err := a.persist(); err != nil {
		t.Fatal(err)
	}

	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "project-p2.json")); err != nil {
		t.Errorf("second project file: %v", err)
	}
	index, err := os.ReadFile(filepath.Join(dir, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pf projectsFile
	if err := json.Unmarshal(index, &pf); err != nil || pf.Current != "p2" || len(pf.Projects) != 2 {
		t.Errorf("projects index: %+v (%v)", pf, err)
	}

	// Switching back restores the default project's tree and environments.
	a.switchProject("p1")
	if len(a.roots) != 1 || a.roots[0].Req == nil || a.roots[0].Req.name != "默认接口" {
		t.Errorf("default project content: %+v", a.roots)
	}
	if got := a.environments[0].Vars[0].Value; got != "http://localhost:8080" {
		t.Errorf("environments leaked between projects: %q", got)
	}

	// The index and the open project come back on a restart.
	b := newApp()
	if b.currentProject != "p1" || b.projectName() != "默认项目" {
		t.Errorf("restart: %q %q", b.currentProject, b.projectName())
	}

	// Renaming changes only the name; deleting the open project opens the
	// first that remains and removes its file; the last one stays.
	b.renameProject("默认")
	if b.projectName() != "默认" {
		t.Errorf("rename: %q", b.projectName())
	}
	b.deleteProject("p1")
	if b.currentProject != "p2" || b.projectName() != "项目二" {
		t.Errorf("after delete: %q %q", b.currentProject, b.projectName())
	}
	if _, err := os.Stat(filepath.Join(dir, "workspace.json")); !os.IsNotExist(err) {
		t.Errorf("deleted project file remains: %v", err)
	}
	b.deleteProject("p2")
	if len(b.projects) != 1 {
		t.Errorf("the last project was deleted: %+v", b.projects)
	}
}

// Project URL slugs are the pinyin of the name, kept unique and updated on
// rename.
func TestProjectSlugs(t *testing.T) {
	for name, want := range map[string]string{
		"海南海控":   "hainanhaikong",
		"卓伟设备":   "zhuoweishebei",
		"API 测试": "api-ceshi",
	} {
		if got := projectSlug(name); got != want {
			t.Errorf("slug of %q: %q, want %q", name, got, want)
		}
	}
	a := testApp(t)
	a.renameProject("海南海控")
	if got := a.projectSlugOf("p1"); got != "hainanhaikong" {
		t.Fatalf("renamed slug %q", got)
	}
	if err := a.createProject("海南海控"); err != nil {
		t.Fatal(err)
	}
	if got := a.projectSlugOf("p2"); got != "hainanhaikong-2" {
		t.Errorf("duplicate slug %q", got)
	}
	a.renameProjectID("p2", "卓伟设备")
	if got := a.projectSlugOf("p2"); got != "zhuoweishebei" {
		t.Errorf("slug after rename %q", got)
	}
}

// Services and fonts are shared by all projects: they are read from
// settings.json, or from the workspace file before settings.json existed,
// and survive a restart whichever project is open.
func TestSharedSettings(t *testing.T) {
	configDirOverride = t.TempDir()
	t.Cleanup(func() { configDirOverride = "" })

	w := workspace{
		Version: 1,
		Roots:   []*item{{ID: "n1", Req: &request{name: "旧接口", method: "GET", bodyType: "none"}}},
		DocService: docServiceConfig{
			Port: 9090,
		},
		Sync: syncConfig{Branch: "dev", FilePath: "old.json"},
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
	if a.docService.Port != 9090 || a.sync.Branch != "dev" {
		t.Errorf("legacy shared settings: %+v %+v", a.docService, a.sync)
	}
	if err := a.createProject("另一个"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(configDirOverrideForTest(t), "settings.json")); err != nil {
		t.Error("settings.json was not written")
	}

	// A restart on another project keeps the shared settings.
	b := newApp()
	if b.currentProject == "p1" {
		t.Fatal("the second project was not the open one")
	}
	if b.docService.Port != 9090 || b.sync.Branch != "dev" {
		t.Errorf("shared settings after restart: %+v %+v", b.docService, b.sync)
	}
}

func configDirOverrideForTest(t *testing.T) string {
	t.Helper()
	if configDirOverride == "" {
		t.Fatal("configDirOverride is not set")
	}
	return configDirOverride
}

// The project pill opens the project menu; naming a project in the dialog
// creates it, opens it, and the pill follows. Deleting it asks first.
func TestProjectUI(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1400, 900)

	if err := tt.Click("默认项目"); err != nil {
		t.Fatal(err)
	}
	items := tt.Menu()
	found := false
	for _, it := range items {
		if it == "默认项目" {
			found = true
		}
	}
	if !found {
		t.Fatalf("project menu: %v", items)
	}
	for _, want := range []string{"复制本项目 MCP 地址", "复制本项目在线文档地址"} {
		ok := false
		for _, it := range items {
			if it == want {
				ok = true
			}
		}
		if !ok {
			t.Errorf("project menu missing %q: %v", want, items)
		}
	}
	if err := tt.ChooseMenuItem("新建项目…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.projOpen {
		t.Fatal("the new project dialog did not open")
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if len(a.projects) != 2 || a.projectName() != "项目 2" {
		t.Fatalf("created project: %+v current %q", a.projects, a.projectName())
	}
	tt.Frame()
	if !tt.HasText("项目 2") {
		t.Error("the pill does not show the new project")
	}

	if err := tt.Click("项目 2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("删除当前项目…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.confirmOpen {
		t.Fatal("deleting a project did not ask for confirmation")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.projectName() != "默认项目" {
		t.Errorf("after the deletion the open project is %q", a.projectName())
	}
}
