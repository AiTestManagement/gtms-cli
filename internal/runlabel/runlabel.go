// Package runlabel holds the ENH-240 run-label rules: the name grammar (Owner
// Decision 2), reading and classifying the run: value in a manual result file
// (Decision 3 second table / AC6 / AC12a), reconciling a --run flag with that value
// (Decision 3 first table), and the byte-careful edits GTMS makes to a tester's result
// file (Decision 4 / --reassign-run / AC5a).
//
// It is pure logic with no CLI or adapter dependencies, so the thin CLI layer and the
// invoker can both call it (CLAUDE rule 1).
package runlabel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
	"gopkg.in/yaml.v3"
)

// nameRule is Owner Decision 2: 1 to 64 characters; lower-case letters, digits, dot,
// hyphen and underscore; the first character a letter or a digit.
var nameRule = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// RuleText states, in prose, what a run name may contain. Error messages embed it so
// a refusal always tells the user the rule (ENH-240 AC2).
const RuleText = "a run name must be 1 to 64 characters using only lower-case letters, digits, dot (.), hyphen (-) and underscore (_), and must start with a letter or a digit"

// IsValidName reports whether name satisfies the Decision 2 rule.
func IsValidName(name string) bool { return nameRule.MatchString(name) }

// ValidateName returns nil when name is a valid run label, else an error that names
// --run and states the rule (ENH-240 AC2).
func ValidateName(name string) error {
	if nameRule.MatchString(name) {
		return nil
	}
	if name == "" {
		return fmt.Errorf("--run needs a name: %s", RuleText)
	}
	return fmt.Errorf("invalid --run name %q: %s", name, RuleText)
}

// FileRunError is a refusal raised while reading or editing the run: value in a manual
// result file that IS a valid YAML document (CLAUDE-001 / #7: a read or parse failure is
// NOT a FileRunError -- it falls through so the adapter reports the broken file as
// before). Kind selects the message: "not-text" (a number/yes-no/date -- quote it),
// "rule" (text that breaks the rule, or a list/mapping), "duplicate" (more than one
// top-level run key -- AC5 requires exactly one), "not-plain" (the run key is not a plain
// single-line scalar GTMS can safely rewrite), or "unsafe-leaf" (the result file is a
// symlink or other non-regular file).
type FileRunError struct {
	Path string
	Kind string
	Raw  string // the offending value as written (best effort)
}

func (e *FileRunError) Error() string {
	switch e.Kind {
	case "not-text":
		return fmt.Sprintf("the run: value in %s is not text (it reads as a number, a yes/no value or a date). Put the run name in quotes, for example run: \"%s\", then retry.", e.Path, e.Raw)
	case "duplicate":
		return fmt.Sprintf("%s has more than one top-level run: key; a result file may carry exactly one. Remove the extra run: line(s) and retry.", e.Path)
	case "not-plain":
		return fmt.Sprintf("the run: key in %s is not a plain single-line value GTMS can rewrite safely. Make it a single line, for example run: \"<name>\", and retry.", e.Path)
	case "unsafe-leaf":
		return fmt.Sprintf("%s is not a regular file (it is a symlink or other special file); GTMS will not write a run label through it.", e.Path)
	default:
		return fmt.Sprintf("the run name in %s is invalid: %s", e.Path, RuleText)
	}
}

// IsFileRunError reports whether err is (or wraps) a *FileRunError, i.e. a refusal about
// a VALID result file's run value, as opposed to a read/parse failure of the file. The
// CLI refuses only on a FileRunError; on any other error it falls through so the adapter
// reports the broken file (ENH-240 #7 / AC9 / AC12).
func IsFileRunError(err error) bool {
	var fre *FileRunError
	return errors.As(err, &fre)
}

// runPair is a top-level run: key node paired with its value node.
type runPair struct {
	key *yaml.Node
	val *yaml.Node
}

// topLevelRunPairs returns every top-level (column-1) run key/value pair in the document.
func topLevelRunPairs(doc *yaml.Node, key string) []runPair {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil
	}
	var pairs []runPair
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			pairs = append(pairs, runPair{key: root.Content[i], val: root.Content[i+1]})
		}
	}
	return pairs
}

