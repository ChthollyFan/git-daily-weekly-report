package store

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Card 是应用里的一张仓库卡片。
type Card struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Name        string `json:"name"`
	ReportDir   string `json:"reportDir"`
	BranchScope string `json:"branchScope"`
	// AuthorEmails 为空表示不按作者过滤；新增卡片时自动取该仓库的 user.email。
	AuthorEmails []string `json:"authorEmails"`
	CreatedAt    string   `json:"createdAt"`
}

// Settings 是全局设置。
// 关闭窗口的两种行为：直接退出进程，或者收进托盘继续跑定时计划。
const (
	CloseActionExit = "exit"
	CloseActionTray = "tray"
)

type Settings struct {
	Provider         string `json:"provider"`
	BaseURL          string `json:"baseUrl"`
	Model            string `json:"model"`
	APIKeyConfigured bool   `json:"apiKeyConfigured"`
	IncludeWorktree  bool   `json:"includeWorktreeChanges"`
	CloseAction      string `json:"closeAction"`
	// ProxyMode 控制更新请求走不走代理：auto 跟随系统、off 直连、custom 用 ProxyURL
	ProxyMode string `json:"proxyMode"`
	ProxyURL  string `json:"proxyUrl"`
}

// ProxyMode 的取值，与界面上的「自动 / 关闭 / 自定义」三段一一对应。
const (
	ProxyModeAuto   = "auto"
	ProxyModeOff    = "off"
	ProxyModeCustom = "custom"
)

// Store 管理 app 目录下的两个 JSON 文件。
type Store struct {
	root string
}

// New 以数据目录构造 Store，目录不存在时由写入时按需创建。
func New(root string) *Store {
	return &Store{root: root}
}

// Root 返回数据目录。
func (s *Store) Root() string { return s.root }

// cardsPath 返回卡片文件路径。
func (s *Store) cardsPath() string { return filepath.Join(s.root, "cards.json") }

// settingsPath 返回设置文件路径。
func (s *Store) settingsPath() string { return filepath.Join(s.root, "settings.json") }

// Cards 读取卡片列表，文件不存在时返回空列表。
func (s *Store) Cards() ([]Card, error) {
	var cards []Card
	err := readJSON(s.cardsPath(), &cards)
	if os.IsNotExist(err) {
		return []Card{}, nil
	}
	if err != nil {
		return nil, err
	}
	return cards, nil
}

// Settings 读取设置，文件不存在时返回默认值。
// 密钥状态以 secrets.json 能否读出为准，避免两个文件各记一份而漂移。
func (s *Store) Settings() (Settings, error) {
	var set Settings
	err := readJSON(s.settingsPath(), &set)
	if os.IsNotExist(err) {
		set = Settings{BaseURL: "https://api.deepseek.com", Model: "deepseek-chat", CloseAction: CloseActionExit}
	} else if err != nil {
		return Settings{}, err
	}
	// 老版本的 settings.json 里没有这个字段，补上默认值，避免上层拿到空串
	if set.CloseAction == "" {
		set.CloseAction = CloseActionExit
	}
	// 代理默认跟随系统（auto）：国内直连 GitHub 经常超时，系统代理往往已经配好
	if set.ProxyMode == "" {
		set.ProxyMode = ProxyModeAuto
	}
	set.APIKeyConfigured = s.HasAPIKey()
	return set, nil
}

// SaveSettings 覆盖写入设置。apiKeyConfigured 由 secrets.json 推导，不写进文件。
func (s *Store) SaveSettings(set Settings) error {
	set.APIKeyConfigured = false
	return writeJSON(s.settingsPath(), set)
}

