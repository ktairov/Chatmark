package desktop

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type compactSave struct {
	file    workspace.File
	ids     []string
	summary conversation.Message
}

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
	a.workspaceAction(func(s *workspace.Store) (string, error) {
		branch, err := s.BranchProtected(file, id, password)
		if err != nil {
			return "", err
		}
		return branch.Document.Meta.ID, nil
	}, func() {
		a.selectedMessages = nil
		a.query = ""
		a.tagFilter = ""
		a.showHidden = false
		a.selectChatModel()
	})
}

func (a *app) compactIDs() []string {
	if a.file == nil {
		return nil
	}
	var ids []string
	for _, m := range a.file.Document.Messages {
		if a.selectedMessages[m.ID] {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

func (a *app) selectCompactRange(id string) {
	current := a.compactIDs()
	a.selectedMessages = map[string]bool{id: true}
	if len(current) != 1 {
		return
	}
	if current[0] == id {
		a.selectedMessages = nil
		return
	}
	doc := a.file.Document
	from := slices.IndexFunc(doc.Messages, func(m conversation.Message) bool { return m.ID == current[0] })
	to := slices.IndexFunc(doc.Messages, func(m conversation.Message) bool { return m.ID == id })
	if from < 0 || to < 0 {
		return
	}
	for _, m := range doc.Messages[min(from, to) : max(from, to)+1] {
		if !hiddenMessage(m) && !slices.Contains(doc.Context.Excluded, m.ID) {
			a.selectedMessages[m.ID] = true
		}
	}
}

func (a *app) compactSelected() {
	if a.navigationBlocked() || a.file == nil {
		return
	}
	ids := a.compactIDs()
	file, store, cfg, key := *a.file, a.store, a.config, a.key()
	if _, err := file.Document.CompactPositions(ids); err != nil {
		a.reportProblem(err.Error())
		return
	}
	if !provider.Supported(cfg.Kind) || strings.TrimSpace(cfg.Model) == "" {
		a.reportProblem("Choose a supported provider and model first")
		return
	}
	prompt := a.preferences.CompactPrompt
	if strings.TrimSpace(prompt) == "" {
		prompt = settings.DefaultCompactPrompt
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	a.busy, a.cancel, a.status = true, cancel, "Compacting selected messages…"
	preview := conversation.NewMessage("summary", "")
	initialPreview := preview
	a.live = &initialPreview
	go func() {
		defer cancel()
		lastUpdate := time.Time{}
		summary, err := provider.GenerateCompact(ctx, cfg, file.Document, ids, prompt, func(event provider.CompactEvent) {
			if event.Reset {
				preview.Content, preview.Reasoning = "", ""
			} else {
				preview.Content += event.Delta.Content
				preview.Reasoning += event.Delta.Reasoning
			}
			if !event.Reset && time.Since(lastUpdate) < 30*time.Millisecond {
				return
			}
			lastUpdate = time.Now()
			copy := preview
			a.update(func() {
				a.live = &copy
				if event.Status != "" {
					a.status = event.Status
				}
			})
		})
		if err != nil {
			a.update(func() { a.busy, a.cancel, a.live = false, nil, nil; a.reportProblem(err.Error()) })
			return
		}
		// Stop wins over a late completion before anything is committed.
		if err := ctx.Err(); err != nil {
			a.update(func() { a.busy, a.cancel, a.live = false, nil, nil; a.reportProblem(err.Error()) })
			return
		}
		saved, saveErr := store.Mutate(file, func(d conversation.Document) (conversation.Document, error) {
			if err := ctx.Err(); err != nil {
				return d, err
			}
			next, err := d.Compact(ids, summary)
			if err != nil {
				return d, err
			}
			if err := ctx.Err(); err != nil {
				return d, err
			}
			return next, nil
		})
		entries, listErr := store.ListAll()
		a.update(func() {
			a.busy, a.cancel, a.live = false, nil, nil
			a.entries = entries
			if saveErr != nil {
				if !errors.Is(saveErr, context.Canceled) && !errors.Is(saveErr, context.DeadlineExceeded) {
					a.pendingCompact = &compactSave{file, ids, summary}
				}
			} else {
				a.file = &saved
				a.selectedMessages = nil
				delete(a.undo, key)
				a.revealMessage = summary.ID
			}
			a.result("Range compacted; originals kept", errors.Join(saveErr, listErr))
		})
	}()
}

func sameCompactSources(before, after conversation.Document, ids []string) bool {
	if before.Meta.ID != after.Meta.ID {
		return false
	}
	for _, id := range ids {
		i := slices.IndexFunc(before.Messages, func(m conversation.Message) bool { return m.ID == id })
		j := slices.IndexFunc(after.Messages, func(m conversation.Message) bool { return m.ID == id })
		if i < 0 || j < 0 || !reflect.DeepEqual(before.Messages[i], after.Messages[j]) {
			return false
		}
	}
	return true
}

func (a *app) savePendingCompact(reload bool) {
	if a.busy || a.pendingCompact == nil {
		return
	}
	result := *a.pendingCompact
	store, key, file := a.store, a.key(), *a.file
	a.busy = true
	go func() {
		var err error
		if reload {
			file, err = store.Reload(result.file)
		}
		if err == nil && !sameCompactSources(result.file.Document, file.Document, result.ids) {
			err = errors.New("Selected source messages changed. Copy or discard the generated summary; originals were not changed")
		}
		if err == nil && !reload {
			file, err = store.Mutate(file, func(d conversation.Document) (conversation.Document, error) {
				return d.Compact(result.ids, result.summary)
			})
		}
		entries, listErr := store.ListAll()
		a.update(func() {
			a.busy = false
			a.entries = entries
			if err == nil {
				a.file = &file
				if !reload {
					a.pendingCompact = nil
					a.selectedMessages = nil
					delete(a.undo, key)
					a.revealMessage = result.summary.ID
				}
			}
			a.result("Range compacted; originals kept", errors.Join(err, listErr))
			if reload && err == nil {
				a.status = "Disk version loaded. Review it before saving the summary"
			}
		})
	}()
}

func (a *app) restoreSummary(id string) {
	if a.navigationBlocked() || a.file == nil {
		return
	}
	file, key := *a.file, a.key()
	a.workspaceAction(func(s *workspace.Store) (string, error) {
		_, err := s.Mutate(file, func(d conversation.Document) (conversation.Document, error) { return d.RestoreCompact(id) })
		return "", err
	}, func() { delete(a.undo, key); a.selectedMessages = nil })
}

func (a *app) contextToolbar(c *ui.Context) {
	file := *a.file
	if file.Document.Meta.ParentID != nil {
		if a.actionButton(c, a.t("Open branch source"), "").Disabled(a.navigationBlocked()).Clicked() {
			href := "chatmark://conversation/" + *file.Document.Meta.ParentID
			if file.Document.Meta.ForkID != nil {
				href += "#" + *file.Document.Meta.ForkID
			}
			a.followLink(href)
		}
	}
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		ctx := file.Document.Context
		if ui.Checkbox(c, &ctx.IncludeSystem, a.t("System prompt")).Disabled(a.navigationBlocked() || file.Document.ReadOnly != "").Changed() {
			a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.WithContext(ctx) }, nil)
		}
		if ui.Checkbox(c, &ctx.IncludeSummaries, a.t("Include summaries")).Disabled(a.navigationBlocked() || file.Document.ReadOnly != "").Changed() {
			a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.WithContext(ctx) }, nil)
		}
		ui.Checkbox(c, &a.showHidden, a.t("Show hidden"))
	})

	if a.pendingCompact != nil {
		ui.Text(c, a.t("Summary is in memory; originals were not changed.")).TextColor(c.Theme().Warning)
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			if a.actionButton(c, a.t("Retry saving summary"), "primary").Disabled(a.busy).Clicked() {
				a.savePendingCompact(false)
			}
			if a.actionButton(c, a.t("Reload disk version"), "").Disabled(a.busy).Clicked() {
				a.savePendingCompact(true)
			}
			if a.actionButton(c, a.t("Discard summary"), "danger").Disabled(a.busy).Clicked() {
				a.pendingCompact = nil
			}
		})
	}
}

