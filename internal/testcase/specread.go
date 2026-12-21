package testcase

// ENH-286: read the spec file of one proven owner, for `gtms show`.
//
// The snapshot answers WHICH file owns an id; it keeps no file content, so a
// command that prints a spec has to read the file once more. That second read is
// the one place a different file could be printed than the one identified -- a
// file swapped, or a link re-pointed, between the snapshot and the read. So the
// read below re-checks what the snapshot proved before anything is returned:
//
//   - bounds: the test cases folder still resolves inside the project, and the
//     owner's canonical file still resolves inside that folder;
//   - the file opened is the file resolved (os.SameFile on the open handle);
//   - identity: the bytes read decode as a valid spec that declares the owner's id.
//
// It reads one file, the one the owner names, and never looks a file up by its
// name. It does not count as a snapshot candidate read.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/aitestmanagement/gtms-cli/internal/layout"
	"github.com/aitestmanagement/gtms-cli/internal/pathsafe"
	"gopkg.in/yaml.v3"
)

// SpecFields are the frontmatter fields `gtms show --json` reports. A field that
// is absent, null or empty in the spec is "" (or nil for Tags).
type SpecFields struct {
	GTMSSchema  string
	Type        string
	TestType    string
	TestCaseID  string
	Title       string
	Requirement string
	Priority    string
	Created     string
	Updated     string
	Status      string
	Tags        []string
}

// OwnedSpec is one proven owner's spec file as read for display.
type OwnedSpec struct {
	// Content is the exact bytes of the file.
	Content []byte
	// Body is everything after the line that closes the frontmatter, exactly.
	Body []byte
	// Fields are the frontmatter fields of the same read.
	Fields SpecFields
}

// ReadOwnedSpec reads the spec file of owner, re-checking that it is still the
// file the snapshot proved, inside the same bounds, before returning its bytes.
// The error never names the path: a path may hold characters that must not reach
// a terminal.
func ReadOwnedSpec(projectRoot string, owner *Owner) (*OwnedSpec, error) {
	if owner == nil {
		return nil, fmt.Errorf("no test case to read")
	}
	changed := fmt.Errorf("the spec of test case '%s' changed while it was being read; run the command again",
		sanitizeIdentityString(owner.id))

	casesAbs, _, err := pathsafe.ResolveUnderRoot(projectRoot, layout.Current().TestCases)
	if err != nil {
		return nil, changed
	}
	if !resolvesInside(casesAbs, owner.canonicalAbs) {
		return nil, changed
	}

	f, err := os.Open(owner.canonicalAbs)
	if err != nil {
		return nil, fmt.Errorf("the spec of test case '%s' cannot be read: %s",
			sanitizeIdentityString(owner.id), pathsafe.ErrorCauseNoPath(err))
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() {
		return nil, changed
	}
	// The file opened must be the file that resolves inside the bounds now, so a
	// link swapped in between the check above and the open is caught.
	if !resolvesInside(casesAbs, owner.canonicalAbs) {
		return nil, changed
	}
	current, err := os.Stat(owner.canonicalAbs)
	if err != nil || !os.SameFile(opened, current) {
		return nil, changed
	}

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("the spec of test case '%s' cannot be read: %s",
			sanitizeIdentityString(owner.id), pathsafe.ErrorCauseNoPath(err))
	}

	doc := decodeCandidate(data)
	if doc.result.Failure != nil || doc.result.ParsedIdentity != owner.id {
		return nil, changed
	}

	md := doc.result.Metadata
	fields := SpecFields{
		GTMSSchema:  scalarFieldValue(doc.fields["gtms_schema"]),
		Type:        scalarFieldValue(doc.fields["type"]),
		TestType:    md.TestType,
		TestCaseID:  md.TestCaseID,
		Title:       md.Title,
		Requirement: md.Requirement,
		Priority:    md.Priority,
		Created:     md.Created,
		Updated:     md.Updated,
		Status:      md.Status,
	}
	if len(md.Tags) > 0 {
		fields.Tags = append([]string(nil), md.Tags...)
	}
	body := doc.body
	if body == nil {
		body = []byte{}
	}
	return &OwnedSpec{Content: data, Body: body, Fields: fields}, nil
}

// resolvesInside reports whether target, resolved again under casesAbs, is still
// a file inside it and the same file as target.
func resolvesInside(casesAbs, target string) bool {
	rel, err := filepath.Rel(casesAbs, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	resolved, _, err := pathsafe.ResolveUnderRoot(casesAbs, rel)
	if err != nil {
		return false
	}
	a, aerr := os.Stat(resolved)
	b, berr := os.Stat(target)
	return aerr == nil && berr == nil && os.SameFile(a, b)
}

// scalarFieldValue returns the authored text of a non-null scalar node, or "".
// It reads the node's own value; it decodes nothing.
func scalarFieldValue(node *yaml.Node) string {
	if node == nil || node.Kind != yaml.ScalarNode || isNullNode(node) {
		return ""
	}
	return node.Value
}
