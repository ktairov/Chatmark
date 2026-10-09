# Bundled Python runtime

`python-wasi-3.14.7.zip` is the CPython 3.14.7 WASI SDK 24 distribution from [brettcannon/cpython-wasi-build](https://github.com/brettcannon/cpython-wasi-build/releases/tag/v3.14.7).

SHA-256: `2e064d3fb8172471d39d741348efa722349c40b96301f69968dff714999c584b`

The archive contains `LICENSE`, `python.wasm`, and its Python standard library. `scripts/prepare-python-wasi.mjs` verifies the archive before unpacking it into app resources. Keep the license file in the distributed app bundle.
