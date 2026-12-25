package conversation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

func (d Document) WithModel(provider, model string) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	value := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if value(d.Meta.DefaultProvider) == provider && value(d.Meta.DefaultModel) == model {
		return d, nil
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
	for key, v := range map[string]string{"default_provider": provider, "default_model": model, "updated_at": Now()} {
		found := false
		field := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
		if v == "" {
			field.Tag, field.Value = "!!null", "null"
		}
		for i := 0; i < len(meta.Content); i += 2 {
			if meta.Content[i].Value == key {
				meta.Content[i+1] = field
				found = true
				break
			}
		}
		if !found {
			meta.Content = append(meta.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, field)
		}
	}
	encoded, err := yaml.Marshal(node)
	if err != nil {
		return d, err
	}
	return Parse("---\n" + string(encoded) + "---\n" + body)
}

func (d Document) WithThinkingMode(mode string) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	if d.Meta.ThinkingMode == mode {
		return d, nil
	}
	return d.withHeader(map[string]any{"thinking_mode": mode})
}

// WithSystem updates the existing Markdown prompt block and leaves message frames intact.
func (d Document) WithSystem(prompt string) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == d.System {
		return d, nil
	}
	if line, _, _ := marker(prompt, start); line != "" ||
		strings.Contains(prompt, systemEnd) || strings.Contains(prompt, "<!-- chatmark:context ") {
		return d, errors.New("System prompt contains a reserved Chatmark marker")
	}

	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	_, first, _ := marker(body, start)
	head, tail := body[:first], body[first:]
	from, to := len(head), len(head)
	block := ""
	if at := strings.Index(head, systemStart); at >= 0 {
		from = at
		content := at + len(systemStart)
		close := strings.Index(head[content:], systemEnd)
		if close < 0 {
			return d, errors.New("Unclosed system prompt")
		}
		to = content + close + len(systemEnd)
	} else {
		_, from, _ = marker(head, "<!-- chatmark:context ")
		to = from
		if prompt != "" {
			block = "\n\n"
		}
	}
	if prompt != "" {
		block = systemStart + "\n" + prompt + "\n\n" + systemEnd + block
	}
	next := d
	next.Raw = d.Raw[:len(d.Raw)-len(body)] + head[:from] + block + head[to:] + tail
	updated, err := next.withHeader(map[string]any{})
	if err != nil {
		return d, err
	}
	return updated, nil
}

// Update replaces only selected frames. Unknown JSON metadata and all untouched
// body bytes survive edits, including data added by newer application versions.
func (d Document) Update(title *string, replacements map[string]Message) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	var body strings.Builder
	position := 0
	found := 0
	for i, old := range d.Messages {
		m, ok := replacements[old.ID]
		if !ok {
			continue
		}
		if m.ID != old.ID {
			return d, errors.New("Message identity cannot change")
		}
		found++
		f := d.frames[i]
		fields := make(map[string]json.RawMessage, len(f.metadata))
		for key, value := range f.metadata {
			fields[key] = value
		}
		oldJSON, _ := json.Marshal(old)
		newJSON, _ := json.Marshal(m)
		var before, after map[string]json.RawMessage
		if err := json.Unmarshal(oldJSON, &before); err != nil {
			return d, err
		}
		if err := json.Unmarshal(newJSON, &after); err != nil {
			return d, err
		}
		for key, value := range before {
			if !bytes.Equal(value, after[key]) {
				delete(fields, key)
			}
		}
		for key, value := range after {
			if !bytes.Equal(value, before[key]) {
				fields[key] = value
			}
		}
		m.Content = strings.TrimRight(m.Content, " \t\r\n")
		contentChanged := m.Content != old.Content
		if contentChanged {
			fields["content_bytes"], _ = json.Marshal(len(m.Content))
		}
		metadata, err := json.Marshal(fields)
		if err != nil {
			return d, err
		}
		body.WriteString(d.Raw[position:f.start])
		body.WriteString(start + string(metadata) + " -->\n")
		if !contentChanged {
			// State-only changes must retain the exact original content bytes and
			// byte hint, including indentation discarded by the legacy parser.
			rawFrame := d.Raw[f.start:f.end]
			body.WriteString(rawFrame[strings.IndexByte(rawFrame, '\n')+1:])
		} else {
			body.WriteString(m.Content + "\n\n" + end + "\n")
		}
		position = f.end
	}
	if found != len(replacements) {
		return d, errors.New("Message no longer exists")
	}
	body.WriteString(d.Raw[position:])
	raw := body.String()
	header, rest, err := split(raw)
	if err != nil {
		return d, err
	}
	node, err := metaNode(header)
	if err != nil {
		return d, err
	}
	meta := node.Content[0]
	set := func(key string, value *yaml.Node) {
		for i := 0; i < len(meta.Content); i += 2 {
			if meta.Content[i].Value == key {
				meta.Content[i+1] = value
				return
			}
		}
		meta.Content = append(meta.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	}
	if title != nil {
		if strings.TrimSpace(*title) == "" {
			return d, errors.New("Title cannot be empty")
		}
		set("title", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: strings.TrimSpace(*title)})
		if d.Meta.ParentID != nil {
			set("branch_title_pending", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		}
	}
	set("updated_at", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: Now()})
	encoded, err := yaml.Marshal(node)
	if err != nil {
		return d, err
	}
	return Parse("---\n" + string(encoded) + "---\n" + rest)
}

