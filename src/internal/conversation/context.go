package conversation

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"chatmark/internal/timestamps"
)

// WithContext preserves unknown context fields and never touches quoted markers
// in message content or the task-run journal before the document header.
func (d Document) WithContext(next Context) (Document, error) {
	if next.Excluded == nil {
		next.Excluded = []string{}
	}
	if next.Skills == nil {
		next.Skills = []string{}
	}
	if d.ReadOnly {
		return d, d.WriteError()
	}
	if reflect.DeepEqual(d.Context, next) {
		return d, nil
	}
	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	base := len(d.Raw) - len(body)
	limit := len(body)
	if len(d.frames) > 0 {
		limit = d.frames[0].start - base
	}
	line, at, after := marker(body[:limit], "<!-- chatmark:context ")
	fields := map[string]json.RawMessage{}
	if line != "" {
		value := strings.TrimSuffix(strings.TrimPrefix(line, "<!-- chatmark:context "), " -->")
		if err := json.Unmarshal([]byte(value), &fields); err != nil {
			return d, err
		}
	}
	known, err := json.Marshal(next)
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(known, &fields); err != nil {
		return d, err
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return d, err
	}
	replacement := "<!-- chatmark:context " + string(data) + " -->\n"
	raw := d.Raw
	if line == "" {
		raw = d.Raw[:base+limit] + replacement + "\n" + d.Raw[base+limit:]
	} else {
		raw = d.Raw[:base+at] + replacement + d.Raw[base+after:]
	}
	nextDoc, err := Parse(raw)
	if err != nil {
		return d, err
	}
	return nextDoc.withHeader(map[string]any{})
}

func (d Document) ToggleContext(id string) (Document, error) {
	if !slices.ContainsFunc(d.Messages, func(m Message) bool { return m.ID == id && (m.State == "" || m.State == "active") }) {
		return d, errors.New("Only active messages can change context membership")
	}
	next := d.Context
	next.Excluded = slices.Clone(next.Excluded)
	if slices.Contains(next.Excluded, id) {
		next.Excluded = slices.DeleteFunc(next.Excluded, func(v string) bool { return v == id })
	} else {
		next.Excluded = append(next.Excluded, id)
	}
	return d.WithContext(next)
}

// withMessages keeps original raw frames for unchanged messages and merges only
// changed fields before reordering. It is shared by branch/compact/restore.
func (d Document) withMessages(messages []Message, stripRuns bool) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	existing := map[string]Message{}
	for _, m := range d.Messages {
		existing[m.ID] = m
	}
	changes := map[string]Message{}
	for _, m := range messages {
		if old, ok := existing[m.ID]; ok && !reflect.DeepEqual(old, m) {
			changes[m.ID] = m
		}
	}
	updated := d
	var err error
	if len(changes) > 0 {
		updated, err = d.Update(nil, changes)
		if err != nil {
			return d, err
		}
	}
	frames := map[string]string{}
	for i, m := range updated.Messages {
		f := updated.frames[i]
		frames[m.ID] = updated.Raw[f.start:f.end]
	}
	prefixEnd := len(updated.Raw)
	if len(updated.frames) > 0 {
		prefixEnd = updated.frames[0].start
	}
	prefix := updated.Raw[:prefixEnd]
	if stripRuns {
		var clean strings.Builder
		for _, line := range strings.SplitAfter(prefix, "\n") {
			if !strings.HasPrefix(line, "<!-- chatmark:task-run ") {
				clean.WriteString(line)
			}
		}
		prefix = clean.String()
	}
	var out strings.Builder
	out.WriteString(prefix)
	if !strings.HasSuffix(prefix, "\n\n") {
		out.WriteString("\n\n")
	}
	seen := map[string]bool{}
	for _, m := range messages {
		if seen[m.ID] {
			return d, errors.New("Duplicate message ID")
		}
		seen[m.ID] = true
		if raw, ok := frames[m.ID]; ok {
			out.WriteString(raw)
			out.WriteByte('\n')
			continue
		}
		m.Content = strings.TrimRight(m.Content, " \t\r\n")
		n := len(m.Content)
		m.ContentBytes = &n
		metadata, err := json.Marshal(m)
		if err != nil {
			return d, err
		}
		out.WriteString(start + string(metadata) + " -->\n" + m.Content + "\n\n" + end + "\n\n")
	}
	if !stripRuns && len(updated.frames) > 0 {
		out.WriteString(updated.Raw[updated.frames[len(updated.frames)-1].end:])
	}
	return Parse(out.String())
}

func (d Document) Branch(messageID string) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	end := slices.IndexFunc(d.Messages, func(m Message) bool { return m.ID == messageID })
	if end < 0 {
		return d, errors.New("Fork message not found")
	}
	keep := map[string]bool{}
	for _, m := range d.Messages[:end+1] {
		keep[m.ID] = true
	}
	// Hidden originals accompany inherited summaries. A queue resolves nested
	// sources once, including cycles, regardless of their position in the file.
	byID := make(map[string][]string, len(d.Messages))
	queue := make([]string, 0, len(d.Messages))
	for _, m := range d.Messages {
		byID[m.ID] = m.SourceIDs
		if keep[m.ID] {
			queue = append(queue, m.ID)
		}
	}
	for at := 0; at < len(queue); at++ {
		for _, id := range byID[queue[at]] {
			if !keep[id] {
				keep[id] = true
				queue = append(queue, id)
			}
		}
	}
	var messages []Message
	for _, m := range d.Messages {
		if keep[m.ID] {
			messages = append(messages, m)
		}
	}
	branch, err := d.withMessages(messages, true)
	if err != nil {
		return d, err
	}
	branch, err = branch.withHeader(map[string]any{
		"id": ID(), "title": branchTitle(d.Messages[end].Content, end), "created_at": Now(),
		"parent_conversation_id": d.Meta.ID, "forked_from_message_id": messageID,
		"branch_title_pending": true, "archived": false,
	}, "tasks", "article_source", "crypto")
	if err != nil {
		return d, err
	}
	next := branch.Context
	next.Excluded = slices.DeleteFunc(slices.Clone(next.Excluded), func(id string) bool { return !keep[id] })
	return branch.WithContext(next)
}

