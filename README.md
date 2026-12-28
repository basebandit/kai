<p align="center">
  <img src="./docs/logo.png" alt="Kai logo" width="130">
</p>

<h1 align="center">Kai</h1>

<p align="center">Ask your AI assistant about your Kubernetes cluster, and let it help you fix things.</p>

<p align="center">
  <a href="https://github.com/basebandit/kai/releases/latest"><img src="https://img.shields.io/github/v/release/basebandit/kai" alt="Latest release"></a>
  <a href="https://github.com/basebandit/kai/actions/workflows/go.yml"><img src="https://github.com/basebandit/kai/actions/workflows/go.yml/badge.svg?branch=main" alt="Build status"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=basebandit_kai"><img src="https://sonarcloud.io/api/project_badges/measure?project=basebandit_kai&metric=alert_status" alt="Quality gate"></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/basebandit/kai" alt="License"></a>
</p>

<p align="center">
  <a href="#get-started">Get started</a> ·
  <a href="#connect-your-assistant">Connect your assistant</a> ·
  <a href="#stay-in-control">Stay in control</a> ·
  <a href="#share-kai-with-your-team">Share it</a> ·
  <a href="./CONTRIBUTING.md">Contributing</a>
</p>

Kai connects AI assistants such as Claude, ChatGPT and Codex to Kubernetes. Ask why
a pod keeps crashing, and your assistant uses Kai to look at the cluster, explain the
problem and, if you allow it, fix it.

It is one small program that speaks the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP), the standard way to
give an assistant new tools. You don't need `kubectl` to run it.

<p align="center">
  <img src="./docs/demo/rollback.gif" alt="Kai finds a failing pod and rolls its deployment back; kubectl confirms it" width="800">
</p>

<details>
<summary><b>More demos:</b> fixing a Service, and saying no</summary>

**A Service that gets no traffic.** Kai finds the wrong selector and fixes it.

<img src="./docs/demo/service.gif" alt="Kai repairs a Service that matches no pods" width="800">

**A request that goes too far.** Kai may only work in `shop`, so it refuses to touch `billing`.

<img src="./docs/demo/limits.gif" alt="Kai refuses to delete a deployment in another namespace" width="800">

</details>

## What you can do with it

- **Find out what's wrong.** Read logs, events and metrics, and get an explanation.
- **Make changes.** Create, scale, update and roll back your workloads.
- **Work with anything in your cluster.** Kai applies any YAML, custom resources included, and warns you before overwriting someone else's change.
- **Switch between clusters** in the middle of a conversation.
- **Decide how far it can go.** Make it read-only, or keep it inside certain namespaces. Its Secret tools show names, never values.

## Get started

You need a Kubernetes cluster you can already reach. A local one, such as minikube or
kind, is a good place to try Kai.

**1. Install Kai**

```sh
go install github.com/basebandit/kai/cmd/kai@latest
```

