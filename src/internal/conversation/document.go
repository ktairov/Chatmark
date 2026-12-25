// Package conversation reads Chatmark v1 without discarding unknown metadata.
package conversation

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const start = "<!-- chatmark:message "
const end = "<!-- /chatmark:message -->"

const systemStart = "<!-- chatmark:system -->"
const systemEnd = "<!-- /chatmark:system -->"

type Message struct {
	TaskID          string            `json:"task_id,omitempty"`
	RunID           string            `json:"run_id,omitempty"`
	Author          string            `json:"author,omitempty"`
	ID              string            `json:"id"`
	Role            string            `json:"role"`
	CreatedAt       string            `json:"created_at"`
	State           string            `json:"state"`
	ContentBytes    *int              `json:"content_bytes,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	Model           string            `json:"model,omitempty"`
	ModelName       string            `json:"model_name,omitempty"`
	Reasoning       string            `json:"reasoning,omitempty"`
	Error           string            `json:"error,omitempty"`
	HTTPStatus      int               `json:"http_status,omitempty"`
	HTTPKind        string            `json:"http_kind,omitempty"`
	StoppedByUser   bool              `json:"stopped_by_user,omitempty"`
	Interrupted     bool              `json:"interrupted,omitempty"`
	Attachments     []json.RawMessage `json:"attachments,omitempty"`
	Inconsistent    bool              `json:"inconsistent,omitempty"`
	SummaryEdits    []json.RawMessage `json:"summary_edits,omitempty"`
	SourceIDs       []string          `json:"source_message_ids,omitempty"`
	CompactPrompt   *string           `json:"compact_prompt,omitempty"`
	InputTokens     *uint64           `json:"input_tokens,omitempty"`
	OutputTokens    *uint64           `json:"output_tokens,omitempty"`
	TokensPerSecond *float64          `json:"tokens_per_second,omitempty"`
	Cost            *float64          `json:"cost,omitempty"`
	Content         string            `json:"-"`
}

func ValidCost(cost float64) bool {
	return cost >= 0 && !math.IsInf(cost, 0)
}

type Context struct {
	IncludeSystem    bool     `json:"include_system_prompt"`
	IncludeSummaries bool     `json:"include_summaries"`
	Excluded         []string `json:"excluded_message_ids"`
	Skills           []string `json:"skill_ids"`
}

type Meta struct {
	CreatedAt         string         `yaml:"created_at"`
	ArticleSource     *ArticleSource `yaml:"article_source"`
	AttachmentCount   int            `yaml:"attachment_count"`
	ProtectionPending bool           `yaml:"native_protection_pending,omitempty"`
	Crypto            *Crypto        `yaml:"crypto"`
	Version           int            `yaml:"chatmark_version"`
	ID                string         `yaml:"id"`
	Title             string         `yaml:"title"`
	UpdatedAt         string         `yaml:"updated_at"`
	Encrypted         bool           `yaml:"encrypted"`
	Archived          bool           `yaml:"archived"`
	Tasks             []yaml.Node    `yaml:"tasks"`
	DefaultProvider   *string        `yaml:"default_provider"`
	DefaultModel      *string        `yaml:"default_model"`
	ThinkingMode      string         `yaml:"thinking_mode"`
	Folder            string         `yaml:"folder"`
	Tags              []string       `yaml:"tags"`
	Pinned            bool           `yaml:"pinned"`
	ParentID          *string        `yaml:"parent_conversation_id"`
	ForkID            *string        `yaml:"forked_from_message_id"`

	BranchTitlePending *bool `yaml:"branch_title_pending,omitempty"`
}

type Document struct {
	Meta           Meta
	System         string
	Context        Context
	Messages       []Message
	TaskRuns       []TaskRun
	Raw            string
	ReadOnly       bool
	readOnlyReason string
	parsedRaw      string
	frames         []frame
}

type frame struct {
	start, end int
	metadata   map[string]json.RawMessage
}

func ID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func Now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func NewMessage(role, content string) Message {
	return Message{ID: ID(), Role: role, CreatedAt: Now(), State: "active", Content: content}
}

func New(title string) (Document, error) {
	now := Now()
	header, err := yaml.Marshal(map[string]any{
		"chatmark_version": 1, "id": ID(), "title": title,
		"created_at": now, "updated_at": now, "encrypted": false,
		"archived": false, "thinking_mode": "auto", "tags": []string{},
		"pinned": false, "folder": "", "attachment_count": 0,
	})
	if err != nil {
		return Document{}, err
	}
	return Parse("---\n" + string(header) + "---\n\n<!-- chatmark:context {\"include_system_prompt\":true,\"include_summaries\":true,\"excluded_message_ids\":[]} -->\n\n")
}

func split(raw string) (string, string, error) {
	if !utf8.ValidString(raw) {
		return "", "", errors.New("Expected UTF-8 Chatmark YAML frontmatter")
	}
	opening := strings.IndexByte(raw, '\n')
	if opening < 0 || strings.TrimSuffix(raw[:opening], "\r") != "---" {
		return "", "", errors.New("Expected UTF-8 Chatmark YAML frontmatter")
	}
	start := opening + 1
	for offset := start; offset < len(raw); {
		next := strings.IndexByte(raw[offset:], '\n')
		if next < 0 {
			break
		}
		next += offset
		if strings.TrimSuffix(raw[offset:next], "\r") == "---" {
			return raw[start:offset], raw[next+1:], nil
		}
		offset = next + 1
	}
	return "", "", errors.New("Unclosed frontmatter")
}

func Parse(raw string) (Document, error) {
	d := Document{Raw: raw, parsedRaw: raw, Context: Context{IncludeSystem: true, IncludeSummaries: true}}
	header, body, err := split(raw)
	if err != nil {
		return d, err
	}
	if d.Meta, err = decodeMeta([]byte(header)); err != nil {
		return d, err
	}
	if d.Meta.Encrypted {
		d.ReadOnly, d.readOnlyReason = true, "Encrypted conversation is locked"
		return d, nil
	}
	if len(d.Meta.Tasks) > 0 {
		d.ReadOnly, d.readOnlyReason = true, "Invalid task definition"
		for _, node := range d.Meta.Tasks {
			var task Task
			if node.Decode(&task) == nil && task.ConversationID == d.Meta.ID && task.ID != "" {
				d.ReadOnly, d.readOnlyReason = false, ""
				break
			}
		}
	}
	if d.Meta.Archived {
		d.ReadOnly, d.readOnlyReason = true, "Archived chat"
	}
	_, first, _ := marker(body, start)
	prefix := body[:first]
	for line := range strings.SplitSeq(taskRunPrefix(prefix), "\n") {
		if body, ok := strings.CutPrefix(line, taskRunStart); ok {
			var run TaskRun
			data, valid := strings.CutSuffix(strings.TrimSuffix(body, "\r"), " -->")
			if valid && json.Unmarshal([]byte(data), &run) == nil && run.TaskID != "" && run.ID != "" {
				d.TaskRuns = append(d.TaskRuns, run)
			}
		}
	}
	if i := strings.Index(prefix, systemStart); i >= 0 {
		s := prefix[i+len(systemStart):]
		j := strings.Index(s, systemEnd)
		if j < 0 {
			return d, errors.New("Unclosed system prompt")
		}
		d.System = strings.TrimSpace(s[:j])
	}
	if line, _, _ := marker(prefix, "<!-- chatmark:context "); line != "" {
		data := strings.TrimSuffix(strings.TrimPrefix(line, "<!-- chatmark:context "), " -->")
		if err := json.Unmarshal([]byte(data), &d.Context); err != nil {
			return d, fmt.Errorf("Context: %w", err)
		}
	}
	for {
		line, atStart, after := marker(body, start)
		if line == "" {
			break
		}
		var m Message
		metadata := []byte(strings.TrimSuffix(strings.TrimPrefix(line, start), " -->"))
		if err := json.Unmarshal(metadata, &m); err != nil {
			return d, err
		}
		if m.ID == "" || m.Role == "" {
			return d, errors.New("Invalid message metadata")
		}
		position := len(raw) - len(body)
		body = body[after:]
		at, next, err := messageEnd(body, m.ContentBytes)
		if err != nil {
			return d, err
		}
		m.Content = strings.TrimSpace(body[:at])
		d.Messages = append(d.Messages, m)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(metadata, &fields); err != nil {
			return d, err
		}
		d.frames = append(d.frames, frame{position + atStart, position + after + next, fields})
		body = body[next:]
	}
	return d, nil
}

func taskRunPrefix(prefix string) string {
	for _, tag := range []string{systemStart, "<!-- chatmark:context "} {
		if i := strings.Index(prefix, tag); i >= 0 {
			prefix = prefix[:i]
		}
	}
	return prefix
}

// marker only accepts a marker at the start of a line.
func marker(s, prefix string) (line string, at, after int) {
	for offset := 0; offset < len(s); {
		i := strings.IndexByte(s[offset:], '\n')
		next := len(s)
		if i >= 0 {
			next = offset + i + 1
		}
		line := strings.TrimRight(s[offset:next], "\r\n")
		if strings.HasPrefix(line, prefix) {
			return line, offset, next
		}
		offset = next
	}
	return "", len(s), len(s)
}

func messageEnd(s string, hint *int) (int, int, error) {
	if hint != nil && *hint >= 0 && *hint <= len(s) {
		for _, gap := range []string{"\n\n", "\r\n\r\n"} {
			if strings.HasPrefix(s[*hint:], gap+end) {
				line, at, next := marker(s[*hint+len(gap):], end)
				if line == end && at == 0 {
					return *hint, *hint + len(gap) + next, nil
				}
			}
		}
	}
	// Legacy frames have no byte hint. Honor fenced examples, but allow a real
	// next UUID frame to recover an interrupted, unclosed Markdown fence.
	fence, width, offset := byte(0), 0, 0
	last, lastNext := -1, 0
	for offset < len(s) {
		next := len(s)
		if i := strings.IndexByte(s[offset:], '\n'); i >= 0 {
			next = offset + i + 1
		}
		line := strings.TrimRight(s[offset:next], "\r\n")
		if line == end {
			last, lastNext = offset, next
			rest := strings.TrimLeft(s[next:], "\r\n")
			frame, at, _ := marker(rest, start)
			var m Message
			validNext := at == 0 && json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(frame, start), " -->")), &m) == nil && (m.ContentBytes != nil || len(m.ID) == 36 || strings.HasPrefix(m.ID, "task-"))
			if fence == 0 || rest == "" || validNext {
				return offset, next, nil
			}
		}
		trim := strings.TrimLeft(line, " ")
		if len(line)-len(trim) <= 3 && len(trim) >= 3 && (trim[0] == '`' || trim[0] == '~') {
			n := 0
			for n < len(trim) && trim[n] == trim[0] {
				n++
			}
			if n >= 3 {
				if fence == 0 {
					fence, width = trim[0], n
				} else if fence == trim[0] && n >= width && strings.TrimSpace(trim[n:]) == "" {
					fence = 0
				}
			}
		}
		offset = next
	}
	if last >= 0 {
		return last, lastNext, nil
	}
	return 0, 0, errors.New("Unclosed Chatmark message")
}

