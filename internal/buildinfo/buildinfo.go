// Package buildinfo says which version a claude-hooks binary was built as.
package buildinfo

import (
	"debug/buildinfo"
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"
)

// version is set at link time by the justfile. The release workflow passes
// the version it is about to publish; a local `just` build passes git's
// description of the checkout, which names a release only when the checkout
// is exactly that release's commit with no changes.
var version string

// described matches a version git could describe, such as v0.20261222.3 or
// v0.20261222.3-2-g0e66a63-dirty. Without a tag, git gives a bare hash.
var described = regexp.MustCompile(`^v\d+\.\d+\.\d+`)

// Version returns the version this binary was built as. Anything other than
// a plain vX.Y.Z is not a release.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		info = &debug.BuildInfo{}
	}
	return resolve(version, info)
}

// linkedVersion finds version's value in the linker flags Go records in a
// binary.
var linkedVersion = regexp.MustCompile(`internal/buildinfo\.version=([^\s"']+)`)

// FileVersion returns the version the Go binary at path was built as. It
// reads the build information in the file and never runs it.
func FileVersion(path string) (string, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read build info: %w", err)
	}
	linked := ""
	for _, s := range info.Settings {
		if s.Key != "-ldflags" {
			continue
		}
		if m := linkedVersion.FindStringSubmatch(s.Value); m != nil {
			linked = m[1]
		}
	}
	return resolve(linked, info), nil
}

// resolve picks the linked version, then the commit a plain `go build`
// recorded, then the module version `go install <path>@<version>` recorded.
// The commit comes before the module version because for a build in a
// checkout Go makes up a pseudo-version one patch above the last tag, which
// reads like a release that does not exist.
func resolve(linked string, info *debug.BuildInfo) string {
	if linked != "" {
		if described.MatchString(linked) {
			return linked
		}
		return "dev-" + linked
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	if revision := settings["vcs.revision"]; revision != "" {
		dev := "dev-" + revision[:min(len(revision), 8)]
		if settings["vcs.modified"] == "true" {
			dev += "-dirty"
		}
		return dev
	}
	if strings.HasPrefix(info.Main.Version, "v") {
		return info.Main.Version
	}
	return "dev"
}
