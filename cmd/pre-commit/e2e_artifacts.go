package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// maxE2EArtifactBytes bounds what one failed suite copies into its report,
// so a suite that leaves traces and videos behind cannot fill the disk.
const maxE2EArtifactBytes = 200 << 20

// copyE2EArtifacts copies the suite's artifacts into
// <reportDir>/e2e/<suite>/artifacts/<artifact>. Missing artifacts are
// skipped; copying stops at maxE2EArtifactBytes.
func copyE2EArtifacts(suite E2ESuite) error {
	if reportDir == "" || len(suite.Artifacts) == 0 {
		return nil
	}
	dest := filepath.Join(reportDir, "e2e", e2eReportName(suite), "artifacts")
	budget := int64(maxE2EArtifactBytes)
	var errs []error
	for _, artifact := range suite.Artifacts {
		rel, err := artifactRel(artifact)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		src := filepath.Join(suite.Dir, rel)
		if err := copyArtifactTree(src, filepath.Join(dest, rel), &budget); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", artifact, err))
		}
	}
	return errors.Join(errs...)
}

// artifactRel cleans an artifact path and refuses one outside the suite's
// folder.
func artifactRel(artifact string) (string, error) {
	clean := filepath.Clean(artifact)
	if filepath.IsAbs(clean) || clean == "." || clean == ".." ||
		strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("artifact %q must be a path inside the suite's dir", artifact)
	}
	return clean, nil
}

// copyArtifactTree copies src (a file or folder) to dst, regular files only,
// taking each file's size out of budget.
func copyArtifactTree(src, dst string, budget *int64) error {
	if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > *budget {
			return fmt.Errorf("stopped at %d MB", maxE2EArtifactBytes>>20)
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if err := copyFile(p, filepath.Join(dst, rel)); err != nil {
			return err
		}
		*budget -= info.Size()
		return nil
	})
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
