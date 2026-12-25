package conversation

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Clone preserves the complete chat body under a new conversation identity.
// Schedules retain their history but start paused under new task IDs.
func (d Document) Clone(title string) (Document, error) {
	if d.ReadOnly {
		return d, d.WriteError()
	}
	id := ID()
	fields := map[string]any{"id": id, "title": title, "created_at": Now()}
	taskIDs := make(map[string]string, len(d.Meta.Tasks))
	if len(d.Meta.Tasks) > 0 {
		tasks := slices.Clone(d.Meta.Tasks)
		for i, node := range tasks {
			var task struct{ ID string }
			if node.Kind != yaml.MappingNode || node.Decode(&task) != nil || !importedTaskID.MatchString(task.ID) {
				return d, errors.New("Invalid task definition")
			}
			if _, exists := taskIDs[task.ID]; exists {
				return d, errors.New("Duplicate task ID")
			}
			taskIDs[task.ID] = ID()
			node.Content = slices.Clone(node.Content)
			for j := 0; j < len(node.Content); j += 2 {
				switch node.Content[j].Value {
				case "id":
					node.Content[j+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: taskIDs[task.ID]}
				case "conversation_id":
					node.Content[j+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: id}
				case "enabled":
					node.Content[j+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
				}
			}
			tasks[i] = node
		}
		fields["tasks"] = tasks
	}
	clone, err := d.withHeader(fields, "parent_conversation_id", "forked_from_message_id", "branch_title_pending", "crypto")
	if err != nil || len(taskIDs) == 0 {
		return clone, err
	}
	return clone.remapClonedTaskHistory(taskIDs)
}

func (d Document) remapClonedTaskHistory(taskIDs map[string]string) (Document, error) {
	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	_, first, _ := marker(body, start)
	prefix := taskRunPrefix(body[:first])
	var runs strings.Builder
	for line := range strings.SplitAfterSeq(prefix, "\n") {
		raw, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), taskRunStart)
		data, valid := strings.CutSuffix(raw, " -->")
		if ok && valid {
			var fields map[string]json.RawMessage
			var taskID string
			if json.Unmarshal([]byte(data), &fields) == nil && json.Unmarshal(fields["task_id"], &taskID) == nil && taskIDs[taskID] != "" {
				fields["task_id"], _ = json.Marshal(taskIDs[taskID])
				encoded, err := json.Marshal(fields)
				if err != nil {
					return d, err
				}
				line = taskRunStart + string(encoded) + " -->\n"
			}
		}
		runs.WriteString(line)
	}
	clone, err := Parse(d.Raw[:len(d.Raw)-len(body)] + runs.String() + body[len(prefix):])
	if err != nil {
		return d, err
	}
	changes := map[string]Message{}
	for _, m := range clone.Messages {
		if m.TaskID == "" {
			// Legacy scheduled reports identify the task and run in the message ID.
			for old := range taskIDs {
				if run, ok := strings.CutPrefix(m.ID, "task-"+old+"-"); ok {
					m.TaskID = old
					m.RunID = strings.TrimSuffix(run, "-"+m.Role)
					break
				}
			}
		}
		if id := taskIDs[m.TaskID]; id != "" {
			m.TaskID = id
			changes[m.ID] = m
		}
	}
	if len(changes) == 0 {
		return clone, nil
	}
	return clone.Update(nil, changes)
}
