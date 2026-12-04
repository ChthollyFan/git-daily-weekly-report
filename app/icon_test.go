package main

import (
	"bytes"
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
