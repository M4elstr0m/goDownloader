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
    go build -trimpath -ldflags "-s -w -X main.version={{version}}" -o bin/godownloader ./cmd/godownloader

run *args: build
    ./bin/godl {{args}}

dev:
    go run ./cmd/godownloader

test:
    go test -race ./...

test-ui:
    go test -count=1 ./ui_test

test-e2e:
    GODL_E2E=1 go test -count=1 -v ./e2e

test-live:
    go test -tags live -count=1 -v -timeout 600s ./live

test-desktop:
    scripts/smoke-desktop.sh

shots dir="build/shots":
    GODL_SHOTS={{dir}} go test -count=1 -run Screenshots ./ui_test

ref-shots dir="build/ref":
    scripts/ref-screenshots.sh {{dir}}

lint:
    go vet ./...
    @test -z "$(gofmt -l .)" || (gofmt -l . && echo "run: just fmt" && exit 1)

fmt:
    gofmt -w .

freeze:
    chmod a-w docs/PROMPT.md

clean:
    rm -rf bin dist build

release tag mode="--dry-run":
    scripts/release.sh {{tag}} {{mode}}

i18n:
    go run ./tools/i18n
