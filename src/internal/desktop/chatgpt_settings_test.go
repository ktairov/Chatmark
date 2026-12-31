package desktop

import (
	"testing"

	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

func TestManualChatGPTSignInAfterBrowserFailure(t *testing.T) {
	const id = "chatgpt-test"
	const address = "https://example.test/authorize?state=synthetic"
	a := &app{configPath: "settings.json"}
	a.preferences.Providers = []settings.Provider{{ID: id, Kind: "chatgpt"}}
	canceled := false
	a.chatGPTAccounts = map[string]*chatGPTAccountView{
		id: {busy: true, cancel: func() { canceled = true }, signInURL: address, browserFailed: true},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.chatGPTAccount(c, id, false) }, 640, 200)
	tt.Frame()
	if !tt.HasText("Open the sign-in link in your browser.") {
		t.Fatal("Missing manual sign-in instructions")
	}
	if err := tt.Click("Copy sign-in link"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != address || canceled {
		t.Fatal("Copying the browser link must keep the original sign-in attempt active")
	}
	if err := tt.Click("Cancel"); err != nil || !canceled {
		t.Fatalf("Could not cancel manual sign-in: %v", err)
	}
}
