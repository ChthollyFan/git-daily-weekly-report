package main

import (
	_ "embed"
	"os"
	"path/filepath"
)

// trayIconICO 是编译期嵌进二进制的托盘图标。
// 打包产物的 exe 旁边没有 icon.ico，靠运行时找文件会拿不到图标，
// 所以这里直接嵌入，图标永远跟着二进制走。
//
//go:embed build/windows/icon.ico
var trayIconICO []byte

/**
 * @brief 把内嵌图标写到 dir/icon.ico，返回系统能读取的路径
 * @param dir 目标目录
 * @return 图标文件路径
 * @note 已存在且大小一致时直接复用，避免每次启动都重写磁盘
 */
func writeIconFile(dir string) (string, error) {
	path := filepath.Join(dir, "icon.ico")
	if info, err := os.Stat(path); err == nil && info.Size() == int64(len(trayIconICO)) {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, trayIconICO, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

/**
 * @brief 给通知注册表的 IconUri 准备一份真实存在的图标
 * @return 图标文件路径，写盘失败时退回 exe 同目录的查找结果
 * @note Windows 通知图标只认文件路径，不认内存里的字节
 */
func ensureIconFile() string {
	path, err := writeIconFile(dataRoot())
	if err != nil {
		return iconPath()
	}
	return path
}
