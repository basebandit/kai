---
name: kai-kubernetes
description: Kubernetes API conventions for Kai. Use when changing code in cluster/ that reads or writes cluster objects, or editing manifests and RBAC in deploy/.
---

# Kubernetes in Kai

## Clients

`Manager.clientsForConfig` is the one place clients are built. It applies the
timeout, user agent, rate limit and guard. The guard works on HTTP method and
path, so it also covers raw manifests and arbitrary custom resources. When a
feature opens a connection some other way, check that it still passes the guard:
WebSocket upgrades are GET requests, so the method alone does not show a write.

Each kubeconfig context has its own typed client, dynamic client and REST
mapper. Take them together at the start of an operation; the active context can
change while it runs.

## Reads

- Lists are bounded. Results go into a model's context window, so use `pageOptions` (default 100) and append `moreResults`.
- Push filtering to the API server with label and field selectors.
- Retry a read only for errors that `isTransient` accepts.
- Controllers lag behind writes: status and child objects describe the previous spec until `observedGeneration` reaches `generation`. Before deciding from them, wait as `observedDeployment` does.
- `checkNamespace` tolerates Forbidden, because accounts limited to a namespace often may not read the Namespace object.

## Writes

- Raw manifests use server-side apply with field manager `kai`. A conflict is reported to the caller; `force` is the caller's choice.
- Typed updates read, modify and update inside `retryOnConflict`. Read the object afresh on each attempt.
- Delete directly and handle NotFound. A Get beforehand is a race and one more permission.
- Set `PropagationPolicy` when deleting owners such as Jobs, whose pods are otherwise orphaned.
- For several objects, report the outcome of each. A failure halfway must still show what changed.

## Errors

Classify with `apierrors.IsNotFound`, `IsConflict`, `IsForbidden` and so on.
Message text varies between resources and versions.

## Manifests in `deploy/`

- `deploy/base` stays read-only and has no access to Secrets. Anything that writes goes in `deploy/overlays/read-write`.
- List resources and verbs explicitly in roles; `*` also grants whatever is added later.
- Containers meet the `restricted` Pod Security level, which the namespace enforces.
- `replicas` stays at 1: sessions and the current context live in memory.
- Give cluster-scoped objects a name unique across `deploy/`. Setups that share one take each other's permissions away.
- Validate every setup you touched with `kubectl kustomize <dir>`, then `kubectl apply --dry-run=server` against a disposable cluster.
