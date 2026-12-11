package main

import (
	_ "embed"
	"log"
	"time"

	"github.com/egoist/mygo"
)

// trayIcon is the window icon, used for the notification area.
//
//go:embed resources/icon.png
var trayIcon []byte

// newRequestSilent creates a request without a toast, for the tray menu.
func (a *app) newRequestSilent() {
	folder := a.myFolder()
	it := a.addRequestTo(folder)
	a.search, a.methodFilter = "", "全部"
	a.reqTab, a.respTab = 1, 0
	a.activate(it)
	_ = a.persist()
}

// setupTray keeps ApiUtil in the notification area when its window closes.
func (a *app) setupTray(win *mygo.Window) {
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: trayIcon, ToolTip: "ApiUtil — 接口调试"})
	if err != nil {
		log.Print("tray: ", err)
		return
	}
	a.tray = tray
	// The tray's single click has no double-click event of its own, so two
	// clicks within the system's double-click time open the main window.
	tray.OnClick(func() {
		now := time.Now()
		if now.Sub(a.lastTrayClick) < 500*time.Millisecond {
			a.lastTrayClick = time.Time{}
			win.Show()
			win.Focus()
			return
		}
		a.lastTrayClick = now
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			// The quit sequence closes the window; let it end the app.
			return
		}
		e.PreventDefault()
		win.Hide() // the app lives on in the tray
	})
	mygo.App.OnWindowAllClosed(func() {})
	a.trayMenu(win)
}

// trayMenu builds the tray's menu: show, new request, sync, service, quit.
func (a *app) trayMenu(win *mygo.Window) {
	if a.tray == nil {
		return
	}
	show := func() {
		win.Show()
		win.Focus()
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
		{Label: "新建接口", Click: func(*mygo.MenuItem, *mygo.Window) {
			show()
			a.newRequestSilent()
		}},
		mygo.Separator(),
		{Label: "同步配置", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.startSync()
		}},
		{Label: "文档服务", Type: mygo.MenuItemCheckbox, Checked: a.server != nil,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if err := a.setDocService(a.server == nil); err != nil {
					log.Print("doc service: ", err)
				}
				a.trayMenu(win)
			}},
		mygo.Separator(),
		// Not Role: quitting must close the window for real, which the
		// window's close handler only does once quitting is set.
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.quitting = true
			mygo.App.Quit()
		}},
	})
	a.tray.SetMenu(menu)
}
