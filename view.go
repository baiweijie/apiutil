package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// view builds the whole window from the app's state: the top bar, the tree
// of the project on the left and the request workspace.
func (a *app) view(c *ui.Context) {
	// The window's own text is the interface font; the tree, the request
	// and the response each start their own region below.
	a.useFont(a.fonts.UI)
	a.theme.Font = a.fonts.UI.Family
	a.theme.FontSize = fontSizeOf(a.fonts.UI)
	c.SetTheme(a.theme)
	if c.Shortcut(ui.Cmd, ui.KeyEnter) {
		a.send()
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) {
		a.save(c)
	}
	if c.Shortcut(ui.Cmd, ui.KeyT) {
		a.newRequest(c)
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.searchFocus.Focus(c)
	}
	if a.sel != nil {
		if c.Shortcut(0, ui.KeyF2) {
			a.startRename(a.sel)
		}
		if c.Shortcut(0, ui.KeyDelete) {
			a.askDelete(a.sel)
		}
	}
	ui.Column(c).Fill().Children(func() {
		a.topBar(c)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c)
			a.workspace(c)
		})
	})
	if a.menuPending != nil {
		fn := a.menuPending
		a.menuPending = nil
		fn()
	}
	a.confirmDialog(c)
	a.projectDialog(c)
	a.settingsDialog(c)
	a.folderHeadersDialog(c)
}

// topBar is the window's header: the project switcher, sharing and service
// actions.
func (a *app) topBar(c *ui.Context) {
	ui.Row(c).Height(52).Padding(0, 14).Gap(8).AlignItems(ui.Center).
		Background(bgCard).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		a.projectSwitcher(c)

		share := ui.ButtonBase(c).Height(32).Padding(0, 12).Gap(5).Radius(6).
			Background(bgCard).Border(1, borderColor).Cursor(ui.CursorPointer)
		share.Children(func() {
			ui.Icon(c, iconShare).Size(14, 14).TextColor(textSecondary)
			ui.Text(c, "分享").FontSize(fs(13)).TextColor(textSecondary)
		})
		if share.Hovered() {
			share.Background(bgHover)
		}
		if share.Clicked() {
			a.shareLink(c, nil) // every interface document, through the index page
		}
		if smallButton(c, "分享 MCP 地址").Clicked() {
			a.copyMCPURL(c)
		}

		if smallButton(c, "同步").Clicked() {
			a.startSync()
			c.Toast("同步：" + a.syncStatus)
		}
		if smallButton(c, "设置").Clicked() {
			a.openSettings(0)
		}
		label := "启动文档服务"
		if a.server != nil {
			label = "停止文档服务"
		}
		if smallButton(c, label).Clicked() {
			if err := a.setDocService(a.server == nil); err != nil {
				c.Toast("文档服务：" + err.Error())
			} else if a.server != nil {
				c.Toast("文档服务已启动：" + a.docServiceAddr())
			} else {
				c.Toast("文档服务已停止")
			}
		}

		ui.Spacer(c)
	})
}

// methodFilters are the choices of the method filter above the tree.
var methodFilters = append([]string{"全部"}, methods...)

// sidebar is the project tree: its search, the folders and requests, and
// the button that adds one.
func (a *app) sidebar(c *ui.Context) {
	a.useFont(a.fonts.Tree)
	ui.Column(c).Width(274).Background(bgCard).BorderWidth(0, 0, 0, 1).
		BorderColor(borderSoft).Font(fontFamily).FontSize(fontSizeOf(a.fonts.Tree)).Children(func() {
		a.sidebarSearch(c)
		a.sidebarHeader(c)
		scroll := ui.Scroll(c).Grow(1).Padding(0, 6).ContextMenu(a.blankMenu(c))
		if id, ok := ui.Drop[string](scroll); ok {
			a.deferMenu(func() { a.moveItem(findItem(a.roots, id), nil) })
		}
		scroll.Children(func() {
			ui.Column(c).Children(func() {
				if !a.anyVisible() {
					ui.Text(c, "没有匹配的接口").FontSize(fs(12)).TextColor(textMuted).
						Padding(10, 8)
					return
				}
				a.treeRows(c, a.roots, 0)
			})
		})
	})
}

// sidebarSearch holds the search field and the method filter.
func (a *app) sidebarSearch(c *ui.Context) {
	ui.Row(c).Padding(10, 10).Gap(8).AlignItems(ui.Center).Children(func() {
		bar := ui.Row(c).Grow(1).Height(fs(32)).Radius(6).Background(bgInput).
			Border(1, borderColor).Clip().AlignItems(ui.Center).Padding(0, 8).Gap(4)
		bar.Children(func() {
			ui.Icon(c, iconSearch).Size(fs(13), fs(13)).TextColor(textMuted)
			ui.TextInputBase(c.Key("tree-search"), &a.search).Bind(&a.searchFocus).
				Grow(1).Height(fs(30)).FontSize(fs(12)).Placeholder("关键字/URL")
			ui.Box(c).Width(1).Height(16).Background(borderColor)
			a.filterSelect(c)
		})
		plus := ui.Box(c).Size(fs(32), fs(32)).Radius(6).Background(accent).
			Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		plus.Children(func() {
			ui.Icon(c, iconPlus).Size(fs(16), fs(16)).TextColor(white)
		})
		if plus.Hovered() {
			plus.Background(accentHover)
		}
		plus.Menu(func(m *ui.Menu) {
			if m.Item("新建接口").Chosen() {
				a.deferMenu(func() { a.newRequest(c) })
			}
			if m.Item("新建文件夹").Chosen() {
				a.deferMenu(func() {
					it := a.addFolderTo(nil)
					a.startRename(it)
				})
			}
		})
	})
}

func (a *app) filterSelect(c *ui.Context) {
	sel := ui.SelectBase(c.Key("tree-filter"), &a.methodFilter)
	sel.Trigger.Width(fs(64)).Height(fs(30)).Gap(2).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Padding(0, 2)
	sel.Trigger.Children(func() {
		ui.Text(c, a.methodFilter).FontSize(fs(11)).TextColor(textSecondary).SingleLine()
		ui.Icon(c, iconChevron).Size(10, 10).TextColor(textMuted)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Background(bgCard).Border(1, borderColor).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.08))
		for _, f := range methodFilters {
			item := sel.Item(f).Height(28).Padding(0, 10).Radius(4)
			if item.Highlighted() {
				item.Background(bgHover)
			}
			item.Children(func() {
				ui.Text(c, f).FontSize(fs(12)).TextColor(textSecondary)
			})
		}
	})
}

