# Contributing to Kai

Bug fixes, new Kubernetes features and documentation are all welcome. By taking
part you agree to the [Code of Conduct](./CODE_OF_CONDUCT.md).

## Before you start

- **Bugs and ideas:** search the [open issues](https://github.com/basebandit/kai/issues) first, then use an issue form. Remove tokens, Secret values and private host names from logs.
- **Security problems:** report them privately, as [SECURITY.md](./SECURITY.md) describes.
- **New tools, flags or changed behaviour:** agree on the approach in an issue before you write code. Small fixes can go straight to a pull request.
- **Something to work on:** look for the `good first issue` and `help wanted` labels, and comment on the issue so nobody else starts on it.

## Set up

You need the Go version from `go.mod` and [golangci-lint](https://golangci-lint.run) v2.

```sh
git clone https://github.com/YOUR_USERNAME/kai.git
cd kai
go build ./... && go test ./...
```

Unit tests use fake clients and need no cluster. To try a change by hand, run it
against a disposable cluster such as [kind](https://kind.sigs.k8s.io):

```sh
go run ./cmd/kai -transport=streamable-http -sse-addr=127.0.0.1:8080 -read-only
npx @modelcontextprotocol/inspector   # connect to http://127.0.0.1:8080/mcp
```

Kai acts with the permissions of your kubeconfig. Leave out `-read-only` only
when you mean to change that cluster.

## Make the change

[AGENTS.md](./AGENTS.md) holds the conventions for code, tests, dependencies, Git
and pull requests, along with the checks to run before you commit. They apply to
people and coding agents alike. To add a tool, follow the steps in
[kai-go](./.claude/skills/kai-go/SKILL.md).

## Open a pull request

- Fill in the template. Reviewers look for proof that the change works, and for what could break.
- CI has to pass, including SonarCloud's quality gate: at least 80% of new code covered by tests.
- Link the issue it resolves.

Using AI tools is fine. You answer for the result: read it, test it and be able
to explain it in review.
