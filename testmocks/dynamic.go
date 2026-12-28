package testmocks

import (
	"encoding/json"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

// NewDynamicClient returns a fake dynamic client on which server-side apply
// creates absent objects, as the API server does. client-go's own fake returns
// NotFound for them. Existing objects are replaced: field ownership and merging
// are not simulated.
func NewDynamicClient(listKinds map[schema.GroupVersionResource]string) *dynamicfake.FakeDynamicClient {
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds)
	client.PrependReactor("patch", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		patch, ok := action.(k8stesting.PatchAction)
		if !ok || patch.GetPatchType() != types.ApplyPatchType {
			return false, nil, nil
		}

		obj := &unstructured.Unstructured{}
		if err := json.Unmarshal(patch.GetPatch(), &obj.Object); err != nil {
			return true, nil, err
		}
		err := client.Tracker().Create(patch.GetResource(), obj, patch.GetNamespace())
		if apierrors.IsAlreadyExists(err) {
			err = client.Tracker().Update(patch.GetResource(), obj, patch.GetNamespace())
		}
		return true, obj, err
	})
	return client
}
