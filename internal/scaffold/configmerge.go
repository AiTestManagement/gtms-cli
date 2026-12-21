package scaffold

// ENH-238: the byte-preserving gtms.config merge engine. Every init route that
// writes an EXISTING gtms.config keeps the user's file and adds only what is new,
// as a text splice over the user's raw bytes. The Config struct is never
// re-marshalled on these routes: yaml.Marshal drops comments, reorders keys,
// drops unknown keys and normalises quoting and EOL, which OD3/AC1/AC3/AC4/AC13
// forbid. This file is pure (no filesystem) so the plan is unit-testable; the
// apply/backup/atomic-write lives in configapply.go.

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
	"gopkg.in/yaml.v3"
)

// mergeFlags drives planConfigMerge.
type mergeFlags struct {
	shippedNode     *yaml.Node        // shipped preset (or manual-for-demo) config, remapped to activeParent; may be nil
	demoSeed        bool              // a --demo route: add demo adapters / demo_seeded
	seeded          bool              // the project is already demo-seeded (demo_seeded: true)
	nameOverride    *string           // OD8: explicit --name
	repoOverride    *string           // OD8: explicit --repo
	guidanceSet     *bool             // OD13: --guidance-off/--guidance-on (nil = no change)
	activeParent    string            // OD16: active GTMS parent ("gtms" or a renamed folder)
	currentDefaults map[string]string // current shipped defaults.<command> (OD7 comparison)
	catalogue       *presetCatalogue  // OD6/OD7 catalogue (defaults to the per-preset catalogue for `preset`)
	forceRoute      bool              // a --force refresh route: OD7 notes and OD16 remap apply

	// ENH-237. preset is the project's resolved preset (manual/bats/playwright) on a
	// force route; it scopes the OD7/OD8 "shipped before" catalogue to that preset
	// (OD7/OD8). presetWriteBack is the preset value to record in project.preset on
	// this run (OD2); "" means no write-back (fresh routes splice the field into the
	// whole config instead, and a recorded field is never rewritten).
	preset          string
	presetWriteBack string
}

// mergePlan is the outcome of planning a merge (no side effects applied yet).
type mergePlan struct {
	changed           bool
	mergedText        []byte   // the spliced result (nil when unsafe/unchanged)
	addedKeyPaths     []string // OD17 Updated block (added key paths, in order)
	staleNotes        []string // OD7 key paths, e.g. "defaults.create"
	overrides         []string // OD8 override report lines
	remappedPaths     []string // OD16 key paths whose value was remapped
	demoSeededChanged bool     // decision 29: demo_seeded flipped false->true
	unsafe            bool     // decision 23: insert target is flow/anchored/aliased
	unsafeReason      string
	invalidMerged     bool   // OD9: merged text fails validation
	companionText     []byte // for unsafe/invalidMerged: full merged text for .gtms-new
}

// demoAdapterSpec is one shipped demo adapter entry (OD10). Field lines are
// hardcoded to the byte-exact shipped shape so the merge output matches today's
// demo config (the demo acceptance rails grep these lines verbatim).
type demoAdapterSpec struct {
	command string
	name    string
	fields  []string // e.g. {"mode: sync", "script: _demo/adapters/create-demo.sh"}
}

// demoAdapterSpecs is the shipped --demo adapter set (OD10). Order fixed for
// deterministic output.
var demoAdapterSpecs = []demoAdapterSpec{
	{"create", "demo", []string{"mode: sync", "script: _demo/adapters/create-demo.sh"}},
	{"automate", "demo-sh", []string{"mode: sync", "script: _demo/adapters/automate-demo-sh.sh"}},
	{"automate", "demo-cmd", []string{"mode: sync", "script: _demo/adapters/automate-demo-cmd.sh"}},
	{"execute", "demo-sh", []string{"mode: sync", "command: sh {artefact_file}"}},
	{"execute", "demo-cmd", []string{"mode: sync", "command: cmd /c {artefact_file}"}},
}

// --- physical-line model (byte-exact; preserves per-line CRLF/LF and trailing newline) ---

// physLine is one physical line: its content without the terminator, plus the
// exact terminator that followed it ("\r\n", "\n", or "" for a final line with
// no trailing newline). Keeping each line's own terminator means a merge never
// normalises a mixed-EOL file: unchanged lines keep their exact bytes (OD3/AC3).
type physLine struct {
	text string
	eol  string
}

// splitPhysicalLines splits content into physical lines, preserving each line's
// terminator, and reports the dominant EOL to use for inserted lines (CRLF if the
// file contains any CRLF, else LF). An all-CRLF or all-LF file round-trips exactly
// through joinPhysicalLines; a mixed file keeps every original line's terminator.
func splitPhysicalLines(content []byte) (lines []physLine, dominant string) {
	dominant = "\n"
	if bytes.Contains(content, []byte("\r\n")) {
		dominant = "\r\n"
	}
	s := string(content)
	for {
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			if s != "" { // trailing content with no final newline
				lines = append(lines, physLine{text: s, eol: ""})
			}
			break
		}
		seg := s[:idx]
		eol := "\n"
		if strings.HasSuffix(seg, "\r") {
			seg = seg[:len(seg)-1]
			eol = "\r\n"
		}
		lines = append(lines, physLine{text: seg, eol: eol})
		s = s[idx+1:]
	}
	return lines, dominant
}

func joinPhysicalLines(lines []physLine) []byte {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return []byte(b.String())
}

// scalarValueEnd returns the index in line just past the scalar value that starts
// at start (0-based), so the trailing whitespace and any ` # comment` after the
// value can be preserved across an in-place value replacement (OD3). It handles
// double-quoted (with backslash escapes), single-quoted (with '' escapes) and
// plain scalars (a plain scalar ends at a whitespace-preceded '#' comment or EOL,
// with trailing whitespace trimmed off the value).
func scalarValueEnd(line string, start int) int {
	if start < 0 || start >= len(line) {
		return len(line)
	}
	switch line[start] {
	case '"':
		for i := start + 1; i < len(line); i++ {
			if line[i] == '\\' {
				i++
				continue
			}
			if line[i] == '"' {
				return i + 1
			}
		}
		return len(line)
	case '\'':
		for i := start + 1; i < len(line); i++ {
			if line[i] == '\'' {
				if i+1 < len(line) && line[i+1] == '\'' {
					i++
					continue
				}
				return i + 1
			}
		}
		return len(line)
	default:
		end := len(line)
		for i := start; i < len(line); i++ {
			if line[i] == '#' && i > start && (line[i-1] == ' ' || line[i-1] == '\t') {
				end = i
				break
			}
		}
		for end > start && (line[end-1] == ' ' || line[end-1] == '\t') {
			end--
		}
		return end
	}
}

// isNullOrEmptyScalar reports whether a section's value node is a YAML null or an
// empty scalar (e.g. `adapters: null`, `adapters:` with no value). Such a section
// is treated as absent and rebuilt as a proper block, rather than having entries
// spliced beneath the scalar (which would be invalid YAML). A flow mapping such as
// `adapters: {}` is a MappingNode, not a scalar, so it is NOT matched here (it
// stays an unsafe insert target, decision 23).
func isNullOrEmptyScalar(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.ScalarNode {
		return false
	}
	if node.Tag == "!!null" {
		return true
	}
	switch node.Value {
	case "", "~", "null", "Null", "NULL":
		return true
	}
	return false
}

// topLevelKeyIndent returns the indentation (0-based column) of the top-level key
// `key` in root, defaulting to 0. Used to rebuild a `<key>:` line when a null
// section is turned into a block.
func topLevelKeyIndent(root *yaml.Node, key string) int {
	if root == nil {
		return 0
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return root.Content[i].Column - 1
		}
	}
	return 0
}

