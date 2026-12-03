//go:build !windows

// Package tray 在非 Windows 平台上是空实现，托盘只有 Windows 才有。
package tray

// Hooks 与 Windows 版本保持同名同形，方便上层只写一份调用代码。
type Hooks struct {
	OnShow func()
	OnQuit func()
}

// Run 在非 Windows 平台什么也不做。
func Run(hooks Hooks, icon []byte, tooltip string) {}

// Quit 在非 Windows 平台什么也不做。
func Quit() {}