// AddCard 添加一张卡片；路径已存在时返回已有卡片且不新建。
func (s *Store) AddCard(path string) (Card, bool, error) {
	clean := filepath.Clean(path)
	cards, err := s.Cards()
	if err != nil {
		return Card{}, false, err
	}
	for _, c := range cards {
		if strings.EqualFold(filepath.Clean(c.Path), clean) {
			return c, false, nil
		}
	}

	card := Card{
		ID:           cardID(clean),
		Path:         clean,
		Name:         filepath.Base(clean),
		ReportDir:    resolveReportDir(clean, cards),
		BranchScope:  "current",
		AuthorEmails: detectAuthorEmail(clean),
		CreatedAt:    nowString(),
	}
	cards = append(cards, card)
	if err := writeJSON(s.cardsPath(), cards); err != nil {
		return Card{}, false, err
	}
	return card, true, nil
}

// detectAuthorEmail 读该仓库本地配置的 user.email；读不到就留空，留空即不过滤作者。
// 必须加 --local：不加会读到 ~/.gitconfig 里的全局邮箱，非 git 目录也会被当成有主。
func detectAuthorEmail(repoPath string) []string {
	out, err := exec.Command("git", "-C", repoPath, "config", "--local", "user.email").Output()
	if err != nil {
		return nil
	}
	email := strings.TrimSpace(string(out))
	if email == "" {
		return nil
	}
	return []string{email}
}

// RemoveCard 按 id 删除卡片。
func (s *Store) RemoveCard(id string) error {
	cards, err := s.Cards()
	if err != nil {
		return err
	}
	kept := cards[:0]
	for _, c := range cards {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	return writeJSON(s.cardsPath(), kept)
}

// cardID 用归一化路径算稳定 id，同一仓库永远得到同一个值。
func cardID(clean string) string {
	sum := sha1.Sum([]byte(strings.ToLower(clean)))
	return hex.EncodeToString(sum[:])[:8]
}

// resolveReportDir 让每张卡的存档目录互不撞车：先试目录名，撞了就加 id 前缀。
func resolveReportDir(path string, cards []Card) string {
	base := filepath.Base(path)
	used := func(name string) bool {
		for _, c := range cards {
			if c.ReportDir == name {
				return true
			}
		}
		return false
	}
	if !used(base) {
		return base
	}
	return fmt.Sprintf("%s-%s", base, cardID(filepath.Clean(path))[:4])
}

// readJSON 读取并解析 JSON 文件。
func readJSON(path string, out interface{}) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// writeJSON 以两空格缩进写入 JSON 文件，父目录不存在时自动创建。
func writeJSON(path string, v interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Card 按 id 取单张卡片。
func (s *Store) Card(id string) (Card, bool) {
	cards, err := s.Cards()
	if err != nil {
		return Card{}, false
	}
	for _, c := range cards {
		if c.ID == id {
			return c, true
		}
	}
	return Card{}, false
}

// RemoveCardKeepReports 删卡片；keep 为 true 时报告文件留在磁盘上，重新添加同路径仓库会带回。
func (s *Store) RemoveCardKeepReports(id string, keep bool) error {
	card, ok := s.Card(id)
	if !ok {
		return os.ErrNotExist
	}
	if !keep {
		if err := os.RemoveAll(filepath.Join(filepath.Dir(s.root), "reports", card.ReportDir)); err != nil {
			return err
		}
	}
	return s.RemoveCard(id)
}

// DeleteReport 删掉单份报告，reportID 形如 2026-12-01-daily。
func (s *Store) DeleteReport(cardID, reportID string) error {
	card, ok := s.Card(cardID)
	if !ok {
		return os.ErrNotExist
	}
	date, kind, ok := SplitReportID(reportID)
	if !ok {
		return errors.New("报告标识格式不对")
	}
	return os.Remove(s.ReportPath(card.ReportDir, date, kind))
}

// SplitReportID 把 2026-12-01-daily 拆成日期与类型。
// 只认短横线一种格式：前后端传的都是这种，避免两套分隔符同时存在。
func SplitReportID(id string) (string, string, bool) {
	for _, k := range []string{"daily", "weekly"} {
		if strings.HasSuffix(id, "-"+k) && len(id) > len(k)+1 {
			return strings.TrimSuffix(id, "-"+k), k, true
		}
	}
	return "", "", false
}
