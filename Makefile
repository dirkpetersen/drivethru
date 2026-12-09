# DriveThru build targets. `make check` is the gate CI runs.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PKG := ./cmd/drivethru

.PHONY: check test live windows linux mac clean

check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...
	GOOS=windows go vet -tags cmount ./...
	CGO_ENABLED=0 GOOS=darwin go vet ./internal/...
	go test ./...

test:
	go test ./...

# End-to-end mount over SSH, e.g. make live TARGET=$(USER)@localhost
live:
	DRIVETHRU_LIVE=$(TARGET) go test -count=1 -run TestLiveMount -v $(PKG)

windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -tags cmount -ldflags "$(LDFLAGS) -H windowsgui" -o dist/drivethru-windows-amd64.exe $(PKG)
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -tags cmount -ldflags "$(LDFLAGS) -H windowsgui" -o dist/drivethru-windows-arm64.exe $(PKG)

linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drivethru-linux-amd64 $(PKG)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drivethru-linux-arm64 $(PKG)

# macOS needs cgo for the menu bar icon, so it builds on a Mac only.
mac:
	CGO_ENABLED=1 GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drivethru-macos-arm64 $(PKG)
	CGO_ENABLED=1 GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drivethru-macos-amd64 $(PKG)
	lipo -create -output dist/drivethru-macos dist/drivethru-macos-arm64 dist/drivethru-macos-amd64
	rm dist/drivethru-macos-arm64 dist/drivethru-macos-amd64

clean:
	rm -rf dist
