package desktop

import (
	"slices"
	"strings"

	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
	"gopkg.in/yaml.v3"
)

func (a *app) taskRunContext(c *ui.Context, draft *taskDraft, disabled bool) {
	task := &draft.task
	ui.Column(c).FillWidth().Padding(12).Gap(8).Radius(8).Border(1, c.Theme().Border).Children(func() {
		ui.Text(c, a.t("Run context")).FontWeight(650)
		ui.Text(c, a.t("Each run uses this instruction, the system prompt and selected context. Later task reports are not included automatically.")).
			FontSize(12).TextColor(c.Theme().TextMuted)
		original := task.SourceMessageIDs == nil || len(*task.SourceMessageIDs) > 0
		if ui.Checkbox(c, &original, a.t("Include original discussion (up to 32,000 characters)")).Disabled(disabled).Changed() {
			task.SourceMessageIDs = nil
			if !original {
				task.SourceMessageIDs = new([]string{})
			}
		}
		last := task.IncludeLastResult == nil || *task.IncludeLastResult
		if ui.Checkbox(c, &last, a.t("Include the last successful result (up to 6,000 characters)")).Disabled(disabled).Changed() {
			task.IncludeLastResult = &last
		}

		label := a.t("Add a conversation or message")
		formLabel(c, label)
		c.Key("task-context-reference")
		input := textControl(c, label, &draft.referenceText).FillWidth().Disabled(disabled).
			Placeholder(a.t("Type @ to choose context"))
		a.taskReferencePicker(c, draft, input, disabled)

		for i, node := range task.ContextReferences {
			var reference workspace.Attachment
			_ = node.Decode(&reference)
			name := reference.Name
			if name == "" {
				name = reference.Path
			}
			if name == "" {
				name = a.t("Invalid conversation reference")
			}
			ui.Row(c).FillWidth().Gap(8).Padding(2, 4, 2, 8).AlignItems(ui.Center).
				Radius(6).Background(c.Theme().SurfaceHover).Children(func() {
				ui.Text(c, name).FontSize(12).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(name)
				remove := strings.ReplaceAll(a.t("Remove {value0}"), "{value0}", name)
				if iconButton(c, remove, iconClose).Size(26, 24).Disabled(disabled).Clicked() {
					task.ContextReferences = slices.Delete(slices.Clone(task.ContextReferences), i, i+1)
					draft.errorText = ""
				}
			})
		}
	})
}

func (a *app) taskReferencePicker(c *ui.Context, draft *taskDraft, input ui.Element, disabled bool) {
	p := &draft.references
	start, query := referenceQuery(draft.referenceText)
	if query != p.query || start < 0 && p.open {
		p.reset(query)
	}
	p.open = !disabled && start >= 0 && p.dismissed != draft.referenceText
	choose := func(option referenceOption) {
		p.open = false
		p.reset("")
		draft.addReference(option)
	}
	input.OnTextKey(func(key ui.TextKey) bool {
		return a.referenceKey(key, p, "", choose)
	})
	if !p.open {
		return
	}
	panel := ui.PopoverBase(c, input, &p.open, func(panel ui.Element) {
		popupSurface(c, panel)
		panel.Width(input.Bounds().W).Label(a.t("Conversation references"))
		a.referenceList(c, panel, p, a.referenceOptions(p, query, ""), 196, func(option referenceOption) {
			draft.referenceText = draft.referenceText[:start]
			choose(option)
			input.Focus()
			c.Invalidate()
		})
	})
	if panel.Dismissed() {
		p.dismissed = draft.referenceText
		p.reset(query)
	}
}

func (draft *taskDraft) addReference(option referenceOption) {
	messageID, name := option.target()
	reference := workspace.NewReference(option.entry.ID, messageID, name)
	for _, node := range draft.task.ContextReferences {
		var existing workspace.Attachment
		if node.Decode(&existing) == nil && existing.Path == reference.Path {
			return
		}
	}
	if len(draft.task.ContextReferences) >= tasks.MaxContextReferences {
		draft.errorText = "Choose at most 20 context references."
		return
	}
	var node yaml.Node
	if err := node.Encode(reference); err != nil {
		draft.errorText = err.Error()
		return
	}
	draft.errorText = ""
	draft.task.ContextReferences = append(draft.task.ContextReferences, node)
}
