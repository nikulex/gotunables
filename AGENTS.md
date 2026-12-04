# Project

- Go library of runtime settings; every directory with a `go.mod` is a module of its own.
- Doc comments of the public API stay and are kept up to date.
- `webui/index.html` is the page of tuneboard: do not edit it, change `//go:generate go run fetch.go vX.Y.Z` and run it.
- Check with `go build ./... && go vet ./... && go test ./...` in each changed module.
- Releases are tags (`webui/vX.Y.Z` for the page module).

# Rules

- Code is self-documenting. Add a comment only when the code really cannot be understood without it: short, why and how, no AI slop. `TODO` and the ones a tool reads are fine. Never delete commented-out code or comments that are already there.
- Keep changes simple; follow the existing code and UI style. No invented help text in UIs, no "·" as a separator, use "|".
- Show the commit message before committing, ask before every push.
- Never read `.env` files.
- Go: check every error.
