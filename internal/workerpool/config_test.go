package workerpool

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeWorkers(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workers.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadMissingFileIsNotConfigured(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "workers.json"))
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Load(missing) = %v, want ErrNotConfigured", err)
	}
}

func TestLoadFillsDefaults(t *testing.T) {
	path := writeWorkers(t, `{"workers":[
		{"name":"tower-ci","host":"tower-ci","label":"Tower","slots":2,"os":"linux","capabilities":["android-e2e"]},
		{"name":"m1-ci","host":"m1-ci","slots":1,"os":"macos","root":"ci/precommit","enabled":false}
	]}`)
	ws, err := Load(path)
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	if len(ws) != 2 {
		t.Fatalf("Load() = %d workers, want 2", len(ws))
	}
	if ws[0].Root != DefaultRoot || ws[0].Label != "Tower" || !ws[0].IsEnabled() {
		t.Errorf("tower-ci = %+v, want default root, its label, enabled", ws[0])
	}
	if ws[1].Label != "m1-ci" || ws[1].Root != "ci/precommit" || ws[1].IsEnabled() {
		t.Errorf("m1-ci = %+v, want label from name, its root, disabled", ws[1])
	}
}

func TestLoadRejectsBadWorkers(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"no name", `{"workers":[{"host":"h","slots":1,"os":"linux"}]}`, "no name"},
		{"duplicate", `{"workers":[{"name":"a","host":"h","slots":1,"os":"linux"},{"name":"a","host":"h","slots":1,"os":"linux"}]}`, "twice"},
		{"no host", `{"workers":[{"name":"a","slots":1,"os":"linux"}]}`, "no host"},
		{"no slots", `{"workers":[{"name":"a","host":"h","os":"linux"}]}`, "slots"},
		{"bad os", `{"workers":[{"name":"a","host":"h","slots":1,"os":"windows"}]}`, "os must be"},
		{"absolute root", `{"workers":[{"name":"a","host":"h","slots":1,"os":"linux","root":"/tmp"}]}`, "root"},
		{"escaping root", `{"workers":[{"name":"a","host":"h","slots":1,"os":"linux","root":"../x"}]}`, "root"},
		{"not json", `{"workers":`, "parse"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(writeWorkers(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load() = %v, want an error mentioning %q", err, tc.want)
			}
		})
	}
}

func TestHasCountsTheOSAsACapability(t *testing.T) {
	w := Worker{OS: "macos", Capabilities: []string{"ios-e2e"}}
	cases := []struct {
		needs []string
		want  bool
	}{
		{nil, true},
		{[]string{"macos"}, true},
		{[]string{"macos", "ios-e2e"}, true},
		{[]string{"linux"}, false},
		{[]string{"ios-e2e", "android-e2e"}, false},
	}
	for _, tc := range cases {
		if got := w.Has(tc.needs); got != tc.want {
			t.Errorf("Has(%v) = %v, want %v", tc.needs, got, tc.want)
		}
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv(WorkersFileEnv, "/x/workers.json")
	if got := DefaultPath(); got != "/x/workers.json" {
		t.Errorf("DefaultPath() with %s = %q", WorkersFileEnv, got)
	}
	t.Setenv(WorkersFileEnv, "")
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if got := DefaultPath(); got != "/cfg/claude-hooks/workers.json" {
		t.Errorf("DefaultPath() with XDG_CONFIG_HOME = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/me")
	if got := DefaultPath(); got != "/home/me/.config/claude-hooks/workers.json" {
		t.Errorf("DefaultPath() = %q", got)
	}
}
