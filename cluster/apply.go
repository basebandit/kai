package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/basebandit/kai"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
)

// fieldManager identifies Kai as the owner of the fields it applies.
const fieldManager = "kai"

// Apply applies one or more YAML/JSON manifest documents to the cluster. It
// mirrors `kubectl apply --server-side -f`: absent objects are created, and on
// existing ones only the fields in the manifest change. Documents are separated
// by `---`.
type Apply struct {
	// Manifest is the raw YAML/JSON, optionally multiple `---` separated docs.
	Manifest string

	// Namespace optionally overrides the target namespace for namespaced objects
	// whose manifest omits metadata.namespace. Ignored for cluster-scoped kinds.
	Namespace string

	// Force takes ownership of fields that another manager holds with a
	// different value, instead of failing with a conflict.
	Force bool
}

// Run applies every document in the manifest and returns a per-object summary.
// One failing object does not stop the rest; the error then carries the summary,
// so the caller can see what did change.
func (a *Apply) Run(ctx context.Context, cm kai.ClusterManager) (string, error) {
	if strings.TrimSpace(a.Manifest) == "" {
		return "", errors.New("manifest is required")
	}

	objs, err := decodeManifests(a.Manifest)
	if err != nil {
		return "", err
	}

	if len(objs) == 0 {
		return "", errors.New("no kubernetes objects found in manifest")
	}

	return forEachObject(cm, "Applied", objs, func(dyn dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured) (string, error) {
		return a.applyObject(ctx, dyn, mapper, obj, cm)
	})
}

// forEachObject runs do on every object and summarizes the outcome of each.
func forEachObject(
	cm kai.ClusterManager,
	verb string,
	objs []*unstructured.Unstructured,
	do func(dynamic.Interface, meta.RESTMapper, *unstructured.Unstructured) (string, error),
) (string, error) {
	dyn, err := cm.GetCurrentDynamicClient()
	if err != nil {
		return "", fmt.Errorf("error getting dynamic client: %w", err)
	}
	mapper, err := cm.GetCurrentRESTMapper()
	if err != nil {
		return "", fmt.Errorf("error getting REST mapper: %w", err)
	}

	var sb strings.Builder
	var errs []error
	for _, obj := range objs {
		line, err := do(dyn, mapper, obj)
		if err != nil {
			errs = append(errs, err)
			line = "FAILED: " + err.Error()
		}
		fmt.Fprintf(&sb, "• %s\n", line)
	}

	summary := strings.TrimRight(sb.String(), "\n")
	if len(errs) > 0 {
		return "", &partialError{
			summary: fmt.Sprintf("%s %d of %d object(s):\n%s", verb, len(objs)-len(errs), len(objs), summary),
			errs:    errs,
		}
	}
	return fmt.Sprintf("%s %d object(s):\n%s", verb, len(objs), summary), nil
}

// partialError reports a manifest of which some objects failed. Its message
// lists every object, and the individual causes stay reachable by errors.Is.
type partialError struct {
	summary string
	errs    []error
}

func (e *partialError) Error() string   { return e.summary }
func (e *partialError) Unwrap() []error { return e.errs }

// decodeManifests splits a multi-document YAML/JSON stream into unstructured
// objects, validating that each carries apiVersion, kind and metadata.name.
func decodeManifests(manifest string) ([]*unstructured.Unstructured, error) {
	dec := yaml.NewYAMLOrJSONDecoder(strings.NewReader(manifest), 4096)
	var objs []*unstructured.Unstructured
	for {
		raw := map[string]interface{}{}
		if err := dec.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("failed to parse manifest: %w", err)
		}
		if len(raw) == 0 {
			continue // empty document between separators
		}
		obj := &unstructured.Unstructured{Object: raw}
		if obj.GetAPIVersion() == "" || obj.GetKind() == "" {
			return nil, errors.New("manifest document missing apiVersion or kind")
		}
		if obj.GetName() == "" {
			return nil, fmt.Errorf("%s document missing metadata.name", obj.GetKind())
		}
		objs = append(objs, obj)
	}
	return objs, nil
}

// resourceFor resolves an object's kind to its resource client, honoring scope.
// Namespaced objects without a namespace get nsOverride, or else the current
// namespace. label names the object for messages.
func resourceFor(
	ctx context.Context,
	dyn dynamic.Interface,
	mapper meta.RESTMapper,
	obj *unstructured.Unstructured,
	nsOverride string,
	cm kai.ClusterManager,
) (ri dynamic.ResourceInterface, label string, err error) {
	gvk := obj.GroupVersionKind()
	mapping, err := meta.ToRESTMapperWithContext(mapper).RESTMappingWithContext(ctx, gvk.GroupKind(), gvk.Version)
	if ctx.Err() != nil {
		// Every caller shares the mapper, and a cancelled discovery can leave it
		// with only some of the kinds.
		meta.MaybeResetRESTMapper(mapper)
	}
	if err != nil {
		return nil, "", fmt.Errorf("unable to resolve %s/%s: %w", gvk.GroupVersion().String(), gvk.Kind, err)
	}

	if mapping.Scope.Name() != meta.RESTScopeNameNamespace {
		return dyn.Resource(mapping.Resource), fmt.Sprintf("%s %s", gvk.Kind, obj.GetName()), nil
	}

	ns := obj.GetNamespace()
	if ns == "" {
		ns = nsOverride
	}
	if ns == "" {
		ns = cm.GetCurrentNamespace()
	}
	obj.SetNamespace(ns)
	return dyn.Resource(mapping.Resource).Namespace(ns), fmt.Sprintf("%s %s/%s", gvk.Kind, ns, obj.GetName()), nil
}

// applyObject applies one object with server-side apply.
func (a *Apply) applyObject(ctx context.Context, dyn dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured, cm kai.ClusterManager) (string, error) {
	ri, label, err := resourceFor(ctx, dyn, mapper, obj, a.Namespace, cm)
	if err != nil {
		return "", err
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	// Manifests exported from a cluster carry managedFields, which the API
	// server rejects in an apply request.
	obj.SetManagedFields(nil)

	_, err = ri.Apply(timeoutCtx, obj.GetName(), obj, metav1.ApplyOptions{FieldManager: fieldManager, Force: a.Force})
	if apierrors.IsConflict(err) {
		return "", fmt.Errorf("failed to apply %s: %w (set force to take over these fields)", label, err)
	}
	if err != nil {
		return "", fmt.Errorf("failed to apply %s: %w", label, err)
	}
	return label + " applied", nil
}
