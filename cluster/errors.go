package cluster

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	utilnet "k8s.io/apimachinery/pkg/util/net"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
)

// isTransient reports whether repeating a read could succeed. Everything else,
// such as Forbidden or an expired deadline, fails the same way again.
func isTransient(err error) bool {
	return apierrors.IsServerTimeout(err) ||
		apierrors.IsServiceUnavailable(err) ||
		apierrors.IsTooManyRequests(err) ||
		apierrors.IsInternalError(err) ||
		utilnet.IsConnectionReset(err) ||
		utilnet.IsConnectionRefused(err)
}

// checkNamespace returns an error when the namespace does not exist, which gives
// a clearer message than an empty list. Accounts limited to a namespace often
// may not read the Namespace object itself, so Forbidden is not a failure: the
// request that follows decides.
func checkNamespace(ctx context.Context, client kubernetes.Interface, name string) error {
	_, err := client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	switch {
	case err == nil, apierrors.IsForbidden(err):
		return nil
	case apierrors.IsNotFound(err):
		return fmt.Errorf("namespace %q not found: %w", name, err)
	default:
		return fmt.Errorf("failed to check namespace %q: %w", name, err)
	}
}

// retryOnConflict runs a read-modify-write again when the object changed between
// the read and the write. do must read the object afresh and wrap API errors.
func retryOnConflict(do func() (string, error)) (string, error) {
	var result string
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var err error
		result, err = do()
		return err
	})
	return result, err
}
