package desktop

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

type toolActivityRow struct {
	label, target, fallback string
	icon                    *ui.SVG
	args                    [][2]string
	status                  provider.ToolStatus
}

type toolDisplay struct {
	label, target string
	icon          *ui.SVG
	fields        []string
}

var toolDisplays = map[string]toolDisplay{
	"get_current_datetime": {"Current date and time", "Computer clock", iconClock, nil},
	"list_files":           {"List files", "Workspace root", iconContext, []string{"path", "pattern", "offset", "limit"}},
	"read_file":            {"Read file", "", iconContext, []string{"path", "start_line", "end_line", "start_column"}},
	"search_files":         {"Search files", "", iconSearch, []string{"query", "path", "mode", "offset", "limit"}},
	"search_conversations": {"Search conversations", "", iconSearch, []string{"query", "offset", "limit"}},
	"list_skills":          {"List skills", "Installed workspace skills", iconBook, []string{"query", "offset", "limit"}},
	"load_skill":           {"Load skill", "", iconBook, []string{"id"}},
	"search_memory":        {"Search memory", "", iconSearch, []string{"query", "offset", "limit"}},
	"read_memory":          {"Read memory", "", iconBook, []string{"id"}},
	"write_memory":         {"Save memory", "", iconEdit, []string{"title", "id", "scope"}},
	"delete_memory":        {"Delete memory", "", iconTrash, []string{"id"}},
	"create_article":       {"Create article", "", iconContext, []string{"title", "folder"}},
	"read_web_page":        {"Read page", "", iconTools, []string{"url", "query", "offset", "limit"}},
	"web_search":           {"Web search", "", iconTools, []string{"query"}},
	"run_python":           {"Run Python", "Isolated Python", iconWrench, nil},
	"write_file":           {"Write file", "", iconEdit, []string{"path"}},
	"delete_file":          {"Delete file", "", iconTrash, []string{"path"}},
}

func displayToolActivity(event provider.ToolActivity) toolActivityRow {
	display, ok := toolDisplays[event.Name]
	if !ok {
		return toolActivityRow{label: strings.ReplaceAll(event.Name, "_", " "), icon: iconWrench, status: event.Status}
	}
	row := toolActivityRow{label: display.label, fallback: display.target, icon: display.icon, status: event.Status}
	if len(display.fields) == 0 {
		return row
	}
	var values map[string]any
	if json.Unmarshal(event.Arguments, &values) != nil {
		return row
	}
	for i, field := range display.fields {
		var visible string
		switch value := values[field].(type) {
		case string:
			if field == "url" {
				value = toolDisplayURL(value)
			}
			visible = strings.Join(strings.Fields(value), " ")
			if chars := []rune(visible); len(chars) > 200 {
				visible = string(chars[:200]) + "…"
			}
		case float64:
			visible = strconv.FormatFloat(value, 'f', -1, 64)
		}
		if visible != "" {
			row.args = append(row.args, [2]string{strings.ReplaceAll(field, "_", " "), visible})
			if i == 0 {
				row.target = visible
			}
		}
	}
	return row
}

func toolDisplayURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.User, u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = nil, "", "", "", false
	return u.String()
}

func (a *app) recordToolActivity(chatID, messageID string, index int, status provider.ToolStatus, row toolActivityRow) {
	activity := a.toolActivities[chatID]
	if status == provider.ToolStarted {
		if activity == nil {
			activity = map[string][]toolActivityRow{}
			if a.toolActivities == nil {
				a.toolActivities = map[string]map[string][]toolActivityRow{}
			}
			a.toolActivities[chatID] = activity
		}
		activity[messageID] = append(activity[messageID], row)
	} else if rows := activity[messageID]; index < len(rows) {
		rows[index].status = status
	}
}

func (a *app) messageToolActivity(c *ui.Context, messageID string, streaming bool) {
	a.toolActivityList(c, a.toolActivities[a.file.Document.Meta.ID][messageID], streaming)
}

