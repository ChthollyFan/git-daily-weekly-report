package plugin

import (
	"fmt"
	"strings"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/prompt"
)

// 风格生效来源的三种取值，前端按它决定状态条的颜色与文案。
const (
	StyleSourcePlugin  = "plugin"  // 插件那份风格正在生效
	StyleSourceApp     = "app"     // 应用自带的那份正在生效
	StyleSourceDefault = "default" // 谁都没改过，用的是随程序内置的默认风格
)

// StyleState 是一次「当前到底用哪份风格」的快照，供界面显示与保存回显。
type StyleState struct {
	Source  string `json:"source"`
	Content string `json:"content"`
	Path    string `json:"path"`
	Note    string `json:"note"`
}

/**
 * @brief 判断当前生效的风格来自哪一份，并带回正文
 * @return 风格快照与读取错误
 * @note 优先级：插件启用且插件风格非空 > 应用自带风格 > 内置默认；
 *       插件启用但内容为空时仍走应用自带风格，并给一句说明，避免用户以为插件坏了
 */
func (r *Registry) StyleState() (StyleState, error) {
	custom, err := r.store.LoadCustomStyle()
	if err != nil {
		return StyleState{}, fmt.Errorf("读取插件风格失败: %w", err)
	}

	appStyle, err := r.store.ReadStyle(prompt.DefaultStyle)
	if err != nil {
		return StyleState{}, fmt.Errorf("读取应用自带风格失败: %w", err)
	}

	path := r.store.CustomStylePath()
	if r.IsEnabled("style") {
		if strings.TrimSpace(custom) != "" {
			return StyleState{Source: StyleSourcePlugin, Content: custom, Path: path}, nil
		}
		return StyleState{
			Source:  StyleSourceApp,
			Content: appStyle,
			Path:    path,
			Note:    "插件已启用，但风格文件还是空的，当前用应用自带风格",
		}, nil
	}

	// 应用自带风格被改过才算独立一份，否则等于内置默认。
	if strings.TrimSpace(appStyle) != strings.TrimSpace(prompt.DefaultStyle) {
		return StyleState{Source: StyleSourceApp, Content: appStyle, Path: r.store.StylePath()}, nil
	}
	return StyleState{Source: StyleSourceDefault, Content: prompt.DefaultStyle, Path: r.store.StylePath()}, nil
}

/**
 * @brief 保存插件风格正文
 * @param content 新的风格正文，空串表示清空
 * @return 写入错误
 * @note 保存即覆盖；未启用时也允许保存，等启用后自动生效
 */
func (r *Registry) SaveCustomStyle(content string) error {
	return r.store.SaveCustomStyle(content)
}

/**
 * @brief 取生成时要用的风格正文
 * @return 风格正文与错误
 * @note 生成链路只关心「用哪段文字」，不关心来源；与 StyleState 保持同一套判定
 */
func (r *Registry) ResolveStyleContent() (string, error) {
	state, err := r.StyleState()
	if err != nil {
		return "", err
	}
	return state.Content, nil
}