// sidebarHeader names the tree, collapses it and refreshes it.
func (a *app) sidebarHeader(c *ui.Context) {
	anyClosed := false
	walkFolders(a.roots, func(it *item) {
		if !it.Open {
			anyClosed = true
		}
	})
	ui.Row(c).Height(fs(32)).Padding(0, 12).Gap(2).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "全部接口").FontSize(fs(12)).FontWeight(600).TextColor(textPrimary)
		ui.Spacer(c)
		if iconButton(c, iconRefresh, 12, "刷新").Clicked() {
			a.refreshFromDisk(c)
		}
		toggle := iconButton(c, iconChevronsDown, 12, "")
		if toggle.Clicked() {
			walkFolders(a.roots, func(it *item) { it.Open = anyClosed })
		}
	})
}

func walkFolders(items []*item, fn func(*item)) {
	for _, it := range items {
		if it.Folder {
			fn(it)
			walkFolders(it.Kids, fn)
		}
	}
}

// refreshFromDisk reloads the open project's file, keeping its saved
// selection. Unsaved edits ask first, since reloading drops them.
func (a *app) refreshFromDisk(c *ui.Context) {
	reload := func() {
		w, err := a.loadCurrentProject()
		if err != nil {
			c.Toast("没有可重新加载的本地项目文件")
			return
		}
		a.roots = w.Roots
		if len(a.roots) == 0 {
			a.roots = sampleTree()
		}
		if len(w.Environments) > 0 {
			a.environments = w.Environments
		} else {
			a.environments = defaultEnvironments()
		}
		a.currentEnv = w.CurrentEnv
		if a.currentEnvironment() == nil {
			a.currentEnv = a.environments[0].Name
		}
		ensureIDs(a, a.roots)
		a.renaming = nil
		a.search, a.methodFilter = "", "全部"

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
		c.Toast("已重新加载本地工作区")
	}
	if a.dirty() {
		a.confirmTitle = "重新加载工作区"
		a.confirmText = "当前有未保存的修改，重新加载会丢弃它们。确定继续吗？"
		a.confirmRun = reload
		a.confirmOpen = true
		return
	}
	reload()
}

// treeRows builds the items visible in the tree, the children of open
// folders under them.
func (a *app) treeRows(c *ui.Context, items []*item, depth int) {
	for _, it := range items {
		if !a.match(it) {
			continue
		}
		a.treeRow(c, it, depth)
		if it.Folder && it.Open {
			a.treeRows(c, it.Kids, depth+1)
		}
	}
}

func (a *app) treeRow(c *ui.Context, it *item, depth int) {
	selected := it == a.sel
	fg := textPrimary
	if selected {
		fg = accent
	}
	row := ui.Row(c).Height(fs(30)).PaddingLeft(float32(6 + depth*14)).PaddingRight(8).
		Gap(6).AlignItems(ui.Center).Radius(4).Cursor(ui.CursorPointer)
	if selected {
		row.Background(accentSoft)
	} else if row.Hovered() {
		row.Background(bgHover)
	}
	row.Children(func() {
		if it.Folder {
			chev := iconChevron
			if !it.Open {
				chev = iconChevronRight
			}
			ui.Icon(c, chev).Size(fs(12), fs(12)).TextColor(textMuted)
			ui.Icon(c, iconFolder).Size(fs(14), fs(14)).TextColor(ui.Hex("#F2B34C"))
		} else {
			ui.Box(c).Width(fs(12))
		}
		switch {
		case it.Folder:
			// the folder icon is the marker
		default:
			m := it.Req.method
			if selected {
				m = a.method
			}
			ui.Text(c, m).FontSize(fs(9)).FontWeight(700).TextColor(methodColor(m)).
				SingleLine().Width(fs(32)).TextAlign(ui.End)
		}
		name := it.Name
		if it.Req != nil {
			name = it.Req.name
			if selected {
				name = a.name
			}
		}
		if a.renaming == it {
			in := ui.TextInputBase(c.Key("rename"), &a.renameText).Width(150).Height(fs(24)).
				FontSize(fs(12)).Padding(0, 4).AutoFocus()
			if in.Submitted() {
				a.commitRename()
			}
			if c.Shortcut(0, ui.KeyEscape) {
				a.cancelRename()
			}
		} else {
			ui.Text(c, name).FontSize(fs(12)).SingleLine().Grow(1).TextColor(fg)
		}
		if it.Folder {
			ui.Textf(c, "(%d)", it.count()).FontSize(fs(10)).TextColor(textMuted)
		}
	})
	row.ContextMenu(a.itemMenu(c, it))
	// Rows drag to reorder or to change folder; dropping on a folder puts the
	// item inside it, on a request it lands before or after it.
	row.Drag(it.ID)
	if id, ok := ui.Drop[string](row); ok {
		after := true
		if _, y, ok := row.PointerPosition(); ok {
			after = y > 15
		}
		a.deferMenu(func() { a.dropOnRow(it, id, after) })
	}
	if _, over := ui.DragOver[string](row); over {
		row.BorderWidth(0, 0, 2, 0).BorderColor(accent)
	}
	if row.Clicked() {
		a.activate(it)
	}
}

// match says whether the search and the method filter show the item.
func (a *app) match(it *item) bool {
	q := strings.ToLower(strings.TrimSpace(a.search))
	f := a.methodFilter
	if it.Folder {
		for _, k := range it.Kids {
			if a.match(k) {
				return true
			}
		}
		return q == "" && f == "全部"
	}
	if it.Req == nil {
		return false
	}
	if f != "全部" && it.Req.method != f {
		return false
	}
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(it.Req.name), q) ||
		strings.Contains(strings.ToLower(it.Req.url), q)
}

func (a *app) anyVisible() bool {
	for _, it := range a.roots {
		if a.match(it) {
			return true
		}
	}
	return false
}

