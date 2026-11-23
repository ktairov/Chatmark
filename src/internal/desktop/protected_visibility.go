package desktop

import "maps"

func (a *app) lockHiddenProtectedView() {
	a.protectHidden = true
	if a.file != nil && a.file.IsProtected() {
		a.cleanProtected = a.busy
		a.password = nil
	}
	a.discardHiddenProtectedView()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// Apply the same lock after asynchronous updates. A reply may still save its
// partial text with the key it captured before the window was hidden.
func (a *app) discardHiddenProtectedView() {
	maps.DeleteFunc(a.recovery.items, func(_ string, item recoveryText) bool { return item.protected })
	if len(a.recovery.items) == 0 {
		a.recovery.review = false
	}
	if a.file == nil || !a.file.IsProtected() {
		return
	}
	id, key := a.file.Document.Meta.ID, a.key()
	if a.file.IsUnlocked() {
		if a.cancel != nil && (a.tasksPage == nil || !a.tasksPage.running) {
			a.cancel()
		}
		a.status, a.problem = "Conversation locked", ""
		locked := a.file.Locked()
		a.file = &locked
	}
	if generation := a.generations[key]; generation != nil && generation.file.IsProtected() {
		generation.file = generation.file.Locked()
		generation.live, generation.pending = nil, nil
		if generation.cancel == nil {
			delete(a.generations, key)
		}
	}
	delete(a.toolActivities, id)
	delete(a.drafts, key)
	delete(a.undo, key)
	a.draft, a.editingID, a.editDraft, a.titleDraft = "", "", "", ""
	a.renaming, a.showHidden, a.toolPermissionsOpen = false, false, false
	a.toolChangesRequest = ""
	a.live, a.pending, a.pendingCompact = nil, nil, nil
	a.assetPreview, a.previewID = nil, ""
	a.pendingAttachments, a.composerReferences, a.selectedMessages = nil, nil, nil
}
