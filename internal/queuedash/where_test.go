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
			data: `{"location":"remote","runner":"tower-ci","label":"Tower","reason":"auto: probe ok"}`,
			want: &Where{Location: "remote", Runner: "tower-ci", Label: "Tower", Reason: "auto: probe ok"},
		},
		{
			name: "local run",
			data: `{"location":"local","runner":"","label":"Local","reason":"auto: tower-ci unreachable"}`,
			want: &Where{Location: "local", Label: "Local", Reason: "auto: tower-ci unreachable"},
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
		{
			name: "mac checks",
			data: `{"location":"remote","label":"Tower","macChecks":["Changelog"," Formatting ","End-to-end tests mobile"]}`,
			want: &Where{Location: "remote", Label: "Tower", MacChecks: []string{"Changelog", "Formatting", "End-to-end tests mobile"}},
		},
		{
			name: "a worker that takes skips mid-run",
			data: `{"location":"remote","runner":"m1-ci","label":"M1","liveSkips":true}`,
			want: &Where{Location: "remote", Runner: "m1-ci", Label: "M1", LiveSkips: true},
		},
		{
			name: "garbled liveSkips keeps the location and means no",
			data: `{"location":"remote","label":"Tower","liveSkips":"yes"}`,
			want: &Where{Location: "remote", Label: "Tower"},
		},
		{
			name: "empty mac checks",
			data: `{"location":"remote","label":"Tower","macChecks":[]}`,
			want: &Where{Location: "remote", Label: "Tower"},
		},
		{
			name: "null mac checks",
			data: `{"location":"remote","label":"Tower","macChecks":null}`,
			want: &Where{Location: "remote", Label: "Tower"},
		},
		{
			name: "garbled mac checks keep the location",
			data: `{"location":"remote","label":"Tower","macChecks":"Changelog"}`,
			want: &Where{Location: "remote", Label: "Tower"},
		},
		{
			name: "mac checks drop entries that are not names",
			data: `{"location":"remote","label":"Tower","macChecks":["Changelog",3,"",null,{"x":1},"Formatting"]}`,
			want: &Where{Location: "remote", Label: "Tower", MacChecks: []string{"Changelog", "Formatting"}},
		},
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

func TestEffectiveWhere(t *testing.T) {
	tower := &Where{Location: "remote", Runner: "tower-ci", Label: "Tower", Reason: "auto: probe ok"}
	tests := []struct {
		name string
		in   *Where
		want *Where
	}{
		{"recorded where is kept", tower, tower},
		{
			"no record is assumed local",
			nil,
			&Where{Location: "local", Label: "Local", Reason: "no location recorded: ran on this Mac", Assumed: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EffectiveWhere(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("EffectiveWhere = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestStepLocation(t *testing.T) {
	remote := &Where{
		Location:  "remote",
		Runner:    "tower-ci",
		Label:     "Tower",
		MacChecks: []string{"Changelog", "Formatting", "End-to-end tests mobile", "End-to-end tests mobile-android"},
	}
	local := StepWhere{Location: "local", Label: "Local"}
	tower := StepWhere{Location: "remote", Label: "Tower"}
	mixed := StepWhere{Location: "mixed", Label: "Local + Tower"}
	tests := []struct {
		name  string
		where *Where
		step  string
		want  StepWhere
	}{
		{"remote: a mac check ran here", remote, "Changelog", local},
		{"remote: a mac e2e suite ran here", remote, "End-to-end tests mobile", local},
		{"remote: an unlisted check ran on the runner", remote, "Typecheck", tower},
		{"remote: an unlisted e2e suite ran on the runner", remote, "End-to-end tests web", tower},
		{"remote: the e2e group with mac suites ran in both places", remote, "End-to-end tests", mixed},
		{"remote: a name that only starts a mac check is not its group", remote, "Format", tower},
		{"remote: no mac checks puts the e2e group on the runner", &Where{Location: "remote", Label: "Tower"}, "End-to-end tests", tower},
		{"local run: every check ran here", &Where{Location: "local", Label: "Local", MacChecks: []string{"Changelog"}}, "Typecheck", local},
		{"assumed local: every check ran here", AssumedLocal(), "End-to-end tests", local},
		{"no where: every check ran here", nil, "Typecheck", local},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.where.StepLocation(tt.step); got != tt.want {
				t.Errorf("StepLocation(%q) = %+v, want %+v", tt.step, got, tt.want)
			}
		})
	}
}

func TestResolveWhere(t *testing.T) {
	remote := &Where{Location: "remote", Label: "Tower", MacChecks: []string{"Changelog"}}
	steps := []RunStep{
		{Name: SetupStep, Derived: true},
		{Name: "Changelog"},
		{Name: "Typecheck"},
	}
	tests := []struct {
		name      string
		state     RunState
		where     *Where
		wantLabel string
		wantSteps []string
	}{
		{"finished without a record is assumed local", StateFinished, nil, "Local", []string{"", "Local", "Local"}},
		{"running without a record is assumed local", StateRunning, nil, "Local", []string{"", "Local", "Local"}},
		{"abandoned without a record is assumed local", StateAbandoned, nil, "Local", []string{"", "Local", "Local"}},
		{"waiting without a record has run nowhere", StateWaiting, nil, "", []string{"", "", ""}},
		{"waiting requeued run keeps its last location", StateWaiting, remote, "Tower", []string{"", "Local", "Tower"}},
		{"remote run splits its checks", StateFinished, remote, "Tower", []string{"", "Local", "Tower"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := Run{State: tt.state, Where: tt.where, Steps: append([]RunStep(nil), steps...)}
			got := ResolveWhere(in)
			if label := whereLabel(got.Where); label != tt.wantLabel {
				t.Errorf("where label = %q, want %q", label, tt.wantLabel)
			}
			var labels []string
			for _, s := range got.Steps {
				label := ""
				if s.Where != nil {
					label = s.Where.Label
				}
				labels = append(labels, label)
			}
			if !reflect.DeepEqual(labels, tt.wantSteps) {
				t.Errorf("step labels = %q, want %q", labels, tt.wantSteps)
			}
			if in.Steps[1].Where != nil {
				t.Error("ResolveWhere changed the input's steps")
			}
		})
	}
}
