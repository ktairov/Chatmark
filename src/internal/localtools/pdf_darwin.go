package localtools

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var loadPDFKit = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/PDFKit.framework/PDFKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

func readPDF(data []byte) (pdfText, error) {
	if len(data) > pdfLimit || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return pdfText{}, errors.New("Invalid or oversized PDF")
	}
	if err := loadPDFKit(); err != nil {
		return pdfText{}, errors.New("PDFKit is unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	send := func(receiver objc.ID, selector string, args ...any) objc.ID {
		return receiver.Send(objc.RegisterName(selector), args...)
	}
	pool := send(objc.ID(objc.GetClass("NSAutoreleasePool")), "new")
	defer send(pool, "release")
	pdfData := send(objc.ID(objc.GetClass("NSData")), "dataWithBytes:length:", unsafe.Pointer(unsafe.SliceData(data)), uintptr(len(data)))
	document := send(send(objc.ID(objc.GetClass("PDFDocument")), "alloc"), "initWithData:", pdfData)
	runtime.KeepAlive(data)
	if document == 0 {
		return pdfText{}, errors.New("Malformed PDF")
	}
	defer send(document, "release")
	if send(document, "isLocked") != 0 {
		return pdfText{}, errors.New("Password-protected PDF is unsupported")
	}
	pages := int(send(document, "pageCount"))
	if pages < 1 || pages > 2000 {
		return pdfText{}, errors.New("PDF page count is outside the supported range")
	}
	var out strings.Builder
	readable := false
	for i := 0; i < pages; i++ {
		page := send(document, "pageAtIndex:", uintptr(i))
		if page == 0 {
			return pdfText{}, errors.New("PDF page could not be opened")
		}
		value := send(page, "string")
		if value == 0 {
			continue
		}
		length := int(send(value, "lengthOfBytesUsingEncoding:", uintptr(4)))
		if length < 0 || length > pdfLimit-out.Len() {
			return pdfText{}, errors.New("Extracted PDF text exceeds the limit")
		}
		if length == 0 {
			continue
		}
		ptr := objc.Send[*byte](value, objc.RegisterName("UTF8String"))
		if ptr == nil {
			return pdfText{}, errors.New("PDF page could not be decoded")
		}
		part := strings.TrimSpace(unsafe.String(ptr, length))
		if part == "" {
			continue
		}
		readable = true
		fmt.Fprintf(&out, "## Page %d\n\n%s\n\n", i+1, part)
		if out.Len() > pdfLimit {
			return pdfText{}, errors.New("Extracted PDF text exceeds the limit")
		}
	}
	if !readable {
		return pdfText{}, errors.New("PDF has no readable text. OCR is required")
	}
	return pdfText{out.String(), pages}, nil
}
