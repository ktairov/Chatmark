use serde_json::{json, Value};
use std::{path::{Path, PathBuf}, sync::{atomic::{AtomicBool, Ordering}, Arc, OnceLock}, time::{Duration, Instant}};
use wasmtime::{Cache, CacheConfig, Config, Engine, Linker, Module, Store, StoreLimits, StoreLimitsBuilder, UpdateDeadline};
use wasmtime_wasi::{p1::{self, WasiP1Ctx}, p2::pipe::MemoryOutputPipe, FsPerms, I32Exit, WasiCtxBuilder};

const MAX_CODE_BYTES: usize = 8_000;
const MAX_OUTPUT_BYTES: usize = 12_000;
const MAX_GUEST_MEMORY_BYTES: usize = 256 * 1024 * 1024;
const TIME_LIMIT: Duration = Duration::from_secs(10);

struct Runtime { engine: Engine, module: Module, folder: PathBuf }
struct PythonState { wasi: WasiP1Ctx, limits: StoreLimits }
static RUNTIME: OnceLock<Result<Runtime, String>> = OnceLock::new();

struct InterruptOnDrop(Arc<AtomicBool>);

impl Drop for InterruptOnDrop {
    fn drop(&mut self) { self.0.store(true, Ordering::Relaxed); }
}

pub(crate) async fn execute_in(args: &Value, folder: PathBuf, cache: PathBuf) -> Result<String, String> {
    let code = args.get("code").and_then(Value::as_str).ok_or("Missing or invalid code.")?;
    if code.is_empty() || code.len() > MAX_CODE_BYTES {
        return Err(format!("Python code must contain 1 to {MAX_CODE_BYTES} UTF-8 bytes."));
    }
    run(code.to_owned(), folder, Some(cache)).await
}

async fn run(code: String, folder: PathBuf, cache: Option<PathBuf>) -> Result<String, String> {
    if !folder.join("python.wasm").is_file() || !folder.join("lib/python3.14/os.py").is_file() {
        return Err("The bundled Python runtime is missing. Reinstall Chatmark.".into());
    }
    let runtime = tokio::task::spawn_blocking(move || RUNTIME.get_or_init(|| prepare(&folder, cache.as_deref())))
        .await.map_err(|error| format!("Cannot prepare Python: {error}"))?;
    let runtime = runtime.as_ref().map_err(Clone::clone)?;
    let cancelled = Arc::new(AtomicBool::new(false));
    let guard = InterruptOnDrop(cancelled.clone());
    let mut task = tokio::task::spawn_blocking(move || run_blocking(runtime, &code, cancelled));
    let result = tokio::time::timeout(TIME_LIMIT + Duration::from_secs(2), &mut task).await;
    match result {
        Ok(joined) => joined.map_err(|error| format!("Python runtime failed: {error}"))?,
        Err(_) => {
            drop(guard);
            let _ = task.await;
            Err("Python execution exceeded the 10-second limit.".into())
        },
    }
}

fn prepare(folder: &Path, cache_dir: Option<&Path>) -> Result<Runtime, String> {
    let mut config = Config::new();
    config.epoch_interruption(true);
    if let Some(cache_dir) = cache_dir {
        let mut cache_config = CacheConfig::new();
        cache_config.with_directory(cache_dir);
        let cache = Cache::new(cache_config).map_err(|error| format!("Cannot initialize Python cache: {error}"))?;
        config.cache(Some(cache));
    }
    let engine = Engine::new(&config).map_err(|error| format!("Cannot initialize Python runtime: {error}"))?;
    let module = Module::from_file(&engine, folder.join("python.wasm"))
        .map_err(|error| format!("Cannot load bundled Python: {error}"))?;
    let ticker = engine.clone();
    std::thread::Builder::new().name("chatmark-python-clock".into()).spawn(move || loop {
        std::thread::sleep(Duration::from_millis(100));
        ticker.increment_epoch();
    }).map_err(|error| format!("Cannot start Python timekeeper: {error}"))?;
    Ok(Runtime { engine, module, folder: folder.to_owned() })
}

