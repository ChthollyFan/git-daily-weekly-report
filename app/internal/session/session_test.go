package session

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/klauspost/compress/zstd"
)

func TestProjectKey(t *testing.T) {
	cases := []struct {
		cwd  string
		want string
	}{
		{`C:\Users\zhangweimo\VscodeProject\git-daily-weekly-report`, `--C-Users-zhangweimo-VscodeProject-git-daily-weekly-report--`},
		{"/home/user/repo", "--home-user-repo--"},
		{"/a//b::c", "--a-b-c--"},
		{`C:\项目\a~b`, `--C-~9879~76EE-a~007Eb--`},
		{"///", "--root--"},
		{strings.Repeat("a", 300), "--" + strings.Repeat("a", 251) + "--"},
	}
	for _, tc := range cases {
		got, err := projectKey(tc.cwd)
		if err != nil {
			t.Fatalf("projectKey(%q) 返回错误: %v", tc.cwd, err)
		}
		if got != tc.want {
			t.Errorf("projectKey(%q) = %q，期望 %q", tc.cwd, got, tc.want)
		}
	}
	if _, err := projectKey(""); err == nil {
		t.Error("空路径应返回错误")
	}
}

func TestResolveDSHHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("无法获取用户主目录: %v", err)
	}
	t.Setenv("DSH_HOME", "   ")
	got, err := resolveDSHHome()
	if err != nil {
		t.Fatalf("空白 DSH_HOME 解析失败: %v", err)
	}
	wantDefault := filepath.Join(home, ".dsh")
	if abs, err := filepath.Abs(wantDefault); err == nil {
		wantDefault = abs
	}
	if got != wantDefault {
		t.Errorf("空白 DSH_HOME 解析为 %q，期望 %q", got, wantDefault)
	}

	custom := t.TempDir()
	t.Setenv("DSH_HOME", custom)
	got, err = resolveDSHHome()
	if err != nil {
		t.Fatalf("自定义 DSH_HOME 解析失败: %v", err)
	}
	if got != custom {
		t.Errorf("自定义 DSH_HOME 解析为 %q，期望 %q", got, custom)
	}

	t.Setenv("DSH_HOME", "~/dsh-custom")
	got, err = resolveDSHHome()
	if err != nil {
		t.Fatalf("波浪号 DSH_HOME 解析失败: %v", err)
	}
	wantTilde := filepath.Join(home, "dsh-custom")
	if abs, err := filepath.Abs(wantTilde); err == nil {
		wantTilde = abs
	}
	if got != wantTilde {
		t.Errorf("波浪号 DSH_HOME 解析为 %q，期望 %q", got, wantTilde)
	}

	rawSpaces := "  " + filepath.Join(t.TempDir(), "dsh") + "  "
	t.Setenv("DSH_HOME", rawSpaces)
	got, err = resolveDSHHome()
	if err != nil {
		t.Fatalf("带空格 DSH_HOME 解析失败: %v", err)
	}
	wantSpaces, _ := filepath.Abs(rawSpaces)
	if got != wantSpaces {
		t.Errorf("非空 DSH_HOME 应保留原值: 得到 %q，期望 %q", got, wantSpaces)
	}
}

func encodeFrame(t *testing.T, data []byte) []byte {
	t.Helper()
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatalf("创建 zstd 编码器失败: %v", err)
	}
	defer enc.Close()
	return enc.EncodeAll(data, nil)
}