// --- yaml.Node helpers ---

// maxNodeLine returns the highest 1-based line number occupied by node and its
// descendants. Used to find where a mapping's block ends so an insertion lands
// after its last line.
func maxNodeLine(node *yaml.Node) int {
	if node == nil {
		return 0
	}
	max := node.Line
	for _, c := range node.Content {
		if l := maxNodeLine(c); l > max {
			max = l
		}
	}
	return max
}

// parseConfigNode parses config bytes into the top-level mapping node (or nil).
func parseConfigNode(content []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yamldecode.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil
	}
	return root, nil
}

// nodeIsUnsafeInsertTarget reports whether inserting keys INTO node cannot be
// spliced as text without changing existing bytes (decision 23/29): a flow-style
// mapping (e.g. `adapters: {}`), an anchored mapping, or a node written as an
// alias.
func nodeIsUnsafeInsertTarget(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	if node.Kind == yaml.AliasNode {
		return true
	}
	if node.Anchor != "" {
		return true
	}
	if node.Kind == yaml.MappingNode && node.Style&yaml.FlowStyle != 0 {
		return true
	}
	return false
}

// hasMergeKey reports whether a mapping node carries a YAML merge key (`<<`).
// REV-301/CODEX-001: a merge key in a mapping whose membership the planner checks
// (the adapters section, an adapters command bucket, or defaults) makes the
// literal presence check unreliable and the insert ambiguous, so such a shape is
// classified unsafe (decision 23) rather than merged in place. Only these
// inspected mappings are checked -- a `<<` inside an adapter ENTRY (never
// inspected, never gains fields) does not trip this.
func hasMergeKey(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		k := node.Content[i]
		if k.Tag == "!!merge" || k.Value == "<<" {
			return true
		}
	}
	return false
}

// mergeKeyTargets returns the resolved anchored mapping(s) a mapping's YAML merge key
// (`<<`) pulls in: a single alias (`<<: *a`) or a sequence of aliases (`<<: [*a, *b]`).
// REV-303/CODEX-001: mappingValue does not resolve `<<`, so the planner needs these to
// see the keys the merge already supplies.
func mergeKeyTargets(node *yaml.Node) []*yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	var targets []*yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		k := node.Content[i]
		if k.Tag != "!!merge" && k.Value != "<<" {
			continue
		}
		targets = append(targets, aliasMappingTargets(node.Content[i+1])...)
	}
	return targets
}

// aliasMappingTargets resolves an alias node, or a sequence of alias nodes, to the
// mapping node(s) they point at (skipping anything that does not resolve to a mapping).
func aliasMappingTargets(node *yaml.Node) []*yaml.Node {
	if node == nil {
		return nil
	}
	switch node.Kind {
	case yaml.AliasNode:
		if node.Alias != nil && node.Alias.Kind == yaml.MappingNode {
			return []*yaml.Node{node.Alias}
		}
	case yaml.SequenceNode:
		var out []*yaml.Node
		for _, c := range node.Content {
			out = append(out, aliasMappingTargets(c)...)
		}
		return out
	case yaml.MappingNode:
		return []*yaml.Node{node}
	}
	return nil
}

// mappingSuppliesKey reports whether a mapping provides key either as a literal child
// or through a YAML merge key (`<<`), resolving the merge target(s) recursively (a merge
// target may itself carry a `<<`). REV-303/CODEX-001: the planner skips a name the merge
// already supplies (ENH-238 add-only-new-keys), so an inserted shipped entry never
// overrides a user's inherited one.
func mappingSuppliesKey(node *yaml.Node, key string) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	if mappingValue(node, key) != nil {
		return true
	}
	for _, t := range mergeKeyTargets(node) {
		if mappingSuppliesKey(t, key) {
			return true
		}
	}
	return false
}

// subtreeHasRemappablePath reports whether node or any descendant has a configPathKey
// scalar value the renamed-folder (OD16) repair would change. REV-303/CLAUDE-001: used
// to detect a gtms/-rooted path reached through a merge key, which the literal repair
// walk cannot see.
func subtreeHasRemappablePath(node *yaml.Node, parent string) bool {
	if node == nil {
		return false
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i]
			v := node.Content[i+1]
			if _, ok := configPathKeys[k.Value]; ok && v.Kind == yaml.ScalarNode {
				if _, changed := remapConfigValue(v.Value, parent); changed {
					return true
				}
			}
			if subtreeHasRemappablePath(v, parent) {
				return true
			}
		}
		return false
	}
	for _, c := range node.Content {
		if subtreeHasRemappablePath(c, parent) {
			return true
		}
	}
	return false
}

// leadingSpaceCount returns the number of leading ASCII spaces in s.
func leadingSpaceCount(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

// blockScalarPhysicalEnd returns the 1-based last physical line of a block scalar
// (literal `|` or folded `>`), which may extend several lines past node.Line (the
// indicator line). It scans the physical lines after the indicator while they are
// blank or indented at least as deep as the content-indentation level. REV-301/CODEX-002:
// maxNodeLine only sees the indicator line, so this is needed to detect an insertion
// anchor that would land inside or just after a multiline body.
//
// REV-302/CODEX-003: when the indicator carries an EXPLICIT indentation indicator
// (`|2`, `>2-`, ...), the content-indentation level is fixed by that digit, not by the
// first content line. Auto-detecting from the first content line is wrong when that
// first line is MORE indented than a later valid content line: the scan would dedent
// too early and an insert could be placed inside the body. With an explicit digit the
// level is (the indicator line's own indentation) + the digit.
func blockScalarPhysicalEnd(node *yaml.Node, lines []physLine) int {
	if node == nil || node.Kind != yaml.ScalarNode || node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
		return 0
	}
	end := node.Line
	contentIndent := -1
	if node.Line-1 >= 0 && node.Line-1 < len(lines) {
		if n, ok := blockScalarExplicitIndent(lines[node.Line-1].text); ok {
			contentIndent = leadingSpaceCount(lines[node.Line-1].text) + n
		}
	}
	for j := node.Line; j < len(lines); j++ { // j is 0-based; node.Line (1-based) index is the indicator line, so j starts at the line after it
		text := lines[j].text
		if strings.TrimSpace(text) == "" {
			continue // a blank line may be inside the block; include only if later content continues
		}
		ind := leadingSpaceCount(text)
		if contentIndent == -1 {
			contentIndent = ind // no explicit indicator: auto-detect from the first content line
		}
		if ind < contentIndent {
			break // dedent: the block ended before this line
		}
		end = j + 1 // 1-based last content line
	}
	return end
}

// blockScalarExplicitIndent parses the explicit indentation indicator digit (1-9) from
// a block scalar indicator line such as `key: |2`, `key: >2-` or `key: |-2`. It returns
// (digit, true) when a digit is present. The indicator header is `|` or `>` optionally
// followed, in either order, by a chomping indicator (`+`/`-`) and a single indentation
// digit. Only the first `|`/`>` on the line is considered (the block indicator).
func blockScalarExplicitIndent(line string) (int, bool) {
	i := strings.IndexAny(line, "|>")
	if i < 0 {
		return 0, false
	}
	for j := i + 1; j < len(line); j++ {
		c := line[j]
		if c == '+' || c == '-' {
			continue // chomping indicator
		}
		if c >= '1' && c <= '9' {
			return int(c - '0'), true
		}
		break // end of the indicator header (whitespace, comment, etc.)
	}
	return 0, false
}

