package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// 前端产物直接以文件形式提交在 frontend/dist 下，没有构建步骤，构建时整体嵌进 exe。
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app, err := NewApp()
	if err != nil {
		println("初始化失败:", err.Error())
		return
	}

	err = wails.Run(&options.App{
		Title:            "GitReport",
		Width:            1180,
		Height:           780,
		MinWidth:         960,
		MinHeight:        640,
		BackgroundColour: &options.RGBA{R: 250, G: 250, B: 249, A: 1},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnBeforeClose:    app.onBeforeClose,
		OnShutdown:       app.onShutdown,
		Bind:             []interface{}{app},
		// 只留一个实例：点通知会用 gitreport:// 再拉起一次进程，
		// 那个进程启动后会立刻退出，把参数转交给已有窗口处理。
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "gitreport-single-instance",
			OnSecondInstanceLaunch: app.onSecondInstance,
		},
	})
	if err != nil {
		// 窗口已经在跑时不弹错也没地方显示，直接打到 stderr 供命令行排查。
		println("启动失败:", err.Error())
	}
}