func (a *app) toolActivityList(c *ui.Context, rows []toolActivityRow, streaming bool) {
	if len(rows) == 0 {
		return
	}
	muted := a.chromeMuted(c)
	panel := ui.Column(c).Key("tool-activity").FillWidth().MinWidth(0).Margin(4, 0).Gap(5)
	type disclosure struct{ expanded, streaming bool }
	state := ui.Local(panel, "disclosure", func() disclosure { return disclosure{streaming, streaming} })
	if state.streaming != streaming {
		state.streaming, state.expanded = streaming, streaming
	}
	panel.Children(func() {
		button := ui.ButtonBase(c).Label(a.t("Tool activity")).Expanded(state.expanded).
			AlignSelf(ui.Start).AlignItems(ui.Center).Height(20).Gap(6)
		button.Children(func() {
			ui.Icon(c, iconWrench).Size(13, 13).TextColor(muted)
			ui.Text(c, a.t("Tools")).FontSize(12).TextColor(muted)
			ui.Text(c, strconv.Itoa(len(rows))).FontSize(11).TextColor(muted)
		})
		if button.Clicked() {
			state.expanded = !state.expanded
		}
		if state.expanded {
			ui.Column(c).FillWidth().MinWidth(0).Gap(2).Margin(0, 0, 0, 6).Padding(0, 0, 0, 11).
				BorderStartWidth(1).BorderColor(c.Theme().Border).Children(func() {
				for i, row := range rows {
					c.Key(i)
					a.toolActivityItem(c, row)
				}
			})
		}
	})
}

func (a *app) generationActivity(c *ui.Context, message conversation.Message) {
	status := ""
	label, _, _ := strings.Cut(a.status, " · ")
	switch label {
	case provider.RestoringConnection, provider.CorrectingToolFormat, provider.FinishingFromTools,
		provider.PreparingArticle, provider.PreparingToolCall:
		status = a.status
	}
	rows := a.toolActivities[a.file.Document.Meta.ID][message.ID]
	a.generationActivityRow(c, generationActivityLabel(rows, message.Reasoning != "" && message.Content == "", status))
}

func generationActivityLabel(rows []toolActivityRow, thinking bool, status string) string {
	if status != "" {
		return status
	}
	label := "Generating response…"
	if thinking {
		label = "Thinking…"
	}
	for _, row := range rows {
		if row.status == provider.ToolStarted {
			label = "Running tool…"
			if row.label == "Create article" {
				label = "Saving article…"
			}
			break
		}
	}
	return label
}

func (a *app) generationActivityRow(c *ui.Context, label string) {
	ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
		generationIndicator(c, a.t("Response in progress"), 16, 2)
		ui.Text(c, a.generationActivityText(label)).FontSize(12).SingleLine().TextColor(a.chromeMuted(c))
	})
}

func (a *app) generationActivityText(status string) string {
	label, value, found := strings.Cut(status, " · ")
	if found && (label == provider.PreparingArticle || label == provider.PreparingToolCall) {
		if count, ok := strings.CutSuffix(value, " characters"); ok {
			return strings.ReplaceAll(a.t(label+" · {count} characters"), "{count}", count)
		}
	}
	return a.t(status)
}

func (a *app) toolActivityItem(c *ui.Context, row toolActivityRow) {
	t, muted := c.Theme(), a.chromeMuted(c)
	target := row.target
	if target == "" {
		target = a.t(row.fallback)
	}
	status, icon := "Completed", iconCheck
	switch row.status {
	case provider.ToolStarted:
		status = "Running…"
	case provider.ToolFailed:
		status, icon = "Failed", iconWarning
	case provider.ToolStopped:
		status, icon = "Stopped", iconClose
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(3).Children(func() {
		button := ui.ButtonBase(c).Label(a.t(row.label)).Tooltip(a.t(status)).
			FillWidth().MinWidth(0).Height(19).AlignItems(ui.Center).Justify(ui.Start).Gap(7)
		open := ui.Local(button, "details", func() bool { return false })
		button.Expanded(*open).Children(func() {
			ui.Icon(c, row.icon).Size(13, 13).Shrink(0).TextColor(muted)
			if row.status == provider.ToolStarted {
				generationIndicator(c, a.t(status), 13, 1.5)
			} else {
				ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(muted).Label(a.t(status))
			}
			ui.Text(c, a.t(row.label)).FontSize(12).SingleLine().Shrink(0).TextColor(t.TextMuted)
			ui.Text(c, target).FontSize(12).TextColor(muted).MinWidth(0).SingleLine().Ellipsis("…")
		})
		if button.Clicked() {
			*open = !*open
		}
		if *open {
			ui.Column(c).FillWidth().MinWidth(0).Margin(0, 0, 5, 33).Padding(3, 8).Gap(4).
				BorderStartWidth(1).BorderColor(t.Border).Children(func() {
				for _, arg := range row.args {
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						ui.Text(c, arg[0]).FontSize(11).Width(80).Shrink(0).TextColor(muted)
						ui.Text(c, arg[1]).FontSize(11).Grow(1).MinWidth(0)
					})
				}
				ui.Text(c, a.t(status)).FontSize(11).TextColor(muted)
			})
		}
	})
}
