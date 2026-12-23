# The last version tag, such as v0.3.0, without its v; after it also the commits since.
VERSION ?= $(patsubst v%,%,$(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev))
LDFLAGS := -s -w -X github.com/milhero/private-compute-network/internal/version.Version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64 darwin/arm64 windows/amd64
BINARIES := pcn:./cli pcn-agent:./agent pcn-hub:./hub

.PHONY: build test vet clean tokens

build:
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=""; [ "$$os" = windows ] && ext=".exe"; \
		for b in $(BINARIES); do \
			name=$${b%%:*}; pkg=$${b#*:}; \
			[ "$$name" = pcn-hub ] && [ "$$os" != linux ] && continue; \
			echo "build $$name $$os/$$arch"; \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" \
				-o dist/$$os-$$arch/$$name$$ext $$pkg || exit 1; \
		done; \
	done

test:
	go test ./...

vet:
	go vet ./...

tokens:
	go run ./apps/design/cmd/tokens

clean:
	rm -rf dist
