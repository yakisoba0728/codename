// This module exists only as a fence: npm packages under node_modules may ship
// .go files, and a nested module keeps `go build ./...`, `go vet ./...` and
// golangci-lint at the repository root from walking into web/.
module github.com/codename-dev/codename/web

go 1.27.0
