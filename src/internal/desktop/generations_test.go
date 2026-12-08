package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/localtools"
	"chatmark/internal/provider"
)

func TestChatSelectionKeepsCurrentFrameUntilLatestReadCompletes(t *testing.T) {
	a, tt, queue := testApp(t)
	first, err := a.store.Create("First destination")
	if err != nil {
		t.Fatal(err)
	}
	skipped, err := a.store.Create("Intermediate destination")
	if err != nil {
		t.Fatal(err)
	}
	latest, err := a.store.Create("Latest destination")
	if err != nil {
		t.Fatal(err)
	}
	a.entries, err = a.store.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	current := a.file
	a.draft = "Unsent text"
	tt.Frame()
	previous := bytes.Clone(tt.Image().Pix)
	a.open(first.Path)
	a.open(skipped.Path)
	a.open(latest.Path)
	tt.Frame()
	if a.file != current || a.busy() || !bytes.Equal(previous, tt.Image().Pix) {
		t.Fatal("Reading a chat changed the current frame")
	}
	select {
	case finish := <-queue:
		finish()
	case <-time.After(5 * time.Second):
		t.Fatal("Timed out waiting for the first read")
	}
	if a.file != current || a.openingChat == nil || a.openingChat.path != latest.Path || !a.readingChat {
		t.Fatal("The first read should only start loading the latest selection")
	}
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Path != latest.Path || a.drafts[generationKey(a.store, current.Path)].text != "Unsent text" {
		t.Fatal("Selection did not open the latest destination and keep the previous draft")
	}
}

