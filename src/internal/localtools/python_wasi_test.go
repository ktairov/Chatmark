package localtools

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental/sock"
)

func TestPythonHostRejectsRawSocketCalls(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Deliberately provide a socket capability: the explicit host policy must
	// still reject calls, independently of CPython and its imported functions.
	ctx = sock.WithConfig(ctx, sock.NewConfig().WithTCPListener("127.0.0.1", 0))
	rt := wazero.NewRuntimeWithConfig(ctx, pythonRuntimeConfig().WithCloseOnContextDone(true))
	defer rt.Close(ctx)
	if err := instantiatePythonWASI(ctx, rt); err != nil {
		t.Fatal(err)
	}
	names := []string{"sock_accept", "sock_recv", "sock_send", "sock_shutdown"}
	for name := range rt.Module("wasi_snapshot_preview1").ExportedFunctionDefinitions() {
		if strings.HasPrefix(name, "sock_") && !slices.Contains(names, name) {
			t.Fatalf("New WASI socket export requires an explicit deny policy: %s", name)
		}
	}
	arities := []int{3, 6, 5, 2}
	guest, err := rt.Instantiate(ctx, socketProbeModule(names, arities))
	if err != nil {
		t.Fatal(err)
	}
	defer guest.Close(ctx)
	for i, name := range names {
		for fd := range 8 {
			args := make([]uint64, arities[i])
			args[0] = uint64(fd)
			result, err := guest.ExportedFunction(name).Call(ctx, args...)
			if err != nil || len(result) != 1 || result[0] != wasiNotSupported {
				t.Fatalf("%s(fd=%d): %v, %v", name, fd, result, err)
			}
		}
	}
}

// A minimal guest calls WASI imports directly, bypassing Python completely.
func socketProbeModule(names []string, arities []int) []byte {
	leb := func(n int) []byte {
		var encoded []byte
		for {
			b := byte(n & 127)
			n >>= 7
			if n != 0 {
				b |= 128
			}
			encoded = append(encoded, b)
			if n == 0 {
				return encoded
			}
		}
	}
	text := func(s string) []byte { return append(leb(len(s)), []byte(s)...) }
	module := []byte{0, 97, 115, 109, 1, 0, 0, 0}
	section := func(id byte, body []byte) {
		module = append(module, id)
		module = append(module, leb(len(body))...)
		module = append(module, body...)
	}
	types, imports, functions, exports, code := []byte{4}, []byte{4}, []byte{4}, []byte{4}, []byte{4}
	for i, name := range names {
		types = append(types, 0x60, byte(arities[i]))
		for range arities[i] {
			types = append(types, 0x7f)
		}
		types = append(types, 1, 0x7f)
		imports = append(imports, text("wasi_snapshot_preview1")...)
		imports = append(imports, text(name)...)
		imports = append(imports, 0, byte(i))
		functions = append(functions, byte(i))
		exports = append(exports, text(name)...)
		exports = append(exports, 0, byte(i+len(names)))
		body := []byte{0}
		for arg := range arities[i] {
			body = append(body, 0x20, byte(arg))
		}
		body = append(body, 0x10, byte(i), 0x0b)
		code = append(code, leb(len(body))...)
		code = append(code, body...)
	}
	section(1, types)
	section(2, imports)
	section(3, functions)
	section(7, exports)
	section(10, code)
	return module
}
