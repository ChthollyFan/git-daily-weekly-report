//go:build !windows

package update

import "errors"

// startInstaller 在非 Windows 平台没有实现，自动替换只有 Windows 版需要。
func startInstaller(scriptPath, newExe, oldExe string) error {
	return errors.New("当前平台不支持自动替换安装")
}