// workspace is the request editor over the response viewer, with the tab of
// the open request above them.
func (a *app) workspace(c *ui.Context) {
	a.useFont(a.fonts.Request)
	ui.Column(c).Grow(1).Padding(0, 8, 8, 8).Font(fontFamily).FontSize(fontSizeOf(a.fonts.Request)).
		Children(func() {
			a.tabStrip(c)
			ui.SplitVerticalPercent(c, &a.splitPercent, func() { a.editor(c) }, func() { a.response(c) }).
				Grow(1).SplitGap(8).SplitReset(58)
		})
}

// tabStrip shows the open request's tab and the environment.
func (a *app) tabStrip(c *ui.Context) {
	ui.Row(c).Height(38).Gap(2).AlignItems(ui.End).Children(func() {
		tab := ui.Row(c).Height(38).Padding(0, 10).Gap(8).AlignItems(ui.Center).
			Radius(8, 8, 0, 0).Background(bgCard).
			BorderWidth(1, 1, 0, 1).BorderColor(borderColor)
		tab.Children(func() {
			ui.Text(c, a.method).FontSize(fs(11)).FontWeight(700).TextColor(methodColor(a.method))
			ui.TextInputBase(c.Key("tab-name"), &a.name).Width(132).Height(24).
				FontSize(fs(13)).Padding(0, 4).Placeholder("未命名接口").
				Tooltip("重命名接口")
			if a.dirty() {
				ui.Box(c).Size(6, 6).Radius(3).Background(red)
			}
			close := ui.Box(c).Size(16, 16).Radius(4).Justify(ui.Center).AlignItems(ui.Center)
			close.Children(func() {
				ui.Icon(c, iconX).Size(11, 11).TextColor(textMuted)
			})
			if close.Hovered() {
				close.Background(bgHover)
			}
			if close.Clicked() {
				a.closeTab()
			}
		})
		if tab.Hovered() {
			tab.Background(ui.Hex("#FCFCFD"))
		}

		if iconButton(c, iconPlus, 14, "新标签页").Clicked() {
			a.newRequest(c)
		}
		ui.Spacer(c)

		env := ui.Row(c).Height(28).Padding(0, 10).Gap(5).Radius(14).
			Background(bgCard).Border(1, borderColor).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).Children(func() {
			ui.Icon(c, iconGlobe).Size(12, 12).TextColor(textSecondary)
			ui.Text(c, a.currentEnv).FontSize(fs(12)).TextColor(textSecondary)
			ui.Icon(c, iconChevron).Size(11, 11).TextColor(textMuted)
		})
		env.Menu(func(m *ui.Menu) {
			for i := range a.environments {
				e := a.environments[i]
				label := e.Name
				if v := baseURLVar(&e); v != nil {
					if base := strings.TrimRight(strings.TrimSpace(v.Value), "/"); base != "" {
						label += "  " + base
					}
				}
				if m.Item(label).Checked(e.Name == a.currentEnv).Chosen() {
					a.currentEnv = e.Name
					_ = a.persist()
				}
			}
			m.Separator()
			if m.Item("管理环境…").Chosen() {
				a.deferMenu(func() { a.openSettings(4) })
			}
		})
	})
}

// editor is the request card: its URL bar, the parameter tabs and the pane
// of the tab chosen.
func (a *app) editor(c *ui.Context) {
	ui.Column(c).Fill().Background(bgCard).Radius(8).Clip().
		BorderWidth(0, 1, 1, 1).BorderColor(borderColor).Children(func() {
		a.urlBar(c)
		a.reqTabs(c)
		a.reqPane(c)
	})
}

// urlBar holds the method, the URL, the protocol and the two actions.
func (a *app) urlBar(c *ui.Context) {
	ui.Row(c).Height(56).Padding(10, 12).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		ui.Row(c).Grow(1).Height(36).AlignItems(ui.Center).Radius(4).
			Border(1, borderColor).Background(bgInput).Clip().Children(func() {
			a.methodSelect(c)
			if base := a.baseURL(); base != "" {
				// The environment's prefix: shown for reference, not typed.
				ui.Row(c).Height(36).Padding(0, 10).AlignItems(ui.Center).
					Background(bgHover).Children(func() {
					ui.Text(c, base).FontSize(fs(13)).TextColor(textMuted)
				})
				ui.Box(c).Width(1).Height(18).Background(borderColor)
			}
			input := ui.TextInputBase(c.Key("url"), &a.rawURL).Grow(1).Height(36).
				Padding(0, 10).FontSize(fs(13)).Placeholder("请输入 URL")
			if input.Changed() {
				a.syncQueryFromURL()
			}
			if input.Submitted() {
				a.send()
			}
			ui.Box(c).Width(1).Height(18).Background(borderColor)
			a.protoSelect(c)
		})

		send := ui.ButtonBase(c).Height(36).Padding(0, 24).Radius(4).Background(accent).
			Cursor(ui.CursorPointer)
		if a.sending {
			send.Background(red)
		}
		send.Children(func() {
			label := "发送"
			if a.sending {
				label = "停止"
			}
			ui.Text(c, label).FontSize(fs(13)).FontWeight(600).TextColor(white)
		})
		if send.Hovered() && !a.sending {
			send.Background(accentHover)
		}
		if send.Clicked() {
			if a.sending {
				a.stop()
			} else {
				a.send()
			}
		}

		ui.Row(c).Height(36).Radius(4).Background(bgCard).Border(1, borderColor).
			Clip().Children(func() {
			saveBtn := ui.Box(c).Height(36).Padding(0, 14).Justify(ui.Center).
				Cursor(ui.CursorPointer).Children(func() {
				ui.Text(c, "保存").FontSize(fs(13)).TextColor(textPrimary)
			})
			if saveBtn.Hovered() {
				saveBtn.Background(bgHover)
			}
			if saveBtn.Clicked() {
				a.save(c)
			}
			ui.Box(c).Width(1).Height(24).Background(borderColor)
			arrow := ui.Box(c).Width(28).Height(36).Justify(ui.Center).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Children(func() {
				ui.Icon(c, iconChevron).Size(12, 12).TextColor(textSecondary)
			})
			if arrow.Hovered() {
				arrow.Background(bgHover)
			}
			if arrow.Clicked() {
				a.save(c)
			}
		})
	})
}