func TestScanZstdFrames(t *testing.T) {
	f1 := encodeFrame(t, []byte("abc\n"))
	f2 := encodeFrame(t, []byte("def\n"))
	data := append(append([]byte(nil), f1...), f2...)

	frames, tornStart, err := scanZstdFrames(data)
	if err != nil {
		t.Fatalf("扫描完整帧失败: %v", err)
	}
	if tornStart != -1 {
		t.Fatalf("完整帧不应报告残帧，得到 %d", tornStart)
	}
	if len(frames) != 2 {
		t.Fatalf("帧数 = %d，期望 2", len(frames))
	}
	if frames[0].Start != 0 || frames[0].End != len(f1) || frames[1].Start != len(f1) || frames[1].End != len(data) {
		t.Fatalf("帧范围不正确: %+v", frames)
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatalf("创建 zstd 解码器失败: %v", err)
	}
	defer dec.Close()
	out, err := dec.DecodeAll(data[frames[0].Start:frames[0].End], nil)
	if err != nil || string(out) != "abc\n" {
		t.Fatalf("首帧解码结果不正确: %q, err=%v", out, err)
	}

	// 第二帧被截断时应只保留完整的第一帧。
	truncated := append([]byte(nil), data[:len(data)-3]...)
	frames, tornStart, err = scanZstdFrames(truncated)
	if err != nil {
		t.Fatalf("扫描截断帧失败: %v", err)
	}
	if len(frames) != 1 || tornStart != len(f1) {
		t.Fatalf("截断帧结果不正确: frames=%+v torn=%d", frames, tornStart)
	}

	// 只追加 3 字节帧头也应判定为残帧。
	partialHeader := append(append([]byte(nil), f1...), 0x28, 0xb5, 0x2f)
	frames, tornStart, err = scanZstdFrames(partialHeader)
	if err != nil {
		t.Fatalf("扫描残帧头失败: %v", err)
	}
	if len(frames) != 1 || tornStart != len(f1) {
		t.Fatalf("残帧头结果不正确: frames=%+v torn=%d", frames, tornStart)
	}

	// magic 不正确属于结构损坏。
	badMagic := append([]byte(nil), f1...)
	badMagic[0] = 0x00
	if _, _, err := scanZstdFrames(badMagic); err == nil {
		t.Error("错误 magic 应返回错误")
	}

	// 帧头保留位必须报错。
	badDescriptor := append([]byte(nil), f1...)
	badDescriptor[4] |= 0x08
	if _, _, err := scanZstdFrames(badDescriptor); err == nil {
		t.Error("帧头保留位应返回错误")
	}

	// 手工构造保留 block 类型的帧：magic、单段帧头、1 字节内容长度、块头。
	raw := make([]byte, 0, 12)
	var magic [4]byte
	binary.LittleEndian.PutUint32(magic[:], zstdMagic)
	raw = append(raw, magic[:]...)
	raw = append(raw, 0x20, 0x00)
	raw = append(raw, 0x07, 0x00, 0x00)
	if _, _, err := scanZstdFrames(raw); err == nil {
		t.Error("保留 block 类型应返回错误")
	}
}

func TestFoldSurfaceReplaceAndInvalidOp(t *testing.T) {
	userData := json.RawMessage(`{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"old"}]}`)
	assistantData := json.RawMessage(`{"message":{"content":[{"type":"text","text":"old answer"}]}}`)
	systemData := json.RawMessage(`{"message":{"content":[{"type":"text","text":"summary"}]}}`)
	newUserData := json.RawMessage(`{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"new"}]}`)
	events := []sessionEvent{
		{Type: surfaceUserMessage, Seq: 1, Time: 100, Data: userData, SurfaceOp: json.RawMessage(`"append"`)},
		{Type: surfaceAssistantMessage, Seq: 2, Time: 101, Data: assistantData, SurfaceOp: json.RawMessage(`"append"`)},
		{Type: surfaceSystemMessage, Seq: 3, Time: 102, Data: systemData, SurfaceOp: json.RawMessage(`{"op":"replace","startSeq":1,"endSeq":2}`)},
		{Type: surfaceUserMessage, Seq: 4, Time: 103, Data: newUserData, SurfaceOp: json.RawMessage(`"append"`)},
	}
	nodes, err := foldSurface(events)
	if err != nil {
		t.Fatalf("折叠 surface 失败: %v", err)
	}
	if len(nodes) != 2 || nodes[0].Seq != 3 || nodes[0].Role != "" || nodes[1].Seq != 4 || nodes[1].Text != "new" {
		t.Fatalf("折叠结果不正确: %+v", nodes)
	}

	// replace 的范围必须在当前事件之前。
	_, err = foldSurface([]sessionEvent{
		{Type: surfaceUserMessage, Seq: 1, Time: 1, Data: newUserData, SurfaceOp: json.RawMessage(`"append"`)},
		{Type: surfaceUserMessage, Seq: 2, Time: 2, Data: newUserData, SurfaceOp: json.RawMessage(`{"op":"replace","startSeq":1,"endSeq":2}`)},
	})
	if err == nil || !strings.Contains(err.Error(), "不在当前 seq") {
		t.Fatalf("非法 replace 范围应报错，得到 %v", err)
	}

	// surface 事件缺少 surfaceOp 应报错。
	_, err = foldSurface([]sessionEvent{
		{Type: surfaceUserMessage, Seq: 1, Time: 1, Data: newUserData},
	})
	if err == nil || !strings.Contains(err.Error(), "缺少 surfaceOp") {
		t.Fatalf("缺少 surfaceOp 应报错，得到 %v", err)
	}
}

