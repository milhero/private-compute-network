VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/milhero/private-compute-network/internal/version.Version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64 darwin/arm64 windows/amd64
BINARIES := pcn:./cli pcn-agent:./agent pcn-hub:./hub

.PHONY: build image test vet clean tokens texts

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
	@mkdir -p dist/windows-amd64/linux && cp dist/linux-amd64/pcn dist/linux-amd64/pcn-agent dist/windows-amd64/linux/

image: build
	docker build -f deploy/docker/Dockerfile -t pcn-hub .

test:
	go test ./...

vet:
	go vet ./...

tokens:
	go run ./apps/design/cmd/tokens

texts:
	go generate ./internal/ui

clean:
	rm -rf dist
