package store

import (
	"os"
	"path/filepath"
)

// sessionSourcesVersion 是 session_sources.json 的当前结构版本。
const sessionSourcesVersion = 1

// SessionSourcesState 是 session_sources.json 的结构。Sources 只记录用户显式保存过的来源开关，
// 缺失的键由上层按来源默认值处理，文件损坏时同样回退默认值。
type SessionSourcesState struct {
	Version int             `json:"version"`
	Sources map[string]bool `json:"sources"`
}

// sessionSourcesPath 返回会话来源开关文件路径。
func (s *Store) sessionSourcesPath() string { return filepath.Join(s.root, "session_sources.json") }

// SessionSources 读取会话来源开关；文件不存在时返回空映射，不返回错误。
// 文件损坏时返回空映射连同错误，调用方按来源默认值处理，下次写入会覆盖坏文件。
func (s *Store) SessionSources() (SessionSourcesState, error) {
	fallback := SessionSourcesState{Version: sessionSourcesVersion, Sources: map[string]bool{}}

	var state SessionSourcesState
	err := readJSON(s.sessionSourcesPath(), &state)
	if os.IsNotExist(err) {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	if state.Version == 0 {
		state.Version = sessionSourcesVersion
	}
	if state.Sources == nil {
		state.Sources = map[string]bool{}
	}
	return state, nil
}

// SetSessionSourceEnabled 保存单个会话来源的开关并立即落盘。
// 文件损坏时用干净状态覆盖；id 是否合法由上层负责，store 只做存取。
func (s *Store) SetSessionSourceEnabled(id string, enabled bool) error {
	state, err := s.SessionSources()
	if err != nil {
		state = SessionSourcesState{Version: sessionSourcesVersion, Sources: map[string]bool{}}
	}
	state.Version = sessionSourcesVersion
	if state.Sources == nil {
		state.Sources = map[string]bool{}
	}
	state.Sources[id] = enabled
	return writeJSON(s.sessionSourcesPath(), state)
}
