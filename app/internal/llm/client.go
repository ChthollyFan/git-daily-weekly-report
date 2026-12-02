package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message 是一条对话消息。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request 是调用模型所需的最小参数集合。
type Request struct {
	BaseURL  string
	APIKey   string
	Model    string
	Messages []Message
	// Timeout 为 0 时使用默认的 120 秒。
	Timeout time.Duration
}

// ErrorKind 把失败原因分成前端能分别处理几类。
type ErrorKind string

const (
	KindAuth     ErrorKind = "auth"      // 401/403，密钥问题，不重试
	KindRateLimit ErrorKind = "rate" // 429，限流
	KindServer   ErrorKind = "server"    // 5xx，服务端问题
	KindTimeout  ErrorKind = "timeout"   // 超时
	KindNetwork  ErrorKind = "network"   // 连不上
	KindEmpty    ErrorKind = "empty"     // 返回了空内容
	KindBadReply ErrorKind = "bad_reply" // 返回内容无法解析
	KindOther    ErrorKind = "other"     // 其余情况
)

// Error 带上分类，让上层能决定提示什么。
type Error struct {
	Kind ErrorKind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// KindOf 取错误分类；非本包错误返回 KindOther。
func KindOf(err error) ErrorKind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindOther
}

// retryDelay 单独提取成变量，测试里置 0 以免拖慢。
var retryDelay = 2 * time.Second

// defaultTimeout 是一次调用的默认上限。
const defaultTimeout = 120 * time.Second

// endpoint 把用户填的 BaseURL 归一成 chat/completions 地址。
func endpoint(base string) string {
	base = strings.TrimSuffix(strings.TrimRight(base, "/"), "/chat/completions")
	return base + "/chat/completions"
}

// Complete 调用一次 OpenAI 兼容接口并返回正文。
func Complete(ctx context.Context, req Request) (string, error) {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	payload := map[string]any{"model": req.Model, "messages": req.Messages, "temperature": 0.3}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", &Error{Kind: KindOther, Msg: "拼装请求失败: " + err.Error()}
	}

	// 429、5xx、网络错误各重试一次；鉴权失败和其它 4xx 不重试。
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(retryDelay):
			case <-ctx.Done():
				return "", &Error{Kind: KindTimeout, Msg: "调用模型超时"}
			}
		}
		text, err, retryable := call(ctx, req, data, timeout)
		if err == nil {
			return text, nil
		}
		lastErr = err
		if !retryable {
			break
		}
	}
	return "", lastErr
}

/**
 * @brief 发一次 HTTP 请求，返回正文与是否值得重试
 * @param ctx 上下文
 * @param req 调用参数
 * @param data 已序列化的请求体
 * @param timeout 单次请求超时
 * @return 正文、错误、该错误是否可重试
 */
func call(ctx context.Context, req Request, data []byte, timeout time.Duration) (string, error, bool) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(req.BaseURL), bytes.NewReader(data))
	if err != nil {
		return "", &Error{Kind: KindOther, Msg: "构造请求失败: " + err.Error()}, false
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+req.APIKey)
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return "", &Error{Kind: KindTimeout, Msg: "调用模型超时"}, false
		}
		return "", &Error{Kind: KindNetwork, Msg: "连不上模型服务: " + err.Error()}, true
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return "", &Error{Kind: KindAuth, Msg: "鉴权失败，请检查 API Key"}, false
	case resp.StatusCode == 429:
		return "", &Error{Kind: KindRateLimit, Msg: "请求过于频繁（429），稍后再试"}, true
	case resp.StatusCode >= 500:
		return "", &Error{Kind: KindServer, Msg: fmt.Sprintf("模型服务出错（HTTP %d）: %s", resp.StatusCode, snippet(body))}, true
	case resp.StatusCode >= 400:
		return "", &Error{Kind: KindOther, Msg: fmt.Sprintf("请求被拒绝（HTTP %d）: %s", resp.StatusCode, snippet(body))}, false
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", &Error{Kind: KindBadReply, Msg: "返回内容无法解析: " + snippet(body)}, false
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", &Error{Kind: KindEmpty, Msg: "模型返回了空内容，请重试"}, false
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil, false
}

// snippet 截取响应体前 200 字，便于把错误原样带到界面上。
func snippet(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
