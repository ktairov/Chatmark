package localtools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--extract-pdf-worker" {
		switch os.Getenv("CHATMARK_TEST_PDF_MODE") {
		case "reply":
			data, _ := io.ReadAll(os.Stdin)
			json.NewEncoder(os.Stdout).Encode(pdfReply{Result: PDFText{Text: string(data), Pages: 1}})
		case "hang":
			time.Sleep(time.Minute)
		case "malformed":
			io.WriteString(os.Stdout, "invalid json")
		case "fail":
			os.Exit(2)
		default:
			if err := PDFWorker(os.Stdin, os.Stdout); err != nil {
				os.Exit(1)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestPDFExtractorUsesIsolatedWorkerProtocol(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	extract := NewPDFExtractor(executable)
	t.Setenv("CHATMARK_TEST_PDF_MODE", "reply")
	result, err := extract(context.Background(), []byte("worker input"))
	if err != nil || result.Text != "worker input" || result.Pages != 1 {
		t.Fatalf("Worker protocol failed: %+v, %v", result, err)
	}
	for _, mode := range []string{"malformed", "fail"} {
		t.Setenv("CHATMARK_TEST_PDF_MODE", mode)
		if _, err := extract(context.Background(), nil); err == nil {
			t.Fatalf("Accepted %s worker response", mode)
		}
	}
	t.Setenv("CHATMARK_TEST_PDF_MODE", "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := extract(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Worker ignored cancellation: %v", err)
	}
	if _, err := NewPDFExtractor("")(context.Background(), []byte("%PDF-")); err == nil {
		t.Fatal("Missing worker silently used in-process extraction")
	}
}

func TestPDFDependencyBelongsToEachSession(t *testing.T) {
	for _, text := range []string{"one", "two"} {
		session, err := Open(t.TempDir(), "fixture", WithPDFExtractor(func(context.Context, []byte) (PDFText, error) { return PDFText{Text: text}, nil }))
		if err != nil {
			t.Fatal(err)
		}
		result, err := session.extractPDF(context.Background(), nil)
		session.Close()
		if err != nil || result.Text != text {
			t.Fatal("PDF dependency leaked between sessions", err)
		}
	}
}
