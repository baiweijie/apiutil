package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settingsSnapshot is the state the settings dialog started from, restored
// when the dialog is cancelled.
type settingsSnapshot struct {
	environments []environment
	currentEnv   string
	docService   docServiceConfig
	sync         syncConfig
	fonts        fontsConfig
	autoStart    bool
	creds        credentials
	serviceOn    bool
}

func (a *app) captureSettings() *settingsSnapshot {
	envs := make([]environment, len(a.environments))
	for i, e := range a.environments {
		envs[i] = e
		envs[i].Vars = append([]envVar(nil), e.Vars...)
		envs[i].Headers = append([]param(nil), e.Headers...)
	}
	return &settingsSnapshot{
		environments: envs,
		currentEnv:   a.currentEnv,
		docService:   a.docService,
		sync:         a.sync,
		fonts:        a.fonts,
		autoStart:    a.autoStart,
		creds:        a.creds,
		serviceOn:    a.server != nil,
	}
}

// openSettings shows the dialog on a tab, remembering the state to cancel to.
func (a *app) openSettings(tab int) {
	if !a.settingsOpen {
		a.settingsBackup = a.captureSettings()
		a.fontFields = [4]fontField{}
	}
	a.settingsOpen = true
	a.settingsTab = tab
}

// applySettings saves every setting and closes the dialog.
func (a *app) applySettings(c *ui.Context) {
	if err := saveCredentials(a.creds); err != nil {
		c.Toast("保存凭据失败：" + err.Error())
		return
	}
	if err := a.persist(); err != nil {
		c.Toast("保存设置失败：" + err.Error())
		return
	}
	a.settingsBackup = nil
	a.settingsOpen = false
	c.Toast("设置已保存")
}

// cancelSettings closes the dialog and puts back what it started with.
func (a *app) cancelSettings() {
	b := a.settingsBackup
	a.settingsOpen = false
	a.settingsBackup = nil
	if b == nil {
		return
	}
	autoStart := a.autoStart
	running := a.server != nil
	a.environments = b.environments
	a.currentEnv = b.currentEnv
	a.docService = b.docService
	a.sync = b.sync
	a.fonts = b.fonts
	a.autoStart = b.autoStart
	a.creds = b.creds
	if autoStart != b.autoStart {
		_ = mygo.App.SetOpenAtLogin(b.autoStart)
	}
	if running != b.serviceOn {
		_ = a.setDocService(b.serviceOn)
		a.docService = b.docService
	}
	_ = saveCredentials(a.creds)
	_ = a.persist()
}

// settingsDialog is the global settings page: general, sync, online docs,
// MCP and environments.
func (a *app) settingsDialog(c *ui.Context) {
	if !a.settingsOpen {
		return
	}
	a.useFont(a.fonts.UI)
	ui.DialogBase(c, &a.settingsOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.35))
		panel.Width(780).Height(560).Radius(12).Background(bgCard).Border(1, borderColor)
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Height(46).Padding(4, 12, 4, 16).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
				ui.Text(c, "全局设置").FontSize(fs(14)).FontWeight(600)
				ui.Spacer(c)
				if iconButton(c, iconX, 14, "关闭设置").Clicked() {
					a.cancelSettings()
				}
			})
			ui.Row(c).Grow(1).Children(func() {
				ui.Column(c).Width(150).FillHeight().Padding(12, 10).Gap(4).
					Background(bgInput).Children(func() {
					for i, label := range []string{"通用", "同步", "在线文档", "MCP", "环境"} {
						if settingsNav(c, label, a.settingsTab == i).Clicked() {
							a.settingsTab = i
						}
					}
				})
				ui.Scroll(c).Grow(1).FillHeight().Padding(20).Children(func() {
					switch a.settingsTab {
					case 0:
						a.settingsGeneral(c)
					case 1:
						a.syncSettings(c)
					case 2:
						a.settingsDocs(c)
					case 3:
						a.settingsMCP(c)
					case 4:
						a.envSettings(c)
					}
				})
			})
			ui.Row(c).Height(54).Padding(4, 16).Gap(8).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(borderSoft).Children(func() {
				ui.Spacer(c)
				cancel := ui.ButtonBase(c).Height(30).Padding(0, 16).Radius(6).
					Background(bgCard).Border(1, borderColor).Cursor(ui.CursorPointer)
				cancel.Children(func() {
					ui.Text(c, "取消").FontSize(fs(12)).TextColor(textSecondary)
				})
				if cancel.Hovered() {
					cancel.Background(bgHover)
				}
				if cancel.Clicked() {
					a.cancelSettings()
				}
				apply := ui.ButtonBase(c).Height(30).Padding(0, 18).Radius(6).
					Background(accent).Cursor(ui.CursorPointer)
				apply.Children(func() {
					ui.Text(c, "应用").FontSize(fs(12)).FontWeight(600).TextColor(white)
				})
				if apply.Hovered() {
					apply.Background(accentHover)
				}
				if apply.Clicked() {
					a.applySettings(c)
				}
			})
		})
	})
	// The backdrop and Escape close the dialog directly; treat them as cancel.
	if !a.settingsOpen {
		a.cancelSettings()
	}
}