// ClassifyFileRun reads the top-level run: value of the manual result file at path and
// classifies it per Owner Decision 3 (second table) and AC12a:
//
//   - no run key / null (null, ~) / empty string ("" or bare `run:`) -> no name
//   - quoted or plain non-empty text that satisfies the rule            -> that name
//   - unquoted number / yes-no / date (not text)                        -> *FileRunError{Kind:"not-text"}
//   - text that breaks the rule, or a list or a mapping                 -> *FileRunError{Kind:"rule"}
//   - more than one top-level run key                                   -> *FileRunError{Kind:"duplicate"}
//
// A missing file surfaces as a read error with os.IsNotExist true; a malformed YAML
// document surfaces as a plain parse error (NEITHER is a *FileRunError), so the caller
// can fall through and let the adapter report the broken file (ENH-240 #7).
func ClassifyFileRun(path string) (name string, hasName bool, err error) {
	// CODEX-001 (cycle 2): Lstat the leaf BEFORE reading, and refuse a symlink, FIFO or
	// other non-regular file, the same policy WriteRunLine applies -- so a crafted link at
	// the result-file path is never read through. (An ancestor-directory / junction check
	// is deliberately NOT added here: that gap predates ENH-240 and applies to every GTMS
	// write into gtms/manual/records; see REV-312, owner follow-up.) os.IsNotExist falls
	// through to the ReadFile not-exist error below so callers keep the not-exist path.
	if fi, lerr := os.Lstat(path); lerr == nil && !fi.Mode().IsRegular() {
		return "", false, &FileRunError{Path: path, Kind: "unsafe-leaf"}
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return "", false, readErr
	}
	var doc yaml.Node
	if uErr := yamldecode.Unmarshal(data, &doc); uErr != nil {
		return "", false, fmt.Errorf("parsing %s: %w", path, uErr)
	}
	name, hasName, kind, raw := classifyRunDoc(&doc)
	if kind != "" {
		return "", false, &FileRunError{Path: path, Kind: kind, Raw: raw}
	}
	return name, hasName, nil
}

// classifyRunDoc applies the Decision 2 / AC12a rule to the top-level run: value
// of a parsed YAML document. It returns the name and hasName for an acceptable
// value, or a non-empty kind ("duplicate", "rule", "not-text") with the offending
// raw value for a bad one. It is the shared core of ClassifyFileRun (manual result
// file) and ClassifyRunBytes (committed execution record, ENH-243 CODEX-001), so
// both reject the SAME unquoted number / yes-no / date forms that yaml.v3 would
// otherwise coerce into a string.
func classifyRunDoc(doc *yaml.Node) (name string, hasName bool, kind, raw string) {
	pairs := topLevelRunPairs(doc, "run")
	if len(pairs) > 1 {
		return "", false, "duplicate", ""
	}
	if len(pairs) == 0 {
		return "", false, "", "" // no run key
	}
	valNode := pairs[0].val
	switch valNode.Kind {
	case yaml.ScalarNode:
		switch valNode.Tag {
		case "!!null":
			return "", false, "", "" // null, ~, or bare `run:`
		case "!!str":
			if valNode.Value == "" {
				return "", false, "", "" // run: "" -> no name
			}
			if !nameRule.MatchString(valNode.Value) {
				return "", false, "rule", valNode.Value
			}
			return valNode.Value, true, "", ""
		default:
			// !!int, !!bool, !!timestamp, !!float -- an unquoted value that reads as
			// something other than text.
			return "", false, "not-text", valNode.Value
		}
	default:
		// A sequence or mapping.
		return "", false, "rule", ""
	}
}

// ClassifyRunBytes classifies the top-level run: value of a YAML document given
// its raw bytes, by the SAME rule ClassifyFileRun applies to a manual result file
// (ENH-243 CODEX-001). It returns hasName=false with a nil error for an absent,
// null or empty value; the name for a quoted/plain !!str that satisfies the rule;
// and a non-nil error for any form the run-label contract rejects -- an unquoted
// number, yes/no value or date, a value that breaks the name rule, a list or
// mapping, or more than one top-level run key. A parse failure is returned as-is.
// Unlike ClassifyFileRun it does no filesystem work and its error carries no path,
// because the caller (the execution-record reader) builds its own message.
func ClassifyRunBytes(data []byte) (name string, hasName bool, err error) {
	var doc yaml.Node
	if uErr := yamldecode.Unmarshal(data, &doc); uErr != nil {
		return "", false, uErr
	}
	n, has, kind, raw := classifyRunDoc(&doc)
	if kind != "" {
		return "", false, &FileRunError{Kind: kind, Raw: raw}
	}
	return n, has, nil
}

