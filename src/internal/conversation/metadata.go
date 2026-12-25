package conversation

import (
	"bufio"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

type MetadataPatch struct {
	Title    *string
	Tags     *[]string
	Pinned   *bool
	Folder   *string
	Archived *bool
}

func Bool(v bool) *bool       { return &v }
func String(v string) *string { return &v }

// ReadMeta reads the Chatmark frontmatter without scanning the message body.
func ReadMeta(source io.Reader) (Meta, error) {
	reader := bufio.NewReader(source)
	opening, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return Meta{}, err
	}
	if opening != "---\n" && opening != "---\r\n" {
		return Meta{}, errors.New("Expected UTF-8 Chatmark YAML frontmatter")
	}
	var header strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return Meta{}, errors.New("Unclosed frontmatter")
		}
		if err != nil {
			return Meta{}, err
		}
		if line == "---\n" || line == "---\r\n" {
			text := header.String()
			if !utf8.ValidString(text) {
				return Meta{}, errors.New("Expected UTF-8 Chatmark YAML frontmatter")
			}
			return decodeMeta([]byte(text))
		}
		header.WriteString(line)
	}
}

func decodeMeta(header []byte) (Meta, error) {
	var meta Meta
	if err := yaml.Unmarshal(header, &meta); err != nil {
		return meta, err
	}
	if meta.Version != 1 || meta.ID == "" {
		return meta, errors.New("Unsupported Chatmark version or missing ID")
	}
	return meta, nil
}

// metaNode validates the YAML structure before any mutation walks key/value pairs.
func metaNode(header string) (*yaml.Node, error) {
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(header), &node); err != nil {
		return nil, err
	}
	if node.Kind != yaml.DocumentNode || len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("Expected a YAML metadata mapping")
	}
	return &node, nil
}

func (d Document) withHeader(fields map[string]any, remove ...string) (Document, error) {
	header, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	node, err := metaNode(header)
	if err != nil {
		return d, err
	}
	meta := node.Content[0]
	for i := 0; i < len(meta.Content); {
		if slices.Contains(remove, meta.Content[i].Value) {
			meta.Content = append(meta.Content[:i], meta.Content[i+2:]...)
		} else {
			i += 2
		}
	}
	if _, ok := fields["updated_at"]; !ok {
		fields["updated_at"] = Now()
	}
	for key, value := range fields {
		field := &yaml.Node{}
		if err := field.Encode(value); err != nil {
			return d, err
		}
		found := false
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

// Metadata only changes public frontmatter. Ciphertext, task history and all
// message frames remain byte-for-byte intact, including in locked chats.
func (d Document) Metadata(p MetadataPatch) (Document, error) {
	fields := map[string]any{}
	if p.Title != nil {
		if d.Meta.Archived {
			return d, errors.New("Restore the conversation before renaming it")
		}
		if strings.TrimSpace(*p.Title) == "" {
			return d, errors.New("Title cannot be empty")
		}
		fields["title"] = strings.TrimSpace(*p.Title)
		if d.Meta.ParentID != nil {
			fields["branch_title_pending"] = false
		}
	}
	if p.Tags != nil {
		tags := []string{}
		for _, tag := range *p.Tags {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			if len([]rune(tag)) > 80 {
				return d, errors.New("Tags cannot exceed 80 characters")
			}
			if !slices.ContainsFunc(tags, func(old string) bool { return strings.EqualFold(old, tag) }) {
				tags = append(tags, tag)
			}
		}
		fields["tags"] = tags
	}
	if p.Pinned != nil {
		if d.Meta.Archived && *p.Pinned {
			return d, errors.New("Archived conversations cannot be pinned")
		}
		fields["pinned"] = *p.Pinned
	}
	if p.Folder != nil {
		fields["folder"] = *p.Folder
	}
	if p.Archived != nil {
		fields["archived"], fields["pinned"] = *p.Archived, false
		if *p.Archived && len(d.Meta.Tasks) > 0 {
			tasks := slices.Clone(d.Meta.Tasks)
			for i := range tasks {
				n := tasks[i]
				n.Content = slices.Clone(n.Content)
				for j := 0; j+1 < len(n.Content); j += 2 {
					if n.Content[j].Value == "enabled" {
						n.Content[j+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
					}
				}
				tasks[i] = n
			}
			fields["tasks"] = tasks
		}
	}
	if len(fields) == 0 {
		return d, nil
	}
	return d.withHeader(fields)
}

func (d Document) WithAttachmentCount() (Document, error) {
	count := 0
	for _, message := range d.Messages {
		count += len(message.Attachments)
	}
	if count == d.Meta.AttachmentCount {
		return d, nil
	}
	return d.withHeader(map[string]any{"attachment_count": count})
}
