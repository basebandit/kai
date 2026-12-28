package cluster

import (
	"testing"

	"github.com/basebandit/kai"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPageOptions(t *testing.T) {
	got := pageOptions(kai.Page{}, metav1.ListOptions{LabelSelector: "a=b"})
	assert.Equal(t, metav1.ListOptions{LabelSelector: "a=b", Limit: defaultPageSize}, got)

	got = pageOptions(kai.Page{Limit: 5, Continue: "tok"}, metav1.ListOptions{})
	assert.Equal(t, metav1.ListOptions{Limit: 5, Continue: "tok"}, got)
}

func TestMoreResults(t *testing.T) {
	assert.Empty(t, moreResults(&metav1.ListMeta{}))

	left := int64(7)
	got := moreResults(&metav1.ListMeta{Continue: "tok", RemainingItemCount: &left})
	assert.Contains(t, got, "7 remaining")
	assert.Contains(t, got, `continue="tok"`)
}
