// Package runtimeassets holds Chatmark’s embedded runtime resources.
package runtimeassets

import _ "embed"

// PythonWASI contains CPython, its read-only standard library, and the license.
//
//go:embed assets/python/python-wasi-3.14.7.zip
var PythonWASI []byte

// Keybindings is the shortcut registry used by Chatmark.
//
//go:embed keybindings.json
var Keybindings []byte