func (d Document) Edit(id, content string) (Document, error) {
	changes := map[string]Message{}
	found := false
	for _, message := range d.Messages {
		if message.ID == id {
			if message.State != "" && message.State != "active" {
				return d, errors.New("Only active messages can be edited")
			}
			if message.Content == strings.TrimSpace(content) {
				return d, nil
			}
			if message.Role == "summary" {
				entry, _ := json.Marshal(map[string]string{"content": message.Content, "edited_at": Now()})
				message.SummaryEdits = append(slices.Clone(message.SummaryEdits), entry)
			}
			message.Content = content
			changes[id], found = message, true
		} else if found {
			message.Inconsistent = true
			changes[message.ID] = message
		}
	}
	if !found {
		return d, errors.New("Message no longer exists")
	}
	return d.Update(nil, changes)
}

// DeleteMessage hides the message without removing its frame or stable ID.
func restorableMessage(m Message) bool {
	return m.State == "deleted" || m.State == "excluded"
}

func (d Document) HasRestorableMessages() bool {
	return slices.ContainsFunc(d.Messages, restorableMessage)
}

func (d Document) RestoreHiddenMessages() (Document, error) {
	replacements := map[string]Message{}
	for _, m := range d.Messages {
		if restorableMessage(m) {
			m.State = "active"
			replacements[m.ID] = m
		}
	}
	if len(replacements) == 0 {
		return d, nil
	}
	return d.Update(nil, replacements)
}

func (d Document) DeleteMessage(id string) (Document, error) {
	index := slices.IndexFunc(d.Messages, func(m Message) bool { return m.ID == id })
	if index < 0 {
		return d, errors.New("Message no longer exists")
	}
	message := d.Messages[index]
	if message.State != "" && message.State != "active" {
		return d, errors.New("Only active messages can be deleted")
	}
	message.State = "deleted"
	changes := map[string]Message{id: message}
	for _, later := range d.Messages[index+1:] {
		if !later.Inconsistent {
			later.Inconsistent = true
			changes[later.ID] = later
		}
	}
	return d.Update(nil, changes)
}

type UndoChange struct {
	id                          string
	invalid                     error
	messages                    []messageChange
	titleBefore, titleAfter     *string
	branchTitleBefore           *bool
	branchTitleChanged          bool
	systemBefore, systemAfter   *string
	contextBefore, contextAfter *Context
}

type messageChange struct{ before, after Message }