func (a *app) methodSelect(c *ui.Context) {
	sel := ui.SelectBase(c.Key("method"), &a.method)
	fg := methodColor(a.method)
	sel.Trigger.Width(96).Height(36).Padding(0, 10).Gap(4).AlignItems(ui.Center).
		Background(methodTint(a.method)).BorderWidth(0, 1, 0, 0).BorderColor(borderColor).
		Cursor(ui.CursorPointer)
	sel.Trigger.Children(func() {
		ui.Text(c, a.method).FontSize(fs(13)).FontWeight(700).TextColor(fg)
		ui.Spacer(c)
		ui.Icon(c, iconChevron).Size(12, 12).TextColor(fg)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Background(bgCard).Border(1, borderColor).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.08))
		for _, m := range methods {
			item := sel.Item(m).Height(30).Padding(0, 10).Radius(4).Gap(6).
				AlignItems(ui.Center).Justify(ui.Center)
			if item.Highlighted() {
				item.Background(bgHover)
			}
			item.Children(func() {
				ui.Text(c, m).FontSize(fs(13)).FontWeight(600).TextColor(methodColor(m)).Grow(1)
			})
		}
	})
}

// protoSelect shows the protocol the request actually used, read-only.
func (a *app) protoSelect(c *ui.Context) {
	text := a.proto
	if text == "" {
		text = "HTTP/1.1"
	}
	ui.Box(c).Width(96).Height(36).Padding(0, 10).Justify(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(fs(12)).TextColor(textSecondary)
	})
}

func (a *app) reqTabs(c *ui.Context) {
	labels := []string{"Header", "Query", "Path", "Body"}
	if a.reqTab >= len(labels) {
		a.reqTab = 0
	}
	ui.Row(c).Height(40).Padding(0, 12).Gap(24).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		for i, label := range labels {
			if underlineTab(c.Key("req-"+label), label, a.reqTab == i, 13, 40).Clicked() {
				a.reqTab = i
			}
		}
	})
}

func (a *app) reqPane(c *ui.Context) {
	switch a.reqTab {
	case 0:
		a.paramTable(c, &a.headers, "参数名", "参数值", nil, false)
	case 1:
		a.paramTable(c, &a.query, "参数名", "参数值", a.syncURLFromQuery, false)
	case 2:
		ui.Column(c).Grow(1).Children(func() {
			a.pathHint(c)
			a.paramTable(c, &a.path, "参数名", "参数值", nil, false)
		})
	case 3:
		a.bodyPane(c)
	}
}

// pathHint says how the path parameters are used.
func (a *app) pathHint(c *ui.Context) {
	ui.Row(c).Padding(8, 12).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		ui.Icon(c, iconAlert).Size(12, 12).TextColor(textMuted)
		ui.Text(c, "路径参数把 URL 中的 :name 或 {name} 替换成参数值，例如 /users/:id").
			FontSize(fs(11)).TextColor(textMuted).Grow(1)
	})
}

// paramTable edits the parameters of the request: their check boxes, names,
// values and descriptions. changed, when set, runs after an edit that alters
// what the table holds. files adds a type column and a file picker, for
// form-data.
func (a *app) paramTable(c *ui.Context, list *[]param, keyTitle, valueTitle string, changed func(), files bool) {
	rows := *list
	all := len(rows) > 0
	for _, p := range rows {
		if !p.On {
			all = false
		}
	}
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Height(34).Padding(0, 12).AlignItems(ui.Center).
			Background(bgHeader).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			ui.Box(c).Width(32).Children(func() {
				if ui.Checkbox(c, &all, "").Changed() {
					for i := range *list {
						(*list)[i].On = all
					}
					if changed != nil {
						changed()
					}
				}
			})
			ui.Text(c, keyTitle).FontSize(fs(12)).TextColor(textMuted).Grow(1).PaddingLeft(8)
			if files {
				ui.Text(c, "类型").FontSize(fs(12)).TextColor(textMuted).Width(80).PaddingLeft(8)
			}
			ui.Text(c, valueTitle).FontSize(fs(12)).TextColor(textMuted).Grow(1).PaddingLeft(8)
			ui.Text(c, "描述").FontSize(fs(12)).TextColor(textMuted).Grow(1).PaddingLeft(8)
			ui.Box(c).Width(44)
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Children(func() {
				for i := range rows {
					a.paramRow(c, list, i, changed, files)
				}
				add := ui.Row(c).Height(36).Padding(0, 12).Gap(6).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Children(func() {
					ui.Icon(c, iconPlus).Size(12, 12).TextColor(accent)
					ui.Text(c, "添加参数").FontSize(fs(12)).TextColor(accent)
				})
				if add.Hovered() {
					add.Background(bgHover)
				}
				add.OnClick(func() {
					*list = append(*list, param{On: true})
					if changed != nil {
						changed()
					}
				})
			})
		})
	})
}

func (a *app) paramRow(c *ui.Context, list *[]param, i int, changed func(), files bool) {
	rows := *list
	p := &rows[i]
	ui.Row(c).Height(38).Padding(0, 12).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		ui.Box(c).Width(32).Children(func() {
			if ui.Checkbox(c, &p.On, "").Changed() && changed != nil {
				changed()
			}
		})
		key := ui.TextInputBase(c, &p.Key).Grow(1).Height(34).Padding(0, 8).FontSize(fs(13)).
			Placeholder("参数名")
		if key.Changed() && changed != nil {
			changed()
		}
		if files {
			formTypeSelect(c, p, fmt.Sprintf("form-type-%d", i))
		}
		if files && p.Type == "file" {
			ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
				name := "未选择文件"
				if p.File != "" {
					name = filepath.Base(p.File)
				}
				ui.Text(c, name).FontSize(fs(12)).TextColor(textSecondary).Grow(1).SingleLine()
				if smallButton(c, "选择文件").Clicked() {
					a.pickFormFile(p)
				}
			})
		} else {
			value := ui.TextInputBase(c, &p.Value).Grow(1).Height(34).Padding(0, 8).FontSize(fs(13)).
				Placeholder("参数值")
			if value.Changed() && changed != nil {
				changed()
			}
		}
		ui.TextInputBase(c, &p.Desc).Grow(1).Height(34).Padding(0, 8).FontSize(fs(13)).
			Placeholder("描述")

		del := ui.Box(c).Width(44).Height(34).Radius(4).Justify(ui.Center).
			AlignItems(ui.Center).Cursor(ui.CursorPointer)
		del.Children(func() {
			ui.Icon(c, iconTrash).Size(13, 13).TextColor(textFaint)
		})
		if del.Hovered() {
			del.Background(redSoft)
		}
		del.OnClick(func() {
			a.removeParam(list, i)
			if changed != nil {
				changed()
			}
		})
	})
}

