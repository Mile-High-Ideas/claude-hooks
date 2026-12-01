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

// Where is where a run's checks ran, as its pre-commit hook recorded it:
//
//	{"location":"remote","runner":"camco-ci","label":"Tower","reason":"auto: probe ok"}
//
// The hook writes it once, early in the run. Runs whose hook does not know
// about the file, and older runs, have none.
type Where struct {
	// Location is "remote" or "local".
	Location string `json:"location"`
	// Runner names the remote machine, such as "camco-ci"; empty when local.
	Runner string `json:"runner"`
	// Label is the short name the dashboard and status show, such as
	// "Tower" or "Local".
	Label string `json:"label"`
	// Reason says why the hook chose the location, such as "auto: probe ok".
	Reason string `json:"reason"`
}

// WhereFile is the path of run name's where file in a repo's runs dir.
func WhereFile(runsDir, name string) string {
	return filepath.Join(runsDir, name+WhereFileSuffix)
}

// ReadWhere reads a run's where file. A missing, unreadable or garbled
// file, or one that names no location or label, gives nil: the dashboard
// then shows no badge rather than failing.
func ReadWhere(path string) *Where {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return ParseWhere(data)
}

// ParseWhere decodes a where file's content, or returns nil when it is not
// a JSON object that names a location or a label. A missing label falls
// back to the location, capitalized.
func ParseWhere(data []byte) *Where {
	var w Where
	if err := json.Unmarshal(data, &w); err != nil {
		return nil
	}
	w.Location = strings.TrimSpace(w.Location)
	w.Label = strings.TrimSpace(w.Label)
	if w.Label == "" {
		w.Label = capitalize(w.Location)
	}
	if w.Label == "" {
		return nil
	}
	return &w
}

func capitalize(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
