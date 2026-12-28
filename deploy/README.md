# Run Kai in your cluster

Pick the setup that fits:

| Setup | What you get |
|---|---|
| [`base`](./base) | Read-only, with a token and a network policy. **Start here.** |
| [`overlays/read-write`](./overlays/read-write) | The base, plus permission to change workloads |
| [`kagent/basic`](./kagent) | Kai managed by kagent, without a token, for trying it out |
| [`kagent/production`](./kagent) | The base, connected to your kagent agents |

None of these roles lets Kai read Secrets.

For the commands, see [Inside your cluster](../README.md#inside-your-cluster) in the main
README, or the [kagent guide](./kagent) if you use kagent.

> [!WARNING]
> With `read-write`, anyone who has the token can run any container in any namespace, and
> a container can mount the Secrets there.
