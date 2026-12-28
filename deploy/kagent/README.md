# Kai with kagent

Two ways to give your [kagent](https://kagent.dev) agents read-only access to the cluster:

| | [`basic`](./basic) | [`production`](./production) |
|---|---|---|
| Good for | Trying Kai out | Shared and production clusters |
| Who can connect | Anyone who can reach the Service | Only labelled namespaces, with a token |
| Connection | HTTP | HTTPS |
| Kai runs | In the `kagent` namespace, managed by kagent | In its own `kai` namespace |

Both expect kagent to run in the `kagent` namespace. Use one or the other: both
register as `kai`.

## Basic

```sh
kubectl apply -f https://raw.githubusercontent.com/basebandit/kai/v1.4.1/deploy/kagent/basic/kai.yaml
```

## Production

Create a token and a certificate, and store them for both sides:

```sh
TOKEN="$(openssl rand -hex 32)"
openssl req -x509 -newkey rsa:2048 -nodes -days 365 \
  -subj "/CN=kai.kai" -addext "subjectAltName=DNS:kai.kai" -keyout kai.key -out kai.crt

kubectl create namespace kai
kubectl -n kai create secret generic kai-auth --from-literal=token="$TOKEN"
kubectl -n kai create secret tls kai-tls --cert=kai.crt --key=kai.key
kubectl -n kagent create secret generic kai-auth \
  --from-literal=authorization="Bearer $TOKEN" --from-file=ca.crt=kai.crt
rm kai.key
```

Let the `kagent` namespace connect, then install Kai:

```sh
kubectl label namespace kagent kai.basebandit.github.io/client=true
kubectl apply -k "https://github.com/basebandit/kai/deploy/kagent/production?ref=v1.4.1"
```

Check that kagent accepted it. `ACCEPTED` can show `False` for a minute or two, until
kagent tries again after Kai has started:

```sh
kubectl -n kagent get remotemcpservers.kagent.dev kai
```

The network policy needs a network plugin that enforces it, such as Calico or Cilium.

The certificate lasts a year. To renew it, or to use one from cert-manager, update both
Secrets and run `kubectl -n kai rollout restart deployment kai`: Kai reads it at startup.

> [!NOTE]
> Tested with kagent 0.10.7. We haven't run Kai with kagent 1.x, which uses another API
> version for this resource and can't trust a certificate you made yourself.
