# Kai

Kai is a Kubernetes MCP server in Go. An LLM calls its tools against real
clusters, so a wrong default or a misleading message has consequences.

## Layout

- `cmd/kai`: flags and wiring. Every flag is also listed in `README.md` under CLI Options.
- Root package `kai`: the MCP server (`server.go`), HTTP security, metrics, readiness, tool filters, and the interfaces and parameter types the other packages share.
- `tools`: one file per resource. Declares MCP tools, reads their arguments and calls `cluster`.
- `cluster`: Kubernetes calls and output formatting. `Manager` holds the clients for every loaded context.
- `testmocks`: mocks and fakes used by the tests of both.
- `deploy`: kustomize manifests. `deploy/base` is read-only by design.

A request flows `tools` handler → operator in `cluster` → client from `ClusterManager`.

## Checks

Run these before every commit; CI runs them too:

```sh
go vet ./...
golangci-lint run
go test -race ./...
```

The integration tests need a real API server, such as a kind cluster. Run them
after changing apply, paging or client setup. They create and delete a namespace
of their own, so point them at a disposable cluster:

```sh
KAI_TEST_KUBECONFIG=/path/to/kubeconfig go test -tags integration -run Integration ./cluster
```

## Go

- Wrap errors with `%w`. Callers classify them with `apierrors.Is…`, which needs the chain intact.
- `Manager` is shared by concurrent requests. Guard its fields with `mu` and release the lock before calling an API server.
- Pass the handler's `ctx` down, with a timeout from the constants in `cluster` where one applies.
- Log with `slog` to stderr. On the stdio transport, stdout carries the protocol.
- Tests use `testify`. Test behaviour through the public operator or handler.

More detail, including how to add a tool: `.claude/skills/kai-go/SKILL.md`.

## Dependencies

Change dependencies with the Go command, so `go.mod` and `go.sum` stay
consistent and the change can be reproduced:

```sh
go get example.com/module@v1.2.3        # add or bump
go get example.com/module@none          # remove
go get -tool example.com/cmd/x@v1.2.3   # add a development tool, run with: go tool x
go get go@1.26.12                       # change the Go version
go mod tidy                             # after any of these
go tool govulncheck ./...               # then scan
```

- `go.mod` is the only place that states a module, tool or Go version. The one copy is the `golang` image in `Dockerfile`, which has to match its `go` line.
- Bump all `k8s.io/*` modules in one `go get`; they are released together.

## Kubernetes

- Get clients from `ClusterManager`. They carry the timeout, the rate limit and the guard that enforces `--read-only` and `--namespaces`; a client built any other way bypasses all of them.
- Keep Secret values out of results and logs, including the copy in the last-applied annotation.
- When a tool reaches a new resource, add it to the role in `deploy/base/rbac.yaml`, or to the read-write overlay if it writes.

More detail, including updates, lists and server-side apply: `.claude/skills/kai-kubernetes/SKILL.md`.

## Git

- Branch from `main`, named `<type>/<short-topic>`, for example `fix/manager-locking`.
- Commit messages are one-line Conventional Commits: `fix(cluster): retry updates on conflict`. The subject is the whole message: no body and no trailers, co-author lines included.
- One logical change per commit. Tests go in the same commit as the code they cover.
- Ask before pushing, tagging, merging or force-pushing, unless the task asked for it.

## Pull requests

- One topic per PR, with a title in the same form as a commit message.
- Fill in `.github/pull_request_template.md`. Tick only what you ran, and say what you did not verify.
- `main` is protected: a review and the `lint`, `Unit Test`, `Build` and `Sonarcloud Scan` checks must pass.
- When PRs build on each other, base each on the previous branch and name that PR in the description. Merge in order with merge commits; squashing rewrites the commits the next branch contains.
- Set the milestone of the release the PR belongs to. Fixes go in a patch release, new flags or tools in a minor one, and removed or changed behaviour in a major one.

## Releases

Pushing a `vX.Y.Z` tag on `main` runs GoReleaser, which creates a draft GitHub
release. Tag once every PR in the milestone is merged and `main` is green, then
review and publish the draft.
