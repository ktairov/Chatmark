package localtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func callJSON(t *testing.T, s *Session, tool string, values map[string]any, target any) error {
	t.Helper()
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Call(context.Background(), tool, raw)
	if err == nil && target != nil {
		if err := json.Unmarshal([]byte(result), target); err != nil {
			t.Fatal(err)
		}
	}
	return err
}

func TestOutputChangesAndRankedSearch(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	write := func(name, content string) error {
		return callJSON(t, s, "write_file", map[string]any{"path": name, "content": content}, nil)
	}
	if err := write("report.md", "alpha"); err == nil {
		t.Fatal("Output write succeeded without authorization")
	}
	s.AllowChanges = true
	if err := write("report.md", "alpha with some unrelated filler"); err != nil {
		t.Fatal(err)
	}
	if err := write("outputs/folder/find.MD", "alpha omega omega"); err != nil {
		t.Fatal(err)
	}
	if err := write("../outside", "escape"); err == nil {
		t.Fatal("Output traversal succeeded")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, outputsBase, "link")); err != nil {
		t.Fatal(err)
	}
	if err := write("link/test.txt", "escape"); err == nil {
		t.Fatal("Output symbolic link was followed")
	}
	if err := callJSON(t, s, "write_file", map[string]any{"path": "report.md"}, nil); err == nil {
		t.Fatal("Missing content silently overwrote a file")
	}

	var files page[listed]
	if err := callJSON(t, s, "list_files", map[string]any{"path": "outputs", "pattern": "**/FIND.md"}, &files); err != nil {
		t.Fatal(err)
	}
	if len(files.Results) != 1 || files.Results[0].Path != "outputs/folder/find.MD" {
		t.Fatalf("Unexpected glob results: %+v", files)
	}

	var search struct {
		Results []match
	}
	if err := callJSON(t, s, "search_files", map[string]any{"path": "outputs", "query": "omega alpha"}, &search); err != nil {
		t.Fatal(err)
	}
	if len(search.Results) != 2 || search.Results[0].Path != files.Results[0].Path || search.Results[0].Score <= search.Results[1].Score {
		t.Fatalf("Unexpected BM25 ordering: %+v", search)
	}
	if err := callJSON(t, s, "delete_file", map[string]any{"path": "outputs/report.md"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, outputsBase, "report.md")); !os.IsNotExist(err) {
		t.Fatalf("Output was not deleted: %v", err)
	}
}

func TestMemoryChangesCheckOwnerAndRevision(t *testing.T) {
	root := t.TempDir()
	owner, err := Open(root, "00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	other, err := Open(root, "00000000-0000-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	owner.AllowChanges, other.AllowChanges = true, true
	values := map[string]any{"title": "Markdown preferences", "content": "Use compact tables", "scope": "conversation"}
	var initial memoryEntry
	if err := callJSON(t, owner, "write_memory", values, &initial); err != nil {
		t.Fatal(err)
	}
	if initial.ID == "" || initial.Revision == "" || initial.Content != "Use compact tables" {
		t.Fatalf("Unexpected initial entry: %+v", initial)
	}
	var hits page[memoryEntry]
	if err := callJSON(t, owner, "search_memory", map[string]any{"query": "tables preferences"}, &hits); err != nil || len(hits.Results) != 1 || hits.Results[0].ID != initial.ID {
		t.Fatalf("Unexpected memory search: %+v, %v", hits, err)
	}
	values["id"], values["expected_revision"], values["content"] = initial.ID, initial.Revision, "Use wide tables"
	if err := callJSON(t, other, "write_memory", values, nil); err == nil {
		t.Fatal("Another conversation updated private memory")
	}
	var updated memoryEntry
	if err := callJSON(t, owner, "write_memory", values, &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Revision == initial.Revision || updated.CreatedAt != initial.CreatedAt || updated.UpdatedAt == "" {
		t.Fatalf("Unexpected updated entry: %+v", updated)
	}
	remove := map[string]any{"id": initial.ID, "expected_revision": initial.Revision}
	if err := callJSON(t, owner, "delete_memory", remove, nil); err == nil {
		t.Fatal("Stale revision deleted memory")
	}
	remove["expected_revision"] = updated.Revision
	owner.Protected = true
	if err := callJSON(t, owner, "delete_memory", remove, nil); err == nil {
		t.Fatal("Protected chat changed plaintext memory")
	}
	owner.Protected = false
	if err := callJSON(t, owner, "delete_memory", remove, nil); err != nil {
		t.Fatal(err)
	}
	if err := callJSON(t, owner, "read_memory", map[string]any{"id": initial.ID}, nil); err == nil {
		t.Fatal("Deleted memory is still available")
	}
}

func TestWebRenderingAndPublicDestinations(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::ffff:10.0.0.1", "169.254.169.254", "100.100.100.200", "2002:7f00:1::", "fd00::1"} {
		if publicIP(netip.MustParseAddr(ip)) {
			t.Fatalf("Accepted reserved address %s", ip)
		}
	}
	for _, raw := range []string{"file:///tmp/test", "http://127.0.0.1", "https://user@example.com", "https://example.com:8443"} {
		if _, err := webURL(raw); err == nil {
			t.Fatalf("Accepted forbidden URL %q", raw)
		}
	}
	base, err := webURL("https://example.com/guide/")
	if err != nil {
		t.Fatal(err)
	}
	redirect, _ := url.Parse("https://[::1]/")
	client := publicClient(0, true)
	if err := client.CheckRedirect(&http.Request{URL: redirect}, []*http.Request{{URL: base}}); err == nil {
		t.Fatal("Accepted redirect to loopback")
	}
	source, err := decodeWeb([]byte("<main><h1>Caf\xe9</h1><script>ignored</script><a href='../docs'>Docs</a></main>"), "text/html; charset=windows-1252", true)
	if err != nil {
		t.Fatal(err)
	}
	markdown, err := htmlMarkdown(source, base)
	if err != nil || !strings.Contains(markdown, "# Café") || strings.Contains(markdown, "ignored") || !strings.Contains(markdown, "https://example.com/docs") {
		t.Fatalf("Unexpected web text: %q, %v", markdown, err)
	}
}

func TestWebPaginationAndRankedExcerpts(t *testing.T) {
	text := strings.Repeat("ordinary text ", 1000) + "unique evidence"
	sequential := webContent(text, args{Limit: 9, Offset: 2})
	if sequential["content"] != "dinary te" || sequential["next_offset"] != 11 {
		t.Fatalf("Unexpected sequential result: %+v", sequential)
	}
	ranked := webContent(text, args{Query: "evidence unique"})
	if ranked["selection_only"] != true || ranked["next_offset"] != nil || !strings.Contains(ranked["content"].(string), "unique evidence") {
		t.Fatalf("Unexpected ranked result: %+v", ranked)
	}
}
