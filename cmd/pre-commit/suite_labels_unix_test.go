//go:build !windows

package main

import "testing"

// A skip can name a suite as it is shown.
func TestASkipByLabel(t *testing.T) {
	labelledSuites(t)
	control, _ := useSteps(t, "End-to-end tests iOS")
	if !control.skipRequested("End-to-end tests mobile") {
		t.Error("the skip by label was not taken")
	}
	if control.skipRequested("End-to-end tests mobile-android") {
		t.Error("another suite was skipped")
	}
}

// Giving a suite a label or a group must not make it run again.
func TestALabelAndAGroupKeepTheRecordedPasses(t *testing.T) {
	newE2ERepo(t)("apps/a.ts", "a")
	tree, err := stagedTree()
	if err != nil {
		t.Fatal(err)
	}
	plain, err1 := e2ePassKey(E2ESuite{Name: "mobile", Paths: []string{"apps"}}, tree)
	labelled, err2 := e2ePassKey(E2ESuite{Name: "mobile", Label: "iOS", Group: "phones", Paths: []string{"apps"}}, tree)
	if err1 != nil || err2 != nil || plain != labelled {
		t.Errorf("keys %s (%v) and %s (%v), want the same", plain, err1, labelled, err2)
	}
}
