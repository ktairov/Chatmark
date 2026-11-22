package desktop

import (
	"context"
	"slices"
	"strings"

	"chatmark/internal/localtools"
	"github.com/egoist/mygo/ui"
)

type memoryDraft struct {
	item localtools.CatalogItem
	tags string
}

func (a *app) memorySettingsDetails(c *ui.Context, view *settingsResources, item localtools.CatalogItem, disabled bool) {
	if draft := view.memoryEdit; draft != nil {
		c.Key("memory-edit:" + draft.item.ID)
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			field(c, a.t("Title"), &draft.item.Title, disabled, false)
			field(c, a.t("Tags"), &draft.tags, disabled, false)
			formLabel(c, a.t("Content"))
			textAreaControl(c, a.t("Memory content"), &draft.item.Content, 160).FillWidth().Disabled(disabled)
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if a.actionButton(c, a.t("Cancel edit"), "").Disabled(disabled).Clicked() {
					view.memoryEdit, a.settingsError = nil, ""
				}
				empty := strings.TrimSpace(draft.item.Title) == "" || strings.TrimSpace(draft.item.Content) == ""
				if a.actionButton(c, a.t("Save memory"), "primary").Disabled(disabled || empty).Clicked() {
					edited := draft.item
					edited.Tags = nil
					for _, tag := range strings.Split(draft.tags, ",") {
						if tag = strings.TrimSpace(tag); tag != "" {
							edited.Tags = append(edited.Tags, tag)
						}
					}
					a.saveMemorySettings(view, edited, false)
				}
			})
		})
		return
	}
	ui.Text(c, item.Title).FontSize(15).FontWeight(650).FillWidth()
	ui.Text(c, item.Content).FontSize(13).FillWidth().Selectable()
	ui.Row(c).Gap(8).Wrap().Children(func() {
		if a.settingsAction(c, "Edit memory", iconEdit, disabled).Clicked() {
			view.memoryEdit = &memoryDraft{item: item, tags: strings.Join(item.Tags, ", ")}
			a.settingsError = ""
		}
		if a.settingsAction(c, "Delete memory", iconTrash, disabled).Clicked() {
			view.memoryDelete = &item
		}
	})
	ui.Divider(c)
	titleFor := func(id string) string {
		for _, entry := range a.entries {
			if entry.ID == id {
				return entry.Title
			}
		}
		return ""
	}
	scope := a.t(item.Scope)
	if item.Owner != "" {
		owner := titleFor(item.Owner)
		if owner == "" {
			owner = a.t("Owner conversation unavailable")
		}
		scope += " · " + owner
	}
	a.memoryFact(c, "Scope", scope)
	if len(item.Tags) > 0 {
		a.memoryFact(c, "Tags", strings.Join(item.Tags, ", "))
	}
	if item.CreatedAt != "" {
		a.memoryFact(c, "Created", taskRunTime(item.CreatedAt))
	}
	if item.UpdatedAt != "" {
		a.memoryFact(c, "Updated", taskRunTime(item.UpdatedAt))
	}
	if item.SourceChat != "" {
		title := titleFor(item.SourceChat)
		if title == "" {
			a.memoryFact(c, "Source", a.t("Source conversation unavailable"))
		} else {
			a.taskFact(c, "Source", func() {
				if a.actionButton(c, title, "").Label(a.t("Open source conversation")).Tooltip(a.t("Open source conversation")).
					Disabled(disabled || a.recovery.path != "").Height(27).FontSize(12).AlignSelf(ui.Start).Clicked() && !a.protectedDraftBlocksNavigation() {
					a.settingsOpen, a.settingsDraft, a.tasksPage = false, nil, nil
					a.openLinkTarget(conversationLink{ID: item.SourceChat, Message: item.SourceMessage})
				}
			})
		}
	} else {
		a.memoryFact(c, "Source", a.t("No recorded source"))
	}
	a.memoryFact(c, "ID", item.ID)
}

func (a *app) memoryFact(c *ui.Context, label, value string) {
	a.taskFact(c, label, func() {
		ui.Text(c, value).FontSize(12).Grow(1).MinWidth(0).Selectable()
	})
}

func (a *app) memoryDeleteDialog(c *ui.Context) {
	view := a.settingsResources
	if !a.settingsOpen || a.settingsSection != "Memory" || view == nil || view.memoryDelete == nil {
		return
	}
	item := *view.memoryDelete
	close := func() { view.memoryDelete = nil }
	a.dialog(c, a.t("Delete memory"), 460, 0, false, close, func() {
		dialogBody(c, func() {
			ui.Text(c, strings.ReplaceAll(a.t("Permanently delete memory “{value0}”? The source conversation will be kept."), "{value0}", item.Title)).FillWidth()
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Clicked() {
				close()
			}
			if a.dialogActionButton(c, a.t("Delete permanently"), "danger").Clicked() {
				close()
				a.saveMemorySettings(view, item, true)
			}
		})
	})
}

func (a *app) saveMemorySettings(view *settingsResources, item localtools.CatalogItem, remove bool) {
	if a.store == nil || a.recovery.path != "" || view.loading {
		return
	}
	store := a.store
	view.loading, a.settingsError = true, ""
	go func() {
		var saved localtools.CatalogItem
		err := store.CheckRoot()
		if err == nil {
			var session *localtools.Session
			session, err = localtools.Open(store.Root, "")
			if err == nil {
				defer session.Close()
				if remove {
					err = session.DeleteSavedMemory(context.Background(), item)
				} else {
					saved, err = session.UpdateSavedMemory(context.Background(), item)
				}
			}
		}
		a.update(func() {
			view.loading = false
			if a.store != store || !a.settingsOpen || a.settingsSection != "Memory" || a.settingsResources != view {
				return
			}
			if err != nil {
				a.settingsError = err.Error()
				return
			}
			if index := slices.IndexFunc(view.items, func(row localtools.CatalogItem) bool { return row.ID == item.ID }); index >= 0 {
				if remove {
					view.items = slices.Delete(view.items, index, index+1)
					view.selected = ""
					if len(view.items) > 0 {
						view.selected = view.items[min(index, len(view.items)-1)].ID
					}
				} else {
					view.items[index] = saved
				}
			}
			view.memoryEdit = nil
		})
	}()
}
