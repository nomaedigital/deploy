# Contributing

Issues and pull requests are welcome. Keep discovery read-only, keep deployment commands explicit, and avoid fixtures containing real account IDs, project IDs, credentials, or private repository names.

Before opening a pull request, run:

```sh
gofmt -w cmd internal
go test ./...
go vet ./...
```

Changes to configuration or safety behavior should include tests and a changelog entry. Releases use semantic versions and signed tags.
