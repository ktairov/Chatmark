package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

func TestNewConversationToolsDefaultAndPersist(t *testing.T) {
	for _, name := range []string{"default-on", "turned-off"} {
		t.Run(name, func(t *testing.T) {
			requests := make(chan []string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Tools []struct{ Function struct{ Name string } }
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				var offered []string
				for _, tool := range body.Tools {
					offered = append(offered, tool.Function.Name)
				}
				requests <- offered
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished\"}}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()

			a, tt, queue := testApp(t)
			a.config.BaseURL = server.URL
			original := a.file.Document.Meta.ID
			statePath := filepath.Join(t.TempDir(), "native-state.json")
			a.stateWriter = settings.NewStateWriter(statePath)
			t.Cleanup(func() { _ = a.stateWriter.Close() })
			if err := tt.Click("New chat"); err != nil {
				t.Fatal(err)
			}
			pump(t, tt, queue, func() bool { return !a.busy })
			id := a.file.Document.Meta.ID
			if id == original || !a.file.IsDraft() || !a.toolsEnabled() {
				t.Fatal("New conversation should start as a draft with Tools enabled")
			}
			wantEnabled := name == "default-on"
			if !wantEnabled {
				if err := tt.Click("Workspace tools"); err != nil {
					t.Fatal(err)
				}
			}
			if err := tt.Click("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("First message")
			if err := tt.Click("Send"); err != nil {
				t.Fatal(err)
			}
			pump(t, tt, queue, func() bool { return !a.busy })
			select {
			case offered := <-requests:
				if (len(offered) > 0) != wantEnabled || slices.Contains(offered, "create_article") != wantEnabled ||
					slices.Contains(offered, "write_file") != wantEnabled || slices.Contains(offered, "write_memory") != wantEnabled {
					t.Fatalf("Unexpected tools in first request: %v", offered)
				}
			default:
				t.Fatal("Missing first provider request")
			}
			if a.file.IsDraft() || a.file.Document.Meta.ID != id || a.toolsEnabled() != wantEnabled {
				t.Fatal("Publishing the draft did not preserve its tool preference")
			}
			if err := a.stateWriter.Close(); err != nil {
				t.Fatal(err)
			}
			state, err := settings.LoadState(statePath)
			if err != nil || state.Tools[a.store.Root][id] != wantEnabled || state.Tools[a.store.Root][original] {
				t.Fatalf("Tool preference did not stay scoped to the new chat: %+v, %v", state.Tools, err)
			}
		})
	}
}

func TestWorkspaceToolsControlsFileChangesWithoutPermissionsPopup(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Function struct{ Name string }
			}
			Messages []map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		step := requests.Add(1)
		found := false
		for _, tool := range body.Tools {
			found = found || tool.Function.Name == "write_file"
		}
		if found != (step == 2 || step == 3) {
			t.Errorf("Unexpected write permission on request %d", step)
		}
		if step == 2 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"write\",\"function\":{\"name\":\"write_file\",\"arguments\":\"{\\\"path\\\":\\\"note.txt\\\",\\\"content\\\":\\\"test output\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		if step == 3 && body.Messages[len(body.Messages)-1]["role"] != "tool" {
			t.Error("Missing write result")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	send := func(prompt string) {
		t.Helper()
		a.draft = prompt
		a.send()
		pump(t, tt, queue, func() bool { return !a.busy })
		if err := a.file.Document.Messages[len(a.file.Document.Messages)-1].Error; err != "" {
			t.Fatal(err)
		}
	}
	if _, found := tt.Find("Tool permissions"); found {
		t.Fatal("The composer still has a Tool permissions button")
	}
	send("Hello")
	if err := tt.RightClick("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Tool permissions") || a.toolsEnabled() {
		t.Fatal("Right-click opened a popup or enabled Tools")
	}
	if err := tt.Click("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	send("Save note.txt")
	output, err := os.ReadFile(filepath.Join(a.store.Root, ".chatmark", "outputs", "note.txt"))
	if err != nil || string(output) != "test output" {
		t.Fatalf("Unexpected write result: %q, %v", output, err)
	}
	if err := tt.Click("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	send("Continue")
	if requests.Load() != 4 {
		t.Fatalf("Unexpected request count: %d", requests.Load())
	}
}

func TestSkillCreatedByModelCanBeEditedAndUsedInAnotherChat(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []map[string]any }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		switch requests.Add(1) {
		case 1:
			args, _ := json.Marshal(map[string]string{
				"id": "review", "markdown": "---\nname: Review\ndescription: Check drafts.\n---\n\nGive review notes.",
			})
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"create\",\"function\":{\"name\":\"create_skill\",\"arguments\":%q}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
			return
		case 2:
			if last := body.Messages[len(body.Messages)-1]; last["role"] != "tool" {
				t.Error("Provider did not receive the skill creation result")
			}
		case 3:
			found := false
			for _, message := range body.Messages {
				found = found || strings.Contains(fmt.Sprint(message["content"]), "Give concrete suggestions.")
			}
			if !found {
				t.Error("Provider did not receive the edited skill instructions")
			}
		default:
			t.Error("Unexpected model request")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	cfg := a.config
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	a.setToolsEnabled(true)
	a.draft = "Save my draft review process as a skill."
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy })
	if requests.Load() != 2 || len(a.file.Document.Context.Skills) != 0 {
		t.Fatal("Creation did not complete as a tool call without selecting the skill")
	}

	click("Settings")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	click("Skills")
	pump(t, tt, queue, func() bool { return !a.settingsResources.loading })
	click("Edit skill")
	pump(t, tt, queue, func() bool { return !a.busy })
	click("SKILL.md")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("---\nname: Review\ndescription: Check drafts.\n---\n\nGive concrete suggestions.")
	click("Save skill")
	pump(t, tt, queue, func() bool { return !a.busy && !a.settingsResources.loading })
	click("Cancel")

	a.create()
	pump(t, tt, queue, func() bool { return !a.busy })
	a.config = cfg
	a.setToolsEnabled(false)
	click("Select skills")
	pump(t, tt, queue, func() bool { return a.chatSkills() != nil && !a.chatSkills().loading })
	click("Review")
	a.draft = "Review this draft."
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy })
	if requests.Load() != 3 || len(a.chatSkills().next) != 0 ||
		a.file.Document.Messages[len(a.file.Document.Messages)-1].Error != "" {
		t.Fatal("The one-shot skill did not run successfully in the new chat")
	}
}
