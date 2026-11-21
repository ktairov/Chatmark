package provider

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
)

// ContextWithAttachments reads only copied files owned by the conversation.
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
				entry.Images = append(entry.Images, ImageInput{mime, base64.StdEncoding.EncodeToString(data)})
			} else if mime == "text/plain; charset=utf-8" && utf8.Valid(data) {
				entry.Content += "\n\nAttachment: " + a.Name + "\n" + string(data)
			}
		}
	}
	return out, nil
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
			result = append(result, m)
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
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + image.MIME + ";base64," + image.Base64}})
		}
		result = append(result, map[string]any{"role": m.Role, "content": parts})
	}
	return result
}
