package conversation

import (
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestAppendPreservesUnknownMetadataAndQuotedFrames(t *testing.T) {
	d, err := New("Русский λ")
	if err != nil {
		t.Fatal(err)
	}
	d.Raw = strings.Replace(d.Raw, "chatmark_version: 1", "future_field: {nested: [one, two]}\nchatmark_version: 1", 1)
	content := "Привет λ\n```md\n<!-- chatmark:message {\"id\":\"quoted\"} -->\nquoted\n<!-- /chatmark:message -->\n```"
	d, err = d.Append(NewMessage("user", content))
	if err != nil {
		t.Fatal(err)
	}
	original := d.Raw
	d, err = d.Append(NewMessage("assistant", "Ответ"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Messages) != 2 || d.Messages[0].Content != content || d.Messages[1].Content != "Ответ" {
		t.Fatalf("Wrong message boundaries: %+v", d.Messages)
	}
	_, oldBody, _ := split(original)
	_, newBody, _ := split(d.Raw)
	if !strings.HasPrefix(newBody, oldBody) || !strings.Contains(d.Raw, "future_field:") {
		t.Fatal("Append discarded existing data")
	}
}

func TestLegacyAndStaleHintBoundaries(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		d, _ := New("Test")
		first := NewMessage("assistant", "An interrupted answer:\n```md\npartial")
		second := NewMessage("user", "Follow-up λ")
		d, err := d.Append(first, second)
		if err != nil {
			t.Fatal(err)
		}
		raw := d.Raw
		if legacy {
			for _, m := range d.Messages {
				raw = strings.ReplaceAll(raw, "\"content_bytes\":"+strconv.Itoa(*m.ContentBytes)+",", "")
			}
		} else {
			raw = strings.Replace(raw, "Follow-up λ", "Externally edited follow-up λ", 1)
		}
		parsed, err := Parse(raw)
		if err != nil || len(parsed.Messages) != 2 || parsed.Messages[0].Content != first.Content {
			t.Fatalf("legacy=%t: %+v, %v", legacy, parsed.Messages, err)
		}
	}
}

func TestReadOnlyAndInvalidDocuments(t *testing.T) {
	d, _ := New("Test")
	for _, change := range []struct{ old, new string }{
		{"encrypted: false", "encrypted: true"},
		{"archived: false", "archived: true"},
		{"chatmark_version: 1", "tasks: [{id: scheduled}]\nchatmark_version: 1"},
	} {
		parsed, err := Parse(strings.Replace(d.Raw, change.old, change.new, 1))
		if err != nil || !parsed.ReadOnly {
			t.Fatalf("Expected read-only: %v", err)
		}
		if _, err := parsed.Append(NewMessage("user", "blocked")); err == nil {
			t.Fatal("Read-only append succeeded")
		}
	}
	if _, err := Parse(strings.Replace(d.Raw, "chatmark_version: 1", "chatmark_version: 2", 1)); err == nil {
		t.Fatal("Accepted unknown version")
	}
	if _, err := Parse(d.Raw + start + "{} -->\nunclosed"); err == nil {
		t.Fatal("Accepted malformed frame")
	}
}

func TestRustFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/rust-v1.md")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if d.Meta.Title != "Native migration λ" || len(d.Messages) != 2 || d.Messages[1].Reasoning != "Thinking λ" {
		t.Fatalf("Rust fixture changed: %+v", d)
	}
	d, err = d.Append(NewMessage("user", "Go follow-up λ"))
	if err != nil || len(d.Messages) != 3 {
		t.Fatalf("Append to Rust fixture: %v", err)
	}
}