// formTypeSelect chooses whether a form-data field sends text or a file.
func formTypeSelect(c *ui.Context, p *param, key string) {
	sel := ui.SelectBase(c.Key(key), &p.Type)
	sel.Trigger.Width(80).Height(30).Padding(0, 6).Radius(4).Gap(4).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if sel.Trigger.Hovered() {
		sel.Trigger.Background(bgHover)
	}
	sel.Trigger.Children(func() {
		label := "文本"
		if p.Type == "file" {
			label = "文件"
		}
		ui.Text(c, label).FontSize(fs(11)).TextColor(textSecondary).Grow(1).SingleLine()
		ui.Icon(c, iconChevron).Size(9, 9).TextColor(textFaint)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Background(bgCard).Border(1, borderColor)
		for _, opt := range []struct{ val, label string }{{"text", "文本"}, {"file", "文件"}} {
			item := sel.Item(opt.val).Height(26).Padding(0, 8).Radius(4).AlignItems(ui.Center)
			if item.Highlighted() || opt.val == p.Type {
				item.Background(bgHover)
			}
			item.Children(func() {
				ui.Text(c, opt.label).FontSize(fs(11)).TextColor(textPrimary).Grow(1)
			})
		}
	})
}

// pickFormFile opens the system file picker and stores the chosen path.
func (a *app) pickFormFile(p *param) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.win,
			Title:  "选择要上传的文件",
		})
		if err != nil || len(paths) == 0 {
			return
		}
		path := paths[0]
		if a.win != nil {
			a.win.Update(func() {
				p.Type = "file"
				p.File = path
			})
		} else {
			p.Type = "file"
			p.File = path
		}
	}()
}

func (a *app) removeParam(list *[]param, i int) {
	rows := *list
	if i < 0 || i >= len(rows) {
		return
	}
	*list = append(rows[:i], rows[i+1:]...)
}

func (a *app) bodyPane(c *ui.Context) {
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Height(44).Padding(0, 12).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			for i, label := range bodyTypeLabels {
				a.bodyTypeChip(c, label, bodyTypeValues[i])
			}
			ui.Spacer(c)
			if a.bodyType == "json" {
				if smallButton(c, "格式化").Clicked() {
					a.formatBody(c)
				}
				if smallButton(c, "提取注释").Clicked() {
					a.refreshBodyNotes()
				}
			}
		})
		if a.bodyType == "json" {
			a.ensureBodyNotes()
			ui.Split(c, &a.bodyNotesWidth, func() {
				ui.Column(c).Fill().Children(func() {
					ranges, _ := a.bodyHL.get(a.body)
					ui.TextAreaBase(c, &a.body).Grow(1).Margin(12).Font(mono()).
						FontSize(fs(12)).
						Placeholder("{\n  \"name\": \"mygo\"\n}").TextRanges(ranges...)
				})
			}, func() {
				fieldNotesPanel(c, &a.bodyNoteRows, &a.bodyNotes, "body-note-",
					"填写 JSON 后点「提取注释」，在这里逐字段写注释")
			}).SplitSecond().SplitReset(320).
				SplitLimits(ui.SplitLimits{FirstMin: 120, SecondMin: 160}).
				Grow(1)
			return
		}
		switch a.bodyType {
		case "text":
			ui.TextArea(c, &a.body).Grow(1).Margin(12).Font(mono()).
				FontSize(fs(12)).NoWrap().Placeholder("纯文本请求体")
		case "form", "urlencoded":
			a.paramTable(c, &a.form, "字段名", "字段值", nil, a.bodyType == "form")
		default:
			centeredEmpty(c, iconFile, "没有请求体", "选择 JSON、文本或表单后在这里填写")
		}
	})
}

// fieldNotesPanel is the right-hand column of a JSON pane: one row per
// field, its name, type and comment all editable. The key prefix keeps the
// inputs of the two panes apart.
func fieldNotesPanel(c *ui.Context, rows *[]noteRow, notes *[]fieldNote, keyPrefix, emptyHint string) {
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(28).Padding(0, 10).Gap(8).AlignItems(ui.Center).
			Background(bgHeader).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			ui.Text(c, "字段注释").FontSize(fs(11)).TextColor(textMuted).Grow(1)
			if len(*rows) > 0 {
				ui.Text(c, fmt.Sprintf("%d 个字段", len(*rows))).FontSize(fs(10)).TextColor(textFaint)
			}
		})
		ui.Row(c).Height(22).Padding(0, 8).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			ui.Text(c, "字段名").FontSize(fs(10)).TextColor(textFaint).Grow(2)
			ui.Text(c, "类型").FontSize(fs(10)).TextColor(textFaint).Grow(1.6)
			ui.Text(c, "注释").FontSize(fs(10)).TextColor(textFaint).Grow(2)
			ui.Box(c).Width(18)
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Children(func() {
				if len(*rows) == 0 {
					ui.Text(c, emptyHint).FontSize(fs(11)).TextColor(textMuted).Padding(10)
					return
				}
				for i := range *rows {
					fieldNoteRow(c, rows, notes, keyPrefix, i)
				}
			})
		})
	})
}

