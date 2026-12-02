package desktop

import (
	"strings"

	"chatmark/internal/workspace"
)

type composerDraft struct {
	text        string
	attachments []workspace.PreparedAttachment
	file        *workspace.File // Unpublished conversations have no file to reopen.
}

func (d composerDraft) hasContent() bool {
	return strings.TrimSpace(d.text) != "" || len(d.attachments) > 0
}

func (a *app) currentDraft() composerDraft {
	return composerDraft{text: a.draft, attachments: a.pendingAttachments}
}

func (a *app) hasDraft() bool {
	return a.currentDraft().hasContent()
}

func (a *app) keepDraft() {
	if a.file != nil && a.file.IsUnlocked() {
		a.clearProtectedView()
		return
	}
	if a.file == nil {
		return
	}
	key := a.key()
	if a.file.IsProtected() || !a.hasDraft() {
		delete(a.drafts, key)
		return
	}
	draft := a.currentDraft()
	if a.file.IsDraft() {
		draft.file = a.file
	}
	if a.drafts == nil {
		a.drafts = make(map[string]composerDraft)
	}
	a.drafts[key] = draft
}

func (a *app) restoreDraft() {
	key := a.key()
	draft := a.drafts[key]
	delete(a.drafts, key)
	if a.file == nil || a.file.IsProtected() {
		draft = composerDraft{}
	}
	a.draft, a.pendingAttachments = draft.text, draft.attachments
}
