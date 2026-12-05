package provider

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
)

// ContextWithAttachments resolves conversation references and copied files.
// An imported absolute path must never cause a local file to be sent to a model.
func ContextWithAttachments(store *workspace.Store, file workspace.File, d conversation.Document) ([]Message, error) {
	out, err := Context(d)
	if err != nil {
		return nil, err
	}
	index := 0
	if d.Context.IncludeSystem && d.System != "" {
		index++
	}
	total := 0
	referenceBudget := 60_000
	sources := map[string]workspace.File{}
	for _, m := range d.Messages {
		if !included(d, m) {
			continue
		}
		entry := &out[index]
		index++
		for _, raw := range m.Attachments {
			var a workspace.Attachment
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, errors.New("Invalid attachment metadata")
			}
			if a.Kind == "conversation" || a.Kind == "message" {
				ref, err := referenceContext(store, a, sources, &referenceBudget)
				if err != nil {
					return nil, err
				}
				entry.Content += "\n\n" + ref
				continue
			}
			if !a.Copied {
				continue
			}
			data, err := store.ReadAttachment(file, a)
			if err != nil {
				return nil, err
			}
			total += len(data)
			if total > 32<<20 {
				return nil, errors.New("Attachments in model context exceed 32 MiB")
			}
			mime := http.DetectContentType(data)
			if a.Kind == "image" && entry.Role == "user" && strings.HasPrefix(mime, "image/") {
				data, mime, err = modelImage(data, mime)
				if err != nil {
					return nil, err
				}
				entry.Images = append(entry.Images, ImageInput{mime, base64.StdEncoding.EncodeToString(data)})
			} else if mime == "text/plain; charset=utf-8" && utf8.Valid(data) {
				entry.Content += "\n\nAttachment: " + a.Name + "\n" + string(data)
			}
		}
	}
	return out, nil
}

func referenceContext(store *workspace.Store, attachment workspace.Attachment, sources map[string]workspace.File, remaining *int) (string, error) {
	if *remaining == 0 {
		return "[Further references omitted: shared reference budget reached]", nil
	}
	chatID, messageID, err := attachment.ReferenceTarget()
	if err != nil {
		return "", err
	}
	source, cached := sources[chatID]
	if !cached {
		source, err = store.Find(chatID)
		if err != nil {
			return "", err
		}
		if source.IsProtected() {
			return "", errors.New("Encrypted conversations cannot be referenced yet.")
		}
		sources[chatID] = source
	}
	var result strings.Builder
	truncated := false
	write := func(text string) {
		for index := range text {
			if *remaining == 0 {
				result.WriteString(text[:index])
				truncated = true
				return
			}
			*remaining -= 1
		}
		result.WriteString(text)
	}
	write(fmt.Sprintf("Referenced %s: %s", attachment.Kind, source.Document.Meta.Title))
	if messageID == "" {
		write("\nSource file: " + source.Path)
	}
	found := false
	for _, m := range source.Document.Messages {
		if (m.State != "" && m.State != "active") || m.Role == "tool" || slices.Contains(source.Document.Context.Excluded, m.ID) ||
			(messageID != "" && m.ID != messageID) {
			continue
		}
		found = true
		write("\n\n" + m.Role + ": ")
		write(m.Content)
		for _, raw := range m.Attachments {
			var copied workspace.Attachment
			if json.Unmarshal(raw, &copied) == nil && copied.Copied {
				write("\n- " + copied.Name + " (" + copied.Path + ")")
			}
		}
		if truncated || messageID != "" {
			break
		}
	}
	if messageID != "" && !found {
		return "", errors.New("Referenced message is unavailable.")
	}
	if truncated {
		result.WriteString("\n[Reference truncated: shared reference budget reached]")
	}
	return result.String(), nil
}

type ImageInput struct{ MIME, Base64 string }

func wireMessages(kind string, messages []Message) []any {
	result := make([]any, 0, len(messages))
	for _, m := range messages {
		if m.Role == "tool" || len(m.calls) > 0 {
			result = append(result, wireToolMessage(kind, m))
			continue
		}
		if len(m.Images) == 0 {
			result = append(result, map[string]string{"role": m.Role, "content": m.Content})
			continue
		}
		if kind == "ollama" {
			images := make([]string, 0, len(m.Images))
			for _, image := range m.Images {
				images = append(images, image.Base64)
			}
			result = append(result, map[string]any{"role": m.Role, "content": m.Content, "images": images})
			continue
		}
		parts := []any{map[string]string{"type": "text", "text": m.Content}}
		for _, image := range m.Images {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": joinedString{"data:", image.MIME, ";base64,", image.Base64}}})
		}
		result = append(result, map[string]any{"role": m.Role, "content": parts})
	}
	return result
}