func newTestDSH(t *testing.T) (*DSH, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("DSH_HOME", root)
	dsh := NewDSHSource()
	dsh.retryDelay = time.Millisecond
	return dsh, root
}

func dayRange(day time.Time) collect.DateRange {
	return collect.DateRange{Start: day, End: day}
}

func testProjectDir(t *testing.T, root, cwd string) string {
	t.Helper()
	key, err := projectKey(cwd)
	if err != nil {
		t.Fatalf("计算 projectKey 失败: %v", err)
	}
	return filepath.Join(root, "sessions", key)
}

func writeRawSession(t *testing.T, root, cwd, dirName string, data []byte) string {
	t.Helper()
	dir := filepath.Join(testProjectDir(t, root, cwd), dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建会话目录失败: %v", err)
	}
	path := filepath.Join(dir, sessionFileName)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写入会话文件失败: %v", err)
	}
	return path
}

func writeSession(t *testing.T, root, cwd, dirName, id string, headerOverride map[string]any, events []map[string]any, tail []byte) string {
	t.Helper()
	header := map[string]any{
		"type":            "session",
		"version":         4,
		"id":              id,
		"createdAt":       0,
		"cwd":             cwd,
		"isSeeded":        false,
		"delegationDepth": 0,
	}
	for k, v := range headerOverride {
		header[k] = v
	}
	headerLine, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("编码会话头失败: %v", err)
	}
	fileData := encodeFrame(t, append(headerLine, '\n'))
	// 每两行事件打一帧，覆盖帧内多行与多帧拼接。
	for i := 0; i < len(events); i += 2 {
		var frameText []byte
		end := i + 2
		if end > len(events) {
			end = len(events)
		}
		for _, ev := range events[i:end] {
			line, err := json.Marshal(ev)
			if err != nil {
				t.Fatalf("编码事件失败: %v", err)
			}
			frameText = append(frameText, line...)
			frameText = append(frameText, '\n')
		}
		fileData = append(fileData, encodeFrame(t, frameText)...)
	}
	fileData = append(fileData, tail...)
	return writeRawSession(t, root, cwd, dirName, fileData)
}

func textBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

func reasoningBlock(text string) map[string]any {
	return map[string]any{"type": "reasoning", "text": text}
}

func toolCallBlock() map[string]any {
	return map[string]any{"type": "tool-call", "callId": "call-1", "name": "bash", "arguments": "{}"}
}

func userEvent(seq, ms int64, text, sourceKind string, op any) map[string]any {
	ev := map[string]any{
		"type": "user/message",
		"seq":  seq,
		"time": ms,
		"data": map[string]any{
			"role":    "user",
			"id":      fmt.Sprintf("user-%d", seq),
			"content": []any{textBlock(text)},
			"source":  map[string]any{"kind": sourceKind},
		},
	}
	if op != nil {
		ev["surfaceOp"] = op
	}
	return ev
}

func assistantEvent(seq, ms int64, blocks []map[string]any, interrupted bool, op any) map[string]any {
	content := make([]any, 0, len(blocks))
	for _, block := range blocks {
		content = append(content, block)
	}
	data := map[string]any{
		"turn": 1,
		"step": 1,
		"message": map[string]any{
			"role":    "assistant",
			"content": content,
		},
		"stream": []any{},
	}
	if interrupted {
		data["interrupted"] = true
	}
	ev := map[string]any{"type": "assistant/message", "seq": seq, "time": ms, "data": data}
	if op != nil {
		ev["surfaceOp"] = op
	}
	return ev
}

