.PHONY: install uninstall build test lint size quick nightly

# Build cali for this machine and put it on PATH (macOS, Linux, WSL, Git Bash).
install:
	sh scripts/install.sh

uninstall:
	sh scripts/install.sh --uninstall

build:
	go build -o bin/cali ./cmd/cali

test:
	go test -v ./...

lint: size
	go vet ./...
	golangci-lint run

# No code file over 1,000 lines unless it is on .baseline-long-files, which may shrink but never grow.
size:
	go run ./scripts/sizecheck .

# Before a push: file size, build, vet and lint, in seconds.
quick: size
	go build ./...
	go vet ./...
	golangci-lint run

# Nightly on main: the full suite with no cached results and the race detector.
nightly:
	go test -race -count=1 ./...