func branchTitle(content string, position int) string {
	title := strings.Join(strings.Fields(content), " ")
	if title == "" {
		return fmt.Sprintf("Branch at message %d", position+1)
	}
	if runes := []rune(title); len(runes) > 48 {
		return string(runes[:47]) + "…"
	}
	return title
}

// NeedsBranchTitle recognizes an untouched provisional title, including in
// branches created before the explicit pending flag was introduced.
func (d Document) NeedsBranchTitle() bool {
	if d.Meta.ParentID == nil || d.Meta.ForkID == nil || d.Meta.Archived ||
		d.Meta.BranchTitlePending != nil && !*d.Meta.BranchTitlePending {
		return false
	}
	fork := slices.IndexFunc(d.Messages, func(m Message) bool { return m.ID == *d.Meta.ForkID })
	if fork < 0 || d.Meta.BranchTitlePending == nil && d.Meta.Title != branchTitle(d.Messages[fork].Content, fork) {
		return false
	}
	// Compacted summaries can inherit source messages that follow the fork in
	// the file. Only messages written since branch creation count as new.
	return !slices.ContainsFunc(d.Messages[fork+1:], func(m Message) bool {
		return m.Role == "user" && m.TaskID == "" &&
			(m.CreatedAt == "" || timestamps.Compare(m.CreatedAt, d.Meta.CreatedAt) >= 0)
	})
}

func (d Document) compactPositions(ids []string) ([]int, error) {
	if d.ReadOnly {
		return nil, d.WriteError()
	}
	if len(ids) == 0 {
		return nil, errors.New("Select a continuous message range first")
	}
	excluded := make(map[string]bool, len(d.Context.Excluded))
	for _, id := range d.Context.Excluded {
		excluded[id] = true
	}
	var visible []int
	for i, m := range d.Messages {
		if (m.State == "active" || m.State == "") && !excluded[m.ID] {
			visible = append(visible, i)
		}
	}
	start := slices.IndexFunc(visible, func(i int) bool { return d.Messages[i].ID == ids[0] })
	if start < 0 || start+len(ids) > len(visible) {
		return nil, errors.New("Compact requires one continuous message range")
	}
	positions := visible[start : start+len(ids)]
	for i, position := range positions {
		if d.Messages[position].ID != ids[i] {
			return nil, errors.New("Compact requires one continuous message range")
		}
	}
	return slices.Clone(positions), nil
}

func (d Document) Compact(ids []string, summary Message) (Document, error) {
	positions, err := d.compactPositions(ids)
	if err != nil {
		return d, err
	}
	if strings.TrimSpace(summary.Content) == "" {
		return d, errors.New("The handoff is empty")
	}
	if summary.ID == "" {
		summary.ID = ID()
	}
	if slices.ContainsFunc(d.Messages, func(m Message) bool { return m.ID == summary.ID }) {
		return d, errors.New("Duplicate summary ID")
	}
	summary.Role, summary.State, summary.SourceIDs = "summary", "active", slices.Clone(ids)
	if summary.CreatedAt == "" {
		summary.CreatedAt = Now()
	}
	var input uint64
	messages := slices.Clone(d.Messages)
	for _, i := range positions {
		messages[i].State = "compacted"
		input += uint64(len([]rune(messages[i].Content)))
	}
	input = (input + 3) / 4
	summary.InputTokens = &input
	if summary.OutputTokens == nil {
		output := (uint64(len([]rune(summary.Content))) + 3) / 4
		summary.OutputTokens = &output
	}
	messages = slices.Insert(messages, positions[0], summary)
	next, err := d.withMessages(messages, false)
	if err != nil {
		return d, err
	}
	return next.withHeader(map[string]any{})
}

func (d Document) RestoreCompact(id string) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	i := slices.IndexFunc(d.Messages, func(m Message) bool { return m.ID == id && m.Role == "summary" && m.State == "active" })
	if i < 0 {
		return d, errors.New("Active summary message not found")
	}
	ids := d.Messages[i].SourceIDs
	if len(ids) == 0 {
		return d, errors.New("This summary has no saved source range")
	}
	existing := make(map[string]bool, len(d.Messages))
	for _, m := range d.Messages {
		existing[m.ID] = true
	}
	sources := make(map[string]bool, len(ids))
	for _, id := range ids {
		sources[id] = true
		if !existing[id] {
			return d, errors.New("A source message is missing; the summary was kept")
		}
	}
	var messages []Message
	for _, m := range d.Messages {
		if m.ID == d.Messages[i].ID {
			continue
		}
		if sources[m.ID] && m.State == "compacted" {
			m.State = "active"
		}
		messages = append(messages, m)
	}
	next, err := d.withMessages(messages, false)
	if err != nil {
		return d, err
	}
	context := next.Context
	context.Excluded = slices.DeleteFunc(slices.Clone(context.Excluded), func(v string) bool { return v == id })
	next, err = next.WithContext(context)
	if err != nil {
		return d, err
	}
	return next.withHeader(map[string]any{})
}
