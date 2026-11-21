package main

import (
	"strings"
	"testing"
)

func TestReserveVersionPreservesConfigAndCarriesBuildNumber(t *testing.T) {
	src := "{\n  \"name\": \"Chatmark\",\n  \"version\": \"0.1.99\",\n  \"other\": true\n}\n"
	updated, next, err := reserveVersion([]byte(src))
	if err != nil || next != "0.1.100" || string(updated) != strings.Replace(src, "0.1.99", "0.1.100", 1) {
		t.Fatalf("Unexpected version %q and config %s: %v", next, updated, err)
	}
	for _, raw := range []string{
		"{\n\"version\": \"0.1.beta\"\n}",
		"{\n\"version\": \"0.1.4294967295\"\n}",
		"{\n\"version\": \"0.1.2\",\n\"version\": \"0.1.3\"\n}",
	} {
		if _, _, err := reserveVersion([]byte(raw)); err == nil {
			t.Fatalf("Accepted invalid build version in %s", raw)
		}
	}
}
