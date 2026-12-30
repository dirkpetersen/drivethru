# DriveThru build targets. `make check` is the gate CI runs.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PKG := ./cmd/drivethru
# The Enterprise edition only installs on managed computers. ENTERPRISE=false
# builds the standard edition, which installs anywhere.
ENTERPRISE ?= true
STANDARD := $(filter false,$(ENTERPRISE))
# New files are not stored in the user's home directory on a server, only
# edited there. HOME_NO_UPLOAD=false builds without this limit.
HOME_NO_UPLOAD ?= true
HOME_UPLOAD := $(filter false,$(HOME_NO_UPLOAD))
# DISABLE_S3=true builds without S3 (Advanced Config, Add S3 Service).
DISABLE_S3 ?= false
NO_S3 := $(filter true,$(DISABLE_S3))
# The Mac build can use macFUSE where it is installed. Building needs its
# headers (brew install --cask macfuse); MACFUSE=false builds without it.
MACFUSE ?= true
MACTAG := $(if $(filter false,$(MACFUSE)),,cmount)
LIVETAG := $(if $(filter Darwin,$(shell uname -s)),$(MACTAG))
TAGS := $(strip $(if $(STANDARD),standard) $(if $(HOME_UPLOAD),home_upload) $(if $(NO_S3),no_s3))
NAME := drivethru$(if $(STANDARD),-standard)$(if $(HOME_UPLOAD),-home-upload)$(if $(NO_S3),-no-s3)
# Windows version resources need dotted numbers: v0.0.1 -> 0.0.1, else 0.0.0.
WINVER := $(or $(shell echo $(VERSION) | sed -n 's/^v\([0-9][0-9.]*\)$$/\1/p'),0.0.0)

.PHONY: check test live windows linux mac clean

check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...
	go vet -tags "standard home_upload no_s3" ./...
	GOOS=windows go vet -tags cmount ./...
	GOOS=windows go vet -tags "cmount standard home_upload no_s3" ./...
	CGO_ENABLED=0 GOOS=darwin go vet ./internal/...
	CGO_ENABLED=0 GOOS=darwin go vet -tags "standard home_upload no_s3" ./internal/...
	go test ./...
	go test -tags "standard no_s3" ./cmd/... ./internal/managed

test:
	go test ./...

# End-to-end mount over SSH, e.g. make live TARGET=$(USER)@localhost
live:
	DRIVETHRU_LIVE=$(TARGET) go test -tags "$(LIVETAG)" -count=1 -run TestLive -v $(PKG)

windows:
	go run ./cmd/drivethru-winres -arch amd64 -version $(WINVER) -o cmd/drivethru/rsrc_windows_amd64.syso
	go run ./cmd/drivethru-winres -arch arm64 -version $(WINVER) -o cmd/drivethru/rsrc_windows_arm64.syso
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -tags "cmount $(TAGS)" -ldflags "$(LDFLAGS) -H windowsgui" -o dist/$(NAME)-windows-amd64.exe $(PKG)
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -tags "cmount $(TAGS)" -ldflags "$(LDFLAGS) -H windowsgui" -o dist/$(NAME)-windows-arm64.exe $(PKG)

linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -tags "$(TAGS)" -ldflags "$(LDFLAGS)" -o dist/$(NAME)-linux-amd64 $(PKG)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -tags "$(TAGS)" -ldflags "$(LDFLAGS)" -o dist/$(NAME)-linux-arm64 $(PKG)

# macOS needs cgo for the menu bar icon, so it builds on a Mac only.
mac:
	CGO_ENABLED=1 GOARCH=arm64 go build -trimpath -tags "$(MACTAG) $(TAGS)" -ldflags "$(LDFLAGS)" -o dist/$(NAME)-macos-arm64 $(PKG)
	CGO_ENABLED=1 GOARCH=amd64 go build -trimpath -tags "$(MACTAG) $(TAGS)" -ldflags "$(LDFLAGS)" -o dist/$(NAME)-macos-amd64 $(PKG)
	lipo -create -output dist/$(NAME)-macos dist/$(NAME)-macos-arm64 dist/$(NAME)-macos-amd64
	rm dist/$(NAME)-macos-arm64 dist/$(NAME)-macos-amd64

clean:
	rm -rf dist
