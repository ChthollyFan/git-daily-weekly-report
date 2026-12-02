//go:build windows

package update

import (
	"os"
	"os/exec"
	"syscall"
)

// startInstaller 以脱离当前进程的方式启动替换脚本，随后立即退出。
// 脚本自身会等 3 秒、杀掉旧进程、覆盖并重启，因此这里不能同步等待。
func startInstaller(scriptPath, newExe, oldExe string) error {
	cmd := exec.Command("cmd", "/c", scriptPath, newExe, oldExe)
	// DETACHED_PROCESS(0x8) 让脚本脱离本进程的控制台，父进程退出不会把它一起带走
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008}
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