func TestTwoConversationsCanStreamIndependently(t *testing.T) {
	first, second := make(chan struct{}, 1), make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []provider.Message }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			t.Error("Missing request context", err)
			return
		}
		content := body.Messages[len(body.Messages)-1].Content
		hold := first
		if content == "Question B" {
			hold = second
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", "Answer to "+content)
		w.(http.Flusher).Flush()
		select {
		case <-hold:
			fmt.Fprint(w, "data: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer server.CloseClientConnections()

	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	a.preferences.Providers = nil
	other, err := a.store.Create("Second conversation")
	if err != nil {
		t.Fatal(err)
	}
	a.entries, err = a.store.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	draft, err := a.store.NewDraft("New conversation", "")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &draft
	a.draft = "Question A"
	a.send()
	pump(t, tt, queue, func() bool { return a.activeGeneration != nil })
	initial := a.file.Path
	if initial == draft.Path || a.generations[a.key()] != a.activeGeneration {
		t.Fatal("The first response is not tracked under the published conversation path")
	}
	if err := tt.Click("Second conversation"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Path != other.Path || len(a.generations) != 1 {
		t.Fatal("Opening a second chat stopped or replaced the running response")
	}

	// Set up the local test provider for the newly opened conversation.
	a.config = provider.Config{Kind: "openai", BaseURL: server.URL, Model: "test-model"}
	a.draft = "Question B"
	a.send()
	pump(t, tt, queue, func() bool { return len(a.generations) == 2 })
	first <- struct{}{}
	pump(t, tt, queue, func() bool { return len(a.generations) == 1 })
	if !a.busy() || a.file.Path != other.Path {
		t.Fatal("Background completion changed the foreground chat or its busy state")
	}
	stored, err := a.store.Read(initial)
	if err != nil || len(stored.Document.Messages) != 2 || stored.Document.Messages[1].Content != "Answer to Question A" {
		t.Fatal("Background response was not saved in the original chat", err)
	}
	second <- struct{}{}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.generations) != 0 || len(a.file.Document.Messages) != 2 || a.file.Document.Messages[1].Content != "Answer to Question B" {
		t.Fatal("Foreground response was not saved independently")
	}
}

func TestConversationSkillKeepsDraftUntilFirstMessage(t *testing.T) {
	a, tt, queue := testApp(t)
	if err := localtools.InstallWorkspaceSkills(a.store.Root); err != nil {
		t.Fatal(err)
	}
	a.create()
	pump(t, tt, queue, func() bool { return !a.busy() })
	draft := *a.file
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Select skills")
	pump(t, tt, queue, func() bool { return a.chatSkills() != nil && !a.chatSkills().loading })
	click("Compact")
	click("Skill scope · Compact")
	click("Whole conversation")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.file.IsDraft() || !slices.Equal(a.file.Document.Context.Skills, []string{"compact"}) {
		t.Fatal("Selecting a conversation skill failed or published an empty conversation")
	}
	if _, err := a.store.Read(draft.Path); !os.IsNotExist(err) {
		t.Fatalf("Unexpected draft file: %v", err)
	}

	click("Skill scope · Compact")
	click("Next reply")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Context.Skills) != 0 || !slices.Equal(a.chatSkills().next, []string{"compact"}) {
		t.Fatal("Switching to next reply did not move the skill to the one-shot selection")
	}
	click("Skill scope · Compact")
	click("Whole conversation")
	pump(t, tt, queue, func() bool { return !a.busy() })

	const title = "Первое сообщение с навыком"
	const message = "# **" + title + "**\n\nBody of the pasted document."
	a.draft = message
	a.generate("send-only", "")
	pump(t, tt, queue, func() bool { return !a.busy() })
	saved, err := a.store.Read(a.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Document.Meta.Title != title || len(saved.Document.Messages) != 1 || saved.Document.Messages[0].Content != message || saved.Document.Meta.ID != draft.Document.Meta.ID ||
		!slices.Equal(saved.Document.Context.Skills, []string{"compact"}) {
		t.Fatalf("First message did not save its title and selected skill: %+v", saved.Document)
	}
}

func TestUnavailableConversationSkillCanBeRemoved(t *testing.T) {
	a, tt, queue := testApp(t)
	file, err := a.store.Mutate(*a.file, func(doc conversation.Document) (conversation.Document, error) {
		next := doc.Context
		next.Skills = []string{"removed"}
		return doc.WithContext(next)
	})
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	pump(t, tt, queue, func() bool { return a.chatSkills() != nil && a.chatSkills().ready })
	if !tt.HasText("Skill unavailable") {
		t.Fatal("Saved selection did not identify a missing skill")
	}
	if err := tt.Click("Remove skill · removed"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Context.Skills) != 0 {
		t.Fatal("Missing skill remained selected after removal")
	}
}

func TestConversationLinkDetachesGenerationAndRejectsStaleRead(t *testing.T) {
	a, tt, queue := testApp(t)
	original := *a.file
	target, err := a.store.Create("Linked destination")
	if err != nil {
		t.Fatal(err)
	}
	message := conversation.NewMessage("user", "Hidden linked message")
	message.State = "excluded"
	target, err = a.store.Append(target, message)
	if err != nil {
		t.Fatal(err)
	}
	gen := &chatGeneration{file: original, cancel: func() {}}
	a.generations = map[string]*chatGeneration{a.key(): gen}
	a.activeGeneration = gen
	a.followLink("chatmark://conversation/" + target.Document.Meta.ID + "#" + message.ID)
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Path != target.Path || a.activeGeneration != nil || !a.showHidden {
		t.Fatal("Link did not open the target and detach its predecessor")
	}
	if a.completeGeneration(a.store, generationKey(a.store, original.Path), gen, original, original, conversation.Message{}, nil) || a.file.Path != target.Path {
		t.Fatal("Background completion replaced the linked conversation")
	}

	a.openLinkTarget(conversationLink{Path: original.Path})
	a.tasksPage = &taskPage{}
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Path != target.Path || a.tasksPage == nil {
		t.Fatal("A stale link read replaced the current task page")
	}
}

func TestGenerationCompletionDoesNotReleaseUnrelatedIO(t *testing.T) {
	a := &app{ioBusy: true}
	gen := &chatGeneration{}
	a.activeGeneration = gen
	if !a.chatNavigationBlocked() {
		t.Fatal("An active generation bypassed the IO guard")
	}
	a.detachGeneration()
	if !a.ioBusy || a.generating() {
		t.Fatal("Detaching a generation released IO")
	}
	a.activeGeneration = gen
	a.completeGeneration(nil, "test", gen, gen.file, gen.file, conversation.Message{}, nil)
	if !a.ioBusy || a.generating() {
		t.Fatal("Completing a generation released IO")
	}
}

func TestLatestLinkFragmentWinsWhileReadingConversation(t *testing.T) {
	a, tt, queue := testApp(t)
	target, err := a.store.Create("Fragment destination")
	if err != nil {
		t.Fatal(err)
	}
	first := conversation.NewMessage("user", "First target")
	latest := conversation.NewMessage("user", "Latest target")
	target, err = a.store.Append(target, first, latest)
	if err != nil {
		t.Fatal(err)
	}
	link := "chatmark://conversation/" + target.Document.Meta.ID + "#"
	a.followLink(link + first.ID)
	a.followLink(link + latest.ID)
	if a.openingChat == nil || a.openingChat.revealMessage != latest.ID {
		t.Fatal("An earlier fragment replaced the latest link selection")
	}
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Path != target.Path || !a.showHidden {
		t.Fatal("The latest link did not open its destination")
	}
}