func fieldNoteRow(c *ui.Context, rows *[]noteRow, notes *[]fieldNote, keyPrefix string, i int) {
	r := &(*rows)[i]
	fg := textPrimary
	if r.Stale {
		fg = textFaint
	}
	ui.Row(c).Height(30).Padding(0, 8).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		path := ui.TextInputBase(c.Key(fmt.Sprintf("%spath-%d", keyPrefix, i)), &r.Path).
			Grow(2).Height(24).Padding(0, 5).FontSize(fs(11)).Font(mono()).
			TextColor(fg).Placeholder("字段名")
		if path.Changed() {
			r.saveNote(notes)
		}
		fieldTypeSelect(c, r, notes, keyPrefix, i)
		note := ui.TextInputBase(c.Key(fmt.Sprintf("%snote-%d", keyPrefix, i)), &r.Note).
			Grow(2).Height(24).Padding(0, 5).FontSize(fs(11)).Placeholder("注释")
		if note.Changed() {
			r.saveNote(notes)
		}
		del := ui.Box(c).Width(18).Height(24).Radius(4).Justify(ui.Center).
			AlignItems(ui.Center).Cursor(ui.CursorPointer)
		del.Children(func() {
			ui.Icon(c, iconTrash).Size(11, 11).TextColor(textFaint)
		})
		if del.Hovered() {
			del.Background(redSoft)
		}
		del.OnClick(func() {
			key := r.Key
			if key == "" {
				key = r.Path
			}
			deleteNote(notes, key)
			*rows = append((*rows)[:i], (*rows)[i+1:]...)
		})
	})
}

// fieldTypes are the types a field may be given by hand.
var fieldTypes = []string{"string", "number", "boolean", "object", "array", "null"}

// fieldTypeSelect is the 类型 column: a drop-down of the JSON types, so a
// field's type is chosen rather than typed.
func fieldTypeSelect(c *ui.Context, r *noteRow, notes *[]fieldNote, keyPrefix string, i int) {
	opts := fieldTypes
	if r.Type != "" {
		known := false
		for _, t := range fieldTypes {
			if t == r.Type {
				known = true
				break
			}
		}
		if !known {
			opts = append([]string{r.Type}, fieldTypes...)
		}
	}
	sel := ui.SelectBase(c.Key(fmt.Sprintf("%stype-%d", keyPrefix, i)), &r.Type)
	sel.Trigger.Grow(1.6).Height(24).Padding(0, 5).Radius(4).Gap(4).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if sel.Trigger.Hovered() {
		sel.Trigger.Background(bgHover)
	}
	sel.Trigger.Children(func() {
		text := r.Type
		if text == "" {
			text = "类型"
		}
		ui.Text(c, text).FontSize(fs(11)).TextColor(textMuted).Grow(1).SingleLine()
		ui.Icon(c, iconChevron).Size(9, 9).TextColor(textFaint)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(6).Background(bgCard).Border(1, borderColor).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.08))
		for _, opt := range opts {
			item := sel.Item(opt).Height(26).Padding(0, 8).Radius(4).AlignItems(ui.Center)
			if item.Highlighted() || opt == r.Type {
				item.Background(bgHover)
			}
			item.Children(func() {
				ui.Text(c, opt).FontSize(fs(11)).TextColor(textPrimary).Grow(1)
			})
		}
	})
	if sel.Trigger.Changed() {
		r.TypeSet = true
		r.saveNote(notes)
	}
}

// bodyTypeChip is one of the body types the request may send.
func (a *app) bodyTypeChip(c *ui.Context, label, value string) {
	active := a.bodyType == value
	chip := ui.Box(c).Height(26).Padding(0, 10).Radius(4).Justify(ui.Center).
		Border(1, borderColor).Cursor(ui.CursorPointer)
	chip.Children(func() {
		fg := textSecondary
		if active {
			fg = accent
		}
		ui.Text(c, label).FontSize(fs(12)).TextColor(fg)
	})
	if active {
		chip.Background(accentSoft).BorderColor(accent)
	} else if chip.Hovered() {
		chip.Background(bgHover)
	}
	if chip.Clicked() {
		a.bodyType = value
	}
}

// response shows the last exchange: its body, headers, the example saved
// from it, or the request that went out.
func (a *app) response(c *ui.Context) {
	a.useFont(a.fonts.Response)
	ui.Column(c).Fill().Background(bgCard).Radius(8).Border(1, borderColor).
		Clip().Font(fontFamily).FontSize(fontSizeOf(a.fonts.Response)).Children(func() {
		ui.Row(c).Height(40).Padding(0, 12).Gap(24).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			for i, label := range []string{"实时响应", "响应头", "响应示例", "实际请求"} {
				if underlineTab(c.Key("resp-"+label), label, a.respTab == i, 13, 40).Clicked() {
					a.respTab = i
				}
			}
			ui.Spacer(c)
			if a.resp != nil {
				if iconButton(c, iconCopy, 14, "复制响应").Clicked() {
					c.WriteClipboard(a.resp.Body)
					c.Toast("已复制响应内容")
				}
			}
		})
		ui.Box(c).Grow(1).Children(func() { a.responsePane(c) })
	})
}

func (a *app) responsePane(c *ui.Context) {
	switch {
	case a.respTab == 2 && a.sel != nil:
		a.responseExample(c)
	case a.sending && (a.resp == nil || !a.resp.Stream):
		ui.Column(c).Fill().Center().Gap(12).Children(func() {
			ui.Spinner(c)
			ui.Text(c, "请求中…").FontSize(fs(12)).TextColor(textMuted)
		})
	case a.resp == nil && a.err != "":
		ui.Column(c).Fill().Padding(16).Children(func() {
			ui.Row(c).Padding(12).Gap(8).Radius(6).Background(redSoft).
				AlignItems(ui.Start).Children(func() {
				ui.Icon(c, iconAlert).Size(15, 15).TextColor(red)
				ui.Text(c, a.err).FontSize(fs(12)).TextColor(red).Selectable().Grow(1)
			})
		})
	case a.resp == nil:
		a.emptyResponse(c)
	default:
		switch a.respTab {
		case 0:
			a.responseBody(c)
		case 1:
			a.responseHeaders(c)
		case 2:
			a.responseExample(c)
		case 3:
			a.sentRequestPane(c)
		}
	}
}

func (a *app) emptyResponse(c *ui.Context) {
	ui.Column(c).Fill().Center().Gap(8).Children(func() {
		ui.Icon(c, iconRocket).Size(76, 76).TextColor(ui.Hex("#DDE0E5"))
		ui.Text(c, "请输入 URL 点击发送按钮获取响应结果").FontSize(fs(12)).TextColor(textMuted)
		ui.Text(c, "原生客户端没有跨域限制，可直接访问本地接口").FontSize(fs(12)).TextColor(textMuted)
		ui.Text(c, "响应内容以 JSON 美化显示，支持复制与查看响应头").FontSize(fs(12)).
			TextColor(textFaint)
	})
}

