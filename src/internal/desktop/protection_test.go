package desktop

import "testing"

func TestProtectionControlsHideAndRestoreBody(t *testing.T) {
	a, tt, q := testApp(t)
	f, err := a.store.Protect(*a.file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	tt.Frame()
	if err = tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	if err = tt.Click("Current password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("fixture password")
	if err = tt.Click("Apply"); err != nil {
		t.Fatal(err)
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
