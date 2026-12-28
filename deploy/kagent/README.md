# Kai with kagent

Two ways to give your [kagent](https://kagent.dev) agents read-only access to the cluster:

| | [`basic`](./basic) | [`production`](./production) |
|---|---|---|
| Good for | Trying Kai out | Shared and production clusters |
| Who can connect | Anyone who can reach the Service | Only labelled namespaces, with a token |
| Kai runs | In the `kagent` namespace, managed by kagent | In its own `kai` namespace |

Both expect kagent to run in the `kagent` namespace. Use one or the other: both
register as `kai`.

## Basic

```sh
kubectl apply -f https://raw.githubusercontent.com/basebandit/kai/v1.3.1/deploy/kagent/basic/kai.yaml
```

## Production

Create one token and store it for both sides:

```sh
TOKEN="$(openssl rand -hex 32)"
kubectl create namespace kai
kubectl -n kai create secret generic kai-auth --from-literal=token="$TOKEN"
kubectl -n kagent create secret generic kai-auth --from-literal=authorization="Bearer $TOKEN"
```

Let the `kagent` namespace connect, then install Kai:

```sh
kubectl label namespace kagent kai.basebandit.github.io/client=true
kubectl apply -k "https://github.com/basebandit/kai/deploy/kagent/production?ref=v1.3.1"
```

Check that kagent accepted it. `ACCEPTED` can show `False` for a minute or two, until
kagent tries again after Kai has started:

```sh
kubectl -n kagent get remotemcpservers.kagent.dev kai
```

The network policy needs a network plugin that enforces it, such as Calico or Cilium.

> [!NOTE]
> Tested with kagent 0.10.7. On kagent 1.x, download the folder and change `apiVersion`
> in `remote-mcp-server.yaml` to `api.kagent.dev/v1alpha3`. The 1.x API accepts the same
> fields, but we haven't run Kai with 1.x yet.
