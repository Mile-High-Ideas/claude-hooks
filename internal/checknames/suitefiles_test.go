package checknames

import "testing"

var mobileSuite = SuiteFiles{
	Paths:  []string{"apps/mobile/", "packages/backend", "package.json", "apps/mobile/e2e/README.md"},
	Ignore: []string{".changelog/", "*.md", "*.test.*", "packages/backend/docs/", "apps/mobile/*.txt"},
}

func TestSuiteFilesMatch(t *testing.T) {
	tests := []struct {
		file        string
		wantListed  string
		wantIgnored bool
	}{
		{"apps/mobile/src/a.tsx", "apps/mobile/", false},
		{"package.json", "package.json", false},
		{"apps/portal/a.tsx", "", false},
		{"apps/portal/a.test.tsx", "", false},
		{"apps/mobile/src/a.test.tsx", "apps/mobile/", true},
		{"packages/backend/convex/deep/x.test.ts", "packages/backend", true},
		{"apps/mobile/.changelog/20261222-fix.txt", "apps/mobile/", true},
		{"apps/mobile/.changelog/held/a.txt", "apps/mobile/", true},
		{"apps/mobile/docs/notes.md", "apps/mobile/", true},
		{"packages/backend/docs/schema.ts", "packages/backend", true},
		{"apps/mobile/docs/schema.ts", "apps/mobile/", false},
		{"apps/mobile/notes.txt", "apps/mobile/", true},
		{"apps/mobile/src/notes.txt", "apps/mobile/", false},
		// Playwright specs and Maestro flows are the suite itself.
		{"apps/mobile/e2e/login.spec.ts", "apps/mobile/", false},
		{"apps/mobile/e2e/flows/login.yaml", "apps/mobile/", false},
		// Listed by its own path, so it counts although *.md is ignored.
		{"apps/mobile/e2e/README.md", "apps/mobile/e2e/README.md", false},
		{"apps/mobile/src/changelog/a.ts", "apps/mobile/", false},
	}
	for _, tt := range tests {
		if listed, ignored := mobileSuite.Match(tt.file); listed != tt.wantListed || ignored != tt.wantIgnored {
			t.Errorf("Match(%s) = %q, %v; want %q, %v", tt.file, listed, ignored, tt.wantListed, tt.wantIgnored)
		}
	}
}

func TestReason(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  string
		runs  bool
	}{
		{"counted by path, in the suite's order", []string{"package.json", "packages/backend/a.ts", "apps/mobile/a.ts", "apps/mobile/b.ts", "apps/mobile/a.test.ts", "README.md"},
			"apps/mobile (2 files), packages/backend (1 file), package.json; 1 ignored", true},
		{"only ignored files", []string{"apps/mobile/.changelog/a.txt", "apps/mobile/a.test.ts"}, "no matching files; 2 ignored", false},
		{"nothing of the suite's", []string{"apps/portal/a.ts"}, "no matching files", false},
	}
	for _, tt := range tests {
		reason := mobileSuite.Reason(tt.files)
		if reason.String() != tt.want || reason.Runs() != tt.runs {
			t.Errorf("%s: %q, runs %v; want %q, %v", tt.name, reason, reason.Runs(), tt.want, tt.runs)
		}
	}
}

func TestValidateIgnore(t *testing.T) {
	if err := ValidateIgnore(mobileSuite.Ignore); err != nil {
		t.Errorf("valid patterns: %v", err)
	}
	for _, pattern := range []string{"", "*", "/", "**/*.md", "/docs/", "[a"} {
		if ValidateIgnore([]string{pattern}) == nil {
			t.Errorf("accepted %q", pattern)
		}
	}
}
