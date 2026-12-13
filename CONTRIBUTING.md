# Contributing

This repository is a workshop learning project. Small, clear changes are
welcome, especially ones that make the agent loop easier to understand or
safer to run.

Before opening a pull request:

```bash
gofmt -w .
go vet ./...
go test -race -count=1 ./...
```

Please include a regression test for bug fixes. For security fixes, add a
test that shows the escape or leak is closed, using fake secrets only.

Keep the scope small: the basic agent comes first, and Harness² work should
follow the plan in `docs/HARNESS2_PLAN.md` one step at a time.
