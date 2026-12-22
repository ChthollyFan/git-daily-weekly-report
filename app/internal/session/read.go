package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	zstdMagic = 0xFD2FB528

	surfaceSystemMessage    = "system/message"
	surfaceDeveloperMessage = "developer/message"
	surfaceUserMessage      = "user/message"
	surfaceAssistantMessage = "assistant/message"
	surfaceToolResult       = "tool/result"
)

// sessionHeader 是会话日志首行的元数据，只保留筛选与校验需要的字段。
type sessionHeader struct {
	Type            string `json:"type"`
	Version         int    `json:"version"`
	ID              string `json:"id"`
	CreatedAt       int64  `json:"createdAt"`
	Cwd             string `json:"cwd"`
	IsSeeded        bool   `json:"isSeeded"`
	DelegationDepth int    `json:"delegationDepth"`
	ParentSession   string `json:"parentSession"`
	Origin          string `json:"origin"`
}

// sessionEvent 是 JSONL 中的一行事件信封。
type sessionEvent struct {
	Type      string          `json:"type"`
	Seq       int64           `json:"seq"`
	Time      int64           `json:"time"`
	Data      json.RawMessage `json:"data"`
	Ignorable bool            `json:"ignorable"`
	SurfaceOp json.RawMessage `json:"surfaceOp"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type userMessageData struct {
	Role    string         `json:"role"`
	Content []contentBlock `json:"content"`
	Source  *struct {
		Kind string `json:"kind"`
	} `json:"source"`
}

type assistantMessageData struct {
	Message struct {
		Role    string         `json:"role"`
		Content []contentBlock `json:"content"`
	} `json:"message"`
	Interrupted bool `json:"interrupted"`
}

// surfaceNode 是折叠后模型可见的一个 surface 节点；非正文节点 Role/Text 为空但仍参与替换。
type surfaceNode struct {
	Seq  int64
	Time int64
	Role string
	Text string
}

type zstdFrame struct {
	Start int
	End   int
}

// errSessionChanged 表示读取期间会话文件仍在变化，需要重新读取快照。
var errSessionChanged = errors.New("会话文件在读取期间仍在变化")

// loadSessionPlaintext 以快照方式读取并解码会话文件，返回完整帧拼出的 JSONL 文本。
// 文件持续变化时重试，最终失败；稳定文件末尾的残帧重试后丢弃，不抢救。
func (d *DSH) loadSessionPlaintext(ctx context.Context, path string) ([]byte, error) {
	retries := d.maxRetries
	if retries < 1 {
		retries = 1
	}
	var lastPlain []byte
	var lastChanged error
	var sawTorn bool
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			if err := sleepContext(ctx, d.retryDelay); err != nil {
				return nil, err
			}
		}
		plain, torn, changed, err := readSessionSnapshot(path)
		if err != nil {
			return nil, err
		}
		if changed {
			lastChanged = errSessionChanged
			continue
		}
		lastChanged = nil
		lastPlain = plain
		sawTorn = torn
		if !torn {
			return plain, nil
		}
	}
	if lastChanged != nil {
		return nil, lastChanged
	}
	if sawTorn {
		// 残帧已由 scanZstdFrames 排除，这里只返回完整帧的数据。
		return lastPlain, nil
	}
	return lastPlain, nil
}

// readSessionSnapshot 执行一次 stat→read→stat，并在内存里扫描、解压完整帧。
// changed 表示前后 stat 不一致；torn 表示文件尾部存在不完整帧。
func readSessionSnapshot(path string) (plain []byte, torn bool, changed bool, err error) {
	before, err := os.Stat(path)
	if err != nil {
		return nil, false, false, fmt.Errorf("无法访问会话文件: %w", err)
	}
	if !before.Mode().IsRegular() {
		return nil, false, false, errors.New("会话文件不是普通文件")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, false, fmt.Errorf("读取会话文件失败: %w", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		return nil, false, false, fmt.Errorf("读取后无法访问会话文件: %w", err)
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, false, true, nil
	}

	frames, tornStart, err := scanZstdFrames(data)
	if err != nil {
		return nil, false, false, err
	}
	decoder, err := zstd.NewReader(nil)
	if err != nil {
		return nil, false, false, fmt.Errorf("初始化 zstd 解码器失败: %w", err)
	}
	defer decoder.Close()
	for i, frame := range frames {
		out, err := decoder.DecodeAll(data[frame.Start:frame.End], nil)
		if err != nil {
			return nil, false, false, fmt.Errorf("解压第 %d 帧失败: %w", i+1, err)
		}
		plain = append(plain, out...)
	}
	return plain, tornStart >= 0, false, nil
}

// sleepContext 等待指定时长，期间响应上下文取消。
func sleepContext(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// scanZstdFrames 按 DSH 的口径扫描完整 zstd 帧，返回帧范围与首个残帧的起点。
// 结构损坏的帧头/block（magic、保留位、保留 block 类型）直接报错；数据截断视为残帧。
func scanZstdFrames(data []byte) ([]zstdFrame, int, error) {
	var frames []zstdFrame
	offset := 0
	n := len(data)
	frameNo := 0
	for offset < n {
		frameNo++
		frameStart := offset
		if n-offset < 4 {
			return frames, frameStart, nil
		}
		magic := binary.LittleEndian.Uint32(data[offset : offset+4])
		offset += 4
		if magic != zstdMagic {
			return nil, -1, fmt.Errorf("第 %d 帧 zstd magic 不正确", frameNo)
		}
		if offset >= n {
			return frames, frameStart, nil
		}
		descriptor := data[offset]
		offset++
		if descriptor&0x18 != 0 {
			return nil, -1, fmt.Errorf("第 %d 帧 zstd 帧头含保留位", frameNo)
		}
		contentSizeFlag := descriptor >> 6
		singleSegment := descriptor&0x20 != 0
		hasChecksum := descriptor&0x04 != 0
		dictionaryFlag := descriptor & 0x03
		dictionaryBytes := int(dictionaryFlag)
		if dictionaryFlag == 3 {
			dictionaryBytes = 4
		}
		contentSizeBytes := 0
		if contentSizeFlag == 0 {
			if singleSegment {
				contentSizeBytes = 1
			}
		} else {
			contentSizeBytes = 1 << contentSizeFlag
		}
		headerRemaining := dictionaryBytes + contentSizeBytes
		if !singleSegment {
			headerRemaining++
		}
		if n-offset < headerRemaining {
			return frames, frameStart, nil
		}
		offset += headerRemaining

		for {
			if n-offset < 3 {
				return frames, frameStart, nil
			}
			blockHeader := uint32(data[offset]) | uint32(data[offset+1])<<8 | uint32(data[offset+2])<<16
			offset += 3
			lastBlock := blockHeader&0x01 != 0
			blockType := (blockHeader >> 1) & 0x03
			blockSize := int(blockHeader >> 3)
			if blockType == 3 {
				return nil, -1, fmt.Errorf("第 %d 帧含保留 block 类型", frameNo)
			}
			payloadBytes := blockSize
			if blockType == 1 {
				payloadBytes = 1
			}
			if n-offset < payloadBytes {
				return frames, frameStart, nil
			}
			offset += payloadBytes
			if lastBlock {
				break
			}
		}
		if hasChecksum {
			if n-offset < 4 {
				return frames, frameStart, nil
			}
			offset += 4
		}
		frames = append(frames, zstdFrame{Start: frameStart, End: offset})
	}
	return frames, -1, nil
}

// parseSessionLog 解析 JSONL 文本，返回 header、事件列表以及是否因来源筛选跳过。
func parseSessionLog(plain []byte, cwd string) (header sessionHeader, events []sessionEvent, skip bool, err error) {
	if len(plain) == 0 {
		return header, nil, false, errors.New("会话文件为空")
	}
	end := bytes.LastIndexByte(plain, '\n')
	if end < 0 {
		return header, nil, false, errors.New("会话文件没有完整的 JSON 行")
	}
	complete := plain[:end+1]
	lines := bytes.Split(complete, []byte{'\n'})
	headerSeen := false
	for i, rawLine := range lines {
		line := bytes.TrimSpace(rawLine)
		if len(line) == 0 {
			continue
		}
		if !headerSeen {
			if err := json.Unmarshal(line, &header); err != nil {
				return header, nil, false, fmt.Errorf("第 %d 行会话头不是有效 JSON: %w", i+1, err)
			}
			if header.Type != "session" {
				return header, nil, false, fmt.Errorf("首行不是会话头: type=%q", header.Type)
			}
			if header.Version != 4 {
				return header, nil, false, fmt.Errorf("不支持的会话版本 %d（只支持 v4）", header.Version)
			}
			if strings.TrimSpace(header.ID) == "" {
				return header, nil, false, errors.New("会话头缺少 id")
			}
			headerSeen = true
			if header.Origin == "subagent" || header.DelegationDepth > 0 {
				skip = true
			}
			if !sameCwd(header.Cwd, cwd) {
				skip = true
			}
			if skip {
				return header, nil, true, nil
			}
			continue
		}
		var ev sessionEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return header, nil, false, fmt.Errorf("第 %d 行事件不是有效 JSON: %w", i+1, err)
		}
		events = append(events, ev)
	}
	if !headerSeen {
		return header, nil, false, errors.New("会话文件缺少会话头")
	}
	return header, events, false, nil
}

// sameCwd 以规范化绝对路径比较会话 header.cwd 与目标工作区。
func sameCwd(headerCwd, cwd string) bool {
	if headerCwd == "" {
		return false
	}
	norm, err := normalizeCwd(headerCwd)
	if err != nil {
		norm = filepath.Clean(headerCwd)
	}
	return norm == cwd
}

// ownStart 返回当前会话自有事件的起始下标：最后一条 inherited=true 的 session/end-seed 之后。
func ownStart(events []sessionEvent) int {
	start := 0
	for i, ev := range events {
		if ev.Type != "session/end-seed" {
			continue
		}
		var data struct {
			Inherited bool `json:"inherited"`
		}
		if err := json.Unmarshal(ev.Data, &data); err == nil && data.Inherited {
			start = i + 1
		}
	}
	return start
}

// foldSurface 按 surfaceOp 折叠事件，返回 current surface 上的节点序列。
func foldSurface(events []sessionEvent) ([]surfaceNode, error) {
	surface := make([]surfaceNode, 0, len(events))
	for _, ev := range events {
		if !isSurfaceEvent(ev.Type) {
			continue
		}
		isAppend, startSeq, endSeq, err := parseSurfaceOp(ev.SurfaceOp, ev.Seq)
		if err != nil {
			return nil, fmt.Errorf("事件 seq=%d（%s）的 surfaceOp 无效: %w", ev.Seq, ev.Type, err)
		}
		node, err := deriveSurfaceNode(ev)
		if err != nil {
			return nil, err
		}
		if isAppend {
			surface = append(surface, node)
			continue
		}
		kept := surface[:0]
		for _, existing := range surface {
			if existing.Seq < startSeq || existing.Seq > endSeq {
				kept = append(kept, existing)
			}
		}
		surface = append(kept, node)
	}
	return surface, nil
}

// isSurfaceEvent 判断事件是否属于 5 种产生 surface 节点的事件类型。
func isSurfaceEvent(eventType string) bool {
	switch eventType {
	case surfaceSystemMessage, surfaceDeveloperMessage, surfaceUserMessage, surfaceAssistantMessage, surfaceToolResult:
		return true
	default:
		return false
	}
}

// parseSurfaceOp 解析 append 或 replace 操作，并校验替换范围在当前事件之前。
func parseSurfaceOp(raw json.RawMessage, currentSeq int64) (isAppend bool, startSeq, endSeq int64, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false, 0, 0, errors.New("缺少 surfaceOp")
	}
	if trimmed[0] == '"' {
		var op string
		if err := json.Unmarshal(trimmed, &op); err != nil {
			return false, 0, 0, err
		}
		if op != "append" {
			return false, 0, 0, fmt.Errorf("未知 surfaceOp %q", op)
		}
		return true, 0, 0, nil
	}
	var op struct {
		Op       string `json:"op"`
		StartSeq *int64 `json:"startSeq"`
		EndSeq   *int64 `json:"endSeq"`
	}
	if err := json.Unmarshal(trimmed, &op); err != nil {
		return false, 0, 0, err
	}
	if op.Op != "replace" {
		return false, 0, 0, fmt.Errorf("未知 surfaceOp 对象 op=%q", op.Op)
	}
	if op.StartSeq == nil || op.EndSeq == nil {
		return false, 0, 0, errors.New("replace 缺少 startSeq 或 endSeq")
	}
	if *op.StartSeq < 0 || *op.EndSeq < *op.StartSeq {
		return false, 0, 0, fmt.Errorf("replace 范围无效: [%d, %d]", *op.StartSeq, *op.EndSeq)
	}
	if *op.StartSeq >= currentSeq || *op.EndSeq >= currentSeq {
		return false, 0, 0, fmt.Errorf("replace 范围 [%d, %d] 不在当前 seq=%d 之前", *op.StartSeq, *op.EndSeq, currentSeq)
	}
	return false, *op.StartSeq, *op.EndSeq, nil
}

// deriveSurfaceNode 从 surface 事件里抽出正文；只保留人类用户与助手 text 块，其余节点留空参与折叠。
func deriveSurfaceNode(ev sessionEvent) (surfaceNode, error) {
	node := surfaceNode{Seq: ev.Seq, Time: ev.Time}
	switch ev.Type {
	case surfaceUserMessage:
		var data userMessageData
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			return node, fmt.Errorf("事件 seq=%d 的 user/message 数据无效: %w", ev.Seq, err)
		}
		if data.Source == nil || data.Source.Kind != "user" {
			return node, nil
		}
		node.Role = RoleUser
		node.Text = joinTextBlocks(data.Content)
	case surfaceAssistantMessage:
		var data assistantMessageData
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			return node, fmt.Errorf("事件 seq=%d 的 assistant/message 数据无效: %w", ev.Seq, err)
		}
		node.Role = RoleAssistant
		node.Text = joinTextBlocks(data.Message.Content)
	}
	return node, nil
}

// joinTextBlocks 按原顺序用换行连接 type=text 的块，忽略空白块并去掉整体首尾空白。
func joinTextBlocks(blocks []contentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type != "text" || strings.TrimSpace(block.Text) == "" {
			continue
		}
		parts = append(parts, block.Text)
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// buildSession 把 current surface 节点筛成日期范围内的正文消息，并按时间、seq 排序。
func buildSession(id string, nodes []surfaceNode, startMs, endMs int64, loc *time.Location) (Session, bool) {
	candidates := make([]Message, 0, len(nodes))
	for _, node := range nodes {
		if node.Role == "" || node.Text == "" {
			continue
		}
		if node.Time < startMs || node.Time >= endMs {
			continue
		}
		candidates = append(candidates, Message{
			Role: node.Role,
			Text: node.Text,
			Time: time.UnixMilli(node.Time).In(loc),
			Seq:  node.Seq,
		})
	}
	if len(candidates) == 0 {
		return Session{}, false
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if !candidates[i].Time.Equal(candidates[j].Time) {
			return candidates[i].Time.Before(candidates[j].Time)
		}
		return candidates[i].Seq < candidates[j].Seq
	})
	return Session{
		ID:       id,
		Start:    candidates[0].Time,
		End:      candidates[len(candidates)-1].Time,
		Messages: candidates,
	}, true
}