func settingsNav(c *ui.Context, label string, active bool) ui.Element {
	e := ui.Box(c).Height(34).Padding(0, 10).Radius(6).Justify(ui.Center).
		Cursor(ui.CursorPointer)
	e.Children(func() {
		fg := textSecondary
		if active {
			fg = accent
		}
		ui.Text(c, label).FontSize(fs(13)).TextColor(fg)
	})
	if active {
		e.Background(accentSoft)
	} else if e.Hovered() {
		e.Background(bgHover)
	}
	return e
}

// fontSettingRow is one region's font family and size in the settings page.
func fontSettingRow(c *ui.Context, a *app, idx int, label string, f *regionFont, key string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(fs(12)).TextColor(textSecondary).Width(64)
		fontFamilySelect(c, a, idx, f, key)
		fontSizeSelect(c, f, key)
	})
}

// fontFamilySelect chooses a region's font family: a field to type in,
// which filters the families as it goes, fuzzy, with the system's font
// first.
func fontFamilySelect(c *ui.Context, a *app, idx int, f *regionFont, key string) {
	q := &a.fontFields[idx]
	if !q.open {
		q.text = familyLabel(f.Family)
	}
	wasOpen := q.open
	cb := ui.ComboboxBase(c.Key(key+"-family"), &q.text)
	cb.Input.Grow(1).Height(30).Padding(0, 8).Radius(4).FontSize(fs(12)).
		Background(bgInput).Border(1, borderColor).Placeholder("输入字体名搜索")
	// A click showing every family selects the name, so the next keystroke
	// replaces it and filters instead of appending to it.
	if cb.Input.Clicked() && !wasOpen && cb.Open() && !cb.Filtering() {
		cb.Input.SetTextSelection(0, len([]rune(q.text)))
	}
	shown := a.fontFamilies()
	if cb.Filtering() {
		shown = fontMatches(shown, q.text)
	}
	cb.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Background(bgCard).Border(1, borderColor).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.08))
		if len(shown) == 0 {
			ui.Text(c, "没有匹配的字体").FontSize(fs(11)).TextColor(textMuted).Padding(6, 8)
			return
		}
		ui.Scroll(c).MaxHeight(360).Children(func() {
			for _, name := range shown {
				item := cb.Item(name).Height(26).Padding(0, 8).Radius(4).AlignItems(ui.Center)
				if item.Highlighted() || name == f.Family {
					item.Background(bgHover)
				}
				item.Children(func() {
					ui.Text(c, familyLabel(name)).FontSize(fs(11)).TextColor(textPrimary).Grow(1)
				})
			}
		})
	})
	if name, ok := cb.Chosen(); ok {
		f.Family = name
		q.text = familyLabel(name)
		cb.Input.SetTextSelection(0, len([]rune(q.text)))
	}
	q.open = cb.Open()
	if !q.open {
		q.text = familyLabel(f.Family)
	}
}

