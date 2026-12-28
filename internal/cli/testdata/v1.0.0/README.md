# The v1.0.0 state corpus

What a build labelled 1.0.0 wrote, kept so that every pull request reads it back
with the current build (`TestV010StateCorpus` in
`internal/cli/v010_state_corpus_integration_test.go`). It holds the index card
in format 2, which lists every service the Compose file declares beside the
routed ones; `v0.1.0/` holds the card in format 1. Everything else is what
`v0.1.0/` holds, written by the newer build.

Nothing here is edited by hand: `internal/cli/testdata/regenerate-corpus.sh` makes
it, with the build's own binary, against the shell fake Docker:

```sh
go build -o "$PWD/treerig-next" -ldflags "-X github.com/sofired/treerig/internal/brand.Version=1.0.0" ./cmd/treerig
internal/cli/testdata/regenerate-corpus.sh --binary "$PWD/treerig-next" --version 1.0.0
```

After 1.0.0 is tagged, whoever cuts the release runs the same command on the
release binary, by hand, to replace this directory with what the release wrote.
`v0.1.0/README.md` says what each file is and what the script scrubs.