func surfaceEvent(eventType string, seq, ms int64, op any) map[string]any {
	ev := map[string]any{
		"type": eventType,
		"seq":  seq,
		"time": ms,
		"data": map[string]any{
			"turn": 1,
			"step": 1,
			"message": map[string]any{
				"role":    "tool",
				"content": []any{textBlock("工具输出或系统文本")},
			},
		},
	}
	if op != nil {
		ev["surfaceOp"] = op
	}
	return ev
}

func endSeedEvent(seq, ms int64) map[string]any {
	return map[string]any{
		"type": "session/end-seed",
		"seq":  seq,
		"time": ms,
		"data": map[string]any{"inherited": true},
	}
}

func messageTexts(messages []Message) []string {
	texts := make([]string, 0, len(messages))
	for _, msg := range messages {
		texts = append(texts, msg.Role+":"+msg.Text)
	}
	return texts
}

func assertTexts(t *testing.T, messages []Message, want []string) {
	t.Helper()
	got := messageTexts(messages)
	if len(got) != len(want) {
		t.Fatalf("消息数 = %d (%v)，期望 %d (%v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条消息 = %q，期望 %q", i, got[i], want[i])
		}
	}
}

func TestCollectDSHFiltersAndOrdering(t *testing.T) {
	dsh, root := newTestDSH(t)
	repo := t.TempDir()
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	startMs := day.UnixMilli()
	nextStartMs := day.AddDate(0, 0, 1).UnixMilli()

	alphaEvents := []map[string]any{
		userEvent(1, startMs-1, "前一天", "user", "append"),
		userEvent(2, startMs, "当天问题", "user", "append"),
		assistantEvent(3, startMs+1000, []map[string]any{reasoningBlock("思考中"), textBlock("第一段"), toolCallBlock(), textBlock("第二段")}, false, "append"),
		assistantEvent(4, startMs+1000, []map[string]any{textBlock("中断正文")}, true, "append"),
		userEvent(5, startMs+1500, "合成注入", "agent-instructions", "append"),
		surfaceEvent("system/message", 6, startMs+1600, "append"),
		surfaceEvent("developer/message", 7, startMs+1700, "append"),
		map[string]any{"type": "tool/call", "seq": 8, "time": startMs + 1800, "data": map[string]any{"turn": 1, "step": 1, "callId": "call-1", "name": "bash", "arguments": "{}"}},
		surfaceEvent("tool/result", 9, startMs+1900, "append"),
		assistantEvent(10, startMs+2000, []map[string]any{textBlock("   ")}, false, "append"),
		userEvent(11, startMs+500, "更早时间", "user", "append"),
		userEvent(12, nextStartMs, "次日消息", "user", "append"),
	}
	writeSession(t, root, repo, "alpha-dir", "session-alpha", nil, alphaEvents, nil)

	betaEvents := []map[string]any{
		userEvent(1, startMs+3000, "beta 用户", "user", "append"),
		assistantEvent(2, startMs+4000, []map[string]any{textBlock("beta 助手")}, false, "append"),
	}
	writeSession(t, root, repo, "beta-dir", "session-beta", nil, betaEvents, nil)

	// 只有工具结果、空白助手文本与合成用户消息的会话应被跳过。
	emptyEvents := []map[string]any{
		surfaceEvent("tool/result", 1, startMs, "append"),
		assistantEvent(2, startMs+1, []map[string]any{textBlock("  \n ")}, false, "append"),
		userEvent(3, startMs+2, "合成", "agent-message", "append"),
	}
	writeSession(t, root, repo, "empty-dir", "session-empty", nil, emptyEvents, nil)

	// 子代理与 cwd 不匹配的会话都应跳过。
	writeSession(t, root, repo, "subagent-dir", "subagent-1", map[string]any{"origin": "subagent", "delegationDepth": 1}, []map[string]any{
		userEvent(1, startMs+10, "子代理", "user", "append"),
	}, nil)
	writeSession(t, root, repo, "wrong-cwd-dir", "session-wrong-cwd", map[string]any{"cwd": t.TempDir()}, []map[string]any{
		userEvent(1, startMs+20, "其他工作区", "user", "append"),
	}, nil)

	result, err := dsh.Collect(context.Background(), repo, dayRange(day))
	if err != nil {
		t.Fatalf("Collect 失败: %v", err)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("不应有失败项: %+v", result.Failures)
	}
	if len(result.Sessions) != 2 {
		t.Fatalf("会话数 = %d，期望 2: %+v", len(result.Sessions), result.Sessions)
	}
	alpha := result.Sessions[0]
	if alpha.ID != "session-alpha" {
		t.Fatalf("首个会话 = %q，期望 session-alpha", alpha.ID)
	}
	assertTexts(t, alpha.Messages, []string{"user:当天问题", "user:更早时间", "assistant:第一段\n第二段", "assistant:中断正文"})
	if alpha.Start.UnixMilli() != startMs || alpha.End.UnixMilli() != startMs+1000 {
		t.Errorf("alpha 时间范围 = [%d, %d]，期望 [%d, %d]", alpha.Start.UnixMilli(), alpha.End.UnixMilli(), startMs, startMs+1000)
	}
	beta := result.Sessions[1]
	if beta.ID != "session-beta" {
		t.Fatalf("第二个会话 = %q，期望 session-beta", beta.ID)
	}
	assertTexts(t, beta.Messages, []string{"user:beta 用户", "assistant:beta 助手"})

	status := dsh.Status()
	if !status.Available || status.Path != filepath.Join(root, "sessions") {
		t.Errorf("Status = %+v，期望可用且路径为 sessions", status)
	}
}

