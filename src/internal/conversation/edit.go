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
	if d.ReadOnly != "" {
		return d, errors.New(d.ReadOnly)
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
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(header), &node); err != nil {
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
	encoded, err := yaml.Marshal(&node)
	if err != nil {
		return d, err
	}
	return Parse("---\n" + string(encoded) + "---\n" + body)
}

func (d Document) WithThinkingMode(mode string) (Document, error) {
	if d.ReadOnly != "" {
		return d, errors.New(d.ReadOnly)
	}
	if d.Meta.ThinkingMode == mode {
		return d, nil
	}
	return d.withHeader(map[string]any{"thinking_mode": mode})
}

// Update replaces only selected frames. Unknown JSON metadata and all untouched
// body bytes survive edits, including data added by newer application versions.
func (d Document) Update(title *string, replacements map[string]Message) (Document, error) {
	if d.ReadOnly != "" {
		return d, errors.New(d.ReadOnly)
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
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(header), &node); err != nil {
		return d, err
	}
	meta := node.Content[0]
	set := func(key, value string) {
		for i := 0; i < len(meta.Content); i += 2 {
			if meta.Content[i].Value == key {
				meta.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
				return
			}
		}
		meta.Content = append(meta.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	}
	if title != nil {
		if strings.TrimSpace(*title) == "" {
			return d, errors.New("Title cannot be empty")
		}
		set("title", strings.TrimSpace(*title))
	}
	set("updated_at", Now())
	encoded, err := yaml.Marshal(&node)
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

// Undo restores only fields changed by this action, preserving later replies.
// Any conflicting message change is rejected instead of overwriting new work.
func (d Document) Undo(before, after Document) (Document, error) {
	if d.Meta.ID != before.Meta.ID || d.Meta.ID != after.Meta.ID {
		return d, errors.New("Undo belongs to a different conversation")
	}
	actual := map[string]Message{}
	expected := map[string]Message{}
	for _, m := range d.Messages {
		actual[m.ID] = m
	}
	for _, m := range after.Messages {
		expected[m.ID] = m
	}
	changes := map[string]Message{}
	for _, previous := range before.Messages {
		result, ok := expected[previous.ID]
		if !ok {
			return d, errors.New("Undo message is missing")
		}
		if reflect.DeepEqual(previous, result) {
			continue
		}
		current, ok := actual[previous.ID]
		if !ok || !reflect.DeepEqual(current, result) {
			return d, fmt.Errorf("Message %s changed after this action", previous.ID)
		}
		changes[previous.ID] = previous
	}
	var title *string
	if before.Meta.Title != after.Meta.Title {
		if d.Meta.Title != after.Meta.Title {
			return d, errors.New("Title changed after this action")
		}
		title = &before.Meta.Title
	}
	next, err := d.Update(title, changes)
	if err != nil {
		return d, err
	}
	if !reflect.DeepEqual(before.Context, after.Context) {
		if !reflect.DeepEqual(d.Context, after.Context) {
			return d, errors.New("Context changed after this action")
		}
		return next.WithContext(before.Context)
	}
	return next, nil
}
