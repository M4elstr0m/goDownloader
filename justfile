set shell := ["bash", "-euo", "pipefail", "-c"]

go_version := "1.27.4"
just_version := "1.58.0"
wails_version := "v3.0.0-beta.29"
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`

default:
    @just --list

check-tools:
    @test "$(go env GOVERSION | sed 's/-.*//')" = "go{{go_version}}" || echo "warning: go {{go_version}} expected, found $(go env GOVERSION)"
    @test "$(just --version)" = "just {{just_version}}" || echo "warning: just {{just_version}} expected"

build:
    mkdir -p bin
    go build -trimpath -ldflags "-s -w -X main.version={{version}}" -o bin/godl ./cmd/godl

run *args: build
    ./bin/godl {{args}}

dev:
    @echo "UI shell not implemented yet, see docs/progress.md"
    @exit 1

test:
    go test -race ./...

lint:
    go vet ./...
    @test -z "$(gofmt -l .)" || (gofmt -l . && echo "run: just fmt" && exit 1)

fmt:
    gofmt -w .

clean:
    rm -rf bin dist build

release version *flags:
    @echo "release not implemented yet, see docs/release.md"
    @exit 1