// MismatchRefusal is returned by ReconcileExecuteRun when a --run disagrees with the
// name the result file already carries and --reassign-run was not given (Owner Decision
// 3, third row). The caller formats the user-facing message (it knows the file path and
// the flag name).
type MismatchRefusal struct {
	FileRun string // the name in the file (BUG-249: or the primed run, when LineGone)
	FlagRun string // the name on --run
	// LineGone marks a BUG-249 case-6 mismatch: the result file LOST its run: line and the
	// mismatch is between the latest completed prime's run (FileRun) and --run (FlagRun).
	// The caller prints the lost-line hint for this case, not the intact-file hint (whose
	// wording a spec pins). The message line is identical either way.
	LineGone bool
}

// ReconcileExecuteRun applies the first table of Owner Decision 3. It returns the
// effective run name, whether the file's run: line must be rewritten (only under
// --reassign-run on a genuine mismatch), and a non-nil refusal when execute must stop
// before writing anything. fileName/fileHasName come from ClassifyFileRun.
func ReconcileExecuteRun(flagRun string, flagSet bool, fileName string, fileHasName, reassign bool) (effective string, needRewrite bool, refusal *MismatchRefusal) {
	if !flagSet {
		// No flag: the file decides (rows R1, R5). An unnamed file means no run.
		return fileName, false, nil
	}
	if !fileHasName {
		// Flag set, file unnamed: the flag names this execute; the file is left as the
		// tester wrote it, with or without --reassign-run (row R4 / tc-dcf2a52c unnamed).
		return flagRun, false, nil
	}
	if fileName == flagRun {
		return flagRun, false, nil // rows R2 / same
	}
	// Genuine mismatch (row R3).
	if reassign {
		return flagRun, true, nil
	}
	return "", false, &MismatchRefusal{FileRun: fileName, FlagRun: flagRun}
}

// LostLineRefusal is returned by ReconcileExecuteRunWithPrime for BUG-249 Decision 3: the
// result file is valid YAML with no run: line, GTMS can see that the latest completed prime
// of this test case was under a run, and no --run was given. Execute must stop before
// writing anything. PrimedRun is the run GTMS saw; the caller formats the message (it knows
// the test case ID and the file path).
type LostLineRefusal struct {
	PrimedRun string // the run of the latest completed prime
}

// ReconcileExecuteRunWithPrime layers the BUG-249 Decision 3 / Decision 4 primed-run
// knowledge over ReconcileExecuteRun. primedRun / primedKnown come from
// task.LatestCompletePrimeRun: primedKnown is true only when the latest completed prime of
// this test case carried a non-empty run. The caller passes primedKnown=false whenever it
// cannot trust the file (missing / unreadable / malformed): there the result is exactly
// ReconcileExecuteRun's, so today's behaviour is preserved (Decision 8).
//
//   - file carries a run: line (fileHasName) -> the file governs (table rows 1-3); delegate.
//   - file has no run: line and no prime known -> as today (rows 7-12, 15); delegate unnamed.
//   - file has no run: line and a prime for X is known:
//   - no --run        -> LostLineRefusal{X} (row 4), effective "".
//   - --run X / --run Y -> treated as if the file carried X: delegate with fileName=X,
//     fileHasName=true (rows 5, 6; mismatch + --reassign-run as today).
func ReconcileExecuteRunWithPrime(flagRun string, flagSet bool, fileName string, fileHasName, reassign bool, primedRun string, primedKnown bool) (effective string, needRewrite bool, mismatch *MismatchRefusal, lost *LostLineRefusal) {
	if fileHasName || !primedKnown {
		eff, rw, mm := ReconcileExecuteRun(flagRun, flagSet, fileName, fileHasName, reassign)
		return eff, rw, mm, nil
	}
	// File has no run: line but a completed prime under primedRun is known.
	if !flagSet {
		return "", false, nil, &LostLineRefusal{PrimedRun: primedRun}
	}
	eff, rw, mm := ReconcileExecuteRun(flagRun, flagSet, primedRun, true, reassign)
	if mm != nil {
		// Case 6: a mismatch from a lost-line file. Mark it so the caller gives the
		// lost-line hint (BUG-249 CLAUDE-001). The message line is unchanged.
		mm.LineGone = true
	}
	return eff, rw, mm, nil
}

