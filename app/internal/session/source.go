// Package session 采集 agent 工具在某个工作区、某段日期内的会话正文，
// 供报告生成链路与 Git 记录合并。每个 agent 工具实现一个 Source，
// 新增工具时只需实现 Source 并注册，不需要改生成链路与界面。
package session

import (
	"context"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
)

// 消息角色，与提示词里的「用户：」「助手：」一一对应。
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Status 描述一个会话来源当前是否可用，供插件页展示路径与状态。
type Status struct {
	Path      string `json:"path"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// Message 是一条纳入报告素材的对话正文。
type Message struct {
	Role string    `json:"role"`
	Text string    `json:"text"`
	Time time.Time `json:"time"`
	Seq  int64     `json:"seq"`
}

// Session 是一个会话在日期范围内筛出的正文与时间范围。
// Start 与 End 取纳入消息的最早与最晚时间；Messages 已按时间与 seq 排好序。
type Session struct {
	ID       string    `json:"id"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Messages []Message `json:"messages"`
}

// Failure 是一次采集里被跳过的会话或不可用目录，由生成链路转成警告。
// SessionID 为空表示来源根目录或工作区目录级失败。
type Failure struct {
	SessionID string `json:"sessionId,omitempty"`
	Path      string `json:"path,omitempty"`
	Reason    string `json:"reason"`
}

// Result 是一次会话采集的结果；坏会话进入 Failures，不影响其余会话。
type Result struct {
	Sessions []Session `json:"sessions"`
	Failures []Failure `json:"failures"`
}

// Source 是一个 agent 工具会话来源的统一接缝。
type Source interface {
	// ID 是来源的稳定标识，用于开关存储与接口返回。
	ID() string
	// Name 是显示名。
	Name() string
	// Summary 是一句说明，展示在插件页来源列表里。
	Summary() string
	// DefaultEnabled 表示用户没有显式设置开关时的默认状态。
	DefaultEnabled() bool
	// Status 返回当前路径与可用性；每次实时探测，不缓存。
	Status() Status
	// Collect 按工作区路径与日期范围（首尾都含）采集正文。
	Collect(ctx context.Context, repoPath string, dates collect.DateRange) (Result, error)
}

// Registry 保存已注册的会话来源；首期只有 DeepSeek Harness。
type Registry struct {
	sources []Source
}

// NewRegistry 构造来源注册表，按传入顺序返回。
func NewRegistry(sources ...Source) *Registry {
	return &Registry{sources: append([]Source(nil), sources...)}
}

// DefaultRegistry 构造带全部内置来源的注册表。
func DefaultRegistry() *Registry {
	return NewRegistry(NewDSHSource())
}

// All 返回全部来源的副本。
func (r *Registry) All() []Source {
	return append([]Source(nil), r.sources...)
}

// Get 按来源 ID 查找。
func (r *Registry) Get(id string) (Source, bool) {
	for _, src := range r.sources {
		if src.ID() == id {
			return src, true
		}
	}
	return nil, false
}
