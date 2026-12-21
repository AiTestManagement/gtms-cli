package scaffold

// BUG-215 AC7: a Go source-level guard that fails if any scaffolded script writes the
// result-contract `artefact:` value by substituting a path into an UNQUOTED YAML scalar.
// YAML ends a plain scalar at " #", so an unquoted path containing " #" (a legal folder
// name such as "qa #1") is silently truncated. Every scaffolded script must emit
// `artefact: "$(yaml_escape "$VAR")"` -- a double-quoted scalar with the value escaped.
//
// This is a pure unit test (no os/exec, no git, no shell): it inspects the Go const
// bodies, so it runs in every tier including `go test -short`.
//
// ENH-241 / ENH-244 may add further scaffolded scripts (a CI result-import adapter, and any
// further generic adapter). When they land, add their script consts to
// scaffoldedScriptsWithArtefact below so this guard covers them too.

import (
	"regexp"
	"testing"
)

// scaffoldedScriptsWithArtefact is every scaffolded Tier 2 script const that writes an
// `artefact:` line into a result contract. Keyed by a human name for clear failures.
func scaffoldedScriptsWithArtefact() map[string]string {
	return map[string]string{
		"agent-create-script.sh":   agentCreateScript,
		"manual-create-script.sh":  manualCreateScript,
		"create-demo.sh":           demoCreateScript,
		"automate-demo-sh.sh":      demoAutomateShScript,
		"automate-demo-cmd.sh":     demoAutomateCmdScript,
		"manual-prime-script.sh":   manualPrimeScript,
		"agent-prime-script.sh":    agentPrimeScript,
		"manual-execute-script.sh": manualExecuteScript,
		"agent-execute-script.sh":  agentExecuteScript,
	}
}

// artefactEmissionLine matches an `artefact:` line at column zero inside a heredoc body
// (so a commented example line beginning with "#" is not matched) and captures the first
// non-space character after the colon.
var artefactEmissionLine = regexp.MustCompile(`(?m)^artefact:[ \t]*(\S)`)

func TestBUG215_ScaffoldedScriptsQuoteArtefact(t *testing.T) {
	for name, body := range scaffoldedScriptsWithArtefact() {
		matches := artefactEmissionLine.FindAllStringSubmatch(body, -1)
		if len(matches) == 0 {
			t.Errorf("%s: expected at least one `artefact:` emission line, found none", name)
			continue
		}
		for _, m := range matches {
			first := m[1]
			if first != `"` {
				t.Errorf("%s: `artefact:` value is not a double-quoted YAML scalar "+
					"(first char after colon is %q, want `\"`). A path with \" #\" would be "+
					"truncated. Use: artefact: \"$(yaml_escape \"$VAR\")\"", name, first)
			}
		}
	}
}

// yamlEscapeHelperDefinition guards that every script which emits a quoted artefact value
// also defines the yaml_escape helper it calls (a quoted value built with an undefined
// helper would emit an empty string under `set -e`+pipefail-less sh and silently corrupt
// the handoff). Pure string check.
func TestBUG215_ScaffoldedScriptsDefineYamlEscape(t *testing.T) {
	for name, body := range scaffoldedScriptsWithArtefact() {
		if !regexp.MustCompile(`(?m)^yaml_escape\(\)`).MatchString(body) {
			t.Errorf("%s: emits a quoted artefact value but does not define yaml_escape()", name)
		}
	}
}
