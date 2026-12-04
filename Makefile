# WASync build entry points. Go and Node are only needed by developers;
# end users get a single executable with the UI embedded.
VERSION ?= 0.1.0-dev
# Commercial builds: make build CLOUD_URL=https://<project>.supabase.co/functions/v1
CLOUD_URL ?=
LDFLAGS := -s -w -X main.version=$(VERSION) -X github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config.DefaultCloudURL=$(CLOUD_URL)
LOCAL := apps/local-app

.PHONY: ui build test test-go test-web test-supabase dev clean windows macos-arm64 macos-amd64 cloud-linux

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

# Web app + cloud sender for an Ubuntu server (systemd, no Docker):
#   make cloud-linux VITE_SUPABASE_URL=https://<ref>.supabase.co VITE_SUPABASE_ANON_KEY=<anon key>
# -> dist/wasync-cloud-linux-<arch>.tar.gz ; on the server: tar xzf ... && sudo ./install.sh app.example.com
ARCH ?= amd64
cloud-linux:
	@test -n "$(VITE_SUPABASE_URL)" -a -n "$(VITE_SUPABASE_ANON_KEY)" || { echo "set VITE_SUPABASE_URL and VITE_SUPABASE_ANON_KEY"; exit 1; }
	npm ci
	VITE_SUPABASE_URL=$(VITE_SUPABASE_URL) VITE_SUPABASE_ANON_KEY=$(VITE_SUPABASE_ANON_KEY) npm run build:web
	rm -rf dist/wasync-cloud && mkdir -p dist/wasync-cloud
	cd apps/cloud-worker && CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o ../../dist/wasync-cloud/wasync-cloud ./cmd/wasync-cloud
	cp -r apps/web/dist dist/wasync-cloud/web
	cp deploy/ubuntu/install.sh deploy/ubuntu/wasync-cloud.service deploy/ubuntu/wasync.env.example deploy/ubuntu/Caddyfile deploy/ubuntu/nginx.conf dist/wasync-cloud/
	tar -C dist -czf dist/wasync-cloud-linux-$(ARCH).tar.gz wasync-cloud
	@echo "dist/wasync-cloud-linux-$(ARCH).tar.gz"

clean:
	rm -rf dist $(LOCAL)/internal/webui/dist/app apps/web/dist
