package store

import (
	"os"
	"path/filepath"
	"strings"
)

// 风格文件放在数据目录的 style 子目录里，与设置、报告分开，方便用户单独备份或编辑。
const (
	styleDir      = "style"
	styleFileName = "report-style.md"
)

/**
 * @brief 返回数据目录里风格文件的绝对路径
 * @return 风格文件路径，文件可能尚不存在
 */
func (s *Store) StylePath() string {
	return filepath.Join(s.Root(), styleDir, styleFileName)
}

/**
 * @brief 确保风格文件存在：缺失或内容为空时写入默认风格，已有内容绝不覆盖
 * @param defaultContent 随程序内置的默认风格
 * @return 风格文件路径与错误
 * @note 用「存在且非空」判定，用户改过的内容不会因为重新启动被还原
 */
func (s *Store) EnsureStyle(defaultContent string) (string, error) {
	path := s.StylePath()
	if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) != "" {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, err
	}
	body := strings.TrimSpace(defaultContent)
	if body == "" {
		return path, nil
	}
	if err := os.WriteFile(path, []byte(body+"\n"), 0o644); err != nil {
		return path, err
	}
	return path, nil
}

/**
 * @brief 读取风格文件内容
 * @param defaultContent 文件缺失或为空时使用的兜底内容
 * @return 风格文本与错误；即使出错也会返回兜底内容供继续生成
 */
func (s *Store) ReadStyle(defaultContent string) (string, error) {
	path, err := s.EnsureStyle(defaultContent)
	if err != nil {
		return defaultContent, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return defaultContent, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return defaultContent, nil
	}
	return string(data), nil
}
