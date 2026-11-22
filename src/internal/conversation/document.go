// Package conversation reads Chatmark v1 without discarding unknown metadata.
package conversation

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const start = "<!-- chatmark:message "
const end = "<!-- /chatmark:message -->"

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
	Reasoning       string            `json:"reasoning,omitempty"`
	Error           string            `json:"error,omitempty"`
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
}

type Document struct {
	Meta     Meta
	System   string
	Context  Context
	Messages []Message
	TaskRuns []TaskRun
	Raw      string
	ReadOnly string
	frames   []frame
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
	if !utf8.ValidString(raw) || !strings.HasPrefix(raw, "---\n") {
		return "", "", errors.New("Expected UTF-8 Chatmark YAML frontmatter")
	}
	i := strings.Index(raw[4:], "\n---\n")
	if i < 0 {
		return "", "", errors.New("Unclosed frontmatter")
	}
	return raw[4 : 4+i], raw[4+i+5:], nil
}

func Parse(raw string) (Document, error) {
	d := Document{Raw: raw, Context: Context{IncludeSystem: true, IncludeSummaries: true}}
	header, body, err := split(raw)
	if err != nil {
		return d, err
	}
	if err = yaml.Unmarshal([]byte(header), &d.Meta); err != nil {
		return d, err
	}
	if d.Meta.Version != 1 || d.Meta.ID == "" {
		return d, errors.New("Unsupported Chatmark version or missing ID")
	}
	if d.Meta.Encrypted {
		d.ReadOnly = "Encrypted conversation is locked"
		return d, nil
	}
	if len(d.Meta.Tasks) > 0 {
		d.ReadOnly = "Invalid task definition"
		for _, node := range d.Meta.Tasks {
			var task Task
			if node.Decode(&task) == nil && task.ConversationID == d.Meta.ID && task.ID != "" {
				d.ReadOnly = ""
				break
			}
		}
	}
	if d.Meta.Archived {
		d.ReadOnly = "Archived chat"
	}
	_, first, _ := marker(body, start)
	prefix := body[:first]
	runPrefix := prefix
	for _, tag := range []string{"<!-- chatmark:system -->", "<!-- chatmark:context "} {
		if i := strings.Index(runPrefix, tag); i >= 0 {
			runPrefix = runPrefix[:i]
		}
	}
	for line := range strings.SplitSeq(runPrefix, "\n") {
		if body, ok := strings.CutPrefix(line, taskRunStart); ok {
			var run TaskRun
			data, valid := strings.CutSuffix(strings.TrimSuffix(body, "\r"), " -->")
			if valid && json.Unmarshal([]byte(data), &run) == nil && run.TaskID != "" && run.ID != "" {
				d.TaskRuns = append(d.TaskRuns, run)
			}
		}
	}
	if i := strings.Index(prefix, "<!-- chatmark:system -->"); i >= 0 {
		s := prefix[i+len("<!-- chatmark:system -->"):]
		j := strings.Index(s, "<!-- /chatmark:system -->")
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
		if m.Role == "tool" {
			d.ReadOnly = "Tool sessions are not yet ported"
		}
		body = body[next:]
	}
	return d, nil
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
	if hint != nil && *hint >= 0 && *hint <= len(s) && strings.HasPrefix(s[*hint:], "\n\n"+end) {
		line, at, next := marker(s[*hint+2:], end)
		if line == end && at == 0 {
			return *hint, *hint + 2 + next, nil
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
	if d.ReadOnly != "" {
		return d, errors.New(d.ReadOnly)
	}
	header, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	var node yaml.Node
	if err = yaml.Unmarshal([]byte(header), &node); err != nil {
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
	encoded, err := yaml.Marshal(&node)
	if err != nil {
		return d, err
	}
	var out strings.Builder
	out.WriteString("---\n" + string(encoded) + "---\n" + body)
	if !strings.HasSuffix(body, "\n\n") {
		out.WriteString("\n\n")
	}
	for _, m := range messages {
		m.Content = strings.TrimRight(m.Content, " \t\r\n")
		n := len(m.Content)
		m.ContentBytes = &n
		data, err := json.Marshal(m)
		if err != nil {
			return d, err
		}
		out.WriteString(start + string(data) + " -->\n" + m.Content + "\n\n" + end + "\n\n")
	}
	return Parse(out.String())
}
