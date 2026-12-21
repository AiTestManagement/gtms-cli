package adapter

import "fmt"

// IsMode3ExecuteAdapterName reports whether the given execute adapter
// name is one of the four Mode 3 execute adapters. These are dispatched
// by name before wiring lookup at execute time (internal/cli/execute.go),
// so they bypass wiring resolution entirely. The Tier-0 names
// (manual-execute, agent-execute) read a filled result template; the
// Tier-2 names (manual-execute-script, agent-execute-script) run their
// configured scripts. Both pairs share the property that wiring cannot
// select them -- they are never canonical wiring runners.
//
// This is intentionally a name-based predicate, distinct from
// IsManualFramework. The wiring-bypass decision happens before
// the adapter is resolved, so the CLI cannot ask the resolved adapter
// what it is. If a future enhancement adds another Mode 3 execute
// adapter, update this list alongside the adapter registration --
// otherwise the new adapter will fall through to wiring lookup and
// fail with "No wiring records found".
//
// ENH-191: exported so that both the CLI dispatch (execute.go) and
// the adapter layer (resolver exclusion, override validation) can
// share one authoritative list.
func IsMode3ExecuteAdapterName(name string) bool {
	return name == "manual-execute" ||
		name == "agent-execute" ||
		name == "manual-execute-script" ||
		name == "agent-execute-script"
}

// ValidateReservedMode3Framework enforces the BUG-210 manual-only AND
// synchronous-only contract for a SELECTED reserved Mode 3 execute adapter. Call
// it only when the chosen execute adapter IsMode3ExecuteAdapterName (selected
// explicitly via --adapter or through defaults.execute), and call it before any
// wiring lookup, task, handoff or execution record is created and before the
// adapter is invoked.
//
// These four adapters always record manual evidence and always run synchronously,
// so a non-manual framework -- whether passed as --framework or set as the
// adapter's configured framework -- and a configured mode: async are refused.
// Omitting --framework, or passing --framework manual, is allowed (configFramework
// empty or "manual"); mode must be "sync" (an omitted mode is already rejected at
// config-load by validateAdapter, so it never reaches here as "").
//
// Precedence (owner-approved, BUG-210 Approved Contract):
//  1. A non-manual explicit flag gives the flag diagnostic, even if the configuration
//     is also non-manual.
//  2. Otherwise, a non-manual configured framework gives the configuration (framework)
//     diagnostic. So --framework manual with framework: fx still gives this one.
//  3. Otherwise, a configured mode: async gives the configuration (mode) diagnostic.
//
// The returned (message, hint) pair is designed for output.Errorf, which prefixes the
// error glyph and indents the hint, reproducing the exact two-line diagnostics the
// specs assert. refused is false (with empty message/hint) when the run is permitted.
// This is a pure predicate with no I/O, so it never validates at config-load time.
func ValidateReservedMode3Framework(adapterName, flagFramework, configFramework, configMode string) (message, hint string, refused bool) {
	if flagFramework != "" && flagFramework != "manual" {
		return fmt.Sprintf("Adapter '%s' records manual results and cannot run under framework '%s'.", adapterName, flagFramework),
			fmt.Sprintf("Omit --framework, or use --framework manual. To run the %s automation, use its adapter.", flagFramework),
			true
	}
	if configFramework != "" && configFramework != "manual" {
		return fmt.Sprintf("Adapter '%s' records manual results but gtms.config sets framework '%s'.", adapterName, configFramework),
			"Remove the framework setting or set it to manual.",
			true
	}
	if configMode == "async" {
		return fmt.Sprintf("Adapter '%s' records manual results but gtms.config sets mode '%s'.", adapterName, configMode),
			"Set its mode to sync.",
			true
	}
	return "", "", false
}

// ValidatePrimeRun refuses `gtms prime --run` with an ASYNCHRONOUS prime adapter
// (ENH-240 AC5b / Owner Decision 4). GTMS writes the run label into the result file
// after the prime adapter has produced it; a background (async) adapter returns before
// the file exists and GTMS has no later prime step at which to add the line, so the named
// prime is refused before anything is written. runSet is true when --run was given.
//
// The mode decision lives here, in the adapter package, rather than in the command file,
// so the CLI never branches on tier/mode (CLAUDE.md rule 2) -- prime.go calls this exactly
// as execute.go calls ValidateReservedMode3Framework. The returned (message, hint) pair is
// shaped for output.Errorf; refused is false with empty strings when the run is permitted.
func ValidatePrimeRun(resolved *ResolvedAdapter, runSet bool) (message, hint string, refused bool) {
	if runSet && resolved != nil && resolved.Mode == "async" {
		return "--run cannot be used with an asynchronous prime adapter",
			"GTMS records the run label after the prime adapter produces the result file, which it cannot do for a background (async) adapter. Use a synchronous prime adapter, or prime without --run.",
			true
	}
	return "", "", false
}

// ValidatePrimeEnv mirrors ValidatePrimeRun for ENH-249: GTMS writes the environment
// line into the result file AFTER a synchronous prime adapter has produced it, which
// it cannot do for a background (async) adapter, so --env with an async prime adapter
// is refused before anything is written (ENH-249 Decision 2 / AC3). The mode decision
// lives here, not in the thin CLI (CLAUDE rule 2).
func ValidatePrimeEnv(resolved *ResolvedAdapter, envSet bool) (message, hint string, refused bool) {
	if envSet && resolved != nil && resolved.Mode == "async" {
		return "--env cannot be used with an asynchronous prime adapter",
			"GTMS records the environment after the prime adapter produces the result file, which it cannot do for a background (async) adapter. Use a synchronous prime adapter, or prime without --env.",
			true
	}
	return "", "", false
}
