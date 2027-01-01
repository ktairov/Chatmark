package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestOrganizationControlsAndFullTextSearch(t *testing.T) {
	a, tt, queue := testApp(t)
	f, err := a.store.Append(*a.file, conversation.NewMessage("user", "Needle only in body λ"))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	current := a.file
	a.draft = "Unsent draft"
	a.refresh()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if err := tt.Click("New folder"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if a.busy() || a.form == nil {
		t.Fatal("Submitting an empty name should keep the dialog open")
	}
	tt.Type("bad/name")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Invalid folder name") {
		t.Fatal("The form did not show the validation error")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Research")
	if _, ok := tt.Find("Confirm"); !ok {
		t.Fatal("The new folder dialog did not show its confirm action")
	}
	tt.Key(0, ui.KeyEnter)
	if !a.busy() {
		t.Fatal("Enter did not start folder creation")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.folders) != 1 || a.folders[0] != "Research" || a.form != nil {
		t.Fatal("Folder creation failed")
	}
	if a.file != current || a.draft != "Unsent draft" {
		t.Fatal("Creating a folder reloaded the conversation or discarded its draft")
	}
	a.activeFolder = "Research"
	if err := tt.Click("New folder"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Notes")
	confirm, ok := tt.Find("Confirm")
	if !ok {
		t.Fatal("The new folder dialog did not show its confirm action")
	}
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	if got, ok := tt.Find("Confirm"); !a.busy() || !ok || got != confirm {
		t.Fatal("Clicking Confirm changed the button while creating the folder")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if _, err := os.Stat(filepath.Join(a.store.Root, "Research", "Notes")); err != nil {
		t.Fatalf("Clicking Confirm did not create the nested folder: %v", err)
	}
	if err := tt.Click("Edit Tags"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if err := tt.Click("Folder name or tags"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Work, λ")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Meta.Tags) != 2 {
		t.Fatal("Tags were not saved")
	}
	if err := tt.Click("Conversation actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Pin"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.file.Document.Meta.Pinned {
		t.Fatal("Pin was not saved")
	}
	a.query = "needle"
	tt.Frame()
	pump(t, tt, queue, func() bool { request := a.sidebarSearchCache.request; return request != nil && request.done })
	if !tt.HasText("★ Native test λ") {
		t.Fatal("Full text search missed content")
	}
	a.query = "tag:wor"
	tt.Frame()
	if tt.HasText("★ Native test λ") {
		t.Fatal("Tag filter was not exact")
	}
	a.query = ""
	tt.Frame()
	a.changeMetadata(*a.file, conversation.MetadataPatch{Archived: conversation.Bool(true)})
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.showArchive || !a.file.Document.Meta.Archived {
		t.Fatal("Archive did not navigate to archived file")
	}
	if !tt.HasText("Archived") || tt.HasText("Archived chat") {
		t.Fatal("The archived state should appear in the header")
	}
	if _, ok := tt.Find("Message"); ok {
		t.Fatal("Archived conversations should not show the composer")
	}
	if err := tt.Click("Restore"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.showArchive || a.file.Document.Meta.Archived {
		t.Fatal("Restore failed")
	}
	if _, ok := tt.Find("Message"); !ok || tt.HasText("Archived") {
		t.Fatal("Restoring should bring the composer back and clear the archived badge")
	}
}

func TestNativeDragMovesChatIntoFolder(t *testing.T) {
	a, tt, queue := testApp(t)
	if err := a.store.CreateFolder("Target"); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	pump(t, tt, queue, func() bool { return !a.busy() })
	source, ok := tt.Find("Native test λ")
	if !ok {
		t.Fatal("Missing chat row")
	}
	target, ok := tt.Find("Folder Target")
	if !ok {
		t.Fatal("Missing folder row")
	}
	x, y := source.X+source.W/2, source.Y+source.H/2
	tt.Press(x, y)
	tt.Move(x+12, y+2)
	tt.Move(target.X+target.W/2, target.Y+target.H/2)
	tt.Release(target.X+target.W/2, target.Y+target.H/2)
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Meta.Folder != "Target" || folderFor(a.file.Path) != "Target" {
		t.Fatal("Native drag did not move the chat")
	}
}

func TestTrashConfirmationAndDraftRemapping(t *testing.T) {
	a, tt, queue := testApp(t)
	a.refresh()
	pump(t, tt, queue, func() bool { return !a.busy() })
	a.draft = "Unsent draft"
	if err := a.store.CreateFolder("Target"); err != nil {
		t.Fatal(err)
	}
	a.setChatForm("move-chat", *a.file)
	a.form.value = "Target"
	tt.Frame()
	confirm, found := tt.Find("Confirm")
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	if pending, ok := tt.Find("Confirm"); !found || !a.busy() || !ok || pending != confirm {
		t.Fatal("The move confirmation changed while saving")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.draft != "Unsent draft" || !strings.HasPrefix(a.file.Path, "Target") {
		t.Fatal("Move lost composer draft")
	}
	trashRoot := t.TempDir()
	a.trash = func(path string) error { return os.Rename(path, filepath.Join(trashRoot, filepath.Base(path))) }
	if err := tt.Click("Conversation actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Move to Trash…"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if _, err := os.Stat(filepath.Join(a.store.Root, a.file.Path)); err != nil {
		t.Fatal("Opening confirmation deleted chat")
	}
	trashButton, found := tt.Find("Move to Trash")
	cancelButton, cancelFound := tt.Find("Cancel")
	if !found || !cancelFound || cancelButton.W != trashButton.W || cancelButton.H != trashButton.H || cancelButton.Y != trashButton.Y {
		t.Fatalf("Misaligned trash confirmation buttons: Cancel %+v, Move to Trash %+v", cancelButton, trashButton)
	}
	if err := tt.Click("Move to Trash"); err != nil {
		t.Fatal(err)
	}
	if pending, ok := tt.Find("Move to Trash"); !found || !a.busy() || !ok || pending != trashButton {
		t.Fatal("The trash confirmation changed while moving the conversation")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file != nil || a.draft != "" {
		t.Fatal("Trash kept deleted chat active")
	}
}

func TestConversationLinksRejectUnsafePathsAndOpenMovedIDs(t *testing.T) {
	id := "3076ac2d-1d24-483a-bd2c-095a5a9ea3ca"
	for _, href := range []string{"chatmark://conversation/" + id + "#message-one", "History/royal%20titles.md", "./History/title.md#message-one", ".chatmark/archive/chat.md"} {
		if _, err := parseConversationLink(href); err != nil {
			t.Fatalf("Valid link %s: %v", href, err)
		}
	}
	for _, href := range []string{"../secret.md", "%2e%2e/secret.md", "/etc/secret.md", "file:///etc/secret.md", "https://example.com/article.md", "javascript:alert(1)", "//host/secret.md", "History%2f..%2fsecret.md", "History%5csecret.md", "History/secret.md?download=1", "History/secret.md#../other", "chatmark://conversation/not-an-id", "chatmark://conversation/" + id + "?workspace=other"} {
		if _, err := parseConversationLink(href); err == nil {
			t.Fatalf("Accepted unsafe link %s", href)
		}
	}
	a, tt, queue := testApp(t)
	m := conversation.NewMessage("user", "Linked λ")
	f, _ := a.store.Append(*a.file, m)
	a.file = &f
	a.followLink("chatmark://conversation/" + f.Document.Meta.ID + "#" + m.ID)
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Document.Messages[0].ID != m.ID {
		t.Fatal("Internal link did not open target")
	}
}

func TestInlineConversationReferencesRespectCodeAndExistingLinks(t *testing.T) {
	input := "See `History/royal titles.md`.\n\n```md\n`History/royal titles.md`\n```\n\n[read `History/royal titles.md`](History/royal%20titles.md)"
	output := linkifyConversations(input, "Open conversation")
	if strings.Count(output, "[`History/royal titles.md`](History/royal%20titles.md)") != 1 || !strings.Contains(output, "```md\n`History/royal titles.md`\n```") || !strings.Contains(output, "[read `History/royal titles.md`](History/royal%20titles.md)") {
		t.Fatal("Reference linking changed code or nested an existing link")
	}
}

func TestConversationURLsRenderAsCompactMarkdownLinks(t *testing.T) {
	const href = "chatmark://conversation/3076ac2d-1d24-483a-bd2c-095a5a9ea3ca"
	const link = "[Open conversation](" + href + ")"
	for _, test := range []struct{ input, want string }{
		{"📄 **Report** 🔗 " + href, "📄 **Report** 🔗 " + link},
		{"(" + href + ").", "(" + link + ")."},
		{href + ", " + href + ".", link + ", " + link + "."},
		{href + "#message-one.", "[Open conversation](" + href + "#message-one)."},
		{"<" + href + ">", link},
		{"`" + href + "`", link},
		{"[Custom title](" + href + ")", "[Custom title](" + href + ")"},
		{"| Reference |\n| --- |\n| " + href + " |", "| Reference |\n| --- |\n| " + link + " |"},
		{"```text\n" + href + "\n```", "```text\n" + href + "\n```"},
		{"> ```\n> " + href + "\n> ```", "> ```\n> " + href + "\n> ```"},
		{"    " + href, "    " + href},
		{"https://example.com/?target=" + href, "https://example.com/?target=" + href},
		{href + "?workspace=other", href + "?workspace=other"},
		{href + "/extra", href + "/extra"},
		{"not-" + href, "not-" + href},
	} {
		if got := linkifyConversations(test.input, "Open conversation"); got != test.want {
			t.Errorf("Linkifying %q gave %q, want %q", test.input, got, test.want)
		}
	}
}

func TestClickBareConversationURLInChat(t *testing.T) {
	a, tt, queue := testApp(t)
	target, err := a.store.Create("Linked report")
	if err != nil {
		t.Fatal(err)
	}
	message := conversation.NewMessage("user", "Linked message")
	if _, err := a.store.Append(target, message); err != nil {
		t.Fatal(err)
	}
	content := "📄 **Linked report** 🔗 chatmark://conversation/" + target.Document.Meta.ID + "#" + message.ID
	file, err := a.store.Append(*a.file, conversation.NewMessage("assistant", content))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if err := tt.Click("Open conversation"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Document.Meta.ID != target.Document.Meta.ID || !tt.HasText("Linked message") {
		t.Fatal("Clicking the rendered link did not open the target message")
	}
}

func TestSingleChatChangesDoNotReloadUnrelatedFiles(t *testing.T) {
	a, tt, queue := testApp(t)
	a.setEntries([]workspace.Entry{a.file.ListingEntry()})
	if err := os.WriteFile(filepath.Join(a.store.Root, "unrelated.md"), []byte("Invalid document"), 0600); err != nil {
		t.Fatal(err)
	}
	a.changeMetadata(*a.file, conversation.MetadataPatch{Pinned: conversation.Bool(true)})
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.status != "Changes saved" || len(a.entries) != 1 || !a.entries[0].Pinned {
		t.Fatalf("Metadata change reloaded workspace: %s %+v", a.status, a.entries)
	}
	a.mutate(func(d conversation.Document) (conversation.Document, error) {
		return d.Append(conversation.NewMessage("user", "Only this chat changed"))
	}, nil)
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.status != "Changes saved" || len(a.file.Document.Messages) != 1 {
		t.Fatalf("Mutation reloaded workspace: %s", a.status)
	}
}

func TestOrganizeDuringReplyAndStopBeforeTrash(t *testing.T) {
	for _, folderTrash := range []bool{false, true} {
		name := "conversation"
		if folderTrash {
			name = "folder"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial answer\"}}]}\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer server.Close()
			defer server.CloseClientConnections()

			a, tt, queue := testApp(t)
			a.config.BaseURL = server.URL
			for _, folder := range []string{"Active", "Other"} {
				if err := a.store.CreateFolder(folder); err != nil {
					t.Fatal(err)
				}
			}
			active, err := a.store.Move(*a.file, "Active")
			if err != nil {
				t.Fatal(err)
			}
			other, err := a.store.Create("Unrelated conversation")
			if err != nil {
				t.Fatal(err)
			}
			a.file, a.draft = &active, "Question"
			a.send()
			pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Partial answer" })

			if err := tt.Click("New folder"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Research")
			tt.Key(0, ui.KeyEnter)
			pump(t, tt, queue, func() bool { return a.form == nil && !a.ioBusy })
			if !a.generating() {
				t.Fatal("Folder creation interrupted the reply")
			}

			a.beginChatForm("move-chat", other.Path)
			pump(t, tt, queue, func() bool { return !a.ioBusy && a.form != nil })
			a.form.value = "Other"
			a.applyOrganizationForm()
			pump(t, tt, queue, func() bool { return !a.ioBusy && a.form == nil })
			moved, err := a.store.Find(other.Document.Meta.ID)
			if err != nil || moved.Document.Meta.Folder != "Other" || !a.generating() {
				t.Fatalf("Unrelated conversation move failed: %v", err)
			}

			a.beginFolderForm("rename-folder", "Active")
			a.form.value = "Renamed"
			a.applyOrganizationForm()
			if a.ioBusy || a.form == nil || !a.generating() {
				t.Fatal("Renaming the active conversation's folder was not blocked")
			}
			a.form = nil

			trash := t.TempDir()
			a.trash = func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) }
			movedPath := filepath.Join(trash, filepath.Base(active.Path))
			if folderTrash {
				a.beginFolderForm("trash-folder", "Active")
				movedPath = filepath.Join(trash, active.Path)
			} else {
				a.beginChatForm("trash-chat", active.Path)
				pump(t, tt, queue, func() bool { return !a.ioBusy && a.form != nil })
			}
			a.applyOrganizationForm()
			if a.form == nil || !a.form.stopping {
				t.Fatal("Trash did not wait for the stopped reply")
			}
			pump(t, tt, queue, func() bool { return !a.ioBusy && !a.generating() && a.form == nil })
			data, err := os.ReadFile(movedPath)
			if err != nil || !strings.Contains(string(data), "Partial answer") {
				t.Fatalf("The stopped reply was not saved before Trash: %v", err)
			}
			if _, err := a.store.Read(active.Path); !os.IsNotExist(err) {
				t.Fatalf("Conversation still exists in the workspace: %v", err)
			}
		})
	}
}
