package cluster

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

// WithReadOnly makes every client refuse requests that could change the
// cluster.
func WithReadOnly(readOnly bool) Option {
	return func(cm *Manager) {
		cm.guard.readOnly = readOnly
	}
}

// WithNamespaces limits every client to the given namespaces. Cluster-scoped
// resources and queries across all namespaces are refused, since neither can be
// confined to the list. The first namespace becomes the current one when
// "default" is not listed.
func WithNamespaces(namespaces ...string) Option {
	return func(cm *Manager) {
		cm.guard.namespaces = namespaces
		if len(namespaces) > 0 && !slices.Contains(namespaces, cm.currentNamespace) {
			cm.currentNamespace = namespaces[0]
		}
	}
}

// guard enforces access limits on API requests. It sits in the HTTP transport,
// below every tool, so raw manifests and arbitrary custom resource paths are
// held to the same limits as the typed tools.
type guard struct {
	readOnly   bool
	namespaces []string
}

func (g guard) wrap(config *rest.Config) {
	if !g.readOnly && len(g.namespaces) == 0 {
		return
	}
	config.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return guardedTransport{guard: g, next: next}
	})
}

type guardedTransport struct {
	guard guard
	next  http.RoundTripper
}

func (t guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if reason := t.guard.deny(req.Method, req.URL.Path); reason != "" {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return forbidden(req, reason)
	}
	return t.next.RoundTrip(req)
}

// deny returns why a request is refused, or "" when it is allowed.
func (g guard) deny(method, path string) string {
	reads := method == http.MethodGet || method == http.MethodHead
	if g.readOnly && (!reads || opensConnection(path)) {
		return "kai is running in read-only mode"
	}
	if len(g.namespaces) == 0 {
		return ""
	}

	// Only the path below the API root matters; a server URL may carry a prefix.
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if slices.Contains(segments, "..") || slices.Contains(segments, ".") {
		return "path is not allowed"
	}
	resource := resourceSegments(segments)
	if len(resource) == 0 {
		return ""
	}
	if resource[0] != "namespaces" || len(resource) < 2 {
		return "only namespaced access is allowed: kai is limited to namespaces " + strings.Join(g.namespaces, ", ")
	}
	if !slices.Contains(g.namespaces, resource[1]) {
		return fmt.Sprintf("namespace %q is not allowed: kai is limited to namespaces %s",
			resource[1], strings.Join(g.namespaces, ", "))
	}
	if len(resource) == 2 && !reads {
		return "changing a namespace itself is not allowed while kai is limited to a namespace list"
	}
	return ""
}

// resourceSegments returns what follows /api/<version> or
// /apis/<group>/<version>. It is empty for discovery and for non-resource
// endpoints such as /version, which expose no objects.
func resourceSegments(segments []string) []string {
	root := slices.IndexFunc(segments, func(s string) bool { return s == "api" || s == "apis" })
	if root < 0 {
		return nil
	}
	start := root + 2
	if segments[root] == "apis" {
		start = root + 3
	}
	return segments[min(start, len(segments)):]
}

// opensConnection reports whether path is a subresource that reaches into a pod,
// node or service. WebSocket clients open these with GET, yet they can run
// commands or send any request.
func opensConnection(path string) bool {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i, s := range segments {
		switch s {
		case "exec", "attach", "portforward", "proxy":
			// <resource>/<name>/<subresource>; elsewhere it is an object's name.
			if i >= 2 && slices.Contains([]string{"pods", "nodes", "services"}, segments[i-2]) {
				return true
			}
		}
	}
	return false
}

// forbidden answers a request the way the API server would, so callers handle
// it as an ordinary Forbidden error.
func forbidden(req *http.Request, reason string) (*http.Response, error) {
	body, err := json.Marshal(metav1.Status{
		TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
		Status:   metav1.StatusFailure,
		Message:  reason,
		Reason:   metav1.StatusReasonForbidden,
		Code:     http.StatusForbidden,
	})
	if err != nil {
		return nil, err
	}
	return &http.Response{
		Status:        "403 Forbidden",
		StatusCode:    http.StatusForbidden,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}, nil
}
