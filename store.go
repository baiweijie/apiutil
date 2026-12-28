package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// workspace is what is saved on disk and synced to Gitee.
type workspace struct {
	Version      int              `json:"version"`
	Roots        []*item          `json:"roots"`
	Selected     string           `json:"selected,omitempty"`
	Environments []environment    `json:"environments,omitempty"`
	CurrentEnv   string           `json:"currentEnv,omitempty"`
	DocService   docServiceConfig `json:"docService"`
	Sync         syncConfig       `json:"sync"`
	Fonts        fontsConfig      `json:"fonts"`
}

// environment is a named set of variables substituted into requests.
type environment struct {
	Name    string   `json:"name"`
	Vars    []envVar `json:"vars,omitempty"`
	Headers []param  `json:"headers,omitempty"` // sent with every request in this environment
}

type envVar struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"` // kept out of the synced file
}

// docServiceConfig is the Gin document service's settings.
type docServiceConfig struct {
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	Token   string `json:"-"` // local only, never synced
}

// syncConfig is the Gitee sync's settings, without its token.
type syncConfig struct {
	RepoURL  string `json:"repoUrl"`
	Branch   string `json:"branch"`
	FilePath string `json:"filePath"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	AutoSync bool   `json:"autoSync"`
	LastSync string `json:"lastSync,omitempty"`
}

// credentials holds secrets kept out of the synced workspace.
type credentials struct {
	GiteeToken string `json:"giteeToken,omitempty"`
	DocToken   string `json:"docToken,omitempty"`
}

// projectInfo is one project: a name and the file in the config directory
// that holds its tree and environments.
type projectInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	File string `json:"file"`
	Slug string `json:"slug,omitempty"` // the pinyin used in online URL paths
}

// projectsFile is projects.json: the known projects and the open one.
type projectsFile struct {
	Version  int           `json:"version"`
	Current  string        `json:"current"`
	Projects []projectInfo `json:"projects"`
}

// settings is settings.json: what every project shares, unlike the tree
// and the environments, which each project keeps in its own file.
type settings struct {
	Version    int              `json:"version"`
	DocService docServiceConfig `json:"docService"`
	Sync       syncConfig       `json:"sync"`
	Fonts      fontsConfig      `json:"fonts"`
}

// MarshalJSON writes the request the tree holds, without its session state.
func (r *request) MarshalJSON() ([]byte, error) {
	type reqJSON struct {
		Name      string      `json:"name"`
		Method    string      `json:"method"`
		URL       string      `json:"url"`
		Query     []param     `json:"query,omitempty"`
		Path      []param     `json:"path,omitempty"`
		Headers   []param     `json:"headers,omitempty"`
		BodyType  string      `json:"bodyType"`
		Body      string      `json:"body,omitempty"`
		Form      []param     `json:"form,omitempty"`
		Example   *response   `json:"example,omitempty"`
		BodyNotes []fieldNote `json:"bodyNotes,omitempty"`
		RespNotes []fieldNote `json:"respNotes,omitempty"`
	}
	return json.Marshal(reqJSON{
		Name: r.name, Method: r.method, URL: r.url,
		Query: r.query, Path: r.path, Headers: r.headers,
		BodyType: r.bodyType, Body: r.body, Form: r.form,
		Example: r.example, BodyNotes: r.bodyNotes, RespNotes: r.respNotes,
	})
}

// UnmarshalJSON restores a saved request.
func (r *request) UnmarshalJSON(data []byte) error {
	type reqJSON struct {
		Name      string      `json:"name"`
		Method    string      `json:"method"`
		URL       string      `json:"url"`
		Query     []param     `json:"query,omitempty"`
		Path      []param     `json:"path,omitempty"`
		Headers   []param     `json:"headers,omitempty"`
		BodyType  string      `json:"bodyType"`
		Body      string      `json:"body,omitempty"`
		Form      []param     `json:"form,omitempty"`
		Example   *response   `json:"example,omitempty"`
		BodyNotes []fieldNote `json:"bodyNotes,omitempty"`
		RespNotes []fieldNote `json:"respNotes,omitempty"`
	}
	var v reqJSON
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	r.name, r.method, r.url = v.Name, v.Method, v.URL
	r.query, r.path, r.headers = v.Query, v.Path, v.Headers
	r.bodyType, r.body, r.form = v.BodyType, v.Body, v.Form
	r.example = v.Example
	r.bodyNotes, r.respNotes = v.BodyNotes, v.RespNotes
	if r.bodyType == "" {
		r.bodyType = "none"
	}
	return nil
}

// configDirOverride lets tests keep the app's files in a temp directory.
var configDirOverride string

// configDir is where ApiUtil keeps its files.
func configDir() (string, error) {
	if configDirOverride != "" {
		if err := os.MkdirAll(configDirOverride, 0o755); err != nil {
			return "", err
		}
		return configDirOverride, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "ApiUtil")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func workspacePath() (string, error) {
	return projectFilePath("workspace.json")
}

func projectFilePath(file string) (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, file), nil
}

func projectsPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "projects.json"), nil
}

func settingsPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

func credentialsPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

// snapshot is the workspace as it should be written now, with the editor's
// request stored back into its item.
func (a *app) snapshot() workspace {
	if a.sel != nil && a.sel.Req != nil {
		a.sel.Req.store(a)
	}
	w := workspace{
		Version:      1,
		Roots:        a.roots,
		Environments: a.environments,
		CurrentEnv:   a.currentEnv,
		DocService:   a.docService,
		Sync:         a.sync,
		Fonts:        a.fonts,
	}
	if a.sel != nil {
		w.Selected = a.sel.ID
	} else if a.keepSelected != "" {
		w.Selected = a.keepSelected
	}
	return w
}

// writeFileAtomic writes a file by renaming a temporary one into place.
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// persist saves the open project to its file, the shared settings beside
// it, and schedules a sync if enabled.
func (a *app) persist() error {
	path, err := a.projectPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(a.snapshot(), "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(path, data); err != nil {
		return err
	}
	if a.virtual {
		a.wrote = true
		return nil
	}
	if err := a.persistSettings(); err != nil {
		return err
	}
	a.scheduleSync()
	return nil
}

// persistSettings writes what the projects share: the services and fonts.
func (a *app) persistSettings() error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	s := settings{Version: 1, DocService: a.docService, Sync: a.sync, Fonts: a.fonts}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// loadWorkspaceFile reads the workspace stored at path, or reports that
// there is none.
func loadWorkspaceFile(path string) (*workspace, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var w workspace
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, err
	}
	return &w, nil
}

// loadCurrentProject reads the open project's file.
func (a *app) loadCurrentProject() (*workspace, error) {
	path, err := a.projectPath()
	if err != nil {
		return nil, err
	}
	return loadWorkspaceFile(path)
}

// loadProjects reads projects.json. The second result reports whether the
// file changed and should be written back: the first start makes the old
// workspace file the default project.
func loadProjects() (projectsFile, bool) {
	if path, err := projectsPath(); err == nil {
		data, err := os.ReadFile(path)
		var pf projectsFile
		if err == nil && json.Unmarshal(data, &pf) == nil && len(pf.Projects) > 0 {
			changed := false
			if !hasProject(pf.Projects, pf.Current) {
				pf.Current = pf.Projects[0].ID
				changed = true
			}
			for i := range pf.Projects {
				if pf.Projects[i].Slug == "" {
					pf.Projects[i].Slug = uniqueProjectSlug(pf.Projects, pf.Projects[i].Name, pf.Projects[i].ID)
					changed = true
				}
			}
			return pf, changed
		}
	}
	return projectsFile{Version: 1, Current: "p1", Projects: []projectInfo{
		{ID: "p1", Name: "默认项目", File: "workspace.json", Slug: "morenxiangmu"},
	}}, true
}

func hasProject(list []projectInfo, id string) bool {
	for _, p := range list {
		if p.ID == id {
			return true
		}
	}
	return false
}

// saveProjects writes projects.json.
func saveProjects(pf projectsFile) error {
	path, err := projectsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// loadSettings reads the shared settings. The boolean reports whether the
// file exists; before it did, the workspace held them.
func loadSettings() (settings, bool) {
	path, err := settingsPath()
	if err != nil {
		return settings{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return settings{}, false
	}
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		return settings{}, false
	}
	return s, true
}

// loadCredentials reads the locally kept secrets.
func loadCredentials() credentials {
	path, err := credentialsPath()
	if err != nil {
		return credentials{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return credentials{}
	}
	var c credentials
	_ = json.Unmarshal(data, &c)
	return c
}

// saveCredentials writes the locally kept secrets.
func saveCredentials(c credentials) error {
	path, err := credentialsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// newID gives the next stable identity of a tree item.
func (a *app) newID() string {
	a.nextID++
	return fmt.Sprintf("n%d", a.nextID)
}

func ensureIDs(a *app, items []*item) {
	for _, it := range items {
		if it.ID == "" {
			it.ID = a.newID()
		} else if n, err := strconv.Atoi(strings.TrimPrefix(it.ID, "n")); err == nil && n > a.nextID {
			a.nextID = n
		}
		ensureIDs(a, it.Kids)
	}
}

// stripDocs removes hand-written documents saved by older versions, which
// the interface-generated documentation replaces.
func stripDocs(items []*item) ([]*item, bool) {
	out := items[:0]
	removed := false
	for _, it := range items {
		if it.Doc {
			removed = true
			continue
		}
		kids, changed := stripDocs(it.Kids)
		if changed {
			it.Kids = kids
			removed = true
		}
		out = append(out, it)
	}
	return out, removed
}

// defaultEnvironments is the set the app starts with.
func defaultEnvironments() []environment {
	return []environment{
		{Name: "本地环境", Vars: []envVar{{Name: "baseUrl", Value: "http://localhost:8080"}}},
		{Name: "开发环境", Vars: []envVar{{Name: "baseUrl", Value: "https://dev.example.com"}}},
		{Name: "生产环境", Vars: []envVar{{Name: "baseUrl", Value: "https://api.example.com"}}},
	}
}

// timeNow is used for timestamps in sync commits and conflicts.
var timeNow = time.Now