// NewUndoChange detaches changed message bodies from the full Markdown source.
func NewUndoChange(before, after Document) UndoChange {
	change := UndoChange{id: before.Meta.ID}
	if before.Meta.ID != after.Meta.ID {
		change.invalid = errors.New("Undo belongs to a different conversation")
		return change
	}
	expected := make(map[string]int, len(after.Messages))
	for i, m := range after.Messages {
		expected[m.ID] = i
	}
	for _, previous := range before.Messages {
		i, ok := expected[previous.ID]
		if !ok {
			change.invalid = errors.New("Undo message is missing")
			return change
		}
		result := after.Messages[i]
		if !reflect.DeepEqual(previous, result) {
			previous.Content = strings.Clone(previous.Content)
			result.Content = strings.Clone(result.Content)
			change.messages = append(change.messages, messageChange{previous, result})
		}
	}
	if before.Meta.Title != after.Meta.Title {
		change.titleBefore, change.titleAfter = String(before.Meta.Title), String(after.Meta.Title)
	}
	change.branchTitleChanged = !reflect.DeepEqual(before.Meta.BranchTitlePending, after.Meta.BranchTitlePending)
	change.branchTitleBefore = before.Meta.BranchTitlePending
	if before.System != after.System {
		change.systemBefore, change.systemAfter = String(strings.Clone(before.System)), String(strings.Clone(after.System))
	}
	if !reflect.DeepEqual(before.Context, after.Context) {
		old, next := before.Context, after.Context
		change.contextBefore, change.contextAfter = &old, &next
	}
	return change
}

func (change UndoChange) Apply(d Document) (Document, error) {
	if change.invalid != nil {
		return d, change.invalid
	}
	if d.Meta.ID != change.id {
		return d, errors.New("Undo belongs to a different conversation")
	}
	changes := make(map[string]Message, len(change.messages))
	for _, pair := range change.messages {
		changes[pair.after.ID] = pair.after
	}
	for _, current := range d.Messages {
		if expected, ok := changes[current.ID]; ok {
			if !reflect.DeepEqual(current, expected) {
				return d, fmt.Errorf("Message %s changed after this action", current.ID)
			}
			delete(changes, current.ID)
		}
	}
	if len(changes) != 0 {
		return d, errors.New("Undo message is missing")
	}
	for _, pair := range change.messages {
		changes[pair.before.ID] = pair.before
	}
	if change.titleAfter != nil && d.Meta.Title != *change.titleAfter {
		return d, errors.New("Title changed after this action")
	}
	if change.systemAfter != nil && d.System != *change.systemAfter {
		return d, errors.New("System prompt changed after this action")
	}
	if change.contextAfter != nil && !reflect.DeepEqual(d.Context, *change.contextAfter) {
		return d, errors.New("Context changed after this action")
	}
	next, err := d.Update(change.titleBefore, changes)
	if err != nil {
		return d, err
	}
	if change.branchTitleChanged {
		if change.branchTitleBefore == nil {
			next, err = next.withHeader(map[string]any{}, "branch_title_pending")
		} else {
			next, err = next.withHeader(map[string]any{"branch_title_pending": *change.branchTitleBefore})
		}
		if err != nil {
			return d, err
		}
	}
	if change.contextBefore != nil {
		next, err = next.WithContext(*change.contextBefore)
		if err != nil {
			return d, err
		}
	}
	if change.systemBefore != nil {
		return next.WithSystem(*change.systemBefore)
	}
	return next, nil
}

// RetainedBytes conservatively estimates the undo payload, counting shared
// strings twice so a shared byte budget never depends on pointer ownership.
func (change UndoChange) RetainedBytes() int {
	size := 256 + len(change.id)
	for _, pair := range change.messages {
		for _, message := range []Message{pair.before, pair.after} {
			size += 512 + len(message.ID) + len(message.TaskID) + len(message.RunID) + len(message.Author) + len(message.Role) + len(message.CreatedAt) + len(message.State) + len(message.Provider) + len(message.Model) + len(message.ModelName) + len(message.Content) + len(message.Reasoning) + len(message.Error)
			for _, value := range message.Attachments {
				size += 24 + len(value)
			}
			for _, value := range message.SummaryEdits {
				size += 24 + len(value)
			}
			for _, value := range message.SourceIDs {
				size += 16 + len(value)
			}
			if message.CompactPrompt != nil {
				size += len(*message.CompactPrompt)
			}
		}
	}
	for _, value := range []*string{change.titleBefore, change.titleAfter, change.systemBefore, change.systemAfter} {
		if value != nil {
			size += 16 + len(*value)
		}
	}
	for _, context := range []*Context{change.contextBefore, change.contextAfter} {
		if context == nil {
			continue
		}
		size += 64
		for _, value := range context.Excluded {
			size += 16 + len(value)
		}
		for _, value := range context.Skills {
			size += 16 + len(value)
		}
	}
	return size
}