// structuralValueEnd returns the 1-based last physical line a value occupies, derived
// purely from document structure: a value runs from its start line up to the line
// before the next node in document order (boundary). The end advances only on real
// content lines, so trailing blank lines AND trailing comment lines are trimmed (a
// comment or blank line between a value and the next node is not part of the value).
// boundary is the 1-based line where the next construct begins (len(lines)+1 when the
// value is the last thing in the file).
//
// REV-310 cycle 2: this replaces the per-character scanning of non-block-scalar shapes.
// The scanners misread YAML syntax -- an anchor/tag before a quoted value, a multibyte
// prefix (Column is a rune count used as a byte index), a `#` inside a flow collection,
// an apostrophe in an unquoted flow item -- and could place an insert inside a value or
// write an invalid proposal (AC3). Structure needs none of that: quotes, brackets,
// anchors, tags and multibyte text all sit between a value's start line and the next
// node, so the span is correct without reading a single character of syntax.
//
// Trailing comments are trimmed, not kept in the span: the shipped presets put a comment
// block between the last adapter field and `defaults:`, so keeping trailing comments in
// the span would wrongly make a single-line value look multi-line and divert the
// `gtms init --demo` in-place merge (TestInitDemoFromEmptyRepo). An INTERIOR comment line
// -- one with real content after it before the boundary -- is still covered, because a
// later content line advances the end past it (e.g. a column-0 `#` inside a flow list,
// CODEX-003). The one shape this cannot see is a quoted value whose final physical line's
// first non-space byte is `#` (comment-looking content inside the quotes); that is
// recorded in REV-310 as a dismissed edge.
func structuralValueEnd(start, boundary int, lines []physLine) int {
	hi := boundary - 1
	if hi > len(lines) {
		hi = len(lines)
	}
	end := start
	for j := start + 1; j <= hi; j++ { // 1-based lines after the start line
		text := lines[j-1].text
		if isDocumentMarker(text) {
			break // a column-0 `---`/`...` ends the active document; stop before it
		}
		t := strings.TrimLeft(text, " \t")
		if t == "" || strings.HasPrefix(t, "#") {
			continue // a trailing/interior blank or comment line is not value content
		}
		end = j // advance only on a real content line
	}
	return end
}

// isDocumentMarker reports whether line is a YAML document marker at column 0 -- a
// directives-end `---` or a document-end `...` that starts the line and is followed by
// end-of-line or whitespace. REV-310 cycle 3: a gtms.config that ends with such a marker
// must not have root-level inserts relocated AFTER it, or they land in a second document
// that yaml.v3 ignores (the config silently loses the additions). An indented `---`/`...`
// is ordinary content, not a marker, so the column-0 check (no leading space) matters.
func isDocumentMarker(line string) bool {
	if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "...") {
		return len(line) == 3 || line[3] == ' ' || line[3] == '\t'
	}
	return false
}

// recordMultiLineSpan appends a span for node when it is a value that occupies more
// than its start line. Block scalars (| and >) keep their existing indentation-based
// end and reason string (AC12, enh238_rev301_test); flow collections and single-line-or-
// multi-line plain/quoted scalars use the structure-derived end. Block mappings and
// block sequences record no span of their own -- their children are walked separately.
func recordMultiLineSpan(node *yaml.Node, boundary int, lines []physLine, spans *[]multiLineSpan) {
	if node == nil || node.Line < 1 || node.Line > len(lines) {
		return
	}
	var end int
	switch {
	case node.Kind == yaml.ScalarNode && node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		end = blockScalarPhysicalEnd(node, lines)
	case (node.Kind == yaml.SequenceNode || node.Kind == yaml.MappingNode) && node.Style&yaml.FlowStyle != 0:
		end = structuralValueEnd(node.Line, boundary, lines)
	case node.Kind == yaml.ScalarNode:
		end = structuralValueEnd(node.Line, boundary, lines)
	default:
		return // a block mapping/sequence: no span of its own
	}
	if end > node.Line {
		*spans = append(*spans, multiLineSpan{start: node.Line, end: end, reason: multiLineSpanReason(node)})
	}
}

// --- rendering ---

// renderGenericBlock renders a shipped mapping entry (name -> valNode) as config
// lines at baseIndent, using yaml.v3's own 2-space formatting so scalar quoting
// matches what GTMS would otherwise emit.
func renderGenericBlock(name string, valNode *yaml.Node, baseIndent int) ([]string, error) {
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}
	wrapper := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{keyNode, valNode}}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(wrapper); err != nil {
		return nil, err
	}
	_ = enc.Close()
	raw := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	pad := strings.Repeat(" ", baseIndent)
	out := make([]string, len(raw))
	for i, ln := range raw {
		if ln == "" {
			out[i] = ""
		} else {
			out[i] = pad + ln
		}
	}
	return out, nil
}

// renderDemoBlock renders one demo adapter entry at baseIndent with its
// hardcoded field lines (byte-exact shipped shape).
func renderDemoBlock(spec demoAdapterSpec, baseIndent int) []string {
	pad := strings.Repeat(" ", baseIndent)
	fieldPad := strings.Repeat(" ", baseIndent+2)
	out := []string{pad + spec.name + ":"}
	for _, f := range spec.fields {
		out = append(out, fieldPad+f)
	}
	return out
}

// --- planning ---

// lineInsert is one splice: renderedLines inserted after afterLine (1-based line
// in the ORIGINAL user file).
type lineInsert struct {
	afterLine int
	lines     []string
}

// valueReplace is an in-place scalar replacement on line (1-based), from column
// valueCol (1-based) to end-of-line, with newValue. Preserves the exact prefix
// bytes (indentation + key + ": ").
type valueReplace struct {
	line     int
	valueCol int
	newValue string
}

// multiLineSpan is the physical line range a value occupies when it spans more than
// one line (1-based; start is node.Line, end is the last physical line), with the
// reason an insertion anchored inside it cannot be applied to the live file. An
// anchor afterLine is "inside" the span when start <= afterLine < end (an anchor
// exactly at end sits after the whole value and is safe).
type multiLineSpan struct {
	start, end int
	reason     string
}

// multiLineSpanReason returns the decision-23 unsafe message for a value node's shape.
// The block-scalar wording is kept byte-for-byte: enh238_rev301_test asserts the
// reason contains "block scalar" and AC12 requires | and > behaviour to be unchanged.
func multiLineSpanReason(node *yaml.Node) string {
	switch {
	case node.Kind == yaml.ScalarNode && node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		return "a block scalar (| or >) extends to or past the insertion point, so the merge cannot be applied in place"
	case (node.Kind == yaml.SequenceNode || node.Kind == yaml.MappingNode) && node.Style&yaml.FlowStyle != 0:
		return "a bracketed list or mapping extends to or past the insertion point, so the merge cannot be applied in place"
	default:
		return "a value continued across multiple lines extends to or past the insertion point, so the merge cannot be applied in place"
	}
}

