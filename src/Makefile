.PHONY: native-dev native-test native-build native-package

# Use a disposable workspace while evaluating the native migration.
native-dev:
	go run ./cmd/chatmark $(if $(WORKSPACE),"$(WORKSPACE)")

native-test:
	go test ./...
	go vet ./...
	go test -race ./...

# Preview numbering stays independent from Tauri.
native-build:
	go run ./tools/buildapp

native-package:
	go run ./tools/buildapp -platform darwin/universal -dmg
