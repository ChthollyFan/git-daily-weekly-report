package plugin

import (
	"context"
	"errors"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/llm"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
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

// Descriptor 描述一个内置插件在插件中心里的展示信息。
// 插件是编译进程序的，这里只有「有哪些、叫什么、长什么样」，不含任何行为。
type Descriptor struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Icon    string `json:"icon"`
}

// AgentSessionsID 是「Agent 会话总结」内置插件的标识，生成链路与前端都按它判断。
const AgentSessionsID = "agent-sessions"

// builtins 是全部内置插件。新增一个插件只需要在这里加一项，并在前端补一个页面。
// 默认全部关闭：用户到插件中心「安装」之后才生效。
var builtins = []Descriptor{
	{
		ID:      "style",
		Name:    "自定义风格",
		Summary: "用自己写的一份 Markdown 风格说明，替换应用内置的报告风格",
		Icon: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
			stroke-linecap="round" stroke-linejoin="round"><path d="M4 20l4-1 9-9-3-3-9 9-1 4z"/>
			<path d="M14.5 6.5l3 3"/></svg>`,
	},
	{
		ID:      "schedule",
		Name:    "定时生成与推送",
		Summary: "按计划自动生成日报或周报，并用 Windows 通知提醒你",
		Icon: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
			stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8"/>
			<path d="M12 7.5v5l3 2"/></svg>`,
	},
	{
		ID:      AgentSessionsID,
		Name:    "Agent 会话总结",
		Summary: "读取与仓库同目录的 DeepSeek Harness 会话正文，与 Git 记录合并生成报告",
		Icon: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
			stroke-linecap="round" stroke-linejoin="round"><path d="M4 5.5h16v10H9l-5 4v-14z"/>
			<path d="M8 9.5h8M8 12.5h5"/></svg>`,
	},
}

// Registry 把内置插件清单与落盘的启用状态合在一起。
type Registry struct {
	store *store.Store
}

// New 构造注册表；启用状态每次都从磁盘现读，改完立即生效。
func New(st *store.Store) *Registry { return &Registry{store: st} }

// All 返回全部内置插件描述符。
func (r *Registry) All() []Descriptor {
	return append([]Descriptor(nil), builtins...)
}

// Get 按 id 查一个内置插件。
func (r *Registry) Get(id string) (Descriptor, bool) {
	for _, d := range builtins {
		if d.ID == id {
			return d, true
		}
	}
	return Descriptor{}, false
}

// IsEnabled 判断插件是否已启用；不在注册表里的 id 一律视为未启用。
func (r *Registry) IsEnabled(id string) bool {
	if _, ok := r.Get(id); !ok {
		return false
	}
	state, err := r.store.Plugins()
	if err != nil {
		// 读不出来就按未启用来，宁可退回内置行为也不要让生成链因为一个配置文件挂掉
		return false
	}
	for _, v := range state.Enabled {
		if v == id {
			return true
		}
	}
	return false
}

// SetEnabled 启用或关闭插件并落盘；id 不在注册表里时返回错误。
func (r *Registry) SetEnabled(id string, enabled bool) error {
	if _, ok := r.Get(id); !ok {
		return errors.New("插件不存在: " + id)
	}
	return r.store.SetPluginEnabled(id, enabled)
}
