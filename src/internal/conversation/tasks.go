package conversation

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var importedTaskID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Schedule struct {
	Frequency       string `yaml:"frequency" json:"frequency"`
	Time            string `yaml:"time" json:"time"`
	Days            []int  `yaml:"days" json:"days"`
	IntervalMinutes *int   `yaml:"interval_minutes,omitempty" json:"interval_minutes,omitempty"`
}

type Task struct {
	ID                string      `yaml:"id"`
	Name              string      `yaml:"name"`
	ConversationID    string      `yaml:"conversation_id"`
	Prompt            string      `yaml:"prompt"`
	ProviderID        string      `yaml:"provider_id"`
	Model             string      `yaml:"model"`
	ThinkingMode      *string     `yaml:"thinking_mode"`
	SkillIDs          []string    `yaml:"skill_ids"`
	FilesEnabled      bool        `yaml:"files_enabled"`
	WebEnabled        bool        `yaml:"web_enabled"`
	ContextReferences []yaml.Node `yaml:"context_references"`
	SourceMessageIDs  *[]string   `yaml:"source_message_ids,omitempty"`
	IncludeLastResult *bool       `yaml:"include_last_result,omitempty"`
	ResultMode        string      `yaml:"result_mode,omitempty"`
	Enabled           bool        `yaml:"enabled"`
	Schedule          Schedule    `yaml:"schedule"`
	CreatedAt         string      `yaml:"created_at"`
	UpdatedAt         string      `yaml:"updated_at"`
	ScheduledAfter    *string     `yaml:"scheduled_after,omitempty"`
	SeenRunID         *string     `yaml:"seen_run_id,omitempty"`
}

type TaskRun struct {
	TaskID     string          `json:"task_id,omitempty"`
	ID         string          `json:"id"`
	StartedAt  string          `json:"started_at"`
	FinishedAt *string         `json:"finished_at"`
	Status     string          `json:"status"`
	Error      *string         `json:"error"`
	Progress   json.RawMessage `json:"progress,omitempty"`
}

const taskRunStart = "<!-- chatmark:task-run "

// PauseImportedTasks detaches schedules from the source workspace before the
// destination can discover them. The journal and unknown fields are retained.
func (d Document) PauseImportedTasks(existing map[string]bool) (Document, error) {
	if len(d.Meta.Tasks) == 0 {
		return d, nil
	}
	if d.Meta.Encrypted {
		return d, errors.New("Encrypted conversations cannot contain scheduled tasks")
	}
	tasks := slices.Clone(d.Meta.Tasks)
	imported := map[string]bool{}
	for i, node := range tasks {
		var task Task
		if node.Kind != yaml.MappingNode || node.Decode(&task) != nil || !importedTaskID.MatchString(task.ID) {
			return d, errors.New("Invalid imported task ID or definition")
		}
		id := strings.ToLower(task.ID)
		if existing[id] || imported[id] {
			return d, errors.New("A task with this ID already exists")
		}
		imported[id] = true
		node.Content = slices.Clone(node.Content)
		for _, field := range []struct {
			name  string
			value any
		}{{"enabled", false}, {"conversation_id", d.Meta.ID}} {
			value := &yaml.Node{}
			if err := value.Encode(field.value); err != nil {
				return d, err
			}
			index := -1
			for j := 0; j < len(node.Content); j += 2 {
				if node.Content[j].Value == field.name {
					index = j + 1
					break
				}
			}
			if index >= 0 {
				node.Content[index] = value
			} else {
				node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: field.name}, value)
			}
		}
		tasks[i] = node
	}
	return d.withHeader(map[string]any{"tasks": tasks})
}

func (d Document) WithTask(id string, task *Task) (Document, error) {
	if d.ReadOnly != "" {
		return d, errors.New(d.ReadOnly)
	}
	tasks := slices.Clone(d.Meta.Tasks)
	index := -1
	for i, node := range tasks {
		var existing struct{ ID string }
		if node.Decode(&existing) == nil && existing.ID == id {
			if index != -1 {
				return d, errors.New("Duplicate task ID")
			}
			index = i
		}
	}
	if task == nil {
		if index == -1 {
			return d, errors.New("Task not found")
		}
		tasks = slices.Delete(tasks, index, index+1)
	} else {
		if task.ID != id || task.ConversationID != d.Meta.ID {
			return d, errors.New("Task owner or identity does not match")
		}
		var node yaml.Node
		if err := node.Encode(task); err != nil {
			return d, err
		}
		if index == -1 {
			tasks = append(tasks, node)
		} else {
			// Preserve fields written by a newer version of Chatmark.
			original := tasks[index]
			for i := 0; i+1 < len(original.Content); i += 2 {
				key := original.Content[i]
				if !slices.Contains(taskFields, key.Value) {
					node.Content = append(node.Content, key, original.Content[i+1])
				}
			}
			tasks[index] = node
		}
	}
	return d.withHeader(map[string]any{"tasks": tasks})
}

var taskFields = strings.Fields("id name conversation_id prompt provider_id model thinking_mode skill_ids files_enabled web_enabled context_references source_message_ids include_last_result result_mode enabled schedule created_at updated_at scheduled_after seen_run_id")

func (d Document) WithTaskRun(run TaskRun) (Document, error) {
	if d.ReadOnly != "" {
		return d, errors.New(d.ReadOnly)
	}
	for _, previous := range d.TaskRuns {
		if previous.TaskID == run.TaskID && previous.ID == run.ID {
			return d, nil
		}
	}
	data, err := json.Marshal(run)
	if err != nil {
		return d, err
	}
	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	header := d.Raw[:len(d.Raw)-len(body)]
	return Parse(header + taskRunStart + string(data) + " -->\n" + body)
}
