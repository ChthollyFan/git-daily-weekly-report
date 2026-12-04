package main

// Version 是应用版本的真源，独立于 npm 包版本；
// 本地构建读这里，CI 由 .github/workflows/release-app.yml 按 tag 用 -ldflags 覆盖。
// 用 var 而不是 const，是为了让 CI 能通过 -X main.Version=<tag 去掉 app-v 前缀> 注入版本号。
var Version = "0.2.2"
