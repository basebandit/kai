# Kai

Kubernetes MCP server in Go. `tools/` declares MCP tools and calls `cluster/`,
which talks to Kubernetes.

## Constraints

- Get Kubernetes clients from `ClusterManager`. They carry the guard behind `--read-only` and `--namespaces`; a client built elsewhere bypasses it.
- `Manager` is shared by concurrent requests. Hold its lock for state only, never across an API call.
- Keep Secret values out of tool results and logs.
- Log with `slog` to stderr. On the stdio transport, stdout carries the protocol.
- A tool failure returns `mcp.NewToolResultError(msg), nil`, so the model can tell it from success.
- `deploy/base` stays read-only.

Before changing these areas, read the matching skill:

- MCP tools, server flags or tests: `.claude/skills/kai-go/SKILL.md`
- `cluster/` or `deploy/`: `.claude/skills/kai-kubernetes/SKILL.md`

## Tests

Existing tests are the guard rail: when one fails, fix the code. Change an
assertion only when the PR changes that behaviour on purpose, and say so in the
PR. A refactor passes the same tests before and after.

## Commands

```sh
go vet ./... && golangci-lint run && go test -race ./...   # before every commit

# Real API server; use a disposable cluster. For apply, paging and client changes.
KAI_TEST_KUBECONFIG=<path> go test -tags integration -run Integration ./cluster
```

Change dependencies with the Go command instead of editing versions by hand:

```sh
go get <module>@<version>         # add or bump; @none removes
go get -tool <package>@<version>  # development tool, run with `go tool`
go mod tidy && go tool govulncheck ./...
```

Bump all `k8s.io/*` modules together. When the Go version changes, update the image in `Dockerfile` to match.

## Git and pull requests

- Branches: `<type>/<topic>`, such as `fix/manager-locking`.
- Commits: one-line Conventional Commits, such as `fix(cluster): retry updates on conflict`. No body and no `Co-authored-by`.
- One topic per PR, with its tests. Mention unrelated problems instead of fixing them.
- Fill in the PR template, tick only what you ran, and set the milestone of the release it belongs to.
- Merge stacked PRs in order with merge commits; squashing breaks the branches above.
- Pushing a `v*` tag publishes a release, so tag only when asked, on a green `main` that passed the release test below. Use an annotated tag: its body becomes the highlights in the release notes.
- Before a major version, push `vX.0.0-rc.1` and test that prerelease first.
- Release test: build with `goreleaser release --snapshot --clean --skip=sign,sbom,publish`, then on a disposable cluster exercise the changed tools with the binary and run the built image under `deploy/base`. Passed when the pod is ready and answers an MCP call with the token.
