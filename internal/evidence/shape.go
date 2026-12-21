package evidence

import (
	"fmt"
	"reflect"

	"gopkg.in/yaml.v3"

	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"github.com/aitestmanagement/gtms-cli/internal/yamldecode"
)

// BUG-268 Decision 1: ONE judge of a manual result file's executed_by, skip_reason,
// defect and steps, used by BOTH gtms execute (to refuse a faulty file before anything is
// written) and the kept-copy reader (ReadEvidence), so the two cannot drift apart. The
// yaml.v3 decoder is the authority: the judge decodes the four fields exactly as the reader
// does and judges the DECODED values (every step has a non-empty step and name and a status
// that is exactly pass, fail or skip). The YAML as written is used ONLY to say WHERE a fault
// is -- the step's number (counting null items), the field, and the name of a key written
// twice. So, whatever YAML comes next, the check and the reader cannot disagree.
//
// Decision 2: no file crashes a command or makes it run without end. The decoder returns an
// error (not a crash) on a merge that leads back to itself or on excessive aliasing; the one
// shape that makes the decoder PANIC -- a merge beside a key that is a list or a map -- is
// caught here with recover and turned into a "could not be read" refusal. A stack overflow is
// not recoverable, which is why the old hand-written merge walk (effectiveValue) is gone:
// the decoder reads a cycle without recursing forever.
//
// Decision 6: a fault that can be placed in a step or field keeps BUG-263's wording
// (<field> ... and the "Each step needs ..." line for a steps fault); any other decoder
// failure gives a second-kind message naming no missing field: "<steps|evidence> could not
// be read: <reason>".

// Fault is the first unacceptable shape found among the four judged fields. It is one of two
// kinds: a PLACEABLE fault (BUG-263 wording, attributable to a field/step), or an UNREADABLE
// fault (the decoder could not read a part of the file; second-kind wording, Decision 6).
type Fault struct {
	// Field is the field at fault: executed_by | skip_reason | defect | steps (top level),
	// or step | name | status | notes | defect, or a duplicated key name (within a step).
	// Empty for an unreadable fault.
	Field string
	// StepNum is the step's 1-based place in the steps list, counting null items; 0 when the
	// fault is not inside a step item.
	StepNum int
	// InSteps is true for ANY placeable fault anywhere in steps -- including steps itself
	// being the wrong kind. It drives the "Each step needs step, name and status" line.
	InSteps bool
	// Message is, for a placeable fault, the clause after the field; for an unreadable fault,
	// the (sanitised, non-empty, panic-free) reason the decoder gave. Already stripped of
	// control characters taken from the file (AC12).
	Message string
	// Unreadable marks the second-kind fault: the decoder could not read this part of the
	// file (a panic, a cycle, excessive aliasing, a merge of the wrong kind, a bad tag, ...).
	// Decision 6: the message names no missing field.
	Unreadable bool
	// Group is "steps" or "evidence", set only for an unreadable fault, saying which part
	// could not be read (Decision 6).
	Group string
}

// Location renders the "where" part of a placeable fault message: "step N: <field>" for a
// step fault, or just "<field>" otherwise (Decision 5).
func (f *Fault) Location() string {
	if f.StepNum > 0 {
		return fmt.Sprintf("step %d: %s", f.StepNum, f.Field)
	}
	return f.Field
}

// Detail renders the full fault clause without the file path (callers that print the path
// prepend it). For an unreadable fault it is "<group> could not be read: <reason>"; for a
// placeable fault it is "<location> <message>".
func (f *Fault) Detail() string {
	if f.Unreadable {
		return f.Group + " could not be read: " + f.Message
	}
	return f.Location() + " " + f.Message
}

// StepNote returns the fixed line naming what a step needs when the fault is a placeable
// steps fault, or "" otherwise (Decision 5 / Decision 6: an unreadable fault carries no
// missing-field note). The substring "Each step needs step, name and status" is contractual.
func (f *Fault) StepNote() string {
	if f.InSteps && !f.Unreadable {
		return "Each step needs step, name and status."
	}
	return ""
}