// Append preserves existing body bytes, task history and unknown message fields.
// Unsupported workflows are blocked before any write or provider request.
func (d Document) Append(messages ...Message) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	header, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	node, err := metaNode(header)
	if err != nil {
		return d, err
	}
	meta := node.Content[0]
	updated := false
	for i := 0; i < len(meta.Content); i += 2 {
		if meta.Content[i].Value == "updated_at" {
			meta.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: Now()}
			updated = true
		}
	}
	if !updated {
		return d, errors.New("Missing updated_at")
	}
	encoded, err := yaml.Marshal(node)
	if err != nil {
		return d, err
	}
	// Parse only new frames. Preserve the existing parsed body and relocate its
	// slices into the new raw allocation, so it cannot retain the previous file.
	newHeader := "---\n" + string(encoded) + "---\n"
	var tail strings.Builder
	tail.WriteString(newHeader)
	for _, m := range messages {
		m.Content = strings.TrimRight(m.Content, " \t\r\n")
		n := len(m.Content)
		m.ContentBytes = &n
		data, err := json.Marshal(m)
		if err != nil {
			return d, err
		}
		tail.WriteString(start)
		tail.Write(data)
		tail.WriteString(" -->\n")
		tail.WriteString(m.Content)
		tail.WriteString("\n\n" + end + "\n\n")
	}
	added, err := Parse(tail.String())
	if err != nil {
		return d, err
	}
	gap := ""
	if !strings.HasSuffix(body, "\n\n") {
		gap = "\n\n"
	}
	suffix := added.Raw[len(newHeader):]
	var out strings.Builder
	out.Grow(len(newHeader) + len(body) + len(gap) + len(suffix))
	out.WriteString(newHeader)
	out.WriteString(body)
	out.WriteString(gap)
	out.WriteString(suffix)
	raw := out.String()
	// Public Raw can be replaced by import/edit callers. Validate it fully when
	// it is not the exact source of the cached frames.
	if d.Raw != d.parsedRaw || len(d.frames) != len(d.Messages) {
		return Parse(raw)
	}
	next := d
	next.Raw, next.parsedRaw, next.Meta = raw, raw, added.Meta
	next.System = strings.Clone(d.System)
	next.Messages = slices.Clone(d.Messages)
	next.frames = slices.Clone(d.frames)
	shift := len(newHeader) - (len(d.Raw) - len(body))
	for i, old := range d.frames {
		contentStart := old.start + strings.IndexByte(d.Raw[old.start:old.end], '\n') + 1
		content := d.Raw[contentStart:old.end]
		contentStart += len(content) - len(strings.TrimLeftFunc(content, unicode.IsSpace))
		end := contentStart + len(d.Messages[i].Content)
		if end > old.end {
			return Parse(raw)
		}
		next.Messages[i].Content = raw[contentStart+shift : end+shift]
		next.frames[i].start += shift
		next.frames[i].end += shift
	}
	appendedShift := len(body) + len(gap)
	for i, m := range added.Messages {
		frame := added.frames[i]
		contentStart := frame.start + strings.IndexByte(added.Raw[frame.start:frame.end], '\n') + 1
		content := added.Raw[contentStart:frame.end]
		contentStart += len(content) - len(strings.TrimLeftFunc(content, unicode.IsSpace))
		m.Content = raw[contentStart+appendedShift : contentStart+appendedShift+len(m.Content)]
		frame.start += appendedShift
		frame.end += appendedShift
		next.Messages = append(next.Messages, m)
		next.frames = append(next.frames, frame)
	}
	return next, nil
}