No Go? Download Kai for macOS, Linux or Windows from the
[releases page](https://github.com/basebandit/kai/releases/latest), and put it
somewhere on your `PATH`.

**2. Pick a cluster**

Kai can use every cluster in your kubeconfig. To be safe, give it a copy with just the
one you want. Replace `minikube` with a name from `kubectl config get-contexts`:

```sh
kubectl config view --minify --flatten --context minikube > ~/.kube/kai.yaml
chmod 600 ~/.kube/kai.yaml
```

**3. [Connect your assistant](#connect-your-assistant)** and ask it something:

> Which pods are failing, and why?

## Connect your assistant

These examples start Kai in read-only mode, so it can look but not touch. When you're
ready to let it make changes, remove `-read-only`.

### In your terminal

Run the line for the assistant you use:

```sh
# Claude Code
claude mcp add kai -- kai -read-only -kubeconfig ~/.kube/kai.yaml

# Codex
codex mcp add kai -- kai -read-only -kubeconfig ~/.kube/kai.yaml

# Devin CLI
devin mcp add kai -- kai -read-only -kubeconfig ~/.kube/kai.yaml

# Factory (Droid)
droid mcp add kai "kai -read-only -kubeconfig $HOME/.kube/kai.yaml"

# Hermes Agent
hermes mcp add kai --command kai --args -read-only -kubeconfig ~/.kube/kai.yaml
```

### In a desktop app or editor

Add this to your app's MCP settings file, with the full paths on your machine:

```json
{
  "mcpServers": {
    "kai": {
      "command": "/full/path/to/kai",
      "args": ["-read-only", "-kubeconfig", "/full/path/to/kai.yaml"]
    }
  }
}
```

| App | Settings file |
| --- | --- |
| Claude Desktop | Settings → Developer → Edit Config |
| Cursor | `~/.cursor/mcp.json` |
| Continue | `.continue/mcpServers/mcp.json` in your workspace |

### On the web

ChatGPT and Devin run in the cloud, so they can't start a program on your computer.

<details>
<summary><b>ChatGPT</b></summary>

<br>

OpenAI's [Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)
lets ChatGPT reach Kai without opening your machine to the internet.

1. Create a tunnel in your [OpenAI settings](https://platform.openai.com/settings/organization/tunnels), and install `tunnel-client` from there.
2. Start it with your own API key and tunnel ID, and leave it running:

   ```sh
   export CONTROL_PLANE_API_KEY="sk-..."
   tunnel-client init --sample sample_mcp_stdio_local --profile kai \
     --tunnel-id tunnel_... \
     --mcp-command "kai -read-only -kubeconfig $HOME/.kube/kai.yaml"
   tunnel-client run --profile kai
   ```

3. In [ChatGPT Plugins](https://chatgpt.com/plugins), choose **+**, then **Add custom MCP server**. Select **Tunnel** and **No authentication**.

Anyone who can use the tunnel can use Kai, so share it with care.

</details>

<details>
<summary><b>Devin</b></summary>

<br>

1. [Run Kai as a server](#share-kai-with-your-team) with a token, at an HTTPS address that Devin can reach.
2. In Devin, open [Customize → MCPs](https://app.devin.ai/customize?tab=mcps), choose **+**, then **New MCP**.
3. Select **HTTP** and enter your address, ending in `/mcp`. Under **Authorization header**, enter `Bearer <your token>`.

</details>

Using something else? Any app that supports MCP can run Kai. Look for "MCP servers" in
its settings.

## Stay in control

Your assistant decides which tools to use, so give Kai only the access it needs:

| To do this | Start Kai with |
| --- | --- |
| Look, but never change anything | `-read-only` |
| Stay inside certain namespaces | `-namespaces=team-a,team-b` |
| Turn off specific tools | `-disable-tools=drain_node,delete_namespace` |
| Use fewer tokens | `-read-only`, or `-enable-tools=` with just the tools you need |

Kai checks the first two on every request it sends to Kubernetes. They work alongside your cluster's own permissions (RBAC) and don't replace them.

Run `kai -help` to see every option.

## Share Kai with your team

### As a server

Kai can also run as a web server that several people or apps connect to. Protect it with
a token:

```sh
export KAI_AUTH_TOKEN="$(openssl rand -hex 32)"
kai -transport=streamable-http -sse-addr=127.0.0.1:8080
```

Apps connect to `http://127.0.0.1:8080/mcp` and send the header
`Authorization: Bearer <your token>`.

> [!WARNING]
> Without a token, anyone who can reach Kai can do whatever Kai can do. If it's
> reachable from other machines, use HTTPS too: set `-tls-cert` and `-tls-key`, or put
> it behind a proxy.

### Inside your cluster

This sets Kai up as read-only, with a token and limited permissions:

```sh
kubectl create namespace kai
kubectl -n kai create secret generic kai-auth --from-literal=token="$(openssl rand -hex 32)"
kubectl apply -k "https://github.com/basebandit/kai/deploy/base?ref=v1.3.1"
```

Only namespaces you label can connect, at `http://kai.kai:8080/mcp`:

```sh
kubectl label namespace <your-namespace> kai.basebandit.github.io/client=true
```

To let Kai make changes, use [`deploy/overlays/read-write`](./deploy/overlays/read-write)
instead.

Using [kagent](https://kagent.dev)? Once its kmcp controller is installed, apply
[this example](./deploy/kagent/kai.example.yaml). It's read-only but has no token, so
don't expose it outside the cluster.

## Get involved

Found a bug or have an idea? [Open an issue](https://github.com/basebandit/kai/issues/new/choose).
If you'd like to contribute code, the [contributing guide](./CONTRIBUTING.md) shows you
how to start.

Kai is free to use under the [MIT License](./LICENSE).