func (a *app) responseBody(c *ui.Context) {
	r := a.resp
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(34).Padding(0, 12).Gap(12).AlignItems(ui.Center).
			Background(bgHeader).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			fg, bg := green, greenSoft
			switch {
			case r.Code >= 400:
				fg, bg = red, redSoft
			case r.Code >= 300:
				fg, bg = blue, blueSoft
			}
			ui.Box(c).Height(22).Padding(0, 8).Radius(4).Background(bg).
				Justify(ui.Center).Children(func() {
				ui.Text(c, r.Status).FontSize(fs(12)).FontWeight(600).TextColor(fg)
			})
			ui.Text(c, r.Proto).FontSize(fs(12)).TextColor(textMuted)
			ui.Text(c, "耗时 "+humanTime(r.Elapsed)).FontSize(fs(12)).TextColor(textMuted)
			ui.Text(c, "大小 "+humanSize(r.Size)).FontSize(fs(12)).TextColor(textMuted)
			if r.JSON {
				ui.Text(c, "JSON").FontSize(fs(11)).TextColor(orange).
					TextBackground(orangeSoft).Padding(1, 5).Radius(3)
			}
			if r.Stream {
				ui.Text(c, "流式").FontSize(fs(11)).TextColor(blue).
					TextBackground(blueSoft).Padding(1, 5).Radius(3)
				ui.Text(c, fmt.Sprintf("事件 %d", len(r.Events))).FontSize(fs(12)).TextColor(textMuted)
				if a.sending {
					ui.Text(c, "接收中…").FontSize(fs(11)).TextColor(orange)
				}
				if r.Stopped {
					ui.Text(c, "已停止").FontSize(fs(11)).TextColor(orange)
				}
				if r.Err != "" {
					ui.Text(c, r.Err).FontSize(fs(11)).TextColor(red).Selectable()
				}
			}
			if r.Truncated {
				ui.Text(c, "已截断至 4 MB").FontSize(fs(11)).TextColor(orange)
			}
			ui.Spacer(c)
		})
		if r.Stream {
			a.streamBody(c, r)
			return
		}
		ui.ScrollBoth(c).Grow(1).Padding(12).Children(func() {
			body := r.Body
			if body == "" {
				ui.Text(c, "(空响应体)").FontSize(fs(12)).TextColor(textMuted)
				return
			}
			if r.JSON {
				if _, spans := a.respHL.get(body); len(spans) > 0 {
					ui.RichText(c, spans...).Font(mono()).FontSize(fs(12)).
						NoWrap().Selectable()
					return
				}
			}
			ui.Text(c, body).Font(mono()).FontSize(fs(12)).TextColor(textPrimary).
				Selectable().NoWrap()
		})
	})
}

// streamBody shows a stream's events as they arrive, or its raw text.
func (a *app) streamBody(c *ui.Context, r *response) {
	ui.Row(c).Height(32).Padding(0, 12).Gap(16).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
		if underlineTab(c.Key("stream-events"), "事件", !a.streamRaw, 12, 32).Clicked() {
			a.streamRaw = false
		}
		if underlineTab(c.Key("stream-raw"), "原始文本", a.streamRaw, 12, 32).Clicked() {
			a.streamRaw = true
		}
	})
	ui.ScrollBoth(c).Grow(1).Padding(12).Children(func() {
		if a.streamRaw {
			if r.Body == "" {
				ui.Text(c, "(还没有内容)").FontSize(fs(12)).TextColor(textMuted)
				return
			}
			ui.Text(c, r.Body).Font(mono()).FontSize(fs(12)).TextColor(textPrimary).
				Selectable().NoWrap()
			return
		}
		if len(r.Events) == 0 {
			ui.Text(c, "等待事件…").FontSize(fs(12)).TextColor(textMuted)
			return
		}
		ui.Column(c).Gap(6).Children(func() {
			for _, ev := range r.Events {
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Text(c, fmt.Sprintf("#%d", ev.Index)).FontSize(fs(11)).
						TextColor(textMuted).Width(44)
					ui.Text(c, "+"+humanTime(ev.At)).FontSize(fs(11)).
						TextColor(textMuted).Width(72)
					if ev.Event != "" {
						ui.Text(c, ev.Event).FontSize(fs(11)).TextColor(blue)
					}
					ui.Text(c, prettyText(ev.Data)).Font(mono()).FontSize(fs(12)).
						TextColor(textPrimary).Selectable().Grow(1)
				})
			}
		})
	})
}

func (a *app) responseHeaders(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(34).Padding(0, 12).AlignItems(ui.Center).
			Background(bgHeader).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			ui.Text(c, "名称").FontSize(fs(12)).TextColor(textMuted).Width(280)
			ui.Text(c, "值").FontSize(fs(12)).TextColor(textMuted).Grow(1)
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Children(func() {
				for _, h := range a.resp.Headers {
					ui.Row(c).Height(34).Padding(0, 12).AlignItems(ui.Center).
						BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
						ui.Text(c, h[0]).FontSize(fs(12)).TextColor(textSecondary).
							Width(280).SingleLine()
						ui.Text(c, h[1]).Font(mono()).FontSize(fs(12)).TextColor(textPrimary).
							Grow(1).Selectable()
					})
				}
			})
		})
	})
}

func (a *app) emptyPane(c *ui.Context, ic *ui.SVG, title, subtitle string) {
	ui.Column(c).Fill().Center().Gap(8).Children(func() {
		ui.Icon(c, ic).Size(40, 40).TextColor(ui.Hex("#DDE0E5"))
		ui.Text(c, title).FontSize(fs(13)).TextColor(textSecondary)
		ui.Text(c, subtitle).FontSize(fs(12)).TextColor(textMuted)
	})
}

