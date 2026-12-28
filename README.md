<p align="center">
  <img src="./docs/logo.png" alt="Kai logo" width="130">
</p>

<h1 align="center">Kai</h1>

<p align="center">Manage Kubernetes from any MCP client, in plain language.</p>

<p align="center">
  <a href="https://github.com/basebandit/kai/releases/latest"><img src="https://img.shields.io/github/v/release/basebandit/kai" alt="Latest release"></a>
  <a href="https://github.com/basebandit/kai/actions/workflows/go.yml"><img src="https://github.com/basebandit/kai/actions/workflows/go.yml/badge.svg?branch=main" alt="Build status"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=basebandit_kai"><img src="https://sonarcloud.io/api/project_badges/measure?project=basebandit_kai&metric=alert_status" alt="Quality gate"></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/basebandit/kai" alt="License"></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#limit-what-kai-can-do">Limits</a> ·
  <a href="#serve-it-over-http">HTTP</a> ·
  <a href="#run-it-in-a-cluster">In a cluster</a> ·
  <a href="./CONTRIBUTING.md">Contributing</a>
</p>

Kai is a [Model Context Protocol](https://modelcontextprotocol.io) server for
Kubernetes. It is a single Go binary that talks to the Kubernetes API directly,
so it does not need `kubectl`. Run it on your machine for a local cluster, or
inside a cluster for a team.

<p align="center">
  <img src="./docs/demo/rollback.gif" alt="Kai finds a failing pod and rolls its deployment back; kubectl confirms it" width="800">
</p>

<details>
<summary><b>More demos:</b> repair a Service, stay inside a namespace</summary>

**A Service without traffic.** Kai finds the wrong selector and fixes it.

<img src="./docs/demo/service.gif" alt="Kai repairs a Service that matches no pods" width="800">

**A request outside the limits.** With `-namespaces=shop`, Kai refuses to touch `billing`.

<img src="./docs/demo/limits.gif" alt="Kai refuses to delete a deployment in another namespace" width="800">

</details>

## Features

- **Everyday operations:** inspect, create, scale, update and roll back workloads, read logs, events and metrics, and forward ports.
- **Any resource:** apply or delete YAML of any kind, including custom resources. Server-side apply reports conflicts instead of overwriting other tools' changes.
- **Many clusters:** use every context in your kubeconfig and switch between them in the conversation.
- **Safe to hand to a model:** read-only mode, namespace limits and a choice of tools. Secret tools show keys, never values.
- **Runs anywhere:** over stdio on your machine, or over HTTP in a cluster, with token authentication, TLS and Prometheus metrics.

## Quick start

### 1. Install

```sh
go install github.com/basebandit/kai/cmd/kai@latest
```

Without Go, on macOS or Linux:

```sh
VERSION=1.3.1
curl -fsSL "https://github.com/basebandit/kai/releases/download/v${VERSION}/kai_${VERSION}_$(uname -s)_$(uname -m | sed s/aarch64/arm64/).tar.gz" | tar xz kai
sudo install kai /usr/local/bin/
```

Windows builds and checksums are on the [releases page](https://github.com/basebandit/kai/releases).

### 2. Choose the cluster

Kai starts on the current context of your kubeconfig, but it can switch to every
context in it. To keep it on one local cluster (kind, minikube, k3d, …), give it a
kubeconfig that holds nothing else:

```sh
kubectl config view --minify --flatten --context minikube > ~/.kube/kai.yaml
chmod 600 ~/.kube/kai.yaml
```

### 3. Connect your client

The client starts Kai and talks to it over stdio. Remove `-read-only` once you want
Kai to make changes.

**Claude Code**

```sh
claude mcp add kai -- kai -read-only -kubeconfig ~/.kube/kai.yaml
```

**Claude Desktop, Cursor, Continue**

```json
{
  "mcpServers": {
    "kai": {
      "command": "/absolute/path/to/kai",
      "args": ["-read-only", "-kubeconfig", "/absolute/path/to/kai.yaml"]
    }
  }
}
```

| Client | File |
| --- | --- |
| Claude Desktop | `claude_desktop_config.json`, in `~/Library/Application Support/Claude/` or `%APPDATA%\Claude\` |
| Cursor | `~/.cursor/mcp.json` |
| Continue | `.continue/mcpServers/mcp.json` in your workspace |

Then ask, for example:

- "Which pods are failing, and why?"
- "Scale the web deployment to 3 replicas."
- "Roll back the last change to the api deployment."

## Limit what Kai can do

A model decides which tools to call, so give Kai only the access it needs:

```sh
kai -read-only                                   # look, never change
kai -namespaces=team-a,team-b                    # stay inside these namespaces
kai -disable-tools=drain_node,delete_namespace   # drop specific tools
```

`-read-only` and `-namespaces` apply to every Kubernetes request, including raw
YAML and custom resources. A namespace limit also refuses cluster-scoped resources. Use these flags together with RBAC, not instead of it.

`kai -help` lists every flag.

## Serve it over HTTP

```sh
export KAI_AUTH_TOKEN="$(openssl rand -hex 32)"
kai -transport=streamable-http -sse-addr=127.0.0.1:8080
```

Clients connect to `http://127.0.0.1:8080/mcp` and send `Authorization: Bearer <token>`.

> [!WARNING]
> Without a token, anyone who can reach this address acts with Kai's permissions.
> Off your own machine, also use TLS: `-tls-cert` and `-tls-key`, or a proxy.

- **Web clients:** only pages on `localhost` may connect. List others in `-allowed-origins`.
- **Operations:** `/healthz`, `/readyz` and Prometheus `/metrics`, which `-metrics-addr` moves to its own address.
- **Older clients:** `-transport=sse-legacy` serves the deprecated SSE transport on `/sse`.

## Run it in a cluster

Signed images for amd64 and arm64 are on `ghcr.io/basebandit/kai` and, on Docker
Hub, `cyclon/kai`. [`deploy/base`](./deploy/base) runs Kai read-only, with a token,
scoped RBAC and a NetworkPolicy:

```sh
kubectl create namespace kai
kubectl -n kai create secret generic kai-auth --from-literal=token="$(openssl rand -hex 32)"
kubectl apply -k "https://github.com/basebandit/kai/deploy/base?ref=v1.3.1"
kubectl label namespace <client-namespace> kai.basebandit.github.io/client=true
```

Clients in the labelled namespace connect to `http://kai.kai:8080/mcp`. To let Kai
change workloads, apply `deploy/overlays/read-write` instead. For
[kagent](https://kagent.dev), start from the
[example](./deploy/kagent/kai.example.yaml).

## Contributing

Bug reports, ideas and pull requests are welcome. Start with the
[contributing guide](./CONTRIBUTING.md).

## License

[MIT](./LICENSE)
