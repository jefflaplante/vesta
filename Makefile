.PHONY: build test clean install uninstall lint fmt vet

BINARY := vesta
GO := go

PREFIX := $(HOME)/.local
BINDIR := $(PREFIX)/bin

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
DATE    ?= $(shell date -u +%Y-%m-%d)
LDFLAGS := -s -w -X github.com/jefflaplante/vesta/cmd.Version=$(VERSION) \
                 -X github.com/jefflaplante/vesta/cmd.Commit=$(COMMIT) \
                 -X github.com/jefflaplante/vesta/cmd.BuildDate=$(DATE)

build:
	$(GO) mod verify
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) .

test:
	CGO_ENABLED=0 $(GO) test ./...

test-v:
	CGO_ENABLED=0 $(GO) test -v ./...

clean:
	rm -f $(BINARY)
	$(GO) clean

# Build and install to $(BINDIR), ~/.local/bin unless PREFIX or BINDIR says
# otherwise, the same as bujo, fuel, reps, vitals and spot.
install: build
	install -d $(BINDIR)
	install -m 755 $(BINARY) $(BINDIR)/$(BINARY)
	@echo "Installed $(BINARY) to $(BINDIR)/$(BINARY)"

# Remove the installed binary (config and state are left alone).
uninstall:
	rm -f $(BINDIR)/$(BINARY)

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

lint: fmt vet

all: clean build test
