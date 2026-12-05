package provider

import (
	"errors"
	"fmt"
	"testing"

	"chatmark/internal/conversation"
)

func TestHTTPErrorSurvivesPersistence(t *testing.T) {
	d, err := conversation.New("Typed error")
	if err != nil {
		t.Fatal(err)
	}
	message := conversation.NewMessage("assistant", "Partial answer")
	SetMessageError(&message, fmt.Errorf("request: %w", HTTPError{Status: 503, Kind: "catalog"}))
	d, err = d.Append(message)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := conversation.Parse(d.Raw)
	if err != nil {
		t.Fatal(err)
	}
	var status HTTPError
	if !errors.As(MessageError(parsed.Messages[0]), &status) || status.Status != 503 || status.Kind != "catalog" {
		t.Fatalf("HTTP classification was lost: %+v", parsed.Messages[0])
	}
	for _, text := range []string{"Provider returned HTTP 503", "custom failure"} {
		restored := MessageError(conversation.Message{Error: text})
		if errors.As(restored, &status) != (text == "Provider returned HTTP 503") {
			t.Fatalf("Legacy error misclassified: %v", restored)
		}
	}
}
