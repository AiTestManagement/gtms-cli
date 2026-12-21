// Package envlabel holds the ENH-249 environment-label rules: classifying the
// environment: value in a manual result file or an execution record (Owner
// Decision 8), reconciling a --env flag with the result file's value at execute
// (Owner Decision 4), and the byte-careful edit GTMS makes to a tester's result
// file on prime (Owner Decision 3).
//
// It mirrors internal/runlabel but is deliberately simpler: an environment has NO
// name grammar (any text is kept exactly), a lost line is NOT refused, and there
// is no switch to move results. Unlike a run name, GTMS OWNS the environment line
// on prime -- it removes any key a prime adapter wrote and writes its own -- so the
// write never refuses a duplicate; it tolerates one (a result file may momentarily
// hold two environment: keys, which is not valid for a strict YAML reader).
//
// It is pure logic with no CLI or adapter dependencies, so the thin CLI layer and
// the invoker can both call it (CLAUDE rule 1).
package envlabel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/fileguard"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
	"gopkg.in/yaml.v3"
)

// FileEnvError is a refusal raised at execute when the environment: value in a
// result file is present but is NOT text (a list, a mapping, a number or a
// yes/no value). Per Owner Decision 8 an environment must read back as text; a
// non-text value is refused, naming the file. A read or parse failure of the
// file is NOT a FileEnvError -- it falls through so the adapter reports the broken
// file, exactly as runlabel does for a run (ENH-240 #7).
type FileEnvError struct {
	Path string
}

func (e *FileEnvError) Error() string {
	return fmt.Sprintf("the environment: value in %s is not text (it reads as a list, a mapping, a number or a yes/no value). Put the environment in quotes if it is text, for example environment: \"staging\", then retry.", e.Path)
}

// IsFileEnvError reports whether err is (or wraps) a *FileEnvError, i.e. a refusal
// about a VALID result file whose environment value is not text, as opposed to a
// read/parse failure of the file.
func IsFileEnvError(err error) bool {
	var fee *FileEnvError
	return errors.As(err, &fee)
}

// ClassifyEnvNode classifies the value node of a top-level environment: key per
// Owner Decision 8. It is the shared rule used by the execute-side result-file
// reader (ClassifyFileEnv) and by the execution-record reader
// (internal/reader/runview.go), so both agree on what is "none", what is text and
// what is a fault:
//
//   - nil / !!null / an empty !!str   -> none           (value "", has false, fault false)
//   - a non-empty !!str               -> that text      (value, true, false)   # a quoted number "5" is text
//   - any other scalar (!!int, !!bool, !!float, !!timestamp) -> fault (false, true)
//   - a sequence or a mapping          -> fault          (false, true)
func ClassifyEnvNode(val *yaml.Node) (value string, has, fault bool) {
	if val == nil {
		return "", false, false
	}
	if val.Kind == yaml.ScalarNode {
		switch val.Tag {
		case "!!null":
			return "", false, false
		case "!!str":
			if val.Value == "" {
				return "", false, false
			}
			return val.Value, true, false
		default:
			// !!int, !!bool, !!float, !!timestamp -- an unquoted value that reads as
			// something other than text.
			return "", false, true
		}
	}
	// A sequence or a mapping.
	return "", false, true
}

// topLevelEnvValue returns the value node of the first top-level (column-1)
// environment key in the document, or nil when there is none.
func topLevelEnvValue(doc *yaml.Node) *yaml.Node {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "environment" {
			return root.Content[i+1]
		}
	}
	return nil
}

// ClassifyFileEnv reads the top-level environment: value of the manual result file
// at path and classifies it (Owner Decision 8). A non-text value returns a
// *FileEnvError; a missing, unreadable or malformed file returns a plain error
// (NOT a *FileEnvError), so the caller can fall through and let the adapter report
// the broken file (ENH-240 #7). A non-regular leaf (symlink / special file) is
// returned as its NotPlainError, also a fall-through (the manual-records tree has
// no stronger link policy -- REV-312).
func ClassifyFileEnv(path string) (value string, has bool, err error) {
	if _, perr := fileguard.InspectPlain(path); perr != nil {
		// A link/special leaf is not a FileEnvError: fall through as runlabel does.
		return "", false, perr
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return "", false, readErr
	}
	var doc yaml.Node
	if uErr := yamldecode.Unmarshal(data, &doc); uErr != nil {
		return "", false, fmt.Errorf("parsing %s: %w", path, uErr)
	}
	v, hasV, fault := ClassifyEnvNode(topLevelEnvValue(&doc))
	if fault {
		return "", false, &FileEnvError{Path: path}
	}
	return v, hasV, nil
}

