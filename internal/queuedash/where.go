package queuedash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// WhereFileSuffix ends the name of the file a run's hook writes to say
// where its checks ran: <state>/runs/<repo>/<name>.where.json, next to
// the run's log.
const WhereFileSuffix = ".where.json"

// Locations a Where or StepWhere names.
const (
	// LocationLocal is this machine.
	LocationLocal = "local"
	// LocationRemote is the runner the hook sent the checks to.
	LocationRemote = "remote"
	// LocationMixed is a step whose parts ran in both places, such as the
	// "End-to-end tests" group when some suites ran here and some remotely.
	LocationMixed = "mixed"
)

// LocalLabel is the label of this machine.
const LocalLabel = "Local"

// AssumedLocalReason is the reason a run with no where file carries: no
// hook recorded a location, so its checks ran here.
const AssumedLocalReason = "no location recorded: ran on this Mac"

// Where is where a run's checks ran, as its pre-commit hook recorded it:
//
//	{"location":"remote","runner":"tower-ci","label":"Tower","reason":"auto: probe ok",
//	 "macChecks":["Changelog","End-to-end tests mobile"]}
//
// The hook writes it once, early in the run. Runs whose hook does not know
// about the file, and older runs, have none; EffectiveWhere gives those the
// assumed Local.
type Where struct {
	// Location is "remote" or "local".
	Location string `json:"location"`
	// Runner names the remote machine, such as "tower-ci"; empty when local.
	Runner string `json:"runner"`
	// Label is the short name the dashboard and status show, such as
	// "Tower" or "Local".
	Label string `json:"label"`
	// Reason says why the hook chose the location, such as "auto: probe ok".
	Reason string `json:"reason"`
	// MacChecks names the checks of a remote run that still ran on this
	// machine, exactly as the log's step lines name them. Every other check
	// of a remote run ran on the runner.
	MacChecks []string `json:"macChecks,omitempty"`
	// LiveSkips is true when the hook passes skips asked while the run goes
	// on to the checks it runs remotely (it keeps a copy of the run's
	// control file on the runner, which those checks read). Without it a
	// remote check sees only the skip list the commit started with, so the
	// dashboard offers a mid-run skip only for the checks in MacChecks.
	LiveSkips bool `json:"liveSkips,omitempty"`
	// Assumed is true when no hook recorded a location and the run is
	// taken to have run here.
	Assumed bool `json:"assumed,omitempty"`
}

// StepWhere is where one check of a run ran.
type StepWhere struct {
	// Location is "local", "remote" or "mixed".
	Location string `json:"location"`
	// Label is what the dashboard shows, such as "Tower", "Local" or
	// "Local + Tower".
	Label string `json:"label"`
}

// whereFile is a where file as written. MacChecks stays raw so a garbled
// list loses only the list, not the location.
type whereFile struct {
	Location  string          `json:"location"`
	Runner    string          `json:"runner"`
	Label     string          `json:"label"`
	Reason    string          `json:"reason"`
	MacChecks json.RawMessage `json:"macChecks"`
	LiveSkips json.RawMessage `json:"liveSkips"`
}

// WhereFile is the path of run name's where file in a repo's runs dir.
func WhereFile(runsDir, name string) string {
	return filepath.Join(runsDir, name+WhereFileSuffix)
}

// ReadWhere reads a run's where file. A missing, unreadable or garbled
// file, or one that names no location or label, gives nil.
func ReadWhere(path string) *Where {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return ParseWhere(data)
}

// ParseWhere decodes a where file's content, or returns nil when it is not
// a JSON object that names a location or a label. A missing label falls
// back to the location, capitalized. A macChecks that is not a list keeps
// none of it; entries that are not strings, or are blank, are dropped.
func ParseWhere(data []byte) *Where {
	var f whereFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil
	}
	w := Where{
		Location:  strings.TrimSpace(f.Location),
		Runner:    f.Runner,
		Label:     strings.TrimSpace(f.Label),
		Reason:    f.Reason,
		MacChecks: parseMacChecks(f.MacChecks),
		LiveSkips: string(f.LiveSkips) == "true",
	}
	if w.Label == "" {
		w.Label = capitalize(w.Location)
	}
	if w.Label == "" {
		return nil
	}
	return &w
}

// parseMacChecks keeps the non-blank strings of a JSON list, trimmed, or
// nil for anything else.
func parseMacChecks(raw json.RawMessage) []string {
	var items []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var names []string
	for _, item := range items {
		var name string
		if json.Unmarshal(item, &name) != nil {
			continue
		}
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// AssumedLocal is the where of a run no hook recorded a location for: it
// ran on this machine.
func AssumedLocal() *Where {
	return &Where{Location: LocationLocal, Label: LocalLabel, Reason: AssumedLocalReason, Assumed: true}
}

// EffectiveWhere is w, or AssumedLocal when no location was recorded.
func EffectiveWhere(w *Where) *Where {
	if w == nil {
		return AssumedLocal()
	}
	return w
}

// IsRemote reports whether the run's checks went to a remote runner.
func (w *Where) IsRemote() bool {
	return w != nil && w.Location == LocationRemote
}

// StepLocation is where the check named step ran. In a local run, or one
// with no record, every check ran here. In a remote run a check listed in
// MacChecks ran here, a group whose parts ("<step> <part>") are listed ran
// in both places, and every other check ran on the runner.
func (w *Where) StepLocation(step string) StepWhere {
	local := StepWhere{Location: LocationLocal, Label: LocalLabel}
	if !w.IsRemote() || w.ranOnMac(step) {
		return local
	}
	if w.hasMacPart(step) {
		return StepWhere{Location: LocationMixed, Label: LocalLabel + " + " + w.Label}
	}
	return StepWhere{Location: LocationRemote, Label: w.Label}
}

// ranOnMac reports whether MacChecks lists step itself.
func (w *Where) ranOnMac(step string) bool {
	for _, name := range w.MacChecks {
		if name == step {
			return true
		}
	}
	return false
}

// hasMacPart reports whether MacChecks lists a part of the group step.
func (w *Where) hasMacPart(step string) bool {
	for _, name := range w.MacChecks {
		if strings.HasPrefix(name, step+" ") {
			return true
		}
	}
	return false
}

func capitalize(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