func TestIncrementalAppendMatchesFullParse(t *testing.T) {
	for _, fixture := range []string{"native-v1.md", "native-branch.md", "native-compacted.md", "rust-v1.md"} {
		t.Run(fixture, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + fixture)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := Parse(string(data))
			if err != nil {
				t.Fatal(err)
			}
			for range 3 {
				previous := doc.Raw
				doc, err = doc.Append(NewMessage("user", "  Leading space λ\n```md\n<!-- /chatmark:message -->\n```"), NewMessage("assistant", ""))
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := Parse(doc.Raw)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(doc, parsed) {
					t.Fatal("Incremental append differs from a full parse")
				}
				if doc.Raw == previous {
					t.Fatal("Append did not change the document")
				}
				// Subsequent frame-based edits must use relocated byte offsets.
				edited, err := doc.Update(nil, map[string]Message{doc.Messages[0].ID: doc.Messages[0]})
				if err != nil || len(edited.Messages) != len(doc.Messages) {
					t.Fatalf("Edit after append: %v", err)
				}
			}
		})
	}
}

func TestMetadataMutationsRejectMalformedPublicRaw(t *testing.T) {
	for _, header := range []string{"\n", "null\n", "scalar\n", "[one, two]\n", "[one, two, three]\n", "{invalid\n"} {
		t.Run(strings.TrimSpace(header), func(t *testing.T) {
			d, err := New("Original")
			if err != nil {
				t.Fatal(err)
			}
			d.Raw = "---\n" + header + "---\n"
			mutations := map[string]func() (Document, error){
				"append":   func() (Document, error) { return d.Append(NewMessage("user", "hello")) },
				"model":    func() (Document, error) { return d.WithModel("provider", "model") },
				"update":   func() (Document, error) { return d.Update(String("Changed"), nil) },
				"metadata": func() (Document, error) { return d.Metadata(MetadataPatch{Title: String("Changed")}) },
			}
			for name, mutate := range mutations {
				t.Run(name, func(t *testing.T) {
					if _, err := mutate(); err == nil {
						t.Fatal("Malformed metadata was accepted")
					}
				})
			}
		})
	}
}

func TestCRLFDocumentsPreserveBodyAndMessageBoundaries(t *testing.T) {
	d, err := New("CRLF λ")
	if err != nil {
		t.Fatal(err)
	}
	content := "First λ\n```md\n<!-- /chatmark:message -->\n```\nLast"
	d, err = d.Append(NewMessage("user", content), NewMessage("assistant", "Reply"))
	if err != nil {
		t.Fatal(err)
	}
	for _, freshHint := range []bool{false, true} {
		raw := strings.ReplaceAll(d.Raw, "\n", "\r\n")
		want := strings.ReplaceAll(content, "\n", "\r\n")
		if freshHint {
			raw = strings.Replace(raw, "\"content_bytes\":"+strconv.Itoa(len(content)), "\"content_bytes\":"+strconv.Itoa(len(want)), 1)
		}
		parsed, err := Parse(raw)
		if err != nil || len(parsed.Messages) != 2 || parsed.Messages[0].Content != want || parsed.Raw != raw {
			t.Fatalf("fresh hint %t: CRLF parsing changed content: %+v, %v", freshHint, parsed.Messages, err)
		}
		meta, err := ReadMeta(strings.NewReader(raw))
		if err != nil || meta.ID != parsed.Meta.ID {
			t.Fatalf("CRLF metadata disagrees with Parse: %+v, %v", meta, err)
		}
		_, before, _ := split(raw)
		appended, err := parsed.Append(NewMessage("user", "Next"))
		if err != nil {
			t.Fatal(err)
		}
		_, after, _ := split(appended.Raw)
		if !strings.HasPrefix(after, before) || len(appended.Messages) != 3 {
			t.Fatal("Appending to CRLF changed the original body")
		}
	}
}

func TestReadOnlyErrorsKeepTheirReasonAndIdentity(t *testing.T) {
	d, err := New("Archived")
	if err != nil {
		t.Fatal(err)
	}
	d, err = d.Metadata(MetadataPatch{Archived: Bool(true)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Append(NewMessage("user", "blocked"))
	if !errors.Is(err, ErrReadOnly) || err.Error() != d.Reason() || !d.ReadOnly {
		t.Fatalf("Read-only identity lost: %v", err)
	}
	writable, _ := New("Writable")
	if writable.WriteError() != nil || writable.Reason() != "" || writable.ReadOnly {
		t.Fatal("Writable document reported a restriction")
	}
}
