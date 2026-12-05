//go:build race

package localtools

import "github.com/tetratelabs/wazero"

func init() {
	// Race instrumentation targets host code, not guest WASM. The interpreter
	// slows guest exceptions beyond execution deadlines under instrumentation.
	// Ordinary macOS tests cover the signed app's interpreter; race tests run
	// the same isolation, memory and cancellation checks using the compiler.
	pythonRuntimeConfig = wazero.NewRuntimeConfigCompiler
}
