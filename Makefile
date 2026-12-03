# WASync build entry points. Go and Node are only needed by developers;
# end users get a single executable with the UI embedded.
VERSION ?= 0.1.0-dev
# Commercial builds: make build CLOUD_URL=https://<project>.supabase.co/functions/v1
CLOUD_URL ?=
LDFLAGS := -s -w -X main.version=$(VERSION) -X github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config.DefaultCloudURL=$(CLOUD_URL)
LOCAL := apps/local-app

.PHONY: ui build test test-go test-web test-supabase dev clean windows macos-arm64 macos-amd64

ui:
	npm ci
	npm run build:local-ui

build: ui
	cd $(LOCAL) && go build -ldflags "$(LDFLAGS)" -o ../../dist/wasync ./cmd/wasync

test: test-go test-web

test-go:
	cd $(LOCAL) && go vet ./... && go test -race ./...

test-web:
	npm run typecheck

test-supabase:
	scripts/test-supabase.sh

# Run the local app without tray/browser; then `npm run dev -w apps/web`.
dev:
	cd $(LOCAL) && WASYNC_DATA_DIR=$$PWD/.devdata go run -tags notray ./cmd/wasync --headless --no-browser

windows: ui
	cd $(LOCAL) && GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS) -H=windowsgui" -o ../../dist/windows/WASync.exe ./cmd/wasync

# macOS builds need CGO (menu bar) and must run on macOS.
macos-arm64: ui
	cd $(LOCAL) && CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o ../../dist/macos/wasync-arm64 ./cmd/wasync
macos-amd64: ui
	cd $(LOCAL) && CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../../dist/macos/wasync-amd64 ./cmd/wasync

clean:
	rm -rf dist $(LOCAL)/internal/webui/dist/app apps/web/dist
