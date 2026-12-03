# Testing Chatmark

From the repository root:

```sh
make -C src native-test
make -C src native-build
```

`native-test` runs the Go test suite, `go vet` and the race detector. Desktop
tests render MyGo controls offscreen and drive the same interaction paths used
by the application. Provider scenarios use loopback fixtures, and file tests
use temporary workspaces.

To capture the native composer test as an image:

```sh
cd src
CHATMARK_NATIVE_SCREENSHOT=/tmp/chatmark.png \
  go test ./internal/desktop -run '^TestNativeComposerStreamAndReopen$' -count=1
```

To smoke-test a build with disposable settings and chat data, pass a workspace
directory on the command line and set `CHATMARK_CONFIG_DIR` to a separate
temporary directory. The regular bundle is available under
`src/build/native/darwin-<arch>/Chatmark.app`.