// decodedEvidence holds the display values the decoder produced for an ACCEPTED file, so the
// reader can show exactly what the judge judged (no second whole-file decode that could
// disagree). Built per item on the accept path.
type decodedEvidence struct {
	ExecutedBy string
	SkipReason string
	Defect     []string
	Steps      []Step
}

// topJudge is the decode used to JUDGE the four fields. executed_by, skip_reason and defect
// are interface{} so a wrong-kind value is a value to judge (not a decode error); steps is a
// yaml.Node so it is captured RAW -- null items and positions preserved, no alias expansion,
// no panic. yaml.v3 resolves top-level merges and aliases into the three interface fields.
type topJudge struct {
	ExecutedBy interface{} `yaml:"executed_by"`
	SkipReason interface{} `yaml:"skip_reason"`
	Defect     interface{} `yaml:"defect"`
	Steps      yaml.Node   `yaml:"steps"`
}

// topDisplay is the decode used to BUILD display values for an accepted file. The three
// evidence fields take their display (string / []string) form -- safe because the judge has
// already accepted them; steps stays a yaml.Node and is decoded per item (Step) below.
type topDisplay struct {
	ExecutedBy string    `yaml:"executed_by"`
	SkipReason string    `yaml:"skip_reason"`
	Defect     []string  `yaml:"defect"`
	Steps      yaml.Node `yaml:"steps"`
}

// InspectResultShape judges the four fields over the raw bytes of a manual result file. The
// caller must already have confirmed the file is valid YAML and passes the four contract
// checks (Decision 8). It returns the first Fault in field order, or nil when all four are
// acceptable. The error return is retained for the historical signature but is always nil:
// every decoder failure is folded into an unreadable Fault (Decision 2).
func InspectResultShape(data []byte) (*Fault, error) {
	_, f := inspectAndDecode(data)
	return f, nil
}

// inspectAndDecode is the single core used by both gtms execute and the reader. On accept it
// returns the decoded display values and a nil fault; on refuse it returns a non-nil fault
// (placeable or unreadable). It never panics and never recurses without bound.
func inspectAndDecode(data []byte) (*decodedEvidence, *Fault) {
	var top topJudge
	if err := yamldecode.Unmarshal(data, &top); err != nil {
		// The three evidence fields could not be decoded (a bad tag, a dup key, a top-level
		// merge the decoder rejects, or a panic caught by the guarded decode). Decision 6: the
		// "evidence" could not be read. steps are judged only when the top decodes.
		return nil, unreadable("evidence", err)
	}

	if !textValueOK(top.ExecutedBy) {
		return nil, &Fault{Field: "executed_by", Message: "must be text"}
	}
	if !textValueOK(top.SkipReason) {
		return nil, &Fault{Field: "skip_reason", Message: "must be text"}
	}
	if !defectValueOK(top.Defect) {
		return nil, &Fault{Field: "defect", Message: "must be a list"}
	}
	if f := inspectSteps(&top.Steps); f != nil {
		return nil, f
	}

	// Accepted: build the display values the same decoder gives, per item (so the reader
	// shows exactly what was judged and no whole-file decode can disagree).
	return buildDisplay(data)
}

// inspectSteps judges the steps node and its items (step numbering counts null items).
func inspectSteps(steps *yaml.Node) *Fault {
	steps = resolveAliasNode(steps)
	if isNullNode(steps) {
		return nil // absent or explicit null: accepted
	}
	if steps.Kind != yaml.SequenceNode {
		return &Fault{Field: "steps", InSteps: true, Message: "must be a list"}
	}
	for i, raw := range steps.Content {
		n := i + 1 // 1-based, counting null items, at the original position
		item := resolveAliasNode(raw)
		if isNullNode(item) {
			continue // a null item is skipped, as if not there
		}
		if item.Kind != yaml.MappingNode {
			return &Fault{Field: "step", StepNum: n, InSteps: true,
				Message: "must be a block with step, name and status"}
		}
		// Decision 1: the name of a key written twice comes from the YAML as written -- the
		// decoder errors generically on a dup key and loses the name, so catch it here first.
		if dup, found := firstDuplicateKey(item); found {
			return &Fault{Field: pathsafe.SanitizeControlChars(dup), StepNum: n, InSteps: true,
				Message: "is set twice"}
		}
		// Decode the step the way the reader does (resolving merges, aliases and tags). A
		// panic (merge beside a list/map key) or an error (merge of the wrong kind, a list
		// key, a cycle, excessive aliasing) means this part could not be read (Decision 6).
		var m map[string]interface{}
		derr := yamldecode.DecodeNode(item, &m)
		if derr != nil {
			return unreadable("steps", derr).withStep(n)
		}
		if f := inspectStepValues(m, n); f != nil {
			return f
		}
	}
	return nil
}