// detectEOL returns the line ending used by content: CRLF if any is present, else LF.
func detectEOL(content []byte) string {
	if strings.Contains(string(content), "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// splitKeepEOL splits data into lines, each retaining its own terminator (the last line
// has none when the file does not end with a newline).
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

// WriteRunLine sets the top-level run: line of the file at path to run: "<name>" and
// replaces an existing top-level run: line IN PLACE by its parsed line number, or appends
// one as a new final line, keeping every other byte, the line endings and the file's
// permissions unchanged (ENH-240 Decision 4 / AC5a). The name is always double-quoted.
//
// Safety (CODEX-001 / CLAUDE-002, #1): the replacement is written to a same-directory
// temp file and renamed over the target, so it is atomic and never a partial in-place
// truncation, and a hard-linked twin keeps the old content (mirrors scaffold.writeFileAtomic,
// REV-165). A non-regular leaf (symlink or special file) is refused, matching the strictest
// existing link policy in the repo (the BUG-209 safe-handoff writer).
//
// Robustness (CODEX-006 / CLAUDE-004, #6): the target line is found from the parsed YAML
// node, not a regex, and GTMS refuses to rewrite a file with more than one top-level run
// key or a run value that is not a plain single-line scalar, rather than risk producing a
// file that no longer parses.
func WriteRunLine(path, name string) error {
	fi, lerr := os.Lstat(path)
	if lerr == nil && !fi.Mode().IsRegular() {
		return &FileRunError{Path: path, Kind: "unsafe-leaf"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if lerr == nil {
		perm = fi.Mode().Perm()
	}
	line := fmt.Sprintf("run: %q", name) // %q yields double quotes, e.g. run: "a"

	var doc yaml.Node
	if uErr := yamldecode.Unmarshal(data, &doc); uErr != nil {
		return fmt.Errorf("parsing %s: %w", path, uErr)
	}
	pairs := topLevelRunPairs(&doc, "run")
	if len(pairs) > 1 {
		return &FileRunError{Path: path, Kind: "duplicate"}
	}

	if len(pairs) == 1 {
		k, v := pairs[0].key, pairs[0].val
		// Only a plain single-line run: at column 0 may be rewritten. Refuse when the key
		// is not top-level, when the value is a collection (a list or mapping), when it is
		// a block scalar (literal | or folded >), or when it begins on a later line -- any
		// of which could span lines GTMS must not clobber.
		if k.Column != 1 || !isPlainSingleLineValue(v, k.Line) {
			return &FileRunError{Path: path, Kind: "not-plain"}
		}
		lines := splitKeepEOL(data)
		idx := k.Line - 1
		if idx < 0 || idx >= len(lines) {
			return &FileRunError{Path: path, Kind: "not-plain"}
		}
		lines[idx] = line + lineEOL(lines[idx])
		candidate := []byte(strings.Join(lines, ""))
		// CODEX-004 (cycle 2): isPlainSingleLineValue misses a value whose whole span is
		// not on the key's line -- e.g. a multi-line double-quoted scalar that begins on
		// the run: line. Reparse the candidate and refuse unless it still parses, carries
		// exactly the intended run value, and every OTHER top-level entry is unchanged.
		if !runReplaceIsClean(data, candidate, name) {
			return &FileRunError{Path: path, Kind: "not-plain"}
		}
		return safeReplaceFile(path, candidate, perm)
	}

	// No run key. BUG-249 Decision 2: insert the run: line directly after the top-level
	// framework: line -- the last line of the "GTMS contract (do not edit)" block -- so an
	// agent or tool that keeps that block keeps the run, and steps appended at the end of
	// the file no longer follow the run: line and break it. The candidate is verified with
	// runReplaceIsClean before it is written; on a pathological file where the insert is
	// not clean we fall back to the end-append path below (it always produces a valid
	// file). With no single framework: anchor we append at the end, exactly as before.
	if fpairs := topLevelRunPairs(&doc, "framework"); len(fpairs) == 1 {
		fk := fpairs[0].key
		lines := splitKeepEOL(data)
		idx := fk.Line - 1
		if fk.Column == 1 && idx >= 0 && idx < len(lines) {
			eol := lineEOL(lines[idx])
			if eol == "" {
				// framework was the final line with no terminator: give it one, using the
				// file's own EOL, so the inserted line stands on its own.
				eol = detectEOL(data)
				lines[idx] = lines[idx] + eol
			}
			inserted := make([]string, 0, len(lines)+1)
			inserted = append(inserted, lines[:idx+1]...)
			inserted = append(inserted, line+eol)
			inserted = append(inserted, lines[idx+1:]...)
			candidate := []byte(strings.Join(inserted, ""))
			if runReplaceIsClean(data, candidate, name) {
				return safeReplaceFile(path, candidate, perm)
			}
			// Not clean: fall through to the end-append path.
		}
	}

	// No run key and no framework anchor: append as a new final line using the file's own
	// EOL, ensuring the file ends with an EOL first so the new line stands on its own.
	eol := detectEOL(data)
	out := make([]byte, 0, len(data)+len(line)+2*len(eol))
	out = append(out, data...)
	if len(data) > 0 && !strings.HasSuffix(string(data), eol) {
		out = append(out, []byte(eol)...)
	}
	out = append(out, []byte(line)...)
	out = append(out, []byte(eol)...)
	return safeReplaceFile(path, out, perm)
}

// isPlainSingleLineValue reports whether a mapping value node is a scalar that sits
// wholly on keyLine and is safe to rewrite as a single `run: "<name>"` line. A null value
// (a bare `run:` the prime path may replace) counts. A collection, a block scalar
// (literal/folded), or a value beginning on a later line does not.
func isPlainSingleLineValue(v *yaml.Node, keyLine int) bool {
	if v == nil {
		return true
	}
	if v.Kind != yaml.ScalarNode {
		return false
	}
	if v.Style == yaml.LiteralStyle || v.Style == yaml.FoldedStyle {
		return false
	}
	if v.Line > keyLine {
		return false
	}
	return true
}

// runReplaceIsClean verifies a candidate replacement before it is written (CODEX-004,
// cycle 2): it must still parse, carry exactly one top-level run key whose value is the
// intended name as text, and leave every other top-level entry unchanged from original.
// This catches a multi-line quoted run value whose later lines a single-line replace would
// orphan.
func runReplaceIsClean(original, candidate []byte, name string) bool {
	var cdoc yaml.Node
	if err := yamldecode.Unmarshal(candidate, &cdoc); err != nil {
		return false
	}
	cpairs := topLevelRunPairs(&cdoc, "run")
	if len(cpairs) != 1 {
		return false
	}
	cv := cpairs[0].val
	if cv == nil || cv.Kind != yaml.ScalarNode || cv.Tag != "!!str" || cv.Value != name {
		return false
	}
	om, oerr := mapWithoutRun(original)
	cm, cerr := mapWithoutRun(candidate)
	if oerr != nil || cerr != nil {
		return false
	}
	return reflect.DeepEqual(om, cm)
}

// mapWithoutRun unmarshals data as a mapping and returns it with the run key removed.
func mapWithoutRun(data []byte) (map[string]interface{}, error) {
	var m map[string]interface{}
	if err := yamldecode.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]interface{}{}
	}
	delete(m, "run")
	return m, nil
}

// safeReplaceFile atomically replaces path with data via a same-directory temp file and
// os.Rename, preserving the file's mode (CODEX-001 / CODEX-003). This mirrors the repo's
// established general atomic-write pattern (internal/scaffold.writeFileAtomic,
// internal/scaffold.writeConfigAtomic): atomic, no in-place truncation, hard-link-safe. A
// failure leaves the original intact and no temp file behind; the caller has already
// refused a non-regular leaf.
//
// It preserves exactly what those general writers preserve -- the Unix mode. No existing
// GTMS primitive preserves the Windows DACL / owner for a file OUTSIDE .gtms/results: the
// only DACL-preserving writer (internal/result's safe-handoff writer) is bound to the
// results directory and cannot write gtms/manual/records. The manual result file is
// written by prime through the same mode-only pattern, so this matches every other GTMS
// write to that path. DACL/owner preservation here would require new ACL code; see REV-312
// (owner follow-up, not built here).
func safeReplaceFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gtms-runlabel-*")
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

// VerifyOrWriteRunOnPrime records name on the manual result file after a successful
// prime (ENH-240 Decision 4): if the file already carries the same name as text it is
// left untouched; if the prime adapter wrote a different or invalid run the prime fails
// (an error is returned); otherwise GTMS inserts the run: line itself.
func VerifyOrWriteRunOnPrime(path, name string) error {
	existing, hasName, err := ClassifyFileRun(path)
	if err != nil {
		if os.IsNotExist(err) {
			return err
		}
		// The adapter wrote a run value that is not a valid name (not-text / rule / list
		// / mapping / duplicate / unparseable): the prime fails rather than overwrite it
		// silently.
		return fmt.Errorf("the prime adapter wrote an invalid run label into the result file: %w", err)
	}
	if hasName {
		if existing == name {
			return nil // adapter already wrote the same name; leave the file as it is
		}
		return fmt.Errorf("the prime adapter wrote a different run label (%q) than requested (%q)", existing, name)
	}
	return WriteRunLine(path, name)
}