fn run_blocking(runtime: &Runtime, code: &str, cancelled: Arc<AtomicBool>) -> Result<String, String> {
    let mut linker: Linker<PythonState> = Linker::new(&runtime.engine);
    p1::add_to_linker_sync(&mut linker, |state| &mut state.wasi)
        .map_err(|error| format!("Cannot initialize Python imports: {error}"))?;
    let stdout = MemoryOutputPipe::new(MAX_OUTPUT_BYTES);
    let stderr = MemoryOutputPipe::new(MAX_OUTPUT_BYTES);
    let mut builder = WasiCtxBuilder::new();
    builder.args(&["python", "-S", "-B", "-c", code]);
    builder.env("PYTHONHOME", "/");
    builder.env("PYTHONPATH", "/lib/python3.14");
    builder.stdout(stdout.clone());
    builder.stderr(stderr.clone());
    builder.preopened_dir(&runtime.folder, "/", FsPerms::ReadOnly)
        .map_err(|error| format!("Cannot mount Python standard library: {error}"))?;
    let mut store = Store::new(&runtime.engine, PythonState {
        wasi: builder.build_p1(),
        limits: StoreLimitsBuilder::new().memory_size(MAX_GUEST_MEMORY_BYTES).build(),
    });
    store.limiter(|state| &mut state.limits);
    store.set_epoch_deadline(1);
    let started = Instant::now();
    let deadline_cancelled = cancelled.clone();
    store.epoch_deadline_callback(move |_| {
        if deadline_cancelled.load(Ordering::Relaxed) || started.elapsed() >= TIME_LIMIT {
            Err(wasmtime::Error::msg("Python execution was stopped or timed out"))
        } else {
            Ok(UpdateDeadline::Continue(1))
        }
    });
    let instance = linker.instantiate(&mut store, &runtime.module)
        .map_err(|error| format!("Cannot start Python: {error}"))?;
    let start = instance.get_typed_func::<(), ()>(&mut store, "_start")
        .map_err(|error| format!("Cannot find Python entry point: {error}"))?;
    let exit_code = match start.call(&mut store, ()) {
        Ok(()) => 0,
        Err(error) => match error.downcast_ref::<I32Exit>() {
            Some(exit) => exit.0,
            None if cancelled.load(Ordering::Relaxed) => return Err("Python execution was stopped.".into()),
            None if started.elapsed() >= TIME_LIMIT => return Err("Python execution exceeded the 10-second limit.".into()),
            None => return Err(format!("Python execution trapped: {error:#}")),
        },
    };
    let stdout = String::from_utf8_lossy(&stdout.contents()).into_owned();
    let stderr = String::from_utf8_lossy(&stderr.contents()).into_owned();
    Ok(json!({"stdout":stdout,"stderr":stderr,"exit_code":exit_code}).to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    #[ignore = "Measures runtime startup; run with scripts/benchmark-python-wasi.mjs."]
    fn benchmark_runtime_startup() {
        let cache = std::env::var_os("CHATMARK_PYTHON_BENCH_CACHE").map(PathBuf::from);
        let started = Instant::now();
        let runtime = prepare(&bundled_folder(), cache.as_deref()).unwrap();
        let preparation_ms = started.elapsed().as_secs_f64() * 1000.0;
        let mut executions_ms = Vec::new();
        for _ in 0..5 {
            let started = Instant::now();
            let output = run_blocking(&runtime, "import json, math\nprint(json.dumps({'value': math.isqrt(81)}))", Arc::new(AtomicBool::new(false))).unwrap();
            assert!(output.contains("value"));
            executions_ms.push(started.elapsed().as_secs_f64() * 1000.0);
        }
        println!("PYTHON_BENCHMARK {}", json!({"preparation_ms":preparation_ms,"executions_ms":executions_ms}));
    }

    fn bundled_folder() -> PathBuf {
        Path::new(env!("CARGO_MANIFEST_DIR")).join("resources/python-wasi")
    }

    #[tokio::test]
    async fn runs_python_without_workspace_access() {
        let output: Value = serde_json::from_str(&run("import os\nprint(2 + 3)\nprint(os.path.exists('/Users'))".into(), bundled_folder(), None).await.unwrap()).unwrap();
        assert_eq!(output["stdout"], "5\nFalse\n");
        assert_eq!(output["exit_code"], 0);
    }

    #[tokio::test]
    async fn reports_python_errors() {
        let output: Value = serde_json::from_str(&run("raise ValueError('example')".into(), bundled_folder(), None).await.unwrap()).unwrap();
        assert_eq!(output["exit_code"], 1);
        assert!(output["stderr"].as_str().unwrap().contains("ValueError: example"));
    }

    #[tokio::test]
    async fn third_party_packages_and_previous_call_state_are_unavailable() {
        let first:Value=serde_json::from_str(&run("marker = 42\nprint(marker)".into(),bundled_folder(),None).await.unwrap()).unwrap();
        assert_eq!(first["stdout"],"42\n");
        let second:Value=serde_json::from_str(&run("import importlib.util\nprint('marker' in globals())\nprint(importlib.util.find_spec('pandas') is None)\nprint(importlib.util.find_spec('pip') is None)".into(),bundled_folder(),None).await.unwrap()).unwrap();
        assert_eq!(second["exit_code"],0);
        assert_eq!(second["stdout"],"False\nTrue\nTrue\n");
    }

    #[tokio::test]
    async fn standard_library_works_but_guest_cannot_write_host_files() {
        let output: Value = serde_json::from_str(&run("import json, math\nprint(json.dumps({'square': math.isqrt(81)}))\ntry:\n    open('/outside.txt', 'w')\nexcept OSError:\n    print('write denied')".into(), bundled_folder(), None).await.unwrap()).unwrap();
        assert_eq!(output["stdout"], "{\"square\": 9}\nwrite denied\n");
        assert_eq!(output["exit_code"], 0);
    }

    #[test]
    fn cancellation_interrupts_an_infinite_guest_loop() {
        let runtime = RUNTIME.get_or_init(|| prepare(&bundled_folder(), None)).as_ref().unwrap();
        let cancelled = Arc::new(AtomicBool::new(true));
        let error = run_blocking(runtime, "while True: pass", cancelled).unwrap_err();
        assert_eq!(error, "Python execution was stopped.");
    }
}
