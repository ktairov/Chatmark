package desktop

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
)

func (a *app) canClose() bool {
	return !a.workspaceRecoveryBusy() && !a.hasPendingQuitReply() && !a.hasUnsavedQuitChanges()
}

func (a *app) finishQuitIfReady(quit func()) {
	if a.quitPrompt && a.canClose() {
		a.quitPrompt = false
		quit()
	}
}

func (a *app) hasPendingQuitReply() bool {
	if len(a.pending) > 0 {
		return true
	}
	for _, gen := range a.generations {
		if gen.pending != nil {
			return true
		}
	}
	return false
}

func (a *app) hasUnsavedQuitChanges() bool {
	if a.hasDraft() || len(a.recovery.items) > 0 || a.hasUnsavedSettings() {
		return true
	}
	active := a.key()
	for path, draft := range a.drafts {
		if path != active && draft.hasContent() {
			return true
		}
	}
	if a.file != nil {
		doc := a.file.Document
		if a.systemDraft != nil && *a.systemDraft != doc.System || a.renaming && a.titleDraft != doc.Meta.Title {
			return true
		}
		if a.editingID != "" {
			for _, message := range doc.Messages {
				if message.ID == a.editingID {
					return a.editDraft != message.Content || a.hasUnsavedOrganizationForm()
				}
			}
			return a.editDraft != ""
		}
	}
	return a.hasUnsavedOrganizationForm()
}

func (a *app) hasUnsavedSettings() bool {
	draft := a.settingsDraft
	if !a.settingsOpen || draft == nil {
		return false
	}
	current, err := json.Marshal(draft)
	if err != nil || !bytes.Equal(current, a.settingsBaseline) ||
		a.settingsBraveRemove || strings.TrimSpace(a.settingsBraveInput) != "" {
		return true
	}
	if a.settingsProvider < 0 || a.settingsProvider >= len(draft.Providers) {
		return false
	}
	provider := draft.Providers[a.settingsProvider]
	var headers map[string]string
	if json.Unmarshal([]byte(a.settingsHeaders), &headers) != nil || len(headers) != len(provider.Headers) {
		return true
	}
	for key, value := range headers {
		if saved, ok := provider.Headers[key]; !ok || value != saved {
			return true
		}
	}
	raw := strings.TrimSpace(a.settingsOutputTokens)
	return (raw != "" || provider.MaxOutputTokens != 0) && raw != strconv.FormatUint(provider.MaxOutputTokens, 10)
}

func (a *app) hasUnsavedOrganizationForm() bool {
	f := a.form
	if f == nil {
		return false
	}
	switch f.operation {
	case "new-folder", "move-folder":
		return strings.TrimSpace(f.value) != ""
	case "rename-folder":
		return f.value != filepath.Base(f.path)
	case "rename-chat":
		return f.file != nil && f.value != f.file.Document.Meta.Title
	case "move-chat":
		return f.value != folderFor(f.path)
	case "tags":
		return f.file != nil && f.value != strings.Join(f.file.Document.Meta.Tags, ", ")
	}
	return false
}
