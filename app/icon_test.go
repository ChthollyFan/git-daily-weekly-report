package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

/**
 * @brief 确认托盘图标真的被编进二进制，而不是靠 exe 旁边那个可能不存在的文件
 * @param t 测试上下文
 * @note 打包产物目录里没有 icon.ico，所以图标必须是编译期嵌进来的
 */
func TestTrayIconEmbedded(t *testing.T) {
	if len(trayIconICO) == 0 {
		t.Fatal("trayIconICO 为空：图标没有嵌入二进制")
	}
	// ICO 文件头固定是 00 00 01 00；格式不对会让 systray 的 LoadImage 直接失败
	if !bytes.HasPrefix(trayIconICO, []byte{0x00, 0x00, 0x01, 0x00}) {
		t.Fatalf("trayIconICO 不是 ICO 格式，前 4 字节：% x", trayIconICO[:4])
	}
}

/**
 * @brief 校验内嵌图标落盘后内容完整，且重复调用复用同一个文件
 * @param t 测试上下文
 * @note 通知注册表的 IconUri 只接受文件路径，图标必须先落到磁盘才能交给系统
 */
func TestWriteIconFile(t *testing.T) {
	dir := t.TempDir()
	path, err := writeIconFile(dir)
	if err != nil {
		t.Fatalf("写图标文件失败: %v", err)
	}
	want := filepath.Join(dir, "icon.ico")
	if path != want {
		t.Fatalf("图标路径不符：得到 %s，期望 %s", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读回图标失败: %v", err)
	}
	if len(data) != len(trayIconICO) {
		t.Fatalf("图标大小不符：得到 %d，期望 %d", len(data), len(trayIconICO))
	}
	if _, err := writeIconFile(dir); err != nil {
		t.Fatalf("复用已有图标失败: %v", err)
	}
}
