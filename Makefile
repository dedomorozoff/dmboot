BINARY  := dmboot
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build release test clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

# Static binaries for release, see dist/.
release:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-amd64 .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-arm64 .

test:
	go test ./...

clean:
	rm -rf dist $(BINARY)
