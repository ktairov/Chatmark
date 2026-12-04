.PHONY: native-dev native-test native-build native-package

native-dev:
	go run ./cmd/chatmark $(if $(WORKSPACE),"$(WORKSPACE)")

native-test:
	go test ./...
	go vet ./...
	go test -race ./...

native-build:
	go run ./tools/buildapp

native-package:
	go run ./tools/buildapp -platform darwin/universal -dmg
