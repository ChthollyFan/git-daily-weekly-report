//go:build windows

// Package tray 提供 Windows 托盘图标：左键亮窗口，右键出菜单。
package tray

import (
	"log"
	"runtime"

	"fyne.io/systray"
)

// Hooks 是托盘回调给应用的两个入口。
type Hooks struct {
	// OnShow 在左键单击图标或点菜单「显示窗口」时调用。
	OnShow func()
	// OnQuit 在点菜单「退出」时调用。
	OnQuit func()
}

// Run 建立托盘图标并处理菜单点击，调用方要放在 goroutine 里。
// 主线程被 Wails 的 WebView 消息循环占着，托盘必须锁一个自己的线程，
// 否则两边共用一个消息泵会互相卡住。
func Run(hooks Hooks, icon []byte, tooltip string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	systray.Run(func() {
		if len(icon) > 0 {
			systray.SetIcon(icon)
		}
		if tooltip != "" {
			systray.SetTooltip(tooltip)
		}
		show := systray.AddMenuItem("显示窗口", "打开 GitReport 主窗口")
		quit := systray.AddMenuItem("退出", "关闭 GitReport")
		// 只接管左键；右键不设回调，交给库弹出菜单
		if hooks.OnShow != nil {
			systray.SetOnTapped(hooks.OnShow)
		}
		go func() {
			for {
				select {
				case <-show.ClickedCh:
					if hooks.OnShow != nil {
						hooks.OnShow()
					}
				case <-quit.ClickedCh:
					if hooks.OnQuit != nil {
						hooks.OnQuit()
					}
				}
			}
		}()
	}, func() {
		log.Print("tray: 托盘已退出")
	})
}

// Quit 结束托盘事件循环，图标随之消失。
func Quit() { systray.Quit() }
