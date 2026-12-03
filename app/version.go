package main

// Version 是应用版本的真源，独立于 npm 包版本；
// app/tools/build.ps1 会把它同步进 wails.json 的 info.productVersion 再构建。
// 用 var 而不是 const，是为了让 CI 能通过 -X main.Version=0.2.0 注入版本号。
var Version = "0.2.0"
