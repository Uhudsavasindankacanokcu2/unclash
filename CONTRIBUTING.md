# Contributing

Keep `unclash` zero-dependency (Go standard library only). Before opening a pull request:

```sh
gofmt -l .
go vet ./...
go test -race ./...
go run ./cmd/unclash selftest
```
