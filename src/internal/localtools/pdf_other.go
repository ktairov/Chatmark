//go:build !darwin

package localtools

import "errors"

func readPDF([]byte) (pdfText, error) {
	return pdfText{}, errors.New("PDF text extraction currently requires macOS")
}
