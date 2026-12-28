---
name: kai-go
description: Go conventions for Kai. Use when adding or changing an MCP tool, a server flag, or Go tests in this repository.
---

# Go in Kai

## Add a tool

1. **Operator** in `cluster/<resource>.go`: a struct with the identifying fields and a method that takes `(ctx, cm kai.ClusterManager)` and returns `(string, error)`. Read-modify-write goes through `retryOnConflict`; lists go through `pageOptions` and `moreResults`.
2. **Handler** in `tools/<resource>.go`: read arguments with a checked type assertion (`v, ok := args["x"].(string)`), call the operator, wrap the result.
3. **Declaration** in the `Register…Tools` function, with one annotation helper from `tools/annotations.go`. The annotation is functional: `--read-only` registers only tools marked read-only.
4. **Registration** of a new `Register…Tools` function in `registerAllTools` in `cmd/kai/main.go`.
5. **RBAC** in `deploy/`, and "What you can do with it" in `README.md` when the tool adds a new capability.

Done when the operator and the handler each have a test for success and for
failure, and the checks in `AGENTS.md` pass.

## Results

- A failure returns `mcp.NewToolResultError(msg), nil`. `isError` is how the model knows to change course, and it drives the `status` metric label. A non-nil Go error is for a broken server, not a failed call.
- "Nothing found" is a normal text result.
- Error text is read by a model: name the object and the namespace, and the next step when there is one ("set force to take over these fields").
- Tool and parameter descriptions are the model's only documentation, and every session pays for them in tokens. State defaults, side effects, and whether a value replaces or merges; leave out what the name already says.

## Server flags

A flag becomes a `ServerOption` (root package) or an `Option` (`cluster`), so
that library users get it too. `main` only parses and wires. `kai -help` is the
full flag list; `README.md` covers only the flags most users need. Secrets also
get an environment variable, because flags show in the process list.

`Dockerfile` copies directories by name. A new top-level package needs a `COPY`
line, or the image build fails while `go build` passes.

## Tests

- Kubernetes calls: `fake.NewClientset(objects...)`, returned by `testmocks.NewMockClusterManager()`. Inject API errors with `PrependReactor` and the constructors in `apierrors`; a plain `errors.New("not found")` does not behave like the API server's error.
- Server-side apply: `testmocks.NewDynamicClient`. client-go's own fake returns NotFound for absent objects.
- Fakes do not implement field ownership or paging, and drop patch options. Check the request with `httptest`, or the behaviour in `cluster/integration_test.go`.
- Fakes run no controllers, so status and child objects never lag. Simulate the delay with `PrependReactor`, as in `rollback_observed_test.go`.
- HTTP endpoints: `startServer` and `call` in the root package.
- Concurrency: run many goroutines against one `Manager` under `-race`, as in `manager_concurrency_test.go`.