// planConfigMerge computes the merge plan for userBytes given flags. It never
// touches the filesystem.
func planConfigMerge(userBytes []byte, flags mergeFlags) (mergePlan, error) {
	cat := flags.catalogue
	if cat == nil {
		cat = activeCatalogueForPreset(flags.preset)
	}
	plan := mergePlan{}

	userNode, err := parseConfigNode(userBytes)
	if err != nil {
		return plan, fmt.Errorf("parsing gtms.config: %w", err)
	}
	if userNode == nil {
		return plan, fmt.Errorf("gtms.config is not a YAML mapping")
	}
	// lines drives the block-scalar span detection below; the splice itself works on
	// its own fresh copy of userBytes (applyConfigSplice), so these lines are never
	// mutated and the dominant EOL is recomputed there.
	lines, _ := splitPhysicalLines(userBytes)

	var inserts []lineInsert
	var replaces []valueReplace
	var nullStrips []valueReplace // null-token removals (key + inline comment kept)

	// stripNullToken turns a `key: null` (or `~`, or a bare `key:`) scalar into a
	// bare `key:` so a block can be nested beneath it. Only the null token and its
	// one separating space are removed (via the scalarValueEnd extent); the key and
	// any trailing inline comment are preserved (OD3/CODEX-003). A bare key
	// (implicit null, no token) is left byte-identical.
	stripNullToken := func(node *yaml.Node) {
		nullStrips = append(nullStrips, valueReplace{line: node.Line, valueCol: node.Column})
	}

	// markUnsafe records a decision-23 unsafe shape (routes the run to the
	// gtms.config.gtms-new companion with a reason, live file untouched). It is kept
	// for the shapes a faithful companion CAN cover (an anchored block adapters mapping,
	// a command-bucket merge key, a block scalar at the insertion point, an empty flow
	// mapping): the live file is left untouched and a complete, valid companion is written.
	markUnsafe := func(reason string) {
		plan.unsafe = true
		plan.unsafeReason = reason
	}

	// refuse records a BUG-227 Decision 2 refusal: a shape a faithful companion CANNOT
	// cover (a non-empty flow mapping, an anchor/alias insert target, an adapters-level
	// merge key supplying an inserted command, or an alias-valued path the OD16 repair
	// would change). planConfigMerge returns this error before any change, so the caller
	// writes nothing -- no companion and no touch of the live gtms.config. The first
	// refusal wins (its shape/key path is the most specific the planner saw first).
	var refusal error
	refuse := func(shape, keyPath string) {
		if refusal == nil {
			refusal = configMergeRefusal(shape, keyPath)
		}
	}

	// BUG-229: collect the physical spans of VALUES that run past their start line -- a
	// block scalar (| or >), a flow list or mapping whose closing bracket is on a later
	// line, or a single/double-quoted or plain scalar continued across lines. After all
	// insertions are planned, any insert whose anchor falls inside a span
	// (start <= afterLine < end) would land inside the value, so the run is classified
	// unsafe and routed to the companion with the span's reason.
	//
	// REV-310 cycle 2: the non-block-scalar ends are derived from document structure, not
	// from scanning characters. `boundary` is the 1-based line where the next construct
	// after a node begins -- the next sibling key/item, or an ancestor's next sibling,
	// bubbled down the recursion, and len(lines)+1 for the last node. A value ends on the
	// last non-blank line before its boundary. This is immune to anchors, tags, comments,
	// quotes, brackets and multibyte text, which the old character scanners misread.
	var multiLineSpans []multiLineSpan
	var collectMultiLineSpans func(n *yaml.Node, boundary int)
	collectMultiLineSpans = func(n *yaml.Node, boundary int) {
		if n == nil {
			return
		}
		recordMultiLineSpan(n, boundary, lines, &multiLineSpans)
		// Recurse only into BLOCK mappings/sequences; a flow collection is covered whole by
		// its own span, and scalars have no children. Each child's boundary is the start
		// line of the following sibling, or this node's own boundary for the last child.
		switch {
		case n.Kind == yaml.MappingNode && n.Style&yaml.FlowStyle == 0:
			for i := 0; i+1 < len(n.Content); i += 2 {
				childBoundary := boundary
				if i+2 < len(n.Content) {
					childBoundary = n.Content[i+2].Line // the next key node
				}
				collectMultiLineSpans(n.Content[i+1], childBoundary)
			}
		case n.Kind == yaml.SequenceNode && n.Style&yaml.FlowStyle == 0:
			for i := 0; i < len(n.Content); i++ {
				childBoundary := boundary
				if i+1 < len(n.Content) {
					childBoundary = n.Content[i+1].Line // the next item node
				}
				collectMultiLineSpans(n.Content[i], childBoundary)
			}
		}
	}
	collectMultiLineSpans(userNode, len(lines)+1)

	adaptersNode := mappingValue(userNode, "adapters")

	// BUG-227 D3: track which inspected mappings an insertion is actually planned
	// INTO, so the merge-key check (below, after realisation) can gate on a real
	// insertion target rather than the mere presence of a `<<` anywhere. A merge key
	// in a mapping nothing is inserted into does not make the run unsafe (decision
	// 29). A `<<` inside an adapter ENTRY is never inspected and never trips this.
	var insertedIntoAdaptersMapping bool           // a new command KEY spliced into the adapters mapping
	insertedIntoCommandBucket := map[string]bool{} // a command bucket gained an adapter entry
	var insertedIntoDefaults bool                  // the defaults mapping gained a key

	// --- adapter command indent helper ---
	// commandKeyIndent is the column (0-based) where a command key such as
	// "  create:" sits under "adapters:". Derived from an existing command, else 2.
	commandKeyIndent := 2
	if adaptersNode != nil && adaptersNode.Kind == yaml.MappingNode && len(adaptersNode.Content) >= 1 {
		commandKeyIndent = adaptersNode.Content[0].Column - 1
	}
	commandChildIndent := func(cmdName string) int {
		cmdNode := mappingValue(adaptersNode, cmdName)
		if cmdNode != nil && cmdNode.Kind == yaml.MappingNode && len(cmdNode.Content) >= 1 {
			return cmdNode.Content[0].Column - 1 // first adapter-name key column
		}
		// Command absent (or empty): adapter names sit one level under the command
		// key, i.e. commandKeyIndent + 2.
		return commandKeyIndent + 2
	}

	// group adapter insertions per command so they share one anchor line
	type adapterInsert struct {
		command string
		name    string
		lines   []string
	}
	var adapterInserts []adapterInsert

	addAdapterInsertion := func(command, name string, rendered []string) {
		adapterInserts = append(adapterInserts, adapterInsert{command, name, rendered})
		plan.addedKeyPaths = append(plan.addedKeyPaths, "adapters."+command+"."+name)
	}

	// addFlatSection plans adding childLines (rendered entry lines) under the
	// top-level section `key`, whose user value node is sectionNode. An absent
	// (nil) or null/empty section is built as a proper block (OD5 "a section
	// entirely absent is added whole"); a block mapping is spliced after its last
	// line; a flow mapping, anchor or alias cannot be merged in place (decision 23).
	addFlatSection := func(key string, sectionNode *yaml.Node, childLines []string) {
		keyIndent := topLevelKeyIndent(userNode, key)
		switch {
		case sectionNode == nil:
			block := append([]string{strings.Repeat(" ", keyIndent) + key + ":"}, childLines...)
			inserts = append(inserts, lineInsert{afterLine: maxNodeLine(userNode), lines: block})
		case isNullOrEmptyScalar(sectionNode):
			stripNullToken(sectionNode)
			inserts = append(inserts, lineInsert{afterLine: sectionNode.Line, lines: childLines})
		case sectionNode.Kind == yaml.MappingNode && !nodeIsUnsafeInsertTarget(sectionNode):
			inserts = append(inserts, lineInsert{afterLine: maxNodeLine(sectionNode), lines: childLines})
		default:
			plan.unsafe = true
			plan.unsafeReason = key + " is written as a flow mapping, anchor or alias and cannot be merged in place"
		}
	}

	// --- 1. generic candidates from shippedNode (preset route) ---
	if flags.shippedNode != nil {
		shippedAdapters := mappingValue(flags.shippedNode, "adapters")
		if shippedAdapters != nil && shippedAdapters.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(shippedAdapters.Content); i += 2 {
				command := shippedAdapters.Content[i].Value
				cmdMap := shippedAdapters.Content[i+1]
				if cmdMap.Kind != yaml.MappingNode {
					continue
				}
				userCmd := mappingValue(adaptersNode, command)
				for j := 0; j+1 < len(cmdMap.Content); j += 2 {
					name := cmdMap.Content[j].Value
					valNode := cmdMap.Content[j+1]
					if userCmd != nil && mappingSuppliesKey(userCmd, name) {
						continue // adapter present (literally or via a merge key): never gains fields (OD5/AC7); REV-303/CODEX-001 add-only-new
					}
					keyPath := "adapters." + command + "." + name
					if cat.keyEverShipped(keyPath) {
						continue // OD6: shipped before and absent => deleted on purpose
					}
					rendered, rErr := renderGenericBlock(name, valNode, commandChildIndent(command))
					if rErr != nil {
						return plan, rErr
					}
					addAdapterInsertion(command, name, rendered)
				}
			}
		}
		// generic defaults candidates (AC9 new-key half)
		shippedDefaults := mappingValue(flags.shippedNode, "defaults")
		userDefaults := mappingValue(userNode, "defaults")
		defaultsChildIndent := 2
		if userDefaults != nil && userDefaults.Kind == yaml.MappingNode && len(userDefaults.Content) >= 1 {
			defaultsChildIndent = userDefaults.Content[0].Column - 1
		}
		var defaultsNewLines []string
		if shippedDefaults != nil && shippedDefaults.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(shippedDefaults.Content); i += 2 {
				key := shippedDefaults.Content[i].Value
				valNode := shippedDefaults.Content[i+1]
				if userDefaults != nil && userDefaults.Kind == yaml.MappingNode && mappingSuppliesKey(userDefaults, key) {
					continue // REV-303/CODEX-001: a default supplied via a merge key is add-only-new too
				}
				keyPath := "defaults." + key
				if cat.keyEverShipped(keyPath) {
					continue
				}
				rendered, rErr := renderGenericBlock(key, valNode, defaultsChildIndent)
				if rErr != nil {
					return plan, rErr
				}
				defaultsNewLines = append(defaultsNewLines, rendered...)
				plan.addedKeyPaths = append(plan.addedKeyPaths, keyPath)
			}
		}
		if len(defaultsNewLines) > 0 {
			addFlatSection("defaults", userDefaults, defaultsNewLines)
			// BUG-227 D3: record a real in-place insertion into the defaults mapping
			// (the only shape that can carry a `<<`). The null/absent/flow branches of
			// addFlatSection do not splice into an existing block mapping, so they
			// cannot be the ambiguous merge-key case.
			if userDefaults != nil && userDefaults.Kind == yaml.MappingNode && !nodeIsUnsafeInsertTarget(userDefaults) {
				insertedIntoDefaults = true
			}
		}
	}

	// --- 2. demo adapter insertions (OD10) ---
	if flags.demoSeed && !flags.seeded {
		for _, spec := range demoAdapterSpecs {
			userCmd := mappingValue(adaptersNode, spec.command)
			if userCmd != nil && mappingSuppliesKey(userCmd, spec.name) {
				continue // already present (literally or via a merge key); REV-303/CODEX-001 add-only-new
			}
			addAdapterInsertion(spec.command, spec.name, renderDemoBlock(spec, commandChildIndent(spec.command)))
		}
	}

	// realise grouped adapter insertions into line inserts, detecting unsafe targets
	byCommand := map[string][]string{}
	commandOrder := []string{}
	for _, ai := range adapterInserts {
		if _, ok := byCommand[ai.command]; !ok {
			commandOrder = append(commandOrder, ai.command)
		}
		byCommand[ai.command] = append(byCommand[ai.command], ai.lines...)
	}
	if len(commandOrder) > 0 {
		switch {
		case adaptersNode == nil:
			// No adapters section at all: build a whole "adapters:" block containing a
			// command header per group, inserted at end of file.
			block := []string{"adapters:"}
			for _, command := range commandOrder {
				block = append(block, strings.Repeat(" ", commandKeyIndent)+command+":")
				block = append(block, byCommand[command]...)
			}
			inserts = append(inserts, lineInsert{afterLine: maxNodeLine(userNode), lines: block})
		case isNullOrEmptyScalar(adaptersNode):
			// `adapters: null` (or empty): an absent section (OD5). Strip only the null
			// token to leave a bare `adapters:` (keeping any inline comment) and build
			// the command blocks beneath it, rather than splicing a mapping under a
			// scalar (which would be invalid YAML).
			stripNullToken(adaptersNode)
			var block []string
			for _, command := range commandOrder {
				block = append(block, strings.Repeat(" ", commandKeyIndent)+command+":")
				block = append(block, byCommand[command]...)
			}
			inserts = append(inserts, lineInsert{afterLine: adaptersNode.Line, lines: block})
		case adaptersNode.Kind == yaml.MappingNode && adaptersNode.Style&yaml.FlowStyle != 0:
			// A flow mapping cannot be spliced in place. An EMPTY `adapters: {}` is filled:
			// strip the flow braces to a bare `adapters:` and build the command blocks
			// beneath it (the same shape as a null/absent section), so the companion splice
			// is a faithful, valid config with the demo/preset adapters (BUG-227 D2; the
			// run is still unsafe -> companion, live file untouched). A NON-empty flow
			// mapping holds the user's own inline entries that cannot be preserved AND
			// extended byte-preservingly, so BUG-227 Decision 2 refuses it rather than ship
			// a companion that drops them.
			if len(adaptersNode.Content) == 0 {
				markUnsafe("adapters is written as a flow mapping and cannot be merged in place")
				// `adapters: {}`: stripNullToken removes the ` {}` token (scalarValueEnd
				// treats `{` as the start of a plain scalar), leaving a bare `adapters:`.
				stripNullToken(adaptersNode)
				var block []string
				for _, command := range commandOrder {
					block = append(block, strings.Repeat(" ", commandKeyIndent)+command+":")
					block = append(block, byCommand[command]...)
				}
				inserts = append(inserts, lineInsert{afterLine: adaptersNode.Line, lines: block})
			} else {
				refuse("a flow mapping", "adapters")
			}
		case adaptersNode.Kind == yaml.MappingNode:
			// Block mapping (possibly anchored). BUG-227 D2: an anchored mapping is still
			// classified unsafe (decision 23: a shared-by-reference mapping must not be
			// edited in the live file), but the per-command block splice below is
			// byte-correct, so the inserts ARE generated -- they are used only to build
			// the faithful companion, never applied to the live file.
			if adaptersNode.Anchor != "" {
				markUnsafe("adapters is written as an anchored mapping and cannot be merged in place")
			}
			// A command may be an existing block (anchor after its last line), a null/empty
			// scalar (strip the null token to a bare "  <command>:" and nest the adapters
			// beneath it -- CODEX-001), or absent (prepend a "  <command>:" header). Two
			// passes so that a null/existing command's header-less children are emitted
			// BEFORE any absent-command block that shares the same anchor line (the adapters
			// tail), which would otherwise misparent them. A per-command unsafe target (a
			// flow/anchored/aliased command bucket) marks the run unsafe and its own insert
			// is skipped (it cannot be spliced), but the OTHER commands are still spliced so
			// the companion carries as many planned insertions as the shape allows.
			for _, command := range commandOrder {
				cmdNode := mappingValue(adaptersNode, command)
				if cmdNode != nil && nodeIsUnsafeInsertTarget(cmdNode) {
					// An EMPTY flow command entry (`execute: {}`) is filled, the same way
					// `adapters: {}` is (BUG-227 Decision 2): strip the braces and nest the
					// planned entries. Any OTHER unsafe command shape -- a non-empty flow
					// mapping, an anchor or an alias (e.g. `execute: *x`) -- holds user
					// content that cannot be preserved and extended byte-preservingly, so it
					// is refused.
					if cmdNode.Kind == yaml.MappingNode && cmdNode.Style&yaml.FlowStyle != 0 && len(cmdNode.Content) == 0 {
						markUnsafe("an adapters command is written as a flow mapping and cannot be merged in place")
						stripNullToken(cmdNode)
						inserts = append(inserts, lineInsert{afterLine: cmdNode.Line, lines: byCommand[command]})
						insertedIntoCommandBucket[command] = true
						continue
					}
					refuse(nodeShapeDescription(cmdNode), "adapters."+command)
					continue
				}
				if cmdNode == nil {
					continue // absent: handled in the second pass
				}
				var anchor int
				if isNullOrEmptyScalar(cmdNode) {
					stripNullToken(cmdNode)
					anchor = cmdNode.Line
				} else {
					anchor = maxNodeLine(cmdNode)
				}
				inserts = append(inserts, lineInsert{afterLine: anchor, lines: byCommand[command]})
				insertedIntoCommandBucket[command] = true // BUG-227 D3: an entry was spliced into this command bucket
			}
			// Second pass: add a header per absent command. Always run -- when the plan is
			// safe these inserts build the live merge; when it is unsafe (anchored adapters
			// mapping, or a sibling unsafe command bucket) they build the faithful companion.
			// The splice anchor (adapters tail) is byte-correct either way.
			for _, command := range commandOrder {
				if mappingValue(adaptersNode, command) != nil {
					continue // handled in the first pass
				}
				header := strings.Repeat(" ", commandKeyIndent) + command + ":"
				cmdLines := append([]string{header}, byCommand[command]...)
				inserts = append(inserts, lineInsert{afterLine: maxNodeLine(adaptersNode), lines: cmdLines})
				insertedIntoAdaptersMapping = true // BUG-227 D3: a new command key was spliced into the adapters mapping
			}
		default:
			// An alias node as the adapters value (`adapters: *a`): cannot be spliced in
			// place and has no block body to append to. A faithful companion cannot carry
			// the planned adapters, so BUG-227 Decision 2 refuses it.
			refuse("an alias", "adapters")
		}
	}

	// --- 2b. merge-key classification (REV-301/CODEX-001 + BUG-227 D3) ---
	// A YAML merge key (<<) in a mapping the planner INSERTS INTO makes its membership
	// check unreliable (mappingValue does not resolve `<<`, so the planner may re-add a
	// key the merge already provides), so classify unsafe. D3 gate: this fires ONLY when
	// an insertion is actually planned into that specific mapping -- a `<<` in a mapping
	// nothing is inserted into (e.g. adapters.execute on a `--force --preset manual` run
	// that adds no execute adapter) merges in place as before. A `<<` inside an adapter
	// ENTRY is never inspected and never trips this.
	if adaptersNode != nil && adaptersNode.Kind == yaml.MappingNode {
		// Adapters-level `<<`: the merge planned a new command HEADER into the adapters
		// mapping, but `mappingValue` cannot see what the `<<` already supplies, so the
		// header may override a command the merge key provides and silently drop the
		// user's adapters (REV-302 CLAUDE-002). A faithful companion cannot be guaranteed,
		// so BUG-227 Decision 2 refuses it.
		if insertedIntoAdaptersMapping && hasMergeKey(adaptersNode) {
			refuse("a YAML merge key (<<)", "adapters")
		}
		// Command-bucket `<<` (e.g. `adapters.execute: {<<: *ex}`): the merge adds NEW
		// named adapter entries alongside the `<<` line, which the splice preserves, so a
		// faithful companion IS produced (BUG-227 D2 row M). Keep it on the companion route.
		for i := 0; i+1 < len(adaptersNode.Content); i += 2 {
			cmdName := adaptersNode.Content[i].Value
			if insertedIntoCommandBucket[cmdName] && hasMergeKey(adaptersNode.Content[i+1]) {
				markUnsafe("an adapters command bucket uses a YAML merge key (<<), so its membership cannot be checked reliably for an in-place merge")
			}
		}
	}
	if insertedIntoDefaults && hasMergeKey(mappingValue(userNode, "defaults")) {
		markUnsafe("the defaults section uses a YAML merge key (<<), so its membership cannot be checked reliably for an in-place merge")
	}

	// --- 3. demo_seeded (decision 21) ---
	if flags.demoSeed {
		dsNode := mappingValue(userNode, "demo_seeded")
		switch {
		case dsNode == nil:
			// insert top-level demo_seeded: true at end of file (an addition, not a
			// changed value -- reported under added keys only)
			inserts = append(inserts, lineInsert{afterLine: maxNodeLine(userNode), lines: []string{"demo_seeded: true"}})
			plan.addedKeyPaths = append(plan.addedKeyPaths, "demo_seeded")
		default:
			// Decide the flip on the resolved YAML boolean, not the source spelling, so
			// every valid false spelling (false / False / FALSE) is reseeded (decision 21).
			var b bool
			if derr := yamldecode.DecodeNode(dsNode, &b); derr == nil && !b {
				replaces = append(replaces, valueReplace{line: dsNode.Line, valueCol: dsNode.Column, newValue: "true"})
				plan.demoSeededChanged = true
			}
		}
	}

	// --- 4. name/repo overrides (OD8) ---
	projectNode := mappingValue(userNode, "project")
	if flags.nameOverride != nil && projectNode != nil {
		if n := mappingValue(projectNode, "name"); n != nil && n.Value != *flags.nameOverride {
			replaces = append(replaces, valueReplace{line: n.Line, valueCol: n.Column, newValue: yamlQuoted(*flags.nameOverride)})
			plan.overrides = append(plan.overrides, fmt.Sprintf("project.name -> %s", *flags.nameOverride))
		}
	}
	if flags.repoOverride != nil && projectNode != nil {
		if r := mappingValue(projectNode, "repo"); r != nil && r.Value != *flags.repoOverride {
			replaces = append(replaces, valueReplace{line: r.Line, valueCol: r.Column, newValue: yamlQuoted(*flags.repoOverride)})
			plan.overrides = append(plan.overrides, fmt.Sprintf("project.repo -> %s", *flags.repoOverride))
		}
	}

	// --- 4b. project.preset write-back (ENH-237 OD2/OD15) ---
	// Record the project's preset on a route that must write it back (R3, R4, bare
	// `gtms init --force` on a project without the field). The key is inserted into the
	// `project:` mapping on the line after `repo:`, or an existing empty `preset:` is
	// filled in place (OD2). OD15: an unusual `project:` shape (a flow mapping, an anchor,
	// an alias, or a `<<` merge key) is refused before any change -- stricter than the
	// adapters rule, which sends an anchored mapping to the companion; here all four
	// refuse, so one simple rule covers the field.
	if flags.presetWriteBack != "" {
		switch {
		case projectNode == nil:
			refuse("an unsupported shape", "project")
		case nodeIsUnsafeInsertTarget(projectNode):
			refuse(nodeShapeDescription(projectNode), "project")
		case hasMergeKey(projectNode):
			refuse("a YAML merge key (<<)", "project")
		default:
			presetNode := mappingValue(projectNode, "preset")
			if presetNode != nil && isNullOrEmptyScalar(presetNode) {
				// Fill the existing empty `preset:` key in place, leaving exactly one
				// preset line (OD2). Prepend a space only when the colon is not already
				// followed by one (a bare `preset:` vs `preset: ""`).
				val := flags.presetWriteBack
				if idx := presetNode.Line - 1; idx >= 0 && idx < len(lines) {
					text := lines[idx].text
					start := presetNode.Column - 1
					if !(start > 0 && start <= len(text) && text[start-1] == ' ') {
						val = " " + val
					}
				}
				replaces = append(replaces, valueReplace{line: presetNode.Line, valueCol: presetNode.Column, newValue: val})
				plan.addedKeyPaths = append(plan.addedKeyPaths, "project.preset")
			} else if presetNode == nil {
				// Insert `  preset: <value>` after the repo line (OD1). project.repo is
				// required by validation, so a refreshable config always has it; fall back
				// to the project block's last line if it is somehow absent.
				childIndent := projectNode.Column + 1 // key column (1-based) -> child indent
				if len(projectNode.Content) >= 1 {
					childIndent = projectNode.Content[0].Column - 1
				}
				anchor := maxNodeLine(projectNode)
				if repoNode := mappingValue(projectNode, "repo"); repoNode != nil {
					anchor = maxNodeLine(repoNode)
				}
				inserts = append(inserts, lineInsert{
					afterLine: anchor,
					lines:     []string{strings.Repeat(" ", childIndent) + "preset: " + flags.presetWriteBack},
				})
				plan.addedKeyPaths = append(plan.addedKeyPaths, "project.preset")
			}
			// A present, non-empty preset is never rewritten (OD2); nothing to do.
		}
	}

	// --- 5. guidance (OD13) ---
	if flags.guidanceSet != nil {
		want := "true"
		if !*flags.guidanceSet {
			want = "false"
		}
		gNode := mappingValue(userNode, "guidance")
		if gNode != nil {
			if gNode.Value != want {
				replaces = append(replaces, valueReplace{line: gNode.Line, valueCol: gNode.Column, newValue: want})
			}
		} else {
			// insert guidance key: after the project block if present, else EOF
			anchor := maxNodeLine(userNode)
			if projectNode != nil {
				anchor = maxNodeLine(projectNode)
			}
			inserts = append(inserts, lineInsert{afterLine: anchor, lines: []string{"guidance: " + want}})
		}
	}

	// --- 6. OD16 path remap on user's own gtms/-rooted path values (--force only) ---
	if flags.forceRoute && flags.activeParent != "" && flags.activeParent != "gtms" && adaptersNode != nil {
		// REV-303/CLAUDE-001: the literal walk below only visits mapping children, so an
		// adapter entry (or command bucket) brought in through a YAML merge key (`<<`) --
		// whose value is an alias -- is skipped. If such a merge-supplied entry carries a
		// gtms/-rooted path the repair would change, it cannot be rewritten in place or in
		// a faithful companion without resolving the merge, so refuse it (the same
		// hidden-by-reference case as an alias-valued path, Decision 2). Checked at the
		// adapters level and in each command bucket.
		for _, t := range mergeKeyTargets(adaptersNode) {
			if subtreeHasRemappablePath(t, flags.activeParent) {
				refuse("reached through a YAML merge key (<<) and carries an adapter path the renamed-folder repair must rewrite", "adapters")
			}
		}
		for i := 0; i+1 < len(adaptersNode.Content); i += 2 {
			cmdMap := adaptersNode.Content[i+1]
			if cmdMap.Kind != yaml.MappingNode {
				continue
			}
			command := adaptersNode.Content[i].Value
			for _, t := range mergeKeyTargets(cmdMap) {
				if subtreeHasRemappablePath(t, flags.activeParent) {
					refuse("reached through a YAML merge key (<<) and carries an adapter path the renamed-folder repair must rewrite", "adapters."+command)
				}
			}
			for j := 0; j+1 < len(cmdMap.Content); j += 2 {
				adName := cmdMap.Content[j].Value
				adMap := cmdMap.Content[j+1]
				if adMap.Kind != yaml.MappingNode {
					continue
				}
				for k := 0; k+1 < len(adMap.Content); k += 2 {
					keyNode := adMap.Content[k]
					valNode := adMap.Content[k+1]
					if _, ok := configPathKeys[keyNode.Value]; !ok {
						continue
					}
					// An alias-valued path the repair would need to rewrite (its resolved
					// target is gtms/-rooted) cannot be changed in place or represented in a
					// faithful companion without resolving the alias, so BUG-227 Decision 2
					// refuses it (REV-302 CODEX-002).
					if valNode.Kind == yaml.AliasNode {
						if valNode.Alias != nil {
							if _, ch := remapConfigValue(valNode.Alias.Value, flags.activeParent); ch {
								refuse("an alias-valued path the renamed-folder repair must rewrite", fmt.Sprintf("adapters.%s.%s.%s", command, adName, keyNode.Value))
							}
						}
						continue
					}
					if valNode.Kind != yaml.ScalarNode {
						continue
					}
					remapped, changed := remapConfigValue(valNode.Value, flags.activeParent)
					if changed {
						replaces = append(replaces, valueReplace{line: valNode.Line, valueCol: valNode.Column, newValue: yamlQuoted(remapped)})
						plan.remappedPaths = append(plan.remappedPaths, fmt.Sprintf("adapters.%s.%s.%s", command, adName, keyNode.Value))
					}
				}
			}
		}
	}

	// --- 7. OD7 stale-default notes (--force only) ---
	if userDefaults := mappingValue(userNode, "defaults"); flags.forceRoute && userDefaults != nil && userDefaults.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(userDefaults.Content); i += 2 {
			cmd := userDefaults.Content[i].Value
			valNode := userDefaults.Content[i+1]
			if valNode.Kind != yaml.ScalarNode {
				continue
			}
			userVal := valNode.Value
			current := ""
			if flags.currentDefaults != nil {
				current = flags.currentDefaults[cmd]
			}
			if cat.wasShippedDefault(cmd, userVal) && userVal != current {
				plan.staleNotes = append(plan.staleNotes, "defaults."+cmd)
			}
		}
	}

	// BUG-229 (generalising REV-301/CODEX-002): if any insertion anchor falls inside a
	// value's physical span (start <= afterLine < end), inserting there would land inside
	// a multi-line value (a block scalar, a flow list or mapping, or a quoted or plain
	// value continued across lines) -> classify unsafe with the span's own reason.
	for _, ins := range inserts {
		for _, sp := range multiLineSpans {
			if sp.start <= ins.afterLine && ins.afterLine < sp.end {
				markUnsafe(sp.reason)
			}
		}
	}

	// BUG-227 Decision 2: a shape a faithful companion cannot cover was found. Stop
	// before any change -- no companion, no touch of the live gtms.config -- with an
	// error naming the shape and key path.
	if refusal != nil {
		return plan, refusal
	}

	// --- changed? ---
	changed := len(inserts) > 0 || len(replaces) > 0 || len(nullStrips) > 0
	plan.changed = changed

	// --- unsafe fallback (decision 23) ---
	if plan.unsafe {
		// BUG-227 D2: the companion must be "the merged text" -- the file the user would
		// get if the shape were safe to splice in place -- so it preserves the user's
		// comments, unknown top-level keys and unknown adapter fields, and carries the
		// planned additions (the same inserts/replaces/nullStrips the plan computed,
		// including the OD16 path remap). Build it by the byte-preserving splice over the
		// user's raw bytes, never by a struct re-marshal (which would drop all three).
		// An insert anchor that falls inside a multi-line value (one of the reasons a
		// shape is unsafe) is relocated past the value so the companion splice is valid;
		// the live-file unsafe classification above is unchanged.
		companionInserts := relocateInsertsPastMultiLineValues(inserts, multiLineSpans)
		companion := applyConfigSplice(userBytes, companionInserts, replaces, nullStrips)
		// BUG-227 Decision 2: validate every companion before it is written. The coverable
		// unsafe shapes (anchored block mapping, command-bucket merge key, block scalar,
		// empty flow mapping) always splice to a valid config, so this is a safety net; if
		// it ever fails, stop and write nothing rather than ship an invalid companion.
		if verr := validateMergedConfig(companion); verr != nil {
			return plan, fmt.Errorf("gtms.config cannot be refreshed in place and the proposed merge would not be a valid gtms.config (%v); gtms.config was left unchanged. Rewrite the flow mappings, anchors, aliases or merge keys in gtms.config in plain block style and run the command again", verr)
		}
		plan.companionText = companion
		plan.mergedText = nil
		plan.changed = true // a companion is written; the apply step treats this specially
		return plan, nil
	}

	if !changed {
		plan.mergedText = nil
		return plan, nil
	}

	merged := applyConfigSplice(userBytes, inserts, replaces, nullStrips)

	// --- validate merged text (OD9) ---
	if err := validateMergedConfig(merged); err != nil {
		plan.invalidMerged = true
		plan.mergedText = nil
		plan.companionText = merged
		plan.changed = true
		return plan, nil
	}

	plan.mergedText = merged
	return plan, nil
}

