package cluster

import (
	"fmt"

	"github.com/basebandit/kai"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// defaultPageSize bounds a list when the caller sets no limit. Results go into a
// model's context window, where thousands of lines crowd out everything else.
const defaultPageSize = 100

// pageOptions adds page to opts.
func pageOptions(page kai.Page, opts metav1.ListOptions) metav1.ListOptions {
	opts.Limit = page.Limit
	if opts.Limit <= 0 {
		opts.Limit = defaultPageSize
	}
	opts.Continue = page.Continue
	return opts
}

// moreResults tells the caller how to get the next page, or returns "" when list
// is the last one.
func moreResults(list metav1.ListInterface) string {
	token := list.GetContinue()
	if token == "" {
		return ""
	}
	remaining := ""
	if n := list.GetRemainingItemCount(); n != nil {
		remaining = fmt.Sprintf(" (%d remaining)", *n)
	}
	return fmt.Sprintf("\n\nMore results available%s. Repeat the call with continue=%q for the next page.", remaining, token)
}
