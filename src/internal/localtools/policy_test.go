package localtools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectCallsRespectSessionPolicy(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.txt"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(root, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.DisableFiles, session.DisableWeb, session.AllowChanges = true, true, true
	called := false
	session.ArticleWriter = func(context.Context, string, string, *string) (any, error) { called = true; return nil, nil }
	for _, call := range []struct{ name, args string }{
		{"read_file", `{"path":"fixture.txt"}`},
		{"write_file", `{"path":"outputs/probe.txt","content":"no"}`},
		{"read_web_page", `{"url":"https://example.com"}`},
		{"web_search", `{"query":"test"}`},
		{"create_article", `{"title":"Test","content":"no"}`},
		{"run_python", `{"code":"print(1)"}`},
	} {
		if _, err := session.Call(context.Background(), call.name, json.RawMessage(call.args)); err == nil {
			t.Fatalf("Disabled %s executed", call.name)
		}
	}
	if called {
		t.Fatal("Disabled article writer was invoked")
	}
	if _, err := os.Stat(filepath.Join(root, ".chatmark", "outputs", "probe.txt")); !os.IsNotExist(err) {
		t.Fatal("Disabled write changed disk")
	}
	if _, err := session.Call(context.Background(), "get_current_datetime", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
}

func TestAdvertisedToolsMatchExecutionPolicy(t *testing.T) {
	for bits := 0; bits < 32; bits++ {
		s := &Session{DisableFiles: bits&1 != 0, DisableWeb: bits&2 != 0, AllowChanges: bits&4 != 0, Protected: bits&8 != 0}
		if bits&16 != 0 {
			s.BraveKey = "configured"
		}
		s.ArticleWriter = func(context.Context, string, string, *string) (any, error) { return nil, nil }
		advertised := map[string]bool{}
		for _, tool := range s.Definitions() {
			advertised[tool.Name] = true
		}
		for _, name := range []string{"get_current_datetime", "list_files", "read_file", "search_files", "search_conversations", "read_memory", "search_memory", "read_skill", "list_skills", "run_python", "create_article", "read_web_page", "web_search", "write_file", "delete_file", "create_skill", "update_skill", "write_memory", "delete_memory"} {
			if advertised[name] != s.toolAllowed(name) {
				t.Fatalf("Policy drift for %s with flags %d", name, bits)
			}
		}
	}
}