// responseExample shows the response saved as the request's example, or an
// empty drop to type one into. The JSON is editable, with the fields'
// comments in the column beside it.
func (a *app) responseExample(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		e := a.example
		if e == nil {
			if a.exampleDraft == nil {
				a.exampleDraft = &response{}
			}
			e = a.exampleDraft
		}
		ui.Row(c).Height(34).Padding(0, 12).Gap(8).AlignItems(ui.Center).
			Background(bgHeader).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			ui.Text(c, "响应示例").FontSize(fs(12)).TextColor(textMuted)
			ui.Spacer(c)
			if e.JSON {
				if smallButton(c, "格式化").Clicked() {
					a.formatExample(c)
				}
			}
			if a.example != nil {
				if smallButton(c, "提取注释").Clicked() {
					a.refreshExampleNotes()
				}
				if smallButton(c, "清除示例").Clicked() {
					a.clearExample()
				}
			}
			if a.resp != nil {
				if smallButton(c, "保存当前响应").Clicked() {
					a.saveExample()
				}
			}
		})
		if e.Status != "" || e.Size > 0 || e.Elapsed > 0 {
			ui.Row(c).Height(30).Padding(0, 12).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, e.Status).FontSize(fs(11)).FontWeight(600).TextColor(green)
				ui.Text(c, humanTime(e.Elapsed)).FontSize(fs(11)).TextColor(textMuted)
				ui.Text(c, humanSize(e.Size)).FontSize(fs(11)).TextColor(textMuted)
			})
		}
		a.ensureExampleNotes()
		ui.Split(c, &a.exampleNotesWidth, func() {
			ui.Column(c).Fill().Children(func() {
				ranges, _ := a.exampleHL.get(e.Body)
				ta := ui.TextAreaBase(c, &e.Body).Grow(1).Margin(12).Font(mono()).
					FontSize(fs(12)).Placeholder("直接输入 JSON 作为响应示例").TextRanges(ranges...)
				if ta.Changed() {
					e.JSON = isJSONBody([]byte(e.Body))
					a.commitExampleDraft()
				}
			})
		}, func() {
			fieldNotesPanel(c, &a.respNoteRows, &a.respNotes, "example-note-",
				"填写 JSON 后点「提取注释」，在这里逐字段写注释")
		}).SplitSecond().SplitReset(320).
			SplitLimits(ui.SplitLimits{FirstMin: 120, SecondMin: 160}).
			Grow(1)
	})
}

// sentRequestPane shows the request exactly as it went out.
func (a *app) sentRequestPane(c *ui.Context) {
	r := a.sent
	if r == nil {
		a.emptyPane(c, iconFile, "还没有发送请求", "发送后这里显示实际发出的方法、URL、请求头和请求体")
		return
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(34).Padding(0, 12).Gap(10).AlignItems(ui.Center).
			Background(bgHeader).BorderWidth(0, 0, 1, 0).BorderColor(borderSoft).Children(func() {
			ui.Text(c, r.Method).FontSize(fs(11)).FontWeight(700).TextColor(methodColor(r.Method))
			ui.Text(c, r.URL).Font(mono()).FontSize(fs(11)).TextColor(textPrimary).
				SingleLine().Grow(1).Selectable()
		})
		ui.Scroll(c).Grow(1).Padding(12).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, "请求头").FontSize(fs(12)).FontWeight(600).TextColor(textSecondary)
				for _, h := range r.Headers {
					ui.Row(c).Gap(12).Children(func() {
						ui.Text(c, h[0]).FontSize(fs(12)).TextColor(textMuted).Width(200).SingleLine()
						ui.Text(c, h[1]).Font(mono()).FontSize(fs(12)).TextColor(textPrimary).
							Selectable().Grow(1)
					})
				}
				if r.Body != "" {
					ui.Text(c, "请求体").FontSize(fs(12)).FontWeight(600).TextColor(textSecondary)
					ui.Text(c, prettyText(r.Body)).Font(mono()).FontSize(fs(12)).
						TextColor(textPrimary).Selectable().NoWrap()
				}
			})
		})
	})
}

// centeredEmpty fills the room left under a pane's toolbar.
func centeredEmpty(c *ui.Context, ic *ui.SVG, title, subtitle string) {
	ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
		ui.Icon(c, ic).Size(40, 40).TextColor(ui.Hex("#DDE0E5"))
		ui.Text(c, title).FontSize(fs(13)).TextColor(textSecondary)
		ui.Text(c, subtitle).FontSize(fs(12)).TextColor(textMuted)
	})
}

// smallButton is a quiet, small action in a pane's toolbar.
func smallButton(c *ui.Context, label string) ui.Element {
	b := ui.Box(c).Height(24).Padding(0, 10).Radius(4).Background(bgCard).
		Border(1, borderColor).Justify(ui.Center).Cursor(ui.CursorPointer)
	b.Children(func() {
		ui.Text(c, label).FontSize(fs(11)).TextColor(textSecondary)
	})
	if b.Hovered() {
		b.Background(bgHover)
	}
	return b
}

// fieldRow labels a control in a dialog row.
func fieldRow(c *ui.Context, label string, build func()) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(fs(12)).TextColor(textSecondary).Width(72).TextAlign(ui.End)
		build()
	})
}

// prettyText indents a JSON text, or leaves it as it is.
func prettyText(s string) string {
	if out, ok := prettyBody([]byte(s)); ok {
		return out
	}
	return s
}

// underlineTab is a tab label with an accent underline while chosen.
func underlineTab(c *ui.Context, label string, active bool, size, height float32) ui.Element {
	e := ui.Box(c).Height(height).Padding(0, 2).Justify(ui.Center).
		Cursor(ui.CursorPointer).Children(func() {
		ui.Text(c, label).FontSize(fs(size)).SingleLine()
	})
	if active {
		e.TextColor(textPrimary).FontWeight(600)
		e.BorderWidth(0, 0, 2, 0).BorderColor(accent)
	} else {
		e.TextColor(textSecondary)
		if e.Hovered() {
			e.TextColor(textPrimary)
		}
	}
	return e
}

// iconButton is a square, quiet button showing one icon.
func iconButton(c *ui.Context, ic *ui.SVG, size float32, label string) ui.Element {
	b := ui.Box(c).Size(30, 30).Radius(6).Justify(ui.Center).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Label(label)
	b.Children(func() {
		ui.Icon(c, ic).Size(size, size).TextColor(textSecondary)
	})
	if b.Hovered() {
		b.Background(bgHover)
	}
	return b
}