// EnvMismatch is returned by ReconcileExecuteEnv when a --env disagrees with the
// environment the result file already carries (Owner Decision 4, refusing row).
// The caller formats the user-facing message (it knows the test case id and the
// file path). There is no reassign path and no rewrite: an environment is never
// moved (Owner Decision 6).
type EnvMismatch struct {
	FileEnv string // the value in the result file
	FlagEnv string // the value on --env
}

// ReconcileExecuteEnv applies the Owner Decision 4 table for a prime-path execute.
// flagSet is cmd.Flags().Changed("env"); an empty flag value counts as "not
// given" (Owner Decision 8: empty means none). fileEnv/fileHas come from
// ClassifyFileEnv. It returns the effective environment and a non-nil mismatch
// when execute must refuse before writing anything.
//
//	file has value, no flag        -> the file's value
//	file has value, flag equal     -> that value
//	file has value, flag differs   -> refuse (EnvMismatch)
//	file has none, flag given      -> the flag's value (the file is left unchanged)
//	file has none, no flag         -> none
func ReconcileExecuteEnv(flagEnv string, flagSet bool, fileEnv string, fileHas bool) (effective string, mismatch *EnvMismatch) {
	flagGiven := flagSet && flagEnv != ""
	if !flagGiven {
		return fileEnv, nil // the file decides (its value, or none)
	}
	if !fileHas {
		return flagEnv, nil // the flag names this execute; the file is left as it is
	}
	if fileEnv == flagEnv {
		return flagEnv, nil
	}
	return "", &EnvMismatch{FileEnv: fileEnv, FlagEnv: flagEnv}
}

// WriteEnvOnPrime records value as the single top-level environment: line of the
// result file at path, inside the "GTMS contract (do not edit)" block (Owner
// Decision 3): after the top-level run: line when there is one, else after the
// top-level framework: line, else appended as a final line. It first removes EVERY
// top-level environment: line the file carries (a prime adapter may have written
// its own, anywhere, possibly more than once), then inserts GTMS's. With an empty
// value it only removes; the file then carries no environment line.
//
// The work is LINE-BASED on purpose: the file may momentarily hold two
// environment: keys (a custom adapter that stamps one on a file GTMS will stamp
// again), which a strict YAML parser rejects -- so this must not yaml.Unmarshal to
// find the lines. Every other byte, the line endings and the file's permissions
// are preserved, and a no-op leaves the file byte-identical and unwritten
// (ENH-249 AC10). The replacement is atomic (same-dir temp + rename) and refuses a
// non-regular leaf, mirroring runlabel.WriteRunLine.
func WriteEnvOnPrime(path, value string) error {
	plain, perr := fileguard.InspectPlain(path)
	if perr != nil {
		return perr // a link/special leaf is refused, as the run writer refuses it
	}
	if !plain {
		// The file does not exist. With no value there is nothing to write; with a
		// value, surface the not-exist read error (the adapter failed to produce it).
		if value == "" {
			return nil
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && value == "" {
			return nil
		}
		return err
	}
	perm := os.FileMode(0o644)
	if fi, statErr := os.Stat(path); statErr == nil {
		perm = fi.Mode().Perm()
	}

	eol := detectEOL(data)
	lines := splitKeepEOL(data)

	// 1. Drop every top-level environment key, header line AND its full value span, so a
	//    block scalar (environment: |) or a multi-line quoted value leaves no orphaned
	//    continuation line behind (CODEX-003).
	kept := removeTopLevelKeySpans(lines, "environment")

	// 2. Insert GTMS's line (when there is a value) after run:, else framework:.
	if value != "" {
		envLine := "environment: " + yamlDoubleQuoted(value)
		anchor := lastIndexOfTopLevelKey(kept, "run")
		if anchor < 0 {
			anchor = lastIndexOfTopLevelKey(kept, "framework")
		}
		if anchor >= 0 {
			if lineEOL(kept[anchor]) == "" {
				// The anchor was the final line with no terminator: give it one.
				kept[anchor] = kept[anchor] + eol
			}
			inserted := make([]string, 0, len(kept)+1)
			inserted = append(inserted, kept[:anchor+1]...)
			inserted = append(inserted, envLine+eol)
			inserted = append(inserted, kept[anchor+1:]...)
			kept = inserted
		} else {
			// No anchor: append at the end, ensuring the file ends with an EOL first.
			if len(kept) > 0 && lineEOL(kept[len(kept)-1]) == "" {
				kept[len(kept)-1] = kept[len(kept)-1] + eol
			}
			kept = append(kept, envLine+eol)
		}
	}

	candidate := strings.Join(kept, "")
	if candidate == string(data) {
		return nil // nothing changed -- leave the file byte-identical and untouched
	}
	return safeReplaceFile(path, []byte(candidate), perm)
}

// isTopLevelKeyLine reports whether a split line is a column-1 "<key>:" line.
func isTopLevelKeyLine(line, key string) bool {
	rest := strings.TrimRight(line, "\r\n")
	return rest == key+":" || strings.HasPrefix(rest, key+": ") || strings.HasPrefix(rest, key+":\t")
}

// removeTopLevelKeySpans returns lines with every top-level "<key>:" entry removed in full --
// the header line and its value's continuation lines (a block scalar's or a multi-line quoted
// scalar's indented body). The span ends at the next top-level entity: a column-1, non-blank
// line (another key, a comment, a document marker) or a blank line (kept, so a separator between
// the contract block and the body survives) or EOF. This tolerates a file that momentarily holds
// more than one such key (a prime adapter that stamped its own environment), which a strict YAML
// parser would reject -- so it must stay line-based and not yaml.Unmarshal (CODEX-003 / ENH-249 T2).
func removeTopLevelKeySpans(lines []string, key string) []string {
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		if !isTopLevelKeyLine(lines[i], key) {
			out = append(out, lines[i])
			i++
			continue
		}
		i++ // drop the header line
		for i < len(lines) {
			body := strings.TrimRight(lines[i], "\r\n")
			if body == "" {
				break // a blank line ends the span and is kept
			}
			if body[0] == ' ' || body[0] == '\t' {
				i++ // indented continuation of the value: drop it
				continue
			}
			break // a column-1 non-blank line: the next top-level entity
		}
	}
	return out
}