// applyConfigSplice applies the planned null-token strips, scalar value replaces and
// line inserts to userBytes as a byte-preserving text splice, returning the merged
// bytes. It never mutates its inputs: it re-splits userBytes into a fresh physical-line
// model, so it is safe to call more than once (the safe in-place merge and the BUG-227
// D2 unsafe companion both use it). Unchanged lines keep their exact bytes and per-line
// terminators (OD3/AC3); inserted lines take the file's dominant EOL.
func applyConfigSplice(userBytes []byte, inserts []lineInsert, replaces, nullStrips []valueReplace) []byte {
	lines, dominant := splitPhysicalLines(userBytes)

	// --- apply null-token strips (in place): remove the null token and its one
	// separating space, keeping the key and any inline comment (CODEX-003). ---
	for _, ns := range nullStrips {
		idx := ns.line - 1
		if idx < 0 || idx >= len(lines) {
			continue
		}
		text := lines[idx].text
		start := ns.valueCol - 1
		if start < 0 || start > len(text) {
			start = len(text)
		}
		end := scalarValueEnd(text, start)
		// eat one separating space before the token so "key: null" -> "key:"
		if start > 0 && text[start-1] == ' ' {
			start--
		}
		lines[idx].text = text[:start] + text[end:]
	}

	// --- apply value replaces (in place, no line-count change) ---
	// Replace only the scalar value's byte extent, preserving the line's exact
	// prefix and any trailing whitespace / inline `# comment` (OD3).
	for _, r := range replaces {
		idx := r.line - 1
		if idx < 0 || idx >= len(lines) {
			continue
		}
		text := lines[idx].text
		start := r.valueCol - 1
		if start < 0 || start > len(text) {
			start = len(text)
		}
		end := scalarValueEnd(text, start)
		lines[idx].text = text[:start] + r.newValue + text[end:]
	}

	// --- apply inserts (bottom-up; merge equal anchors preserving order) ---
	// Inserted lines take the file's dominant EOL. If an insert follows a final
	// line with no terminator, give that line a terminator first so the inserted
	// lines do not merge onto it.
	type grp struct {
		after int
		lines []string
	}
	order := []int{}
	groups := map[int][]string{}
	for _, ins := range inserts {
		if _, ok := groups[ins.afterLine]; !ok {
			order = append(order, ins.afterLine)
		}
		groups[ins.afterLine] = append(groups[ins.afterLine], ins.lines...)
	}
	grps := make([]grp, 0, len(order))
	for _, a := range order {
		grps = append(grps, grp{after: a, lines: groups[a]})
	}
	sort.Slice(grps, func(i, j int) bool { return grps[i].after > grps[j].after })
	for _, g := range grps {
		idx := g.after // insert after 1-based line g.after => 0-based index g.after
		if idx > len(lines) {
			idx = len(lines)
		}
		if idx > 0 && lines[idx-1].eol == "" {
			lines[idx-1].eol = dominant
		}
		block := make([]physLine, len(g.lines))
		for i, t := range g.lines {
			block[i] = physLine{text: t, eol: dominant}
		}
		newLines := make([]physLine, 0, len(lines)+len(block))
		newLines = append(newLines, lines[:idx]...)
		newLines = append(newLines, block...)
		newLines = append(newLines, lines[idx:]...)
		lines = newLines
	}

	return joinPhysicalLines(lines)
}

