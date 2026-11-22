package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestProtectionControlsHideAndRestoreBody(t *testing.T) {
	a, tt, q := testApp(t)
	f, err := a.store.Protect(*a.file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	tt.Frame()
	if !tt.HasText("Conversation is locked") || !tt.HasText("Enter the password to view its messages.") {
		t.Fatal("The protected conversation did not show the locked screen")
	}
	if _, found := tt.Find("Message"); found {
		t.Fatal("The composer is still visible while the conversation is locked")
	}
	if err = tt.Click("Unlock conversation"); err != nil {
		t.Fatal(err)
	}
	if err = tt.Click("Current password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("fixture password")
	if !tt.HasText("Unlock conversation") || !tt.HasText("Unlock") {
		t.Fatal("The unlock dialog is missing its title or action")
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Unlocking…") {
		t.Fatal("The unlock dialog did not show its pending action")
	}
	pump(t, tt, q, func() bool { return !a.busy })
	if !a.file.IsUnlocked() {
		t.Fatal(a.status)
	}
	if err = tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, q, func() bool { return !a.busy })
	if a.file.IsUnlocked() || a.file.Document.ReadOnly == "" {
		t.Fatal("Conversation remained unlocked")
	}
}
