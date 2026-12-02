package plugin

import (
	"context"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/llm"
)

// Generator 是「拼好提示词之后、拿到报告正文之前」这一段的可替换接缝。
// 插件可以替换它，但拿到的只能是拼好的消息，碰不到采集、存档与界面。
// 信任边界：实现方会收到用户提交的完整内容与机器上的 API Key，前两版只装可信插件。
type Generator interface {
	// Name 出现在存档的 model 字段里，便于事后分辨哪一版生成的。
	Name() string
	// Complete 调一次模型，返回报告正文。
	Complete(ctx context.Context, req llm.Request) (string, error)
}

// Default 是内置实现，直接把请求交给 OpenAI 兼容客户端。
type Default struct{}

// Name 返回内置实现的标识。
func (Default) Name() string { return "default" }

// Complete 调用 llm.Complete。
func (Default) Complete(ctx context.Context, req llm.Request) (string, error) {
	return llm.Complete(ctx, req)
}
