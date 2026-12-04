package main

import _ "embed"

// trayIconICO 是编译期嵌进二进制的托盘图标。
// 打包产物的 exe 旁边没有 icon.ico，靠运行时找文件会拿不到图标，
// 所以这里直接嵌入，图标永远跟着二进制走。
//
//go:embed build/windows/icon.ico
var trayIconICO []byte