// inspectStepValues judges one decoded step: step, name, status, notes and the step-level
// defect, in that order (Decision 5 / tc-0a0a0f5a ordering).
func inspectStepValues(m map[string]interface{}, n int) *Fault {
	if f := requiredText(m["step"], "step", n); f != nil {
		return f
	}
	if f := requiredText(m["name"], "name", n); f != nil {
		return f
	}
	if f := judgeStatus(m["status"], n); f != nil {
		return f
	}
	if isListOrMap(m["notes"]) {
		return &Fault{Field: "notes", StepNum: n, InSteps: true, Message: "must be text"}
	}
	if !defectValueOK(m["defect"]) {
		return &Fault{Field: "defect", StepNum: n, InSteps: true, Message: "must be a list"}
	}
	return nil
}

// requiredText judges a required free-text step field (step or name): a list or map is the
// wrong kind; absent, null or an exact empty string is missing; a whitespace string, a
// number or a bool counts as present.
func requiredText(v interface{}, field string, n int) *Fault {
	if isListOrMap(v) {
		return &Fault{Field: field, StepNum: n, InSteps: true, Message: "must be text"}
	}
	if isMissingScalar(v) {
		return &Fault{Field: field, StepNum: n, InSteps: true, Message: "is missing"}
	}
	return nil
}

// judgeStatus judges the decoded status value against the allowed set.
func judgeStatus(v interface{}, n int) *Fault {
	if isListOrMap(v) {
		return &Fault{Field: "status", StepNum: n, InSteps: true,
			Message: "must be one of pass, fail or skip"}
	}
	if isMissingScalar(v) {
		return &Fault{Field: "status", StepNum: n, InSteps: true, Message: "is missing"}
	}
	s := scalarString(v)
	switch s {
	case "pass", "fail", "skip":
		return nil
	default:
		return &Fault{Field: "status", StepNum: n, InSteps: true,
			Message: fmt.Sprintf("%q is not pass, fail or skip", pathsafe.SanitizeControlChars(s))}
	}
}

// buildDisplay decodes an ACCEPTED file into its display values. The three evidence fields
// take their string/[]string form (safe post-accept); steps are decoded per item so a huge
// alias list cannot trip the decoder's budget where the per-item judge did not.
func buildDisplay(data []byte) (*decodedEvidence, *Fault) {
	var td topDisplay
	if err := yamldecode.Unmarshal(data, &td); err != nil {
		// Post-accept this should not happen; treat defensively as unreadable evidence.
		return nil, unreadable("evidence", err)
	}
	ev := &decodedEvidence{ExecutedBy: td.ExecutedBy, SkipReason: td.SkipReason, Defect: td.Defect}
	steps := resolveAliasNode(&td.Steps)
	if steps != nil && steps.Kind == yaml.SequenceNode {
		for _, raw := range steps.Content {
			item := resolveAliasNode(raw)
			if isNullNode(item) {
				continue // a null item is dropped and not shown
			}
			var s Step
			if err := yamldecode.DecodeNode(item, &s); err != nil {
				return nil, unreadable("steps", err)
			}
			ev.Steps = append(ev.Steps, s)
		}
	}
	if ev.Steps == nil {
		ev.Steps = []Step{}
	}
	return ev, nil
}

// --- value helpers (judge the Go value the decoder produced) ---

