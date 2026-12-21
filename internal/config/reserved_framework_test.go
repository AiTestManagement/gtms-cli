package config

import (
	"strings"
	"testing"
)

// TestReservedFrameworkAgent_RefusedBothForms pins ENH-275 Decision 6: a project may not use
// `agent` as a framework name, in either of the two ways an adapter carries one, and the
// refusal happens at config-load so every command that loads the config reports it.
func TestReservedFrameworkAgent_RefusedBothForms(t *testing.T) {
	base := "project:\n  name: x\n  repo: x\n"

	// Form (a): an adapter with an explicit framework: agent.
	formA := base + "adapters:\n  execute:\n    runner:\n      mode: sync\n      command: \"echo hi\"\n      framework: agent\n"
	if _, err := LoadFromBytes([]byte(formA)); err == nil {
		t.Fatal("form (a) 'framework: agent' must be refused at load")
	} else if !strings.Contains(err.Error(), "agent") || !strings.Contains(err.Error(), "gtms.config") {
		t.Fatalf("message must name gtms.config and 'agent': %v", err)
	}

	// Form (b): an adapter NAMED agent with no framework: line (it would take its own name).
	formB := base + "adapters:\n  execute:\n    agent:\n      mode: sync\n      command: \"echo hi\"\n"
	if _, err := LoadFromBytes([]byte(formB)); err == nil {
		t.Fatal("form (b) adapter named 'agent' with no framework must be refused at load")
	}

	// An adapter NAMED agent that DOES set a framework keeps that framework and is allowed:
	// the name is then only an adapter name, not a framework.
	okNamed := base + "adapters:\n  execute:\n    agent:\n      mode: sync\n      command: \"echo hi\"\n      framework: shell\n"
	if _, err := LoadFromBytes([]byte(okNamed)); err != nil {
		t.Fatalf("an adapter named 'agent' with framework shell should load: %v", err)
	}

	// A plain config, and a normal framework, load unaffected.
	if _, err := LoadFromBytes([]byte(base)); err != nil {
		t.Fatalf("a plain config should load: %v", err)
	}
	okFw := base + "adapters:\n  execute:\n    runner:\n      mode: sync\n      command: \"echo hi\"\n      framework: shell\n"
	if _, err := LoadFromBytes([]byte(okFw)); err != nil {
		t.Fatalf("a normal framework should load: %v", err)
	}
}

// TestIsReservedFrameworkName pins the predicate the CLI refusals and config share.
func TestIsReservedFrameworkName(t *testing.T) {
	if !IsReservedFrameworkName("agent") {
		t.Fatal("'agent' must be reserved")
	}
	for _, ok := range []string{"manual", "bats", "shell", "", "agentic", "my-agent"} {
		if IsReservedFrameworkName(ok) {
			t.Fatalf("%q must not be reserved", ok)
		}
	}
}