func TestCollectDSHCompactionAndInherited(t *testing.T) {
	dsh, root := newTestDSH(t)
	repo := t.TempDir()
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	startMs := day.UnixMilli()

	compactEvents := []map[string]any{
		userEvent(1, startMs, "旧问题", "user", "append"),
		assistantEvent(2, startMs+1, []map[string]any{textBlock("旧回答")}, false, "append"),
		userEvent(3, startMs+2, "压缩摘要", "user", map[string]any{"op": "replace", "startSeq": 1, "endSeq": 2}),
		userEvent(4, startMs+3, "新问题", "user", "append"),
	}
	writeSession(t, root, repo, "compact-dir", "session-compact", nil, compactEvents, nil)

	inheritEvents := []map[string]any{
		userEvent(1, startMs, "继承一", "user", "append"),
		endSeedEvent(2, startMs+1),
		userEvent(3, startMs+2, "继承二", "user", "append"),
		endSeedEvent(4, startMs+3),
		userEvent(5, startMs+4, "自有", "user", "append"),
	}
	writeSession(t, root, repo, "inherit-dir", "session-inherit", map[string]any{"isSeeded": true}, inheritEvents, nil)

	badReplaceEvents := []map[string]any{
		userEvent(1, startMs, "已有", "user", "append"),
		userEvent(2, startMs+1, "替换", "user", map[string]any{"op": "replace", "startSeq": 1, "endSeq": 5}),
	}
	writeSession(t, root, repo, "bad-replace-dir", "session-bad-replace", nil, badReplaceEvents, nil)

	result, err := dsh.Collect(context.Background(), repo, dayRange(day))
	if err != nil {
		t.Fatalf("Collect 失败: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Fatalf("会话数 = %d，期望 2: %+v", len(result.Sessions), result.Sessions)
	}
	byID := make(map[string]Session, len(result.Sessions))
	for _, sess := range result.Sessions {
		byID[sess.ID] = sess
	}
	compact, ok := byID["session-compact"]
	if !ok {
		t.Fatal("缺少 session-compact")
	}
	assertTexts(t, compact.Messages, []string{"user:压缩摘要", "user:新问题"})
	inherited, ok := byID["session-inherit"]
	if !ok {
		t.Fatal("缺少 session-inherit")
	}
	assertTexts(t, inherited.Messages, []string{"user:自有"})
	if len(result.Failures) != 1 || result.Failures[0].SessionID != "session-bad-replace" || !strings.Contains(result.Failures[0].Reason, "surfaceOp") {
		t.Errorf("坏替换会话应记失败: %+v", result.Failures)
	}
}

func TestCollectDSHFailuresAndTornTail(t *testing.T) {
	dsh, root := newTestDSH(t)
	repo := t.TempDir()
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	startMs := day.UnixMilli()

	writeSession(t, root, repo, "ok-dir", "session-ok", nil, []map[string]any{
		userEvent(1, startMs, "正常会话", "user", "append"),
	}, nil)

	// magic 损坏的会话无法读出 header，失败项用目录名标识。
	writeRawSession(t, root, repo, "bad-magic-dir", []byte("not zstd"))

	// 事件行损坏时仍能用 header.id 标识失败会话。
	headerLine, _ := json.Marshal(map[string]any{
		"type": "session", "version": 4, "id": "session-bad-json", "createdAt": 0, "cwd": repo, "isSeeded": false, "delegationDepth": 0,
	})
	badJSON := append(encodeFrame(t, append(headerLine, '\n')), encodeFrame(t, []byte("{bad json}\n"))...)
	writeRawSession(t, root, repo, "bad-json-dir", badJSON)

	// 只有目录没有 v4 会话文件，应记录为失败项。
	if err := os.MkdirAll(filepath.Join(testProjectDir(t, root, repo), "no-file-dir"), 0o755); err != nil {
		t.Fatalf("创建空会话目录失败: %v", err)
	}

	// 稳定文件尾部带残帧时，重试后丢弃残帧并保留完整帧数据。
	writeSession(t, root, repo, "torn-dir", "session-torn", nil, []map[string]any{
		userEvent(1, startMs+500, "残帧前的消息", "user", "append"),
	}, []byte{0x28, 0xb5, 0x2f})

	result, err := dsh.Collect(context.Background(), repo, dayRange(day))
	if err != nil {
		t.Fatalf("Collect 失败: %v", err)
	}
	if len(result.Sessions) != 2 {
		t.Fatalf("会话数 = %d，期望 2（正常与残帧）: %+v", len(result.Sessions), result.Sessions)
	}
	byID := make(map[string]Session, len(result.Sessions))
	for _, sess := range result.Sessions {
		byID[sess.ID] = sess
	}
	if torn, ok := byID["session-torn"]; !ok {
		t.Error("缺少 session-torn")
	} else {
		assertTexts(t, torn.Messages, []string{"user:残帧前的消息"})
	}
	if _, ok := byID["session-ok"]; !ok {
		t.Error("缺少 session-ok")
	}

	if len(result.Failures) != 3 {
		t.Fatalf("失败项数 = %d，期望 3: %+v", len(result.Failures), result.Failures)
	}
	failures := make(map[string]Failure, len(result.Failures))
	for _, failure := range result.Failures {
		failures[failure.SessionID] = failure
	}
	if f, ok := failures["bad-magic-dir"]; !ok || !strings.Contains(f.Reason, "magic") {
		t.Errorf("bad-magic-dir 失败项不正确: %+v", failures)
	}
	if f, ok := failures["session-bad-json"]; !ok || !strings.Contains(f.Reason, "JSON") {
		t.Errorf("session-bad-json 失败项不正确: %+v", failures)
	}
	if f, ok := failures["no-file-dir"]; !ok || !strings.Contains(f.Reason, sessionFileName) {
		t.Errorf("no-file-dir 失败项不正确: %+v", failures)
	}
}

func TestCollectDSHRootMissingAndProjectMissing(t *testing.T) {
	dsh, root := newTestDSH(t)
	repo := t.TempDir()
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)

	status := dsh.Status()
	if status.Available || !strings.Contains(status.Reason, "不存在") {
		t.Errorf("sessions 根缺失时 Status 不正确: %+v", status)
	}
	result, err := dsh.Collect(context.Background(), repo, dayRange(day))
	if err != nil {
		t.Fatalf("Collect 不应返回错误: %v", err)
	}
	if len(result.Sessions) != 0 || len(result.Failures) != 1 || !strings.Contains(result.Failures[0].Reason, "不存在") {
		t.Errorf("sessions 根缺失时结果不正确: %+v", result)
	}

	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o755); err != nil {
		t.Fatalf("创建 sessions 目录失败: %v", err)
	}
	status = dsh.Status()
	if !status.Available {
		t.Errorf("sessions 根存在时 Status 应可用: %+v", status)
	}
	result, err = dsh.Collect(context.Background(), repo, dayRange(day))
	if err != nil {
		t.Fatalf("Collect 失败: %v", err)
	}
	if len(result.Sessions) != 0 || len(result.Failures) != 0 {
		t.Errorf("工作区目录不存在时应返回空结果且不告警: %+v", result)
	}
}