// isListOrMap reports whether v is a sequence or a mapping (so a text field does not hold
// it). It recognises a map or a sequence WHATEVER its key or element type: yaml.v3 decodes a
// mapping with any non-string key (e.g. `{1: a}`) into map[interface{}]interface{}, not
// map[string]interface{} (REV-414 CLAUDE-001 / CODEX-001). Using reflect.Kind keeps this
// correct for every decoded collection type without special-casing a particular key.
func isListOrMap(v interface{}) bool {
	if v == nil {
		return false
	}
	switch reflect.TypeOf(v).Kind() {
	case reflect.Map, reflect.Slice, reflect.Array:
		return true
	default:
		return false
	}
}

// isMissingScalar reports whether a required scalar is absent, null, or an exact empty
// string. A whitespace-only string, a number or a bool is present. v must not be a list/map.
func isMissingScalar(v interface{}) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return s == ""
	}
	return false
}

// scalarString renders a decoded scalar for a message. A string is used verbatim; any other
// scalar is formatted with %v.
func scalarString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// textValueOK reports whether an optional free-text field (executed_by, skip_reason) is
// acceptable: absent, or any scalar (string, number, bool, null). A list or a map is not.
func textValueOK(v interface{}) bool {
	return !isListOrMap(v)
}

// defectValueOK reports whether a defect field is acceptable: absent, an explicit null, or a
// list whose items are all scalars (null items allowed). A non-null scalar, a map, or a list
// holding a list or a map is not.
func defectValueOK(v interface{}) bool {
	switch t := v.(type) {
	case nil:
		return true
	case []interface{}:
		for _, it := range t {
			if isListOrMap(it) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// --- node helpers ---

// resolveAliasNode follows YAML alias nodes to the node they anchor, bounded against a
// pathological chain. It is used only for the raw structural reads (numbering, dup-key, node
// kind); value resolution is left to the decoder.
func resolveAliasNode(n *yaml.Node) *yaml.Node {
	for i := 0; n != nil && n.Kind == yaml.AliasNode && i < 100; i++ {
		n = n.Alias
	}
	return n
}

// isNullNode reports whether a node is absent (a zero Node, Kind 0), an explicit YAML null,
// or nil. The node is alias-resolved first.
func isNullNode(n *yaml.Node) bool {
	n = resolveAliasNode(n)
	if n == nil || n.Kind == 0 {
		return true
	}
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// firstDuplicateKey returns the name of the first DIRECT key that appears more than once in a
// mapping node, and whether one was found (BUG-263 shape 15). The found bool is separate from
// the name so a duplicated empty key ("") is reported too. It names only a key written twice
// as a LITERAL scalar (its text as written); it deliberately skips alias key nodes, whose
// identity is the value the anchor holds, not the anchor name -- so `name: good` beside a key
// written `*name` (anchor &name = "other") is NOT a duplicate name (tc-66e915aa). A genuine
// collision through an alias is caught by the decoder instead (the step then "could not be
// read", Decision 6), not misnamed here.
func firstDuplicateKey(node *yaml.Node) (string, bool) {
	seen := make(map[string]bool)
	for i := 0; i+1 < len(node.Content); i += 2 {
		kn := node.Content[i]
		if kn.Kind == yaml.AliasNode {
			continue // an alias key's identity is its resolved value; the decoder judges it
		}
		k := kn.Value
		if seen[k] {
			return k, true
		}
		seen[k] = true
	}
	return "", false
}

// --- unreadable helpers ---

// unreadable builds a second-kind fault naming the part that could not be read and a plain,
// sanitised, non-empty reason (never panic text or a stack).
func unreadable(group string, err error) *Fault {
	reason := ""
	if err != nil {
		reason = pathsafe.SanitizeControlChars(err.Error())
	}
	if reason == "" {
		reason = "the YAML could not be decoded"
	}
	return &Fault{Unreadable: true, Group: group, Message: reason}
}

// withStep records the step number on an unreadable fault (used only for internal context;
// an unreadable fault's message names no field or step per Decision 6, so Detail() ignores
// StepNum for an unreadable fault).
func (f *Fault) withStep(n int) *Fault {
	f.StepNum = n
	return f
}
