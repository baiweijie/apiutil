package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// askDelete asks before deleting an item and its children.
func (a *app) askDelete(it *item) {
	name := it.Name
	kind := "接口"
	if it.Folder {
		kind = "文件夹"
	} else if it.Req != nil {
		name = it.Req.name
	}
	a.confirmTitle = "删除「" + name + "」"
	n := it.count()
	switch {
	case it.Folder && n > 0:
		a.confirmText = fmt.Sprintf("将删除该%s及其包含的 %d 个接口，且不可恢复。确定删除吗？", kind, n)
	default:
		a.confirmText = "将删除该" + kind + "，且不可恢复。确定删除吗？"
	}
	a.confirmRun = func() { a.deleteItem(it) }
	a.confirmOpen = true
}

// itemMenu is the context menu of a tree row.
func (a *app) itemMenu(c *ui.Context, it *item) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		switch {
		case it.Folder:
			if m.Item("新建接口").Chosen() {
				a.deferMenu(func() {
					req := a.addRequestTo(it)
					a.activate(req)
					_ = a.persist()
				})
			}
			if m.Item("新建文件夹").Chosen() {
				a.deferMenu(func() { a.addFolderTo(it) })
			}
			m.Separator()
			if m.Item("设置请求头").Chosen() {
				a.folderHeaderEdit = it
				a.folderHeadersOpen = true
			}
			m.Separator()
			if m.Item("全部展开").Chosen() {
				walkFolders(it.Kids, func(k *item) { k.Open = true })
				it.Open = true
			}
			if m.Item("全部折叠").Chosen() {
				walkFolders(it.Kids, func(k *item) { k.Open = false })
				it.Open = false
			}
			m.Separator()
		case it.Req != nil:
			if m.Item("打开").Chosen() {
				a.activate(it)
			}
			m.Separator()
			if m.Item("复制 URL").Chosen() {
				if u, err := a.requestURLFor(it.Req); err == nil {
					c.WriteClipboard(u)
					c.Toast("已复制 URL")
				}
			}
			if m.Item("分享接口文档链接").Chosen() {
				a.shareLink(c, it)
			}
		}

		if m.Item("重命名").Shortcut(0, ui.KeyF2).Chosen() {
			a.startRename(it)
		}
		m.Submenu("移动到…", func(m *ui.Menu) {
			if m.Item("根目录").Chosen() {
				a.deferMenu(func() { a.moveItem(it, nil) })
			}
			for _, f := range allFolders(a.roots) {
				if f.ID == it.ID || contains(it, f.ID) {
					continue
				}
				folder := f
				if m.Item(a.folderPath(folder)).Chosen() {
					a.deferMenu(func() { a.moveItem(it, folder) })
				}
			}
		})
		m.Separator()
		if m.Item("删除").Shortcut(0, ui.KeyDelete).Chosen() {
			a.askDelete(it)
		}
	}
}

// folderPath names a folder by its ancestors, for the Move to submenu.
func (a *app) folderPath(folder *item) string {
	var parts []string
	var walk func(items []*item) bool
	walk = func(items []*item) bool {
		for _, it := range items {
			if it.ID == folder.ID {
				return true
			}
			if it.Folder && contains(it, folder.ID) {
				parts = append([]string{it.Name}, parts...)
				return walk(it.Kids)
			}
		}
		return false
	}
	walk(a.roots)
	parts = append(parts, folder.Name)
	return strings.Join(parts, " / ")
}

// blankMenu is the context menu of the tree's empty area.
func (a *app) blankMenu(c *ui.Context) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item("新建接口").Chosen() {
			a.deferMenu(func() { a.newRequest(c) })
		}
		if m.Item("新建文件夹").Chosen() {
			a.deferMenu(func() { a.addFolderTo(nil) })
		}
		m.Separator()
		if m.Item("全部展开").Chosen() {
			walkFolders(a.roots, func(it *item) { it.Open = true })
		}
		if m.Item("全部折叠").Chosen() {
			walkFolders(a.roots, func(it *item) { it.Open = false })
		}
	}
}

// confirmDialog is the modal that guards destructive actions.
func (a *app) confirmDialog(c *ui.Context) {
	if !a.confirmOpen {
		return
	}
	a.useFont(a.fonts.UI)
	ui.DialogBase(c, &a.confirmOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.35))
		panel.Width(420).Radius(12).Background(bgCard).Border(1, borderColor)
		ui.Column(c).Padding(20).Gap(14).Children(func() {
			ui.Text(c, a.confirmTitle).FontSize(fs(15)).FontWeight(600)
			ui.Text(c, a.confirmText).FontSize(fs(12)).TextColor(textSecondary)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if smallButton(c, "取消").Clicked() {
					a.confirmOpen = false
				}
				del := ui.Box(c).Height(30).Padding(0, 16).Radius(5).
					Background(red).Justify(ui.Center).Cursor(ui.CursorPointer)
				del.Children(func() {
					ui.Text(c, "删除").FontSize(fs(12)).FontWeight(600).TextColor(white)
				})
				if del.Clicked() {
					a.confirmOpen = false
					if a.confirmRun != nil {
						a.confirmRun()
					}
				}
			})
		})
	})
}

// deferMenu runs a tree-mutating action after the build pass, so the loop
// building the rows finishes first.
func (a *app) deferMenu(fn func()) {
	a.menuPending = fn
}

// requestURLFor builds the URL of a saved request, with the environment's
// base URL, its variables and its own parameters.
func (a *app) requestURLFor(r *request) (string, error) {
	return buildURL(a.substitute(joinBaseURL(a.baseURL(), r.url)), r.query, r.path, a.substitute)
}
