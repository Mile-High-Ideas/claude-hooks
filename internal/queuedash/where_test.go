package queuedash

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseWhere(t *testing.T) {
	tests := []struct {
		name string
		data string
		want *Where
	}{
		{
			name: "remote run",
			data: `{"location":"remote","runner":"camco-ci","label":"Tower","reason":"auto: probe ok"}`,
			want: &Where{Location: "remote", Runner: "camco-ci", Label: "Tower", Reason: "auto: probe ok"},
		},
		{
			name: "local run",
			data: `{"location":"local","runner":"","label":"Local","reason":"auto: camco-ci unreachable"}`,
			want: &Where{Location: "local", Label: "Local", Reason: "auto: camco-ci unreachable"},
		},
		{
			name: "label falls back to the location",
			data: `{"location":"remote"}`,
			want: &Where{Location: "remote", Label: "Remote"},
		},
		{
			name: "unknown fields are ignored",
			data: `{"location":"local","label":"Local","extra":42}`,
			want: &Where{Location: "local", Label: "Local"},
		},
		{name: "empty file", data: ``, want: nil},
		{name: "empty object", data: `{}`, want: nil},
		{name: "null", data: `null`, want: nil},
		{name: "truncated", data: `{"location":"remo`, want: nil},
		{name: "not an object", data: `["remote"]`, want: nil},
		{name: "wrong field type", data: `{"location":1,"label":"Tower"}`, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseWhere([]byte(tt.data))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseWhere(%q) = %+v, want %+v", tt.data, got, tt.want)
			}
		})
	}
}

func TestReadWhere(t *testing.T) {
	dir := t.TempDir()
	path := WhereFile(dir, "issue-1")
	if filepath.Base(path) != "issue-1.where.json" {
		t.Fatalf("WhereFile = %q, want issue-1.where.json", path)
	}
	if got := ReadWhere(path); got != nil {
		t.Errorf("missing file: ReadWhere = %+v, want nil", got)
	}
	if err := os.WriteFile(path, []byte(`{"location":"remote","label":"Tower"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadWhere(path); got == nil || got.Label != "Tower" {
		t.Errorf("ReadWhere = %+v, want Tower", got)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadWhere(path); got != nil {
		t.Errorf("garbled file: ReadWhere = %+v, want nil", got)
	}
}