// fontSizeSelect chooses a region's size, in the steps of fontSizes.
func fontSizeSelect(c *ui.Context, f *regionFont, key string) {
	sel := ui.SelectBase(c.Key(key+"-size"), &f.Size)
	sel.Trigger.Width(128).Height(30).Padding(0, 8).Radius(4).Gap(6).
		AlignItems(ui.Center).Background(bgInput).Border(1, borderColor).
		Cursor(ui.CursorPointer)
	sel.Trigger.Children(func() {
		ui.Text(c, sizeLabel(f.Size)).FontSize(fs(12)).TextColor(textPrimary).
			Grow(1).SingleLine()
		ui.Icon(c, iconChevron).Size(10, 10).TextColor(textMuted)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Background(bgCard).Border(1, borderColor).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.08))
		for _, size := range fontSizes {
			item := sel.Item(size).Height(26).Padding(0, 8).Radius(4).AlignItems(ui.Center)
			if item.Highlighted() || size == f.Size {
				item.Background(bgHover)
			}
			item.Children(func() {
				ui.Text(c, sizeLabel(size)).FontSize(fs(11)).TextColor(textPrimary).Grow(1)
			})
		}
	})
}

// settingsGeneral holds startup and common switches.
func (a *app) settingsGeneral(c *ui.Context) {
	ui.Column(c).Gap(14).Children(func() {
		ui.Text(c, "通用").FontSize(fs(16)).FontWeight(600)
		if ui.Checkbox(c, &a.autoStart, "开机自启动（登录 Windows 时启动 ApiUtil）").Changed() {
			if err := mygo.App.SetOpenAtLogin(a.autoStart); err != nil {
				c.Toast("设置开机自启动失败：" + err.Error())
			} else {
				c.Toast("已保存")
			}
		}
		ui.Checkbox(c, &a.docService.Enabled, "启动应用时自动启动在线文档与 MCP 服务").
			OnChange(func() {
				if err := a.setDocService(a.docService.Enabled); err != nil {
					a.docService.Enabled = !a.docService.Enabled
					c.Toast(err.Error())
				}
			})
		ui.Text(c, "窗口关闭后常驻右下角托盘，双击托盘图标可重新打开主界面。").
			FontSize(fs(12)).TextColor(textMuted)
		ui.Text(c, "字体").FontSize(fs(16)).FontWeight(600)
		ui.Text(c, "每个区域可以单独选择字体与字号；字号以界面默认 13 为基准缩放该区域的文字。").
			FontSize(fs(11)).TextColor(textMuted)
		fontSettingRow(c, a, 0, "接口树", &a.fonts.Tree, "font-tree")
		fontSettingRow(c, a, 1, "请求区", &a.fonts.Request, "font-request")
		fontSettingRow(c, a, 2, "响应区", &a.fonts.Response, "font-response")
		fontSettingRow(c, a, 3, "界面", &a.fonts.UI, "font-ui")
	})
}

// settingsDocs shows the online document service and its links.
func (a *app) settingsDocs(c *ui.Context) {
	ui.Column(c).Gap(12).Children(func() {
		ui.Text(c, "在线文档").FontSize(fs(16)).FontWeight(600)
		status := "未启动"
		label := "启动服务"
		if a.server != nil {
			status, label = "运行中", "停止服务"
		}
		ui.Text(c, "状态："+status).FontSize(fs(12)).TextColor(textSecondary)
		ui.Row(c).Gap(8).Children(func() {
			if smallButton(c, label).Clicked() {
				if err := a.setDocService(a.server == nil); err != nil {
					c.Toast(err.Error())
				}
			}
			if smallButton(c, "复制本项目 MCP 地址").Clicked() {
				a.copyMCPURL(c)
			}
			if smallButton(c, "复制本项目在线文档地址").Clicked() {
				a.shareLink(c, nil)
			}
		})
		ui.Text(c, "监听地址：0.0.0.0（允许局域网访问）").FontSize(fs(12)).TextColor(textMuted)
		if a.server == nil {
			ui.Text(c, "服务未启动，下面的链接暂时不可访问；点「启动服务」后即可使用。").
				FontSize(fs(11)).TextColor(orange)
		}
		ui.Text(c, "接口文档索引（浏览器查看）：").FontSize(fs(12)).TextColor(textSecondary)
		linkRow(c, a.lanBaseURL()+a.docBasePath())
		ui.Text(c, "接口文档 API 列表：").FontSize(fs(12)).TextColor(textSecondary)
		linkRow(c, a.docsAPIURL())
		ui.Text(c, "地址路径使用项目名称的汉语拼音（/p/<拼音>/docs、/p/<拼音>/api/documents）；换成其他项目的拼音即可查看对应项目的文档。").
			FontSize(fs(11)).TextColor(textMuted)
		ui.Text(c, "只读令牌（可选，留空则不校验）").FontSize(fs(12)).TextColor(textSecondary)
		ui.TextInputBase(c, &a.creds.DocToken).Grow(1).Height(30).Padding(0, 8).
			Radius(4).Background(bgInput).Border(1, borderColor).FontSize(fs(12))
		ui.Row(c).Children(func() {
			if smallButton(c, "保存令牌").Clicked() {
				_ = saveCredentials(a.creds)
				c.Toast("已保存")
			}
		})
	})
}

