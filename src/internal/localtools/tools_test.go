package localtools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestWorkspaceToolsRespectChatAndResourceBoundaries(t *testing.T) {
	root := t.TempDir()
	put := func(name, value string) {
		t.Helper()
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := conversation.New("Notes λ")
	hidden := conversation.NewMessage("assistant", "HIDDEN-CHAT-TEXT")
	hidden.State = "compacted"
	d, _ = d.Append(conversation.NewMessage("user", "public evidence λ"), hidden)
	put("chat.md", d.Raw)
	put(".chatmark/skills/demo/SKILL.md", "---\nname: Demo\ndescription: Demo skill\n---\nInstructions λ")
	put(".chatmark/skills/demo/references/example.md", "resource evidence λ")
	put(".chatmark/skills/other/SKILL.md", "---\nname: Other\ndescription: Other skill\n---\nOther instructions")
	put(".secrets", "private")
	if err := os.Symlink(filepath.Join(root, ".secrets"), filepath.Join(root, "shortcut")); err != nil {
		t.Fatal(err)
	}
	allowed := "00000000-0000-4000-8000-000000000001"
	scoped := "00000000-0000-4000-8000-000000000002"
	put(".chatmark/memory/"+allowed+".md", "---\nid: "+allowed+"\ntitle: Knowledge\nscope: workspace\n---\nsaved evidence λ")
	put(".chatmark/memory/"+scoped+".md", "---\nid: "+scoped+"\ntitle: Knowledge\nscope: conversation\nconversation_id: other-chat\n---\nscoped evidence")
	s, err := Open(root, d.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	call := func(name, args string) (string, error) { return s.Call(context.Background(), name, []byte(args)) }
	for _, name := range []string{"../outside", ".secrets", "shortcut", ".chatmark/skills/demo/references/example.md"} {
		if _, err := call("read_file", `{"path":"`+name+`"}`); err == nil {
			t.Fatalf("Unexpected access to %q", name)
		}
	}
	if text, err := call("read_file", `{"path":"chat.md"}`); err != nil || !strings.Contains(text, "public evidence") || strings.Contains(text, "HIDDEN-CHAT") {
		t.Fatalf("Chat data scope: %s %v", text, err)
	}
	if _, err := call("load_skill", `{"id":"demo"}`); err == nil {
		t.Fatal("Unselected skill loaded")
	}
	if text, err := s.Guidance([]string{"demo"}); err != nil || !strings.Contains(text, "Instructions λ") {
		t.Fatalf("Skill load: %s %v", text, err)
	}
	if text, err := call("read_file", `{"path":".chatmark/skills/demo/references/example.md"}`); err != nil || !strings.Contains(text, "resource evidence") {
		t.Fatalf("Resource read: %s %v", text, err)
	}
	if _, err := call("read_file", `{"path":".chatmark/skills/other/SKILL.md"}`); err == nil {
		t.Fatal("Unselected skill resource was readable")
	}
	if text, err := call("search_memory", `{"query":"evidence"}`); err != nil || !strings.Contains(text, allowed) || strings.Contains(text, scoped) {
		t.Fatalf("Memory scope: %s %v", text, err)
	}
	if _, err := call("read_memory", `{"id":"`+scoped+`"}`); err == nil {
		t.Fatal("Read another conversation's private memory")
	}
}
