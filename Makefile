# The last version tag, such as v0.3.0, without its v; after it also the commits since.
VERSION ?= $(patsubst v%,%,$(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev))
LDFLAGS := -s -w -X github.com/milhero/private-compute-network/internal/version.Version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64 darwin/arm64 windows/amd64
BINARIES := pcn:./cli pcn-agent:./agent pcn-hub:./hub

.PHONY: build image test vet clean tokens icons texts

build:
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=""; [ "$$os" = windows ] && ext=".exe"; \
		for b in $(BINARIES); do \
			name=$${b%%:*}; pkg=$${b#*:}; \
			echo "build $$name $$os/$$arch"; \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" \
				-o dist/$$os-$$arch/$$name$$ext $$pkg || exit 1; \
		done; \
	done
	@# On Windows the agent runs inside of WSL.
	@for a in $(patsubst windows/%,%,$(filter windows/%,$(PLATFORMS))); do \
		mkdir -p dist/windows-$$a/linux && cp dist/linux-$$a/pcn dist/linux-$$a/pcn-agent dist/windows-$$a/linux/ || exit 1; \
	done

image: build
	docker build -f deploy/docker/Dockerfile -t pcn-hub .

test:
	go test ./...

vet:
	go vet ./...

tokens:
	go run ./apps/design/cmd/tokens

# Draws the icons from the logo in apps/design/icons and the colors in tokens.json.
icons:
	go run ./apps/design/cmd/icons

texts:
	go generate ./internal/ui

clean:
	rm -rf dist
