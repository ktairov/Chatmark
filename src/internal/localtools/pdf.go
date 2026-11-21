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

// PDFExecutable is set by the desktop executable. A separate process lets Stop
// interrupt PDFKit and isolates parser crashes from the conversation.
var PDFExecutable string

type pdfText struct {
	Text  string `json:"text"`
	Pages int    `json:"pages"`
}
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

func extractPDF(ctx context.Context, data []byte) (pdfText, error) {
	if PDFExecutable == "" {
		return readPDF(data)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, PDFExecutable, "--extract-pdf-worker")
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return pdfText{}, ctx.Err()
	}
	if err != nil {
		return pdfText{}, errors.New("PDF extraction failed")
	}
	var reply pdfReply
	if err = json.Unmarshal(output, &reply); err != nil {
		return pdfText{}, errors.New("Invalid PDF extraction result")
	}
	if reply.Error != "" {
		return pdfText{}, errors.New(reply.Error)
	}
	return reply.Result, nil
}
