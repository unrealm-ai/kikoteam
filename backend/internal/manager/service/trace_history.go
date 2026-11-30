package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const replayLineLimit = 16 << 20
const replayTextLimit = 4096
const replayPageScanLimit = 2 << 20

var replayFileName = regexp.MustCompile(`^[0-9a-f]{32}\.jsonl$`)

type ReplayEntry struct {
	ID       string       `json:"id"`
	ParentID *string      `json:"parent_id,omitempty"`
	At       string       `json:"at"`
	Role     string       `json:"role"`
	Parts    []ReplayPart `json:"parts"`
}
type ReplayPart struct {
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	Tool      string `json:"tool,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Error     bool   `json:"error,omitempty"`
}
type ReplayHistory struct {
	State      string        `json:"state"`
	Entries    []ReplayEntry `json:"entries,omitempty"`
	NextOffset int64         `json:"next_offset,omitempty"`
}

type nativeReplayEntry struct {
	Type     string  `json:"type"`
	ID       string  `json:"id"`
	ParentID *string `json:"parentId"`
	At       string  `json:"timestamp"`
	Summary  string  `json:"summary"`
	Message  struct {
		Sections map[string]string `json:"sections"`
		Role     string            `json:"role"`
		Content  json.RawMessage   `json:"content"`
		Tool     string            `json:"toolName"`
		CallID   string            `json:"toolCallId"`
		Error    bool              `json:"isError"`
	} `json:"message"`
}

func replayFile(root, workspace string, s ReplaySession) (*os.File, os.FileInfo, string, error) {
	base := path.Join("workspaces", workspace, "sessions", s.ID, "pi")
	f, _, err := openProjectFile(root, base, "session.json")
	if err != nil {
		return nil, nil, "", err
	}
	defer closeProjectHandle(f)
	var m struct {
		ID       string `json:"id"`
		NativeID string `json:"nativeId"`
		File     string `json:"sessionFile"`
	}
	name := ""
	if json.NewDecoder(io.LimitReader(f, 8192)).Decode(&m) == nil {
		name = filepath.Base(m.File)
	}
	if m.ID != s.NativeID || m.NativeID == "" || !replayFileName.MatchString(name) ||
		filepath.Clean(m.File) != filepath.Join(root, filepath.FromSlash(base), "sessions", name) {
		return nil, nil, "", Fail("history_unavailable", 409, "会话历史校验失败")
	}
	history, info, err := openProjectFile(root, base, path.Join("sessions", name))
	return history, info, m.NativeID, err
}

func readReplay(ctx context.Context, root, workspace string, s ReplaySession, offset int64) (ReplayHistory, error) {
	f, info, native, err := replayFile(root, workspace, s)
	if err != nil {
		var se *Error
		if errors.As(err, &se) && se.Status == 404 {
			return ReplayHistory{State: "missing"}, nil
		}
		return ReplayHistory{}, err
	}
	defer closeProjectHandle(f)
	return readReplayPage(ctx, f, info.Size(), native, offset)
}

func readReplayPage(ctx context.Context, f io.ReaderAt, size int64, native string, offset int64) (ReplayHistory, error) {
	out := ReplayHistory{State: "ready"}
	head := bufio.NewReaderSize(io.NewSectionReader(f, 0, size), 8192)
	line, err := head.ReadSlice('\n')
	var h nativeReplayEntry
	if len(line) == 0 && errors.Is(err, io.EOF) {
		return ReplayHistory{State: "missing"}, nil
	}
	if err != nil || json.Unmarshal(line, &h) != nil || h.Type != "session" || h.ID != native {
		return out, Fail("history_unavailable", 409, "会话历史校验失败")
	}
	if offset == 0 {
		offset = int64(len(line))
	} else if !replayOffsetOK(f, size, int64(len(line)), offset) {
		return out, Fail("invalid_argument", 400, "回放位置无效")
	}
	pageStart := offset
	reader := bufio.NewReader(io.NewSectionReader(f, offset, size-offset))
	for count := 0; count < 50 && offset < size; count++ {
		if err = ctx.Err(); err != nil {
			return out, err
		}
		line, err = replayReadLine(reader)
		if errors.Is(err, io.EOF) {
			return out, nil // Pi may still be appending this record.
		}
		if err != nil {
			return out, err
		}
		offset += int64(len(line))
		var entry nativeReplayEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			return out, Fail("history_unavailable", 409, "会话历史包含无法解析的记录")
		}
		if row, ok := replayEntry(entry); ok {
			out.Entries = append(out.Entries, row)
		}
		if len(out.Entries) >= 12 || offset-pageStart >= replayPageScanLimit {
			break
		}
	}
	if offset < size {
		if _, err = reader.Peek(1); err == nil {
			out.NextOffset = offset
		}
	}
	return out, nil
}

func replayOffsetOK(f io.ReaderAt, size, start, offset int64) bool {
	var marker [1]byte
	if offset < start || offset > size {
		return false
	}
	_, err := f.ReadAt(marker[:], offset-1)
	return err == nil && marker[0] == '\n'
}

func replayReadLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > replayLineLimit {
			return nil, Fail("history_unavailable", 409, "会话历史存在超长记录")
		}
		line = append(line, part...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

func replayEntry(v nativeReplayEntry) (ReplayEntry, bool) {
	out := ReplayEntry{ID: v.ID, ParentID: v.ParentID, At: v.At, Role: v.Message.Role}
	switch v.Type {
	case "compaction", "branch_summary":
		out.Role = "summary"
		out.Parts = []ReplayPart{{Kind: "text", Text: replayText(v.Summary)}}
	case "message":
		if !replayRoleVisible(out.Role) {
			return out, false
		}
		out.Parts = replayParts(v)
	default:
		return out, false
	}
	return out, len(out.Parts) > 0
}

func replayRoleVisible(role string) bool {
	switch role {
	case "user", "assistant", "system", "toolResult":
		return true
	default:
		return false
	}
}

func replayParts(v nativeReplayEntry) []ReplayPart {
	if v.Message.Role == "toolResult" && privateReplayTool(v.Message.Tool) {
		return []ReplayPart{{Kind: "omitted", Text: "此工具结果不在回放中展示", Tool: replayText(v.Message.Tool), CallID: replayText(v.Message.CallID), Error: v.Message.Error}}
	}
	if v.Message.Role == "system" && len(v.Message.Sections) > 0 {
		keys := make([]string, 0, len(v.Message.Sections))
		for key := range v.Message.Sections {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := []ReplayPart{}
		for _, key := range keys {
			parts = append(parts, ReplayPart{Kind: "text", Text: replayText(key + ": " + v.Message.Sections[key])})
			if len(parts) >= 8 && len(keys) > 8 {
				return append(parts, ReplayPart{Kind: "omitted", Text: "其余段落已截断"})
			}
		}
		return parts
	}
	var plain string
	if json.Unmarshal(v.Message.Content, &plain) == nil && plain != "" {
		return []ReplayPart{{Kind: "text", Text: replayText(plain), Tool: replayText(v.Message.Tool), CallID: replayText(v.Message.CallID), Error: v.Message.Error}}
	}
	var blocks []struct {
		Type, Text, Name, ID string
		Arguments            json.RawMessage
	}
	if json.Unmarshal(v.Message.Content, &blocks) != nil {
		return nil
	}
	parts := []ReplayPart{}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, ReplayPart{Kind: "text", Text: replayText(b.Text), Tool: replayText(v.Message.Tool), CallID: replayText(v.Message.CallID), Error: v.Message.Error})
		case "toolCall":
			parts = append(parts, ReplayPart{Kind: "tool", Tool: replayText(b.Name), CallID: replayText(b.ID), Arguments: replayToolArgs(b.Name, b.Arguments)})
		case "image", "document":
			parts = append(parts, ReplayPart{Kind: "omitted", Text: "已省略附件内容"})
		}
		if len(parts) >= 8 {
			return append(parts, ReplayPart{Kind: "omitted", Text: "其余内容已截断"})
		}
	}
	return parts
}

var replaySecrets = regexp.MustCompile(`(?i)(bearer\s+)[^\s"']+|((?:api[_-]?key|access[_-]?token|refresh[_-]?token|password|credential|authorization|cookie|client[_-]?secret|private[_-]?key)["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&]+)|\b(?:sk-(?:proj-)?|gh[opusr]_|github_pat_|xox[baprs]-)[a-zA-Z0-9_-]{12,}\b|\b[A-Za-z0-9+/]{256,}={0,2}`)
var replayArgSecrets = regexp.MustCompile(`(?i)password|passwd|secret|token|api.?key|authorization|cookie|credential|private.?key|signature`)

func replayText(s string) string {
	s = replaySecrets.ReplaceAllString(s, "[已脱敏]")
	if len(s) > replayTextLimit {
		s = strings.ToValidUTF8(s[:replayTextLimit], "") + "…[已截断]"
	}
	return s
}

func privateReplayTool(tool string) bool {
	if strings.HasPrefix(tool, "mcp__") {
		if idx := strings.LastIndex(tool, "__"); idx >= 0 {
			tool = tool[idx+2:]
		}
	}
	return strings.HasPrefix(tool, "work_item_") || strings.Contains(tool, "human_confirmation") ||
		tool == "ask_human" || tool == "list_human_recipients" || tool == "update_task_progress"
}

func replayToolArgs(tool string, raw json.RawMessage) string {
	if privateReplayTool(tool) {
		return "[此工具参数不在回放中展示]"
	}
	return replayArguments(raw)
}

func replayArguments(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	if len(raw) > 64<<10 {
		return "[工具参数过长，已省略]"
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "[工具参数无法安全展示]"
	}
	clean, err := json.MarshalIndent(replayScrub(v, 0), "", "  ")
	if err != nil {
		return "[工具参数无法安全展示]"
	}
	return replayText(string(clean))
}

func replayScrub(v any, depth int) any {
	if depth > 12 {
		return "[已省略]"
	}
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			if replayArgSecrets.MatchString(k) {
				x[k] = "[已脱敏]"
			} else {
				x[k] = replayScrub(v, depth+1)
			}
		}
	case []any:
		for i, v := range x {
			x[i] = replayScrub(v, depth+1)
		}
	case string:
		return replayText(x)
	}
	return v
}
