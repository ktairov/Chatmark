use super::*;

#[test]
#[ignore = "Measures runtime startup; run with scripts/benchmark-python-wasi.mjs."]
fn benchmark_runtime_startup() {
    let cache = std::env::var_os("CHATMARK_PYTHON_BENCH_CACHE").map(PathBuf::from);
    let started = Instant::now();
    let runtime = prepare(&Path::new(env!("CARGO_MANIFEST_DIR")).join("resources/python-wasi"), cache.as_deref()).unwrap();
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