func (a *app) messageContextActions(c *ui.Context, m conversation.Message) {
	active := m.State == "" || m.State == "active"
	disabled := a.navigationBlocked() || a.file.Document.ReadOnly != "" || !active
	ui.Row(c).Wrap().AlignItems(ui.Center).Gap(3).Children(func() {
		if messageAction(c, a.t("Branch"), iconBranch).Disabled(disabled).Clicked() {
			a.branchAt(m.ID)
		}
		excluded := slices.Contains(a.file.Document.Context.Excluded, m.ID)
		label := "Exclude from context"
		if excluded {
			label = "Include in context"
		}
		if messageAction(c, a.t(label), iconContext).Disabled(disabled).Clicked() {
			a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.ToggleContext(m.ID) }, nil)
		}

		if m.Role == "summary" && len(m.SourceIDs) > 0 {
			if quietButton(c, a.t("Restore range")).Disabled(disabled).Clicked() {
				a.restoreSummary(m.ID)
			}
		}
	})
}

func (a *app) messageCompactAction(c *ui.Context, m conversation.Message, disabled bool) {
	excluded := slices.Contains(a.file.Document.Context.Excluded, m.ID)
	if m.Role != "summary" {
		selected := a.selectedMessages[m.ID]
		label := "Compact"
		if selected {
			label = "Selected"
		}
		button := ui.ButtonBase(c).Label(a.t("Select for Compact")).Tooltip(a.t(label)).Height(22).
			Padding(2, 6).Gap(4).Radius(5).AlignItems(ui.Center).Disabled(disabled || excluded)
		ink := c.Theme().TextMuted
		if selected {
			ink = c.Theme().Accent
		}
		if button.Hovered() {
			button.Background(c.Theme().SurfaceHover)
		}
		button.Children(func() {
			ui.Icon(c, iconCompact).Size(12, 12).TextColor(ink)
			ui.Text(c, a.t(label)).FontSize(10).TextColor(ink)
		})
		if button.Clicked() {
			a.selectCompactRange(m.ID)
		}
	}
}
