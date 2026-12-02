package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCompleteSuccess(t *testing.T) {
	retryDelay = 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("缺少鉴权头: %v", r.Header)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "deepseek-chat" {
			t.Errorf("模型名没传对: %v", body["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"1、做了 A"}}]}`))
	}))
	defer srv.Close()

	out, err := Complete(context.Background(), Request{
		BaseURL: srv.URL, APIKey: "k", Model: "deepseek-chat",
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out != "1、做了 A" {
		t.Fatalf("正文不对: %q", out)
	}
}

func TestCompleteAuthErrorNoRetry(t *testing.T) {
	retryDelay = 0
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"bad key"}`))
	}))
	defer srv.Close()

	_, err := Complete(context.Background(), Request{BaseURL: srv.URL, APIKey: "k", Messages: []Message{{Role: "user", Content: "hi"}}})
	if KindOf(err) != KindAuth {
		t.Fatalf("401 应判定为鉴权失败，实际 %v", err)
	}
	if hits != 1 {
		t.Fatalf("401 不应重试，实际请求 %d 次", hits)
	}
}

func TestCompleteRetries429Once(t *testing.T) {
	retryDelay = 0
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(429)
		public := http.StatusTooManyRequests
		_ = public
	}))
	defer srv.Close()

	_, err := Complete(context.Background(), Request{BaseURL: srv.URL, APIKey: "k", Messages: []Message{{Role: "user", Content: "hi"}}})
	if KindOf(err) != KindRateLimit {
		t.Fatalf("429 应判定为限流，实际 %v", err)
	}
	if hits != 2 {
		t.Fatalf("429 应重试一次共 2 次，实际 %d 次", hits)
	}
}

func TestCompleteRetries5xx(t *testing.T) {
	retryDelay = 0
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(500)
	}))
	defer srv.Close()

	_, err := Complete(context.Background(), Request{BaseURL: srv.URL, APIKey: "k", Messages: []Message{{Role: "user", Content: "hi"}}})
	if KindOf(err) != KindServer {
		t.Fatalf("5xx 应判定为服务端错误，实际 %v", err)
	}
	if hits != 2 {
		t.Fatalf("5xx 应重试一次共 2 次，实际 %d 次", hits)
	}
}

func TestCompleteEmptyContent(t *testing.T) {
	retryDelay = 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""}}]}`))
	}))
	defer srv.Close()

	_, err := Complete(context.Background(), Request{BaseURL: srv.URL, APIKey: "k", Messages: []Message{{Role: "user", Content: "hi"}}})
	if KindOf(err) != KindEmpty {
		t.Fatalf("空内容应判定为空结果，实际 %v", err)
	}
}

func TestCompleteTimeout(t *testing.T) {
	retryDelay = 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := Complete(ctx, Request{BaseURL: srv.URL, APIKey: "k", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("超时应当报错")
	}
	if !strings.Contains(err.Error(), "超时") && KindOf(err) != KindNetwork && KindOf(err) != KindTimeout {
		t.Fatalf("超时应被识别，实际 %v", err)
	}
}
