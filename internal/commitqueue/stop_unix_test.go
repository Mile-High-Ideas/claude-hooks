//go:build !windows

package commitqueue

import "testing"

func TestSameProgram(t *testing.T) {
	tests := []struct {
		name          string
		comm, program string
		want          bool
	}{
		{"exact", "commit-queue", "commit-queue", true},
		{"cut to 15 by Linux", "commit-queue.te", "commit-queue.test", true},
		{"full name on macOS", "commit-queue.test", "commit-queue.test", true},
		{"other program", "bash", "commit-queue", false},
		{"short prefix is not a cut", "commit", "commit-queue", false},
		{"15 characters that do not start the name", "other-program-x", "commit-queue.test", false},
		{"15-character program is not a prefix match", "commit-queue-ab", "commit-queue-ab", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sameProgram(tt.comm, tt.program); got != tt.want {
				t.Errorf("sameProgram(%q, %q) = %v, want %v", tt.comm, tt.program, got, tt.want)
			}
		})
	}
}