// settingsMCP shows the MCP endpoint for AI tools.
func (a *app) settingsMCP(c *ui.Context) {
	ui.Column(c).Gap(12).Children(func() {
		ui.Text(c, "MCP（AI 工具操作接口）").FontSize(fs(16)).FontWeight(600)
		ui.Text(c, "MCP 地址（局域网内其他机器的 AI 工具也能访问）：").FontSize(fs(12)).TextColor(textSecondary)
		linkRow(c, a.mcpURL())
		ui.Text(c, "地址路径使用项目名称的汉语拼音（/p/<拼音>/mcp）；换成其他项目的拼音即可让 AI 工具操作对应项目，无需切换当前项目。").
			FontSize(fs(11)).TextColor(textMuted)
		if a.creds.DocToken == "" {
			ui.Text(c, "未设置令牌：局域网内任何人都能通过 MCP 读写接口和文件夹，建议在「在线文档」页设置令牌。").
				FontSize(fs(11)).TextColor(orange)
		} else {
			ui.Text(c, "已设置令牌：AI 工具需带 Authorization: Bearer <令牌> 或 ?token=<令牌>。").
				FontSize(fs(11)).TextColor(textMuted)
		}
		ui.Text(c, "支持工具：list_interfaces、get_interface、create_interface、update_interface、delete_interface、search_interfaces；list_folders、create_folder、update_folder、delete_folder；list_environments、create_environment、update_environment、delete_environment、set_current_environment").
			FontSize(fs(12)).TextColor(textMuted)
		ui.Text(c, "AI 工具通过项目路径在后台读写对应项目的文件，不依赖当前打开的项目；若修改的是当前项目，界面会自动刷新。接口文档随参数自动生成。接口工具支持设置 Query 参数及其说明，以及响应示例（状态与响应体）。").FontSize(fs(12)).TextColor(textMuted)
	})
}

// linkRow shows a URL with copy and open actions.
func linkRow(c *ui.Context, url string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, url).Font(mono()).FontSize(fs(12)).TextColor(blue).Selectable().Grow(1)
		if smallButton(c, "复制").Clicked() {
			c.WriteClipboard(url)
			c.Toast("已复制链接")
		}
		if smallButton(c, "打开").Clicked() {
			c.OpenURL(url)
		}
	})
}

// folderHeadersDialog edits the headers a folder gives its descendants.
func (a *app) folderHeadersDialog(c *ui.Context) {
	if a.folderHeaderEdit == nil || !a.folderHeadersOpen {
		return
	}
	a.useFont(a.fonts.UI)
	it := a.folderHeaderEdit
	ui.DialogBase(c, &a.folderHeadersOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.35))
		panel.Width(620).Height(460).Radius(12).Background(bgCard).Border(1, borderColor)
		ui.Column(c).FillHeight().Padding(20).Gap(12).Children(func() {
			ui.Text(c, "文件夹请求头："+it.Name).FontSize(fs(15)).FontWeight(600)
			ui.Text(c, "这些请求头对该文件夹及其子文件夹中的所有接口生效；接口自己的同名请求头会覆盖它们。").
				FontSize(fs(11)).TextColor(textMuted)
			a.paramTable(c, &it.Headers, "请求头", "值", nil, false)
			ui.Row(c).Justify(ui.End).Children(func() {
				if smallButton(c, "完成").Clicked() {
					a.folderHeadersOpen = false
				}
			})
		})
	})
	// Closing by the backdrop or Escape saves too and forgets the folder.
	if !a.folderHeadersOpen {
		a.folderHeaderEdit = nil
		_ = a.persist()
	}
}
