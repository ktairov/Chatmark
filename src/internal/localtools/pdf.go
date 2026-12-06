package localtools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"time"
)

const pdfLimit = 10_000_000

// PDFExtractor is an immutable dependency of a tool session.
type PDFExtractor func(context.Context, []byte) (PDFText, error)

type PDFText struct {
	Text  string `json:"text"`
	Pages int    `json:"pages"`
}
type pdfText = PDFText

type pdfReply struct {
	Result pdfText `json:"result"`
	Error  string  `json:"error,omitempty"`
}

func PDFWorker(in io.Reader, out io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(in, pdfLimit+1))
	if err != nil {
		return err
	}
	result, err := readPDF(data)
	reply := pdfReply{Result: result}
	if err != nil {
		reply.Error = err.Error()
	}
	return json.NewEncoder(out).Encode(reply)
}

// NewPDFExtractor always uses a worker process. There is no implicit in-process
// fallback, so cancellation and parser crash isolation have the same semantics
// in interactive chats, scheduled tasks and injected test configurations.
func NewPDFExtractor(executable string) PDFExtractor {
	return func(ctx context.Context, data []byte) (PDFText, error) {
		if executable == "" {
			return PDFText{}, errors.New("PDF worker executable is unavailable")
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable, "--extract-pdf-worker")
		cmd.Stdin = bytes.NewReader(data)
		output, err := cmd.Output()
		if ctx.Err() != nil {
			return PDFText{}, ctx.Err()
		}
		if err != nil {
			return PDFText{}, errors.New("PDF extraction failed")
		}
		var reply pdfReply
		if err := json.Unmarshal(output, &reply); err != nil {
			return PDFText{}, errors.New("Invalid PDF extraction result")
		}
		if reply.Error != "" {
			return PDFText{}, errors.New(reply.Error)
		}
		return reply.Result, nil
	}
}

func (s *Session) extractPDF(ctx context.Context, data []byte) (PDFText, error) {
	if s.pdf == nil {
		return PDFText{}, errors.New("PDF extractor is unavailable")
	}
	return s.pdf(ctx, data)
}
