package adapter

import (
	"context"
	"path/filepath"
	"strings"

	gitpkg "github.com/aitestmanagement/gtms-cli/internal/git"
	"github.com/aitestmanagement/gtms-cli/internal/layout"
)

// gitDirtyOutsideGTMS reports whether the working tree has an uncommitted
// change OUTSIDE the folders GTMS writes into (BUG-262). It is the one check
// used by every place that stamps git_dirty -- the launch-time stamp, the
// re-stamp after a synchronous script adapter returns, the no-result execute
// path, and applyRunFacts when the contract it was handed has no commit
// (Decision 6). The value is what git reported when GTMS looked; an adapter
// that writes a file outside these folders while it runs can still make it true.
//
// A change is ignored only when every path it touches lies under one of the
// project-relative folders of Decision 2, whether git tracks them or not:
//
//	.gtms/, <data>/tasks/, <data>/execution/, <data>/manual/records/, <data>/triage/
//
// where <data> is the project's layout parent (gtms unless the project renamed
// it). A link record under <data>/automation/wiring/ is deliberately NOT one of
// them and counts (Decision 3). Everything else -- test cases, scripts,
// adapters, gtms.config, and every file elsewhere in the repository -- counts.
//
// git reports paths from the repository top, which may sit above the GTMS
// project when the project is in a subfolder, so the folders are first rebased
// onto the project's offset within the repository.
func gitDirtyOutsideGTMS(ctx context.Context, projectRoot string) (bool, error) {
	paths, err := gitpkg.StatusPaths(ctx, projectRoot)
	if err != nil {
		return false, err
	}
	ignored, err := gtmsIgnoredPrefixes(ctx, projectRoot)
	if err != nil {
		return false, err
	}
	for _, p := range paths {
		if !underAny(filepath.ToSlash(p), ignored) {
			return true, nil
		}
	}
	return false, nil
}

// gtmsIgnoredPrefixes returns the repository-relative directory prefixes (each
// ending in "/") whose contents must not make git_dirty true. The trailing "/"
// is load-bearing: it stops a sibling folder whose name merely starts with the
// same letters (gtmsx/tasks/) being treated as GTMS's own (BUG-262 AC10).
//
// It returns an error when the project's offset within the repository cannot be
// determined, rather than falling back to the repository root: an empty prefix
// would compare repository-relative paths against root-level prefixes, giving a
// wrong answer for a subfolder project. The error propagates so the caller
// leaves git_dirty unwritten, matching Decision 8 ("git_commit alone when the
// check could not be made") (BUG-262 CODEX-001).
func gtmsIgnoredPrefixes(ctx context.Context, projectRoot string) ([]string, error) {
	parent := layout.Current().Parent
	rel := []string{
		".gtms",
		parent + "/tasks",
		parent + "/execution",
		parent + "/manual/records",
		parent + "/triage",
	}
	// Rebase onto the project's offset within the git repository. git status
	// prints paths from the repo top; the project may be a subfolder. git
	// itself reports that offset (trailing slash, forward slashes, empty at the
	// top) via rev-parse --show-prefix, which is how it builds the status paths.
	prefix, err := gitpkg.ShowPrefix(ctx, projectRoot)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rel))
	for i, r := range rel {
		out[i] = prefix + r + "/"
	}
	return out, nil
}

// underAny reports whether p (a forward-slash, repository-relative path) lies
// under one of prefixes. Plain prefix comparison, never glob, so spaces and
// characters like `[` in a renamed data folder are matched literally.
func underAny(p string, prefixes []string) bool {
	for _, pre := range prefixes {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}
