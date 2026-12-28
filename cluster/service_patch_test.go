package cluster

import (
	"testing"

	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestPatchServiceRefusesWhatItCannotApply(t *testing.T) {
	for name, tc := range map[string]struct {
		patch map[string]any
		want  string
	}{
		"kubernetes shape": {
			map[string]any{"labels": map[string]any{"a": "b"}, "spec": map[string]any{"type": "NodePort"}},
			`cannot patch "spec"`,
		},
		"labels type":      {map[string]any{"labels": "a=b"}, "labels must be an object"},
		"selector type":    {map[string]any{"selector": "a=b"}, "selector must be an object"},
		"type type":        {map[string]any{"type": 1.0}, "type must be a string"},
		"externalIPs type": {map[string]any{"externalIPs": "10.0.0.1"}, "externalIPs must be an array"},
		"externalIPs item": {map[string]any{"externalIPs": []any{1.0}}, "externalIPs must hold strings"},
		"empty":            {map[string]any{}, "patch is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			client := fake.NewClientset(&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: testNamespace}})
			cm := testmocks.NewMockClusterManager()
			cm.On("GetCurrentClient").Return(client, nil)

			_, err := (&Service{Name: "web", Namespace: testNamespace}).Patch(t.Context(), cm, tc.patch)

			require.ErrorContains(t, err, tc.want)
			for _, action := range client.Actions() {
				assert.NotEqual(t, "update", action.GetVerb(), "a refused patch must change nothing")
			}
		})
	}
}
