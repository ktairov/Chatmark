package provider

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type ToolArgument struct{ Field, Value string }

var toolArgumentFields = map[string][]string{
	"list_files":           {"path", "pattern", "offset", "limit"},
	"read_file":            {"path", "start_line", "end_line", "start_column"},
	"search_files":         {"query", "path", "mode", "offset", "limit"},
	"search_conversations": {"query", "offset", "limit"},
	"read_skill":           {"id"},
	"create_skill":         {"id"},
	"update_skill":         {"id"},
	"list_skills":          {"query", "offset", "limit"},
	"load_skill":           {"id"},
	"search_memory":        {"query", "scope", "offset", "limit"},
	"read_memory":          {"id"},
	"write_memory":         {"title", "id", "scope"},
	"delete_memory":        {"id"},
	"create_article":       {"title", "folder"},
	"read_web_page":        {"url", "query", "offset", "limit"},
	"web_search":           {"query"},
	"write_file":           {"path"},
	"delete_file":          {"path"},
}

func ToolPreviewDefaultTarget(name string) string {
	switch name {
	case "get_current_datetime":
		return "Computer clock"
	case "run_python":
		return "Isolated Python"
	case "list_files":
		return "Workspace root"
	case "list_skills":
		return "Installed workspace skills"
	default:
		return ""
	}
}

// ToolArgumentsPreview includes only known display fields so file bodies, code,
// and credentials embedded in web URLs do not go into task history.
func ToolArgumentsPreview(name string, raw json.RawMessage) (string, []ToolArgument) {
	fields := toolArgumentFields[name]
	if len(fields) == 0 {
		return "", nil
	}
	var values map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&values) != nil {
		return "", nil
	}
	var target string
	var args []ToolArgument
	for _, field := range fields {
		var visible string
		switch value := values[field].(type) {
		case string:
			if field == "url" {
				value = ToolPreviewURL(value)
			}
			visible = ShortToolText(value, 200)
		case json.Number:
			visible = ShortToolText(value.String(), 200)
		case bool:
			visible = fmt.Sprint(value)
		}
		if visible == "" {
			continue
		}
		args = append(args, ToolArgument{field, visible})
		switch {
		case field == fields[0], name == "write_memory" && field == "id" && target == "":
			target = visible
		case name == "list_files" && field == "pattern":
			if target == "" {
				target = "Workspace root"
			}
			target = ShortToolText(target+" · "+visible, 200)
		}
	}
	return target, args
}

func ToolPreviewURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.User, u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = nil, "", "", "", false
	return u.String()
}

func ShortToolText(value string, limit int) string {
	visible := strings.Join(strings.Fields(value), " ")
	if chars := []rune(visible); len(chars) > limit {
		return string(chars[:limit]) + "…"
	}
	return visible
}

func toolResultSummary(name, result string) string {
	var data struct {
		Time          string            `json:"local_datetime"`
		TotalMatches  int               `json:"total_matches"`
		Results       []json.RawMessage `json:"results"`
		Lines         []json.RawMessage `json:"lines"`
		NextLine      *int              `json:"next_line"`
		NextOffset    *int              `json:"next_offset"`
		ReturnedChars int               `json:"returned_chars"`
		TotalChars    int               `json:"total_chars"`
		BytesWritten  int               `json:"bytes_written"`
		Created       *bool             `json:"created"`
		ExitCode      int               `json:"exit_code"`
		Name          string            `json:"name"`
		ID            string            `json:"id"`
		Resources     []json.RawMessage `json:"resources"`
	}
	if json.Unmarshal([]byte(result), &data) != nil {
		return "Completed"
	}
	more := ""
	if data.NextOffset != nil || data.NextLine != nil {
		more = " · more available"
	}
	switch name {
	case "get_current_datetime":
		if data.Time != "" {
			return "Local time: " + ShortToolText(data.Time, 60)
		}
		return "Current time retrieved"
	case "list_files":
		return fmt.Sprintf("%d of %d matching entries%s", len(data.Results), data.TotalMatches, more)
	case "read_file":
		if len(data.Lines) == 1 {
			return "1 line returned" + more
		}
		return fmt.Sprintf("%d lines returned%s", len(data.Lines), more)
	case "search_files", "search_conversations", "search_memory":
		return fmt.Sprintf("%d matches · %d shown%s", data.TotalMatches, len(data.Results), more)
	case "list_skills":
		return fmt.Sprintf("%d of %d skills%s", len(data.Results), data.TotalMatches, more)
	case "load_skill":
		label := data.Name
		if label == "" {
			label = data.ID
		}
		if label = ShortToolText(label, 80); label == "" {
			label = "skill"
		}
		return fmt.Sprintf("Loaded %s · %d resource files", label, len(data.Resources))
	case "read_skill":
		return "Skill read"
	case "create_skill":
		return "Skill created"
	case "update_skill":
		return "Skill updated"
	case "read_memory":
		return "Memory retrieved"
	case "write_memory":
		return "Memory saved"
	case "delete_memory":
		return "Memory deleted"
	case "web_search":
		return fmt.Sprintf("%d web results", len(data.Results))
	case "read_web_page":
		return fmt.Sprintf("%d of %d characters%s", data.ReturnedChars, data.TotalChars, more)
	case "write_file":
		return fmt.Sprintf("%d bytes written", data.BytesWritten)
	case "delete_file":
		return "File deleted"
	case "create_article":
		if data.Created != nil && !*data.Created {
			return "Article already saved"
		}
		return "Article saved"
	case "run_python":
		return fmt.Sprintf("Python exited with code %d", data.ExitCode)
	default:
		return "Completed"
	}
}