// lastIndexOfTopLevelKey returns the index of the last column-1 "<key>:" line, or
// -1. The contract block carries each of run: and framework: once, so first/last
// coincide; last is used so a trailing contract key is the anchor.
func lastIndexOfTopLevelKey(lines []string, key string) int {
	idx := -1
	for i, ln := range lines {
		if isTopLevelKeyLine(ln, key) {
			idx = i
		}
	}
	return idx
}

// yamlDoubleQuoted renders s as a YAML double-quoted scalar: `"staging"` for a
// plain value, and correctly escaped (\t, \n, \xNN, \", \\) for a value with
// characters that need it, so the written line reads back as exactly s. Go's %q is
// NOT used because its escape set is not YAML's; a yaml.Node round-trips exactly.
func yamlDoubleQuoted(s string) string {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s, Style: yaml.DoubleQuotedStyle}
	out, err := yaml.Marshal(n)
	if err != nil {
		// Unreachable for a scalar node; keep a safe fallback that still quotes.
		return "\"" + strings.ReplaceAll(strings.ReplaceAll(s, "\\", "\\\\"), "\"", "\\\"") + "\""
	}
	return strings.TrimRight(string(out), "\n")
}

// detectEOL returns the line ending used by content: CRLF if any is present, else LF.
func detectEOL(content []byte) string {
	if strings.Contains(string(content), "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// splitKeepEOL splits data into lines, each retaining its own terminator (the last
// line has none when the file does not end with a newline).
func splitKeepEOL(data []byte) []string {
	var lines []string
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			lines = append(lines, string(data[start:i+1]))
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, string(data[start:]))
	}
	return lines
}

// lineEOL returns the terminator a split line carries ("\r\n", "\n", or "").
func lineEOL(line string) string {
	switch {
	case strings.HasSuffix(line, "\r\n"):
		return "\r\n"
	case strings.HasSuffix(line, "\n"):
		return "\n"
	default:
		return ""
	}
}

// safeReplaceFile atomically replaces path with data via a same-directory temp
// file and os.Rename, preserving the file's mode. It mirrors the established
// atomic-write pattern (internal/runlabel.safeReplaceFile,
// internal/scaffold.writeFileAtomic): atomic, no in-place truncation,
// hard-link-safe. The caller has already refused a non-regular leaf via
// fileguard.InspectPlain.
func safeReplaceFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gtms-envlabel-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once the rename has succeeded
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
