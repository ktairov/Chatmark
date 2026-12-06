package timestamps

import "testing"

func TestCompareInstants(t *testing.T) {
	for _, pair := range [][2]string{
		{"2026-12-06T12:00:00.5Z", "2026-12-06T12:00:00.55Z"},
		{"2026-12-06T12:00:00Z", "2026-12-06T12:00:00.1Z"},
		{"2026-12-06T13:00:00+02:00", "2026-12-06T12:00:00Z"},
		{"invalid", "2026-12-06T12:00:00Z"},
	} {
		if Compare(pair[0], pair[1]) >= 0 || Compare(pair[1], pair[0]) <= 0 {
			t.Fatalf("Wrong chronological order: %v", pair)
		}
	}
	if Compare("2026-12-06T14:00:00.500+02:00", "2026-12-06T12:00:00.5Z") != 0 {
		t.Fatal("Equivalent instants compare differently")
	}
	if Compare("", "invalid") >= 0 || Compare("", "") != 0 {
		t.Fatal("Malformed timestamps have no stable order")
	}
}
