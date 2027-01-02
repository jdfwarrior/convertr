export GOCACHE := $(CURDIR)/build/go-cache
VERSION ?= dev
.PHONY: build test check smoke package publish release
build:
	@mkdir -p dist
	go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o dist/convertr .

test:
	go test -count=1 ./...

check: test
	go vet ./...
	@test -z "$$(gofmt -l *.go)"
	@for script in scripts/*.sh; do bash -n "$$script" || exit 1; done

smoke: build
	@command -v ffmpeg >/dev/null && command -v ffprobe >/dev/null || { echo "Install FFmpeg with ffprobe to run smoke tests." >&2; exit 1; }
	./scripts/smoke.sh

package:
	./scripts/check-version.sh "$(VERSION)"
	$(MAKE) smoke
	./scripts/package.sh "$(VERSION)"

publish:
	./scripts/publish.sh

release:
	./scripts/release.sh "$(VERSION)"
