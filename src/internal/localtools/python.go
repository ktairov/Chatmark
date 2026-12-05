package localtools

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"

	runtimeassets "chatmark"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

type pythonRuntime struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
	stdlib  *zip.Reader
}

var pythonReady = make(chan struct{})
var startPython = sync.OnceFunc(func() {
	go func() {
		python, pythonErr = compilePython()
		close(pythonReady)
	}()
})
var python *pythonRuntime
var pythonErr error

// Production macOS builds use the interpreter because the signed app has no
// JIT entitlement. Tests can choose an engine without changing guest policy.
var pythonRuntimeConfig = func() wazero.RuntimeConfig {
	if runtime.GOOS == "darwin" {
		return wazero.NewRuntimeConfigInterpreter()
	}
	return wazero.NewRuntimeConfig()
}

func compilePython() (*pythonRuntime, error) {
	data := runtimeassets.PythonWASI
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "2e064d3fb8172471d39d741348efa722349c40b96301f69968dff714999c584b" {
		return nil, errors.New("Bundled Python archive checksum does not match")
	}
	files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	binary, err := files.Open("python.wasm")
	if err != nil {
		return nil, err
	}
	wasm, err := io.ReadAll(binary)
	binary.Close()
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	cfg := pythonRuntimeConfig()
	pages, err := pythonMemoryPages()
	if err != nil {
		return nil, err
	}
	cfg = cfg.WithMemoryLimitPages(pages).WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err = wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		rt.Close(ctx)
		return nil, err
	}
	module, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		rt.Close(ctx)
		return nil, err
	}
	return &pythonRuntime{rt, module, files}, nil
}

// A ceiling limits abusive scripts; it does not reserve this much memory.
// Read once when compiling the shared runtime, before any guest is started.
func pythonMemoryPages() (uint32, error) {
	mib := uint64(128)
	if value, exists := os.LookupEnv("CHATMARK_PYTHON_MEMORY_MIB"); exists {
		var err error
		mib, err = strconv.ParseUint(value, 10, 32)
		if err != nil || mib < 64 || mib > 256 {
			return 0, errors.New("CHATMARK_PYTHON_MEMORY_MIB must be between 64 and 256")
		}
	}
	return uint32(mib * 16), nil
}

type cappedOutput struct {
	buffer    bytes.Buffer
	truncated bool
}

func (w *cappedOutput) Write(data []byte) (int, error) {
	remaining := max(0, 12000-w.buffer.Len())
	n := min(remaining, len(data))
	w.buffer.Write(data[:n])
	w.truncated = w.truncated || n < len(data)
	return len(data), nil
}

func runPython(ctx context.Context, code string) (any, error) {
	if len(code) == 0 || len(code) > 8000 {
		return nil, errors.New("Python code must contain 1 to 8000 bytes")
	}
	// The archive and module are immutable. A fresh instance owns each run's
	// globals and has no host directory, environment, sockets or process access.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	startPython()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-pythonReady:
		if pythonErr != nil {
			return nil, fmt.Errorf("Could not prepare bundled Python: %w", pythonErr)
		}
	}
	rt := python
	timeout := 10 * time.Second
	if runtime.GOOS == "darwin" {
		// Interpreted Python needs more time to start and handle exceptions.
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stdout, stderr cappedOutput
	module, err := rt.runtime.InstantiateModule(ctx, rt.module, wazero.NewModuleConfig().
		WithName("").WithArgs("python", "-I", "-S", "-B", "-c", code).
		WithEnv("PYTHONHOME", "/").WithFSConfig(wazero.NewFSConfig().WithFSMount(rt.stdlib, "/")).
		WithStdout(&stdout).WithStderr(&stderr))
	if module != nil {
		defer module.Close(context.Background())
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("Python stopped: %w", ctx.Err())
	}
	var codeError *sys.ExitError
	status := uint32(0)
	if errors.As(err, &codeError) {
		status = codeError.ExitCode()
	} else if err != nil {
		return nil, errors.New("Python guest failed")
	}
	return map[string]any{"stdout": stdout.buffer.String(), "stderr": stderr.buffer.String(), "exit_code": status, "truncated": stdout.truncated || stderr.truncated}, nil
}
