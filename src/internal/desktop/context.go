package desktop

import (
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *app) branchAt(id string) {
	if a.navigationBlocked() || a.file == nil {
		return
	}
	if a.file.IsUnlocked() {
		if a.protectedDraftBlocksNavigation() {
			return
		}
		a.password = &passwordForm{operation: "branch", messageID: id}
		return
	}
	a.createBranch(id, "")
}

func (a *app) createBranch(id, password string) {
	file := *a.file
	a.openConversationCopy("branch", func(s *workspace.Store) (workspace.File, error) {
		return s.BranchProtected(file, id, password)
	})
}

func (a *app) cloneConversation() {
	if a.navigationBlocked() || a.file == nil || a.file.IsDraft() || a.file.Document.ReadOnly != "" {
		return
	}
	if a.file.IsUnlocked() {
		if !a.protectedDraftBlocksNavigation() {
			a.password = &passwordForm{operation: "clone"}
		}
		return
	}
	a.createClone("")
}

func (a *app) createClone(password string) {
	file := *a.file
	title := strings.ReplaceAll(a.t("{value0} (Clone)"), "{value0}", file.Document.Meta.Title)
	a.openConversationCopy("clone", func(s *workspace.Store) (workspace.File, error) {
		return s.CloneConversation(file, title, password)
	})
}

func (a *app) openConversationCopy(operation string, create func(*workspace.Store) (workspace.File, error)) {
	a.workspaceAction(func(s *workspace.Store) (string, error) {
		file, err := create(s)
		if err != nil {
			return "", err
		}
		return file.Document.Meta.ID, nil
	}, func() {
		if a.password != nil && a.password.operation == operation {
			a.password = nil
		}

		a.query = ""
		a.tagFilter = ""
		a.showHidden = false
		a.selectChatModel()
	})
}

func (a *app) restoreSummary(id string) {
	if a.navigationBlocked() || a.file == nil {
		return
	}
	file, key := *a.file, a.key()
	a.workspaceAction(func(s *workspace.Store) (string, error) {
		_, err := s.Mutate(file, func(d conversation.Document) (conversation.Document, error) { return d.RestoreCompact(id) })
		return "", err
	}, func() { delete(a.undo, key) })
}

func (a *app) branchSourceView(c *ui.Context) {
	meta := a.file.Document.Meta
	if meta.ParentID == nil {
		return
	}
	href := "chatmark://conversation/" + *meta.ParentID
	message := a.t("unknown")
	if meta.ForkID != nil && *meta.ForkID != "" {
		message = *meta.ForkID
		href += "#" + message
	}
	tip := strings.ReplaceAll(a.t("Forked at message {value0}"), "{value0}", message)
	a.conversationSourceLink(c, a.t("Parent conversation"), tip, href)
}