// relocateInsertsPastMultiLineValues returns a copy of inserts in which any insert whose
// anchor falls inside a value's physical span (sp.start <= afterLine < sp.end) is moved
// to the span's last line (sp.end). The companion splice then lands AFTER the multi-line
// value (a block scalar, a flow list or mapping, or a quoted or plain value continued
// across lines) instead of inside it, so an unsafe shape whose only obstacle is a
// trailing multi-line value still yields a valid companion. The planner's own
// multiLineSpans check (which classifies such a shape unsafe for the LIVE file) runs on
// the original anchors and is unaffected.
func relocateInsertsPastMultiLineValues(inserts []lineInsert, spans []multiLineSpan) []lineInsert {
	out := make([]lineInsert, len(inserts))
	copy(out, inserts)
	for i := range out {
		for {
			moved := false
			for _, sp := range spans {
				if sp.start <= out[i].afterLine && out[i].afterLine < sp.end {
					out[i].afterLine = sp.end
					moved = true
				}
			}
			if !moved {
				break
			}
		}
	}
	return out
}

// insertProjectPresetField splices `  preset: <preset>` into the project mapping on
// the line after `repo:` of a FRESH, GTMS-shipped config text (ENH-237 OD1/AC1). It is
// used on the fresh routes (R1, R2) so the preset .yaml files stay preset-agnostic; the
// splice preserves every other byte. A missing project/repo node (never true for shipped
// text) returns the content unchanged.
func insertProjectPresetField(content []byte, preset string) ([]byte, error) {
	node, err := parseConfigNode(content)
	if err != nil {
		return nil, err
	}
	proj := mappingValue(node, "project")
	if proj == nil || proj.Kind != yaml.MappingNode || len(proj.Content) == 0 {
		return content, nil
	}
	repo := mappingValue(proj, "repo")
	if repo == nil {
		return content, nil
	}
	childIndent := proj.Content[0].Column - 1
	ins := []lineInsert{{
		afterLine: maxNodeLine(repo),
		lines:     []string{strings.Repeat(" ", childIndent) + "preset: " + preset},
	}}
	return applyConfigSplice(content, ins, nil, nil), nil
}

