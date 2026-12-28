package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// scheduleSync runs a sync 5 seconds after the last save when auto-sync is
// on, as the plan asks.
func (a *app) scheduleSync() {
	if !a.sync.AutoSync || a.sync.RepoURL == "" {
		return
	}
	seq := atomic.AddInt32(&a.syncSeq, 1)
	time.AfterFunc(5*time.Second, func() {
		if atomic.LoadInt32(&a.syncSeq) != seq {
			return
		}
		if a.win != nil {
			a.win.Update(a.startSync)
		}
	})
}

// startSync syncs the workspace to Gitee in the background.
func (a *app) startSync() {
	if a.syncStatus == "同步中…" {
		return
	}
	if a.sync.RepoURL == "" {
		a.syncStatus = "未配置 Gitee 仓库"
		return
	}
	a.syncStatus = "同步中…"
	win, cfg, token := a.win, a.sync, a.creds.GiteeToken
	src, srcErr := a.projectPath()
	go func() {
		err := srcErr
		if err == nil {
			err = syncWorkspace(src, cfg, token)
		}
		win.Update(func() {
			if err != nil {
				a.syncStatus = "失败：" + err.Error()
				return
			}
			a.sync.LastSync = timeNow().Format(time.RFC3339)
			a.syncStatus = "已同步 " + timeNow().Format("15:04:05")
			_ = a.persist()
		})
	}()
}

func gitAuth(token string) transport.AuthMethod {
	if token == "" {
		return nil
	}
	return &githttp.BasicAuth{Username: "oauth2", Password: token}
}

// syncWorkspace clones or opens the Gitee repository, pulls, writes the
// project's file (src) into it and pushes. On a differing remote file, the
// old version is backed up first, as the plan's local-first rule asks.
func syncWorkspace(src string, cfg syncConfig, token string) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	repoDir := filepath.Join(dir, "gitee")
	if cfg.Branch == "" {
		cfg.Branch = "main"
	}
	if cfg.FilePath == "" {
		cfg.FilePath = "workspace.json"
	}

	var repo *git.Repository
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); os.IsNotExist(err) {
		if err := os.MkdirAll(repoDir, 0o755); err != nil {
			return err
		}
		repo, err = git.PlainClone(repoDir, false, &git.CloneOptions{
			URL:           cfg.RepoURL,
			ReferenceName: plumbing.NewBranchReferenceName(cfg.Branch),
			SingleBranch:  true,
			Auth:          gitAuth(token),
		})
		if err != nil && (err == plumbing.ErrReferenceNotFound || strings.Contains(err.Error(), "empty")) {
			repo, err = git.PlainInit(repoDir, false)
			if err == nil {
				_, err = repo.CreateRemote(&config.RemoteConfig{
					Name: "origin", URLs: []string{cfg.RepoURL},
				})
			}
		}
		if err != nil {
			return fmt.Errorf("clone: %w", err)
		}
	} else {
		repo, err = git.PlainOpen(repoDir)
		if err != nil {
			return fmt.Errorf("open: %w", err)
		}
	}

	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	pullErr := wt.Pull(&git.PullOptions{
		RemoteName:    "origin",
		ReferenceName: plumbing.NewBranchReferenceName(cfg.Branch),
		Auth:          gitAuth(token),
	})
	if pullErr != nil && pullErr != git.NoErrAlreadyUpToDate {
		// A repository without the branch yet, or an empty one, is fine:
		// the push below creates it.
		if pullErr != plumbing.ErrReferenceNotFound &&
			!strings.Contains(pullErr.Error(), "empty") {
			return fmt.Errorf("pull: %w", pullErr)
		}
	}

	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	dst := filepath.Join(repoDir, cfg.FilePath)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(dst); err == nil && !bytes.Equal(old, data) {
		backup := filepath.Join(repoDir,
			fmt.Sprintf("workspace.conflict-%s.json", timeNow().Format("20060102-150405")))
		if err := os.WriteFile(backup, old, 0o644); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return err
	}
	if _, err := wt.Add(cfg.FilePath); err != nil {
		return fmt.Errorf("add: %w", err)
	}
	status, err := wt.Status()
	if err != nil {
		return err
	}
	if status.IsClean() {
		return nil
	}
	_, err = wt.Commit(fmt.Sprintf("sync: %s by ApiUtil", timeNow().Format("2006-01-02 15:04")),
		&git.CommitOptions{Author: &object.Signature{
			Name: cfg.Name, Email: cfg.Email, When: timeNow(),
		}})
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if err := repo.Push(&git.PushOptions{Auth: gitAuth(token)}); err != nil {
		return fmt.Errorf("push: %w", err)
	}
	return nil
}

// syncSettings is the Gitee sync section of the global settings page.
func (a *app) syncSettings(c *ui.Context) {
	ui.Column(c).Gap(12).Children(func() {
		ui.Text(c, "Gitee 同步").FontSize(fs(16)).FontWeight(600)
		ui.Text(c, "配置保存到本地目录的 git 工作区；令牌只存本地，不进仓库。").
			FontSize(fs(11)).TextColor(textMuted)

		syncField(c, "仓库地址", &a.sync.RepoURL, "https://gitee.com/<owner>/<repo>.git")
		syncField(c, "分支", &a.sync.Branch, "main")
		syncField(c, "文件路径", &a.sync.FilePath, "workspace.json")
		syncField(c, "署名", &a.sync.Name, "你的名字")
		syncField(c, "邮箱", &a.sync.Email, "you@example.com")
		syncField(c, "私人令牌", &a.creds.GiteeToken, "Gitee 私人令牌（仅本地保存）")
		ui.Checkbox(c, &a.sync.AutoSync, "保存后自动同步（防抖 5 秒）")

		ui.Row(c).Gap(8).Children(func() {
			if smallButton(c, "保存设置").Clicked() {
				_ = saveCredentials(a.creds)
				_ = a.persist()
				c.Toast("同步设置已保存")
			}
			if smallButton(c, "检查连接").Clicked() {
				a.checkConnectivity()
			}
			ui.Spacer(c)
			if smallButton(c, "立即同步").Clicked() {
				a.startSync()
			}
		})
		if a.syncStatus != "" {
			ui.Text(c, a.syncStatus).FontSize(fs(12)).TextColor(textSecondary).Selectable()
		}
		for _, line := range a.checkResults {
			ui.Text(c, line).FontSize(fs(11)).TextColor(textMuted).Selectable()
		}
	})
}

// syncField is a labeled input of the sync dialog.
func syncField(c *ui.Context, label string, value *string, placeholder string) ui.Element {
	var e ui.Element
	fieldRow(c, label, func() {
		e = ui.TextInputBase(c, value).Grow(1).Height(30).Padding(0, 8).
			Radius(4).Background(bgInput).Border(1, borderColor).FontSize(fs(12)).
			Placeholder(placeholder)
	})
	return e
}
