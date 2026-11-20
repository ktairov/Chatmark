.PHONY: native-dev native-test native-build

# Use a disposable workspace while evaluating the native migration.
native-dev:
	go run ./cmd/chatmark $(if $(WORKSPACE),"$(WORKSPACE)")

native-test:
	go test ./...
	go vet ./...
	go test -race ./...

# A separate preview bundle; the Tauri release and build counter stay independent.
native-build:
	go run github.com/egoist/mygo/cmd/mygo@v0.7.4 build -platform darwin/arm64 -skip-dmg
