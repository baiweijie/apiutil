package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// baseURLKey is the environment variable every request URL starts with. It
// exists in every environment and cannot be renamed or removed.
const baseURLKey = "baseUrl"

// baseURLVar is an environment's base URL variable, or nil.
func baseURLVar(e *environment) *envVar {
	if e == nil {
		return nil
	}
	for i := range e.Vars {
		if e.Vars[i].Name == baseURLKey {
			return &e.Vars[i]
		}
	}
	return nil
}

// ensureBaseURL gives every environment the base URL variable.
func ensureBaseURL(envs []environment) {
	for i := range envs {
		if baseURLVar(&envs[i]) == nil {
			envs[i].Vars = append([]envVar{{Name: baseURLKey}}, envs[i].Vars...)
		}
	}
}

// baseURL is the URL prefix of the current environment.
func (a *app) baseURL() string {
	v := baseURLVar(a.currentEnvironment())
	if v == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(v.Value), "/")
}

// currentEnvironment is the environment in use.
func (a *app) currentEnvironment() *environment {
	for i := range a.environments {
		if a.environments[i].Name == a.currentEnv {
			return &a.environments[i]
		}
	}
	return nil
}

// envSettings is the environment manager of the global settings page:
// environments, their variables and the headers they give every request.
func (a *app) envSettings(c *ui.Context) {
	ui.Column(c).Gap(12).Children(func() {
		ui.Text(c, "环境").FontSize(fs(16)).FontWeight(600)
		ui.Text(c, "切换当前环境，或编辑变量与请求头；请求中的 {{name}} 会在发送前替换为当前环境的值。baseUrl 会拼在每个请求地址前面，名称固定、不能删除。").
			FontSize(fs(11)).TextColor(textMuted)

		ui.Row(c).Gap(6).Wrap().Children(func() {
			for i := range a.environments {
				e := &a.environments[i]
				a.envChip(c, e)
			}
			if smallButton(c, "＋ 新建环境").Clicked() {
				a.environments = append(a.environments, environment{
					Name: a.newEnvName(), Vars: []envVar{{Name: baseURLKey}},
				})
				_ = a.persist()
			}
		})

		cur := a.currentEnvironment()
		if cur == nil {
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "环境名").FontSize(fs(12)).TextColor(textSecondary).Width(56)
			name := ui.TextInputBase(c, &cur.Name).Grow(1).Height(30).Padding(0, 8).
				Radius(4).Background(bgInput).Border(1, borderColor).FontSize(fs(12))
			name.OnChange(func() {
				// Renaming the current environment keeps it selected.
				if a.currentEnvironment() == nil {
					a.currentEnv = cur.Name
				}
				_ = a.persist()
			})
			if smallButton(c, "删除环境").Clicked() {
				a.deleteEnvironment(cur.Name)
			}
		})

		ui.Text(c, "环境变量").FontSize(fs(13)).FontWeight(600)
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "变量名").FontSize(fs(11)).TextColor(textMuted).Width(170)
				ui.Text(c, "值").FontSize(fs(11)).TextColor(textMuted).Grow(1)
				ui.Text(c, "敏感").FontSize(fs(11)).TextColor(textMuted).Width(34)
			})
			for i := range cur.Vars {
				v := &cur.Vars[i]
				idx := i
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if v.Name == baseURLKey {
						// Every request URL starts with it, so its name is
						// fixed and it cannot be removed.
						ui.Row(c).Width(170).Height(28).Padding(0, 6).Radius(4).
							Background(bgInput).AlignItems(ui.Center).Children(func() {
							ui.Text(c, v.Name).FontSize(fs(12)).TextColor(textMuted)
						})
					} else {
						ui.TextInputBase(c, &v.Name).Width(170).Height(28).Padding(0, 6).
							Radius(4).Background(bgInput).FontSize(fs(12)).OnChange(func() { _ = a.persist() })
					}
					ui.TextInputBase(c, &v.Value).Grow(1).Height(28).Padding(0, 6).
						Radius(4).Background(bgInput).FontSize(fs(12)).OnChange(func() { _ = a.persist() })
					ui.Checkbox(c, &v.Secret, "").Tooltip("敏感变量只存本地，不同步到 Gitee").
						OnChange(func() { _ = a.persist() })
					if v.Name != baseURLKey && smallButton(c, "删").Clicked() {
						cur.Vars = append(cur.Vars[:idx], cur.Vars[idx+1:]...)
						_ = a.persist()
					}
				})
			}
		})
		ui.Row(c).Children(func() {
			if smallButton(c, "＋ 添加变量").Clicked() {
				cur.Vars = append(cur.Vars, envVar{})
				_ = a.persist()
			}
		})

		ui.Text(c, "环境请求头").FontSize(fs(13)).FontWeight(600)
		ui.Text(c, "对该环境下的所有请求生效，可被文件夹或接口的同名请求头覆盖。").
			FontSize(fs(11)).TextColor(textMuted)
		ui.Column(c).Gap(6).Children(func() {
			for i := range cur.Headers {
				h := &cur.Headers[i]
				idx := i
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Checkbox(c, &h.On, "").OnChange(func() { _ = a.persist() })
					ui.TextInputBase(c, &h.Key).Width(170).Height(28).Padding(0, 6).
						Radius(4).Background(bgInput).FontSize(fs(12)).Placeholder("请求头名称").
						OnChange(func() { _ = a.persist() })
					ui.TextInputBase(c, &h.Value).Grow(1).Height(28).Padding(0, 6).
						Radius(4).Background(bgInput).FontSize(fs(12)).Placeholder("值").
						OnChange(func() { _ = a.persist() })
					if smallButton(c, "删").Clicked() {
						cur.Headers = append(cur.Headers[:idx], cur.Headers[idx+1:]...)
						_ = a.persist()
					}
				})
			}
		})
		ui.Row(c).Children(func() {
			if smallButton(c, "＋ 添加请求头").Clicked() {
				cur.Headers = append(cur.Headers, param{On: true})
				_ = a.persist()
			}
		})
	})
}

// envChip is one environment in the dialog, selecting it on click.
func (a *app) envChip(c *ui.Context, e *environment) {
	active := e.Name == a.currentEnv
	chip := ui.Box(c).Height(28).Padding(0, 12).Radius(14).Justify(ui.Center).
		Border(1, borderColor).Cursor(ui.CursorPointer)
	chip.Children(func() {
		fg := textSecondary
		if active {
			fg = accent
		}
		ui.Text(c, e.Name).FontSize(fs(12)).TextColor(fg)
	})
	if active {
		chip.Background(accentSoft).BorderColor(accent)
	} else if chip.Hovered() {
		chip.Background(bgHover)
	}
	if chip.Clicked() {
		a.currentEnv = e.Name
		_ = a.persist()
	}
}

// newEnvName gives a fresh environment name.
func (a *app) newEnvName() string {
	return fmt.Sprintf("环境%d", len(a.environments)+1)
}

// deleteEnvironment removes an environment by name.
func (a *app) deleteEnvironment(name string) {
	for i := range a.environments {
		if a.environments[i].Name == name {
			a.environments = append(a.environments[:i], a.environments[i+1:]...)
			break
		}
	}
	if a.currentEnv == name {
		a.currentEnv = ""
		if len(a.environments) > 0 {
			a.currentEnv = a.environments[0].Name
		}
	}
	_ = a.persist()
}
