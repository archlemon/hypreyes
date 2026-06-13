BINARY   := hypreyes
PREFIX   ?= $(HOME)/.local
BINDIR   := $(PREFIX)/bin
VERSION  := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS  := -ldflags "-X main.version=$(VERSION)"

.PHONY: all build test vet lint clean install uninstall help

all: build

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

build: ## Build the binary
	go build $(LDFLAGS) -o $(BINARY) .

test: ## Run tests
	go test ./...

vet: ## Run go vet
	go vet ./...

lint: vet ## Run vet + staticcheck
	@command -v staticcheck >/dev/null 2>&1 && staticcheck ./... || echo "staticcheck not installed, skipping"

clean: ## Remove built binary
	rm -f $(BINARY)

install: build ## Install to $(PREFIX)/bin
	install -Dm755 $(BINARY) $(BINDIR)/$(BINARY)

uninstall: ## Remove from $(PREFIX)/bin
	rm -f $(BINDIR)/$(BINARY)
