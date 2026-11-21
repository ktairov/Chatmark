// Package runtimeassets holds the same pinned Python distribution used by the Rust app.
package runtimeassets

import _ "embed"

// PythonWASI contains CPython, its read-only standard library, and the license.
//
//go:embed src-tauri/vendor/python-wasi-3.14.7.zip
var PythonWASI []byte
