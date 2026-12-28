package cluster

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/basebandit/kai"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

// Delete removes one or more YAML/JSON manifest documents from the cluster. It
// mirrors `kubectl delete -f`: every document is resolved to its resource and
// deleted. Documents are separated by `---`.
type Delete struct {
	// Manifest is the raw YAML/JSON, optionally multiple `---` separated docs.
	Manifest string
	// Namespace optionally overrides the target namespace for namespaced objects
	// whose manifest omits metadata.namespace. Ignored for cluster-scoped kinds.
	Namespace string
}

// Run deletes every document in the manifest and returns a per-object summary.
// Failures are reported as in Apply.Run.
func (d *Delete) Run(ctx context.Context, cm kai.ClusterManager) (string, error) {
	if strings.TrimSpace(d.Manifest) == "" {
		return "", errors.New("manifest is required")
	}

	objs, err := decodeManifests(d.Manifest)
	if err != nil {
		return "", err
	}
	if len(objs) == 0 {
		return "", errors.New("no kubernetes objects found in manifest")
	}

	return forEachObject(cm, "Deleted", objs, func(dyn dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured) (string, error) {
		return d.deleteObject(ctx, dyn, mapper, obj, cm)
	})
}

// deleteObject deletes one object. A missing object is reported, not treated as
// an error, so deleting an already-gone manifest is idempotent.
func (d *Delete) deleteObject(ctx context.Context, dyn dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured, cm kai.ClusterManager) (string, error) {
	ri, label, err := resourceFor(ctx, dyn, mapper, obj, d.Namespace, cm)
	if err != nil {
		return "", err
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	err = ri.Delete(timeoutCtx, obj.GetName(), metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return label + " not found (already deleted)", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to delete %s: %w", label, err)
	}
	return label + " deleted", nil
}

// deleteEach deletes every name, even when some fail. where completes the
// message, as in "namespaces with label selector ...".
func deleteEach(names []string, where string, remove func(name string) error) (string, error) {
	var deleted []string
	var errs []error
	for _, name := range names {
		if err := remove(name); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		deleted = append(deleted, name)
	}

	switch {
	case len(deleted) == 0:
		return "", fmt.Errorf("failed to delete any %s: %w", where, errors.Join(errs...))
	case len(errs) > 0:
		return "", &partialError{
			summary: fmt.Sprintf("Deleted %d of %d %s:\n- %s\nFailed:\n%s",
				len(deleted), len(names), where, strings.Join(deleted, "\n- "), errors.Join(errs...)),
			errs: errs,
		}
	}
	return fmt.Sprintf("Deleted %d %s:\n- %s", len(deleted), where, strings.Join(deleted, "\n- ")), nil
}