// yamlQuoted returns s as a YAML double-quoted scalar (safe for spaces, ':',
// '#'). Used for inserted/overridden scalar values (OD3 safe quoting).
func yamlQuoted(s string) string {
	return `"` + yamlSafeString(s) + `"`
}

// configMergeRefusal is the BUG-227 Decision 2 error for a shape a faithful
// gtms.config.gtms-new companion cannot cover. It names the shape and its key path and
// tells the user to rewrite that part in plain block style, then re-run. The live
// gtms.config is left unchanged and no companion is written.
func configMergeRefusal(shape, keyPath string) error {
	return fmt.Errorf("gtms.config cannot be refreshed in place: %s is %s, which gtms cannot merge into without rewriting your file; gtms.config was left unchanged.\n    Rewrite %s in plain block style (no flow mapping, anchor, alias or merge key there) and run the command again.", keyPath, shape, keyPath)
}

// nodeShapeDescription returns a short noun phrase naming the unusual YAML shape of
// node, for a Decision 2 refusal message.
func nodeShapeDescription(node *yaml.Node) string {
	switch {
	case node == nil:
		return "an unsupported shape"
	case node.Kind == yaml.AliasNode:
		return "an alias"
	case node.Anchor != "":
		return "an anchored mapping"
	case node.Kind == yaml.MappingNode && node.Style&yaml.FlowStyle != 0:
		return "a flow mapping"
	default:
		return "an unsupported shape"
	}
}

// validateMergedConfig checks that proposed merged bytes parse and validate.
var validateMergedConfig = func(merged []byte) error {
	_, err := loadConfigBytes(merged)
	return err
}
