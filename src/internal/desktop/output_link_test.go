package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"chatmark/internal/localtools"
	"github.com/egoist/mygo"
)

func TestDownloadOutputLink(t *testing.T) {
	a, tt, queue := testApp(t)
	session, err := localtools.Open(a.store.Root, a.file.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.AllowChanges = true
	result, err := session.Call(t.Context(), "write_file", json.RawMessage(`{"path":"outputs/тест LaTeX.md","content":"# Fractions"}`))
	if err != nil {
		t.Fatal(err)
	}
	var output struct{ Path string }
	if err := json.Unmarshal([]byte(result), &output); err != nil {
		t.Fatal(err)
	}
	path, ok := outputLinkPath("outputs/%D1%82%D0%B5%D1%81%D1%82%20LaTeX.md")
	if !ok || path != output.Path {
		t.Fatalf("Unexpected output link: %q, %v", path, ok)
	}
	destination := filepath.Join(t.TempDir(), "preview.md")
	chat := a.file
	a.downloadOutput(path, func(options mygo.SaveDialogOptions) (string, error) {
		if options.DefaultPath != "тест LaTeX.md" {
			t.Errorf("Unexpected suggested file name: %q", options.DefaultPath)
		}
		return destination, nil
	})
	pump(t, tt, queue, func() bool { return !a.busy() })
	data, err := os.ReadFile(destination)
	if err != nil || string(data) != "# Fractions" || a.file != chat {
		t.Fatalf("Download failed or changed the conversation: %q, %v", data, err)
	}

	a.downloadOutput("outputs/../preview.md", func(mygo.SaveDialogOptions) (string, error) {
		t.Error("Invalid output path reached the save dialog")
		return "", nil
	})
	pump(t, tt, queue, func() bool { return !a.busy() })
}
