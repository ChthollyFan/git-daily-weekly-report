package store

import (
	"os"
	"path/filepath"
	"sort"
)

// plugins.json 只记「启用哪几个插件」。插件的名称、简介与图标写在代码里，
// 不在文件里再存一份，避免两边漂移。
const pluginsVersion = 1

// PluginsState 是 plugins.json 的结构。
type PluginsState struct {
	Version int      `json:"version"`
	Enabled []string `json:"enabled"`
}

// pluginsPath 返回插件状态文件路径。
func (s *Store) pluginsPath() string { return filepath.Join(s.root, "plugins.json") }

/**
 * @brief 读取插件启用状态
 * @return 状态与错误；文件不存在时返回「全部关闭」的默认值
 * @note 文件损坏时同样返回默认值并把错误一起给出，调用方可以选择覆盖重写
 */
func (s *Store) Plugins() (PluginsState, error) {
	fallback := PluginsState{Version: pluginsVersion, Enabled: []string{}}

	var state PluginsState
	err := readJSON(s.pluginsPath(), &state)
	if os.IsNotExist(err) {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	if state.Version == 0 {
		state.Version = pluginsVersion
	}
	if state.Enabled == nil {
		state.Enabled = []string{}
	}
	return state, nil
}

/**
 * @brief 启用或关闭一个插件并立即落盘
 * @param id 插件标识
 * @param enabled true 启用，false 关闭
 * @return 写入失败时返回错误
 * @note 关闭一个不在列表里的 id 视为成功；id 是否合法由 plugin 包负责，store 只做存取
 */
func (s *Store) SetPluginEnabled(id string, enabled bool) error {
	state, err := s.Plugins()
	if err != nil {
		// 文件坏了就让这次写入把它覆盖成干净内容，不然用户会一直被卡在读取失败上
		state = PluginsState{Version: pluginsVersion, Enabled: []string{}}
	}
	state.Version = pluginsVersion
	state.Enabled = setMembership(state.Enabled, id, enabled)
	return writeJSON(s.pluginsPath(), state)
}

// setMembership 返回加入或移除 id 之后的新列表，并排序以保证文件内容稳定。
func setMembership(list []string, id string, enabled bool) []string {
	out := make([]string, 0, len(list)+1)
	for _, v := range list {
		if v != id {
			out = append(out, v)
		}
	}
	if enabled {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
