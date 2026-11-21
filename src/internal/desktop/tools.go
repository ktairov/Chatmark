package desktop

import (
	"chatmark/internal/conversation"
	"chatmark/internal/localtools"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *app) toolsEnabled() bool {
	return a.store != nil && a.file != nil && a.state.Tools[a.store.Root][a.file.Document.Meta.ID]
}

func (a *app) toolsControls(c *ui.Context) {
	enabled := a.toolsEnabled()
	if ui.Checkbox(c, &enabled, a.t("Workspace tools")).Tooltip(a.t("Allow the model to read workspace files, skills and memory, fetch public web pages, and run sandboxed Python.")).Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "").Changed() {
		if a.state.Tools == nil {
			a.state.Tools = map[string]map[string]bool{}
		}
		root, id := a.store.Root, a.file.Document.Meta.ID
		if a.state.Tools[root] == nil {
			a.state.Tools[root] = map[string]bool{}
		}
		if enabled {
			a.state.Tools[root][id] = true
		} else {
			delete(a.state.Tools[root], id)
			a.articleRequest = ""
			a.toolChangesRequest = ""
		}
		a.persistSession()
	}
	if quietButton(c, a.t("Select skills")).Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "").Clicked() {
		value := strings.Join(a.file.Document.Context.Skills, ", ")
		a.skillDraft = &value
	}
	if enabled && !a.file.IsProtected() && a.file.Document.ReadOnly == "" {
		change := a.toolChangesRequest == a.toolPermissionKey()
		if ui.Checkbox(c, &change, a.t("Allow file and memory changes for next reply")).Tooltip(a.t("The model can write or delete generated files and saved memory.")).Disabled(a.navigationBlocked()).Changed() {
			a.toolChangesRequest = ""
			if change {
				a.toolChangesRequest = a.toolPermissionKey()
			}
		}
		create := a.articleRequest == a.toolPermissionKey()
		if ui.Checkbox(c, &create, a.t("Allow article creation for next reply")).Tooltip(a.t("The model can save new Markdown articles in this workspace.")).Disabled(a.navigationBlocked()).Changed() {
			a.articleRequest = ""
			if create {
				a.articleRequest = a.toolPermissionKey()
			}
		}
	}
	if len(a.file.Document.Context.Skills) > 0 {
		ui.Text(c, a.t("Selected skills")+" · "+strings.Join(a.file.Document.Context.Skills, ", ")).TextColor(c.Theme().TextMuted)
	}
}

func (a *app) skillEditor(c *ui.Context) {
	if a.skillDraft == nil {
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		c.Key("skill-ids")
		ui.TextInput(c, a.skillDraft).Label(a.t("Installed skill IDs")).Placeholder(a.t("Installed skill IDs, separated by commas")).Grow(1).Disabled(a.blocked())
		if ui.Button(c, a.t("Apply skills")).Disabled(a.blocked()).Clicked() {
			var ids []string
			for _, id := range strings.Split(*a.skillDraft, ",") {
				id = strings.TrimSpace(id)
				if id != "" && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
			root := a.store.Root
			a.mutate(func(d conversation.Document) (conversation.Document, error) {
				session, err := localtools.Open(root, d.Meta.ID)
				if err != nil {
					return d, err
				}
				defer session.Close()
				if _, err = session.Guidance(ids); err != nil {
					return d, err
				}
				next := d.Context
				next.Skills = ids
				return d.WithContext(next)
			}, func() { a.skillDraft = nil })
		}
		if ui.Button(c, a.t("Cancel")).Disabled(a.blocked()).Clicked() {
			a.skillDraft = nil
		}
	})
}

func (a *app) toolPermissionKey() string {
	if a.store == nil || a.file == nil {
		return ""
	}
	return a.store.Root + "\x00" + a.file.Document.Meta.ID
}
