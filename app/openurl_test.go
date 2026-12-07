package main

import "testing"

// 打开外链只放行 http 与 https，避免把 file:、javascript: 之类交给系统 shell。
func TestValidateHTTPURL(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"https 通过", "https://github.com/a/b", "https://github.com/a/b", false},
		{"首尾空白被去掉", "  https://x.com/y  ", "https://x.com/y", false},
		{"大写协议也算合法", "HTTPS://x.com", "HTTPS://x.com", false},
		{"http 通过", "http://127.0.0.1:7890", "http://127.0.0.1:7890", false},
		{"ftp 拒绝", "ftp://x.com/a", "", true},
		{"file 拒绝", "file:///C:/Windows", "", true},
		{"javascript 拒绝", "javascript:alert(1)", "", true},
		{"空串拒绝", "   ", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validateHTTPURL(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("应当报错，实际返回 %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("不应报错：%v", err)
			}
			if got != tt.want {
				t.Fatalf("got = %q, want = %q", got, tt.want)
			}
		})
	}
}
