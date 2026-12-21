# GTMS Quick Reference for AI Coding Assistants

*Compact operating reference for AI agents driving GTMS through its CLI. For
the full narrative, walkthroughs, and configuration depth, see
USER-GUIDE.md (run gtms --help for the version-pinned URL).*

GTMS is to testers and test cases what git is to developers and source code.
Invoke `gtms` the same way you invoke `git`: a standard CLI whose artefacts
are plain text files in the repo. GTMS stamps files and tracks results; you
(the agent) fill in the content.

---

## Commands

### Pipeline Commands

| Command | Syntax | Purpose |
|---------|--------|---------|
| `create` | `gtms create <folder> [name]` | Stamp or generate test case specs in `<folder>/` under the test cases directory (`gtms/test/cases/` by default), or in the create adapter's `output-dir`. A target that resolves outside that boundary is refused before anything is written. No built-in default: needs `--adapter` or `defaults.create` (every scaffolded preset sets one) |
| `prime` | `gtms prime <tc-id>` | Stamp a manual result template at `gtms/manual/records/<tc-id>--manual.result.yaml` with an empty `result:` field to fill |
| `automate` | `gtms automate [tc-id \| folder]` | Stamp a test script skeleton plus a wiring record linking it to the test case. Bare form runs every test case (bulk). On the `manual` preset it stops and points you at the prime path |
| `execute` | `gtms execute [tc-id \| folder]` | Run the wired script, or record a primed result -- the effective adapter decides which path (see Workflow Sequences) |
| `import` | `gtms import <file> --framework <name> --run <name> [tc-id \| folder]` | Record the results in a JUnit XML file as finished-execute records (no test is run). For each linked test case in the target, store the file's result under the run and framework. Readers (`status`, `gaps`, `map`, `compare`, `triage`) see it like any executed result |
| `triage` | `gtms triage <tc-id>` | Classify the latest result with `--value <key>`, `--resolve` an existing classification, or read records back with `--show` / `--list` |

### Visibility Commands

| Command | Syntax | Purpose |
|---------|--------|---------|
| `status` | `gtms status [tc-id \| folder]` | Pipeline dashboard. Bare = folder summary; folder = per-TC table; `tc-id` = detail card. `--show-triage` / `--triage <value>` add the triage lens. `--run <name>` reads a named run back; `--no-run` reads the results recorded with no run name (not a run) |
| `show` | `gtms show <tc-id>` | Print one TC spec, found by the ID inside it: the whole file, frontmatter included. `cat` and `type` are the same command. Without a flag, control characters (other than tab and line endings), a lone CR, bytes that are not valid UTF-8 and direction characters print as `?`, with one stderr line naming `--raw`. `--raw` = exact bytes; `--path` = the absolute native path on one line; `--json` = `test_case_id`, `path` (project-relative), `frontmatter` (the known fields that have a value) and `body` (exact). One flag at most; one TC ID only, no folder. An unknown, duplicated or unreadable TC is refused as `gtms status <tc-id>` refuses it; a folder, two flags together, a body or path `--json` cannot give and a path `--path` will not print have messages of their own. Changes no file on a project on the current layout |
| `gaps` | `gtms gaps [folder]` | Coverage gaps by category. Folder scope only -- a TC ID errors and points you at `gtms status <tc-id>`. TRIAGED / UNTRIAGED columns are always on |
| `map` | `gtms map [tc-id \| folder]` | Test cases grouped by requirement (traceability); `--detail` for full titles |
| `compare` | `gtms compare <run-a> <run-b> [tc-id \| folder]` | Line up two sets of results (two runs, or two frameworks under one run) by test case: `same` / `differ` / `only in A` / `only in B`; `--all` adds matching and in-neither rows; `--json`. Reads the committed execution records like `status --run`. `--no-run-a` / `--no-run-b` make a side the results recorded with no run name (not a run); that side's run name is left out of the arguments, the header shows `(no run)` and `--json` gives its `run` as `null`. Under each differing pair (and each matching pair with `--all`) prints what ran each side and who (`manual`/`agent`/`<framework>`/`<framework>, imported`, and the name); `--json` adds `last_run_adapter`/`run_kind`/`executed_by` per side. A single test case always shows its row with each side's manual evidence; `--json` carries `evidence_a`/`evidence_b` on every pair |
| `list` | `gtms list <adapters\|frameworks\|all>` | Adapter and framework inventory. Bare `gtms list` prints help, not data |

Over a folder, `-r`, or the whole project, `status`, `gaps`, `map`, and
`triage --list` leave out a duplicated test case ID or an unreadable test case
spec, name each on stderr, and exit 1 while still printing the rest. A refused
handoff under `.gtms/results/` does the same: it is left out and named on
stderr, and the command exits 1. Check the exit code, not just the output (see
AI-Specific Gotchas).

### Lifecycle Commands

| Command | Syntax | Purpose |
|---------|--------|---------|
| `init` | `gtms init [--preset manual\|bats\|playwright]` | Scaffold a project. Plain `gtms init` in a repo with no GTMS project = `manual` preset; in an initialised project it changes nothing and names the project's preset (recorded in `gtms.config` as `project.preset`, or detected from its shape) plus the `gtms init --force` refresh command. `--presets` lists without scaffolding. `--name <project>` sets the project name (default: the directory name); `--demo` seeds demo data and cannot be combined with `--preset` |
| `link` | `gtms link <tc-id> --framework <fw> --artefact <path>` | Write or repair a wiring record by hand; `--refresh` re-hashes to confirm a deliberate spec edit (or a script edit under `execute.on-script-change: refuse`); `--adapter <name>` repoints the stored execute adapter (see Key Flags) |
| `delete` | `gtms delete <tc-id \| folder>` | Remove GTMS-owned state: test case specs, wiring records, manual records, result files, task files, result contracts. Referenced test artefacts are PRESERVED by default (`--force-artefact-deletion` to remove them; `--keep-spec` to keep specs; `--dry-run` to preview). A refused handoff is left untouched: delete finishes the safe cleanup, names it with the manual fix, and exits non-zero (`--dry-run` too) |
| `reset` | `gtms reset [tc-id \| folder]` | Clear recorded results: every handoff under `.gtms/results/` (all stages), their exact `<handoff>.tmp-<16 hex>` staging leftovers, and finished execute task files. Wiring records, test case specs and committed `gtms/execution/` records untouched (`--dry-run` to preview). Any refused handoff in `.gtms/results/`, even another TC's, is left in place: reset finishes the safe cleanup, names it with the manual fix, and exits non-zero (`--dry-run` too) |
| `version` | `gtms version` | Print the version (canonical form; `--version` also works) |

Task-level run listing: `gtms create status`, `gtms automate status`,
`gtms execute status` -- one row per invocation that reached its adapter (a
preflight refusal or a bulk skip writes no task). Reach for these when a run
has not shown up on `gtms status` and you want to know whether the adapter is
still running or already failed. `-v` on the automate/execute detail views
adds a `Handoff:` line naming the result contract under `.gtms/results/`.

### Key Flags

| Flag | Commands | Purpose |
|------|----------|---------|
| `--adapter` | create, prime, automate, execute, link | Select the adapter (overrides `defaults.<command>`). On a wired execute, selects a same-framework adapter as the runner for this invocation only; cross-framework is rejected. All four Mode 3 execute names (manual-execute, agent-execute, and their -script variants) take the prime path instead and are never wiring runners or repoint targets. They are manual-only and sync-only: a non-manual `--framework`, a non-manual configured `framework:` or a configured `mode: async` is refused when one is selected (see Gotchas). On link, repoints the stored execute adapter permanently: same framework only, over a single TC (bare `tc-XXXXXXXX` or folder-qualified `folder/tc-XXXXXXXX`) or a folder/`-r`/`--all` scope |
| `--framework` | prime, automate, execute, link, triage, status, gaps, map, import (required) | Framework label on write commands; selector/filter on read commands. On `gtms status` and `gtms map`, `agent` selects the results an agent recorded and `manual` the results a person recorded or whose origin is not known, while a script framework's filter (such as `bats`) shows only that framework's own results and never a prime-path result (which is stored under `manual`). `agent` is a reserved framework name: no project may store a framework called `agent` (gtms.config is refused if it does), and every other command rejects `--framework agent` before writing anything, since an agent's results are recorded under `manual`. Required on execute when a TC is wired for more than one framework; with a Mode 3 execute adapter only `manual` (or no flag) is accepted; required on triage when more than one candidate exists (several wired frameworks, or a wired framework plus a recorded manual execution -- `manual` is a candidate, `manual-execute` is an adapter name and does not select it) |
| `--reference` | create | Requirement identifier recorded in the test case (e.g. `REQ-001`) |
| `--focus` | create | Focus area within the source document (prompt-driven adapters) |
| `--context-file` | create, prime, automate | Supplementary context file for the adapter |
| `--env` | prime, automate, execute | Environment label recorded and passed to the adapter; GTMS does not route on it. On execute it is also written to the committed execution record, and on prime into the manual result file; `gtms status` shows it for a single test case. On the prime path `gtms execute` takes the environment from the result file: leave `--env` off, because a different value is refused. The value is committed to a file, so it must not hold a secret |
| `--run` | execute, prime, triage, status, import | Run label. On `import` it is required: the run the imported results are recorded under. On execute/prime: recorded and passed to the adapter; in a bulk execute it decides which prior passes count as already passing. On `triage --value` it classifies the result that run holds (chosen from the committed execution records, like `status --run`) and records the run; on `triage --show`/`--resolve` it selects that run's note; on `triage --list` it lists only that run's notes. On `status` it reads a run back and, with `--show-triage`/`--triage`, shows that run's note. `--reassign-run` (execute) moves a primed result to the named run |
| `--no-run` | status, triage | Select the results, or the note, recorded with no run name. The results with no run name are not a run: they are every result recorded without a name, whenever that was; for each test case and framework the latest of them is shown. On `status` it reads those results back in every view that takes `--run`, from the committed execution records, as `--run <name>` reads a named run. On `triage` it selects the no-run note for `--show`/`--resolve`, or lists only the no-run notes with `--list` (also with `--list --value <key>`). Not with `--run`, and not when classifying with `triage --value` |
| `--no-run-a`, `--no-run-b` | compare | Make side A (or B) the results recorded with no run name; that side's run name is then left out of the arguments. The results with no run name are not a run. The header shows `(no run)` for that side and `--json` gives its `run` as `null` |
| `--executed-at` | execute, import | Record the time the test RAN (full RFC3339 with a zone, e.g. `2026-11-26T17:07:00Z`; stored UTC; past allowed, >5 min ahead refused), as distinct from GTMS's own recorded time (`completed`, which an execute adapter can no longer set). Every "latest result" choice orders by the time the test ran. A Tier 2 adapter's own `executed_at` wins over the flag. On `import` it overrides the suite timestamps in the file. Not on `prime` |
| `--executed-by` | prime, automate, execute | Operator identity recorded on the run (default: `GTMS_EXECUTED_BY`, then git `user.name`) |
| `--repo` | init | Repository identity stored as `project.repo`. Inferred from the remote named `origin`; when no identity resolves there, GTMS stores the reserved value `no-origin-remote`. That sentinel reaches adapters unchanged as `{repo}` / `GTMS_REPO` -- treat it as "identity not configured", never build a URL from it. `--repo org/name` sets it explicitly |
| `-r, --recursive` | automate, execute, status, gaps, map, delete, reset, link (refresh, repoint), triage (`--list` only) | Include subdirectories |
| `--force` | init, prime, automate, execute, link | Meaning varies: merge new keys into an existing `gtms.config` (your file is kept; only genuinely new keys are added, and a key you removed is not added back), writing a `gtms.config.bak` backup only when the merge changes the config (then `.bak.2`, ...; never overwritten, named in the output), or allow a nested project (init; with `--preset <name>` or `--demo` it also refreshes scaffolded files: a pristine recognised older shipped copy is upgraded in place, a current copy is skipped, and an edited or unknown copy is left untouched while the shipped version is written beside it as a `.gtms-new` companion (or the next `.gtms-new.N` name when needed); CRLF copies count as unedited; every route covers the test case and result templates, the six create, prime and execute scripts (manual and agent), authoring guide, result schema, the `gtms-tests-create`, `gtms-tests-prime`, `gtms-tests-execute` and `gtms-compare` skills and the skills `README.md`; `--preset bats` adds `bats-runner.sh`, the TAP classifier `lib/bats-tap.sh` and the BATS template, `--preset playwright` adds `playwright-runner.sh`, and `--demo` adds the three demo scripts (`_demo/adapters/create-demo.sh`, `automate-demo-sh.sh`, `automate-demo-cmd.sh`) with no BATS or Playwright files; the v0.2.0 bats runner and classifier are not recognised and get the companion; the bats runner is upgraded or installed only when the classifier is current after the refresh -- when it is not (an edited classifier, for example), an older or missing runner gets a `.gtms-new` companion and a runner that is already current is left unchanged with no companion; bare `gtms init --force` in an existing project refreshes it with the project's recorded or detected preset (`project.preset` in `gtms.config`, detected from the project shape when absent and recorded then; a `--preset` that differs is refused)), overwrite result template (prime), reprocess and replace only output files the test case provably owns -- it never substitutes for ownership (automate), overwrite an existing wiring record (link), re-run already-passing TCs in a bulk run (execute -- change checks still apply, and an automated TC with an active execute task is still skipped; manual and agent execution unchanged) |
| `--update-hash` | prime | Refresh `test_case_hash` only; preserves the filled `result:` and execute history |
| `--allow-stale` | execute | Bypass the spec and script change checks for this run only; accepts nothing for later runs. Does NOT update wiring, and does NOT bypass a missing or unreadable script or the pending bootstrap |
| `--guidance-off` / `--guidance-on` | init | Turn the post-command guidance block off or on and record the choice in `gtms.config`. Guidance is on by default and prints after most commands, so turning it off narrows what you have to parse. The short `Next:` hints that `gtms status`, `gtms gaps` and `gtms map` print are guidance too: they go to stderr when guidance is on and are silent when it is off, never on stdout. The `gtms status` hint under a list of test cases names the framework you asked for with `--framework` |
| `--fail-fast` | automate, execute | Stop a bulk run on first failure |
| `--framework-a`, `--framework-b` | compare | The framework of side A / side B. Needed when that side's run has comparable results in more than one framework anywhere in the project (the command is refused, listing them, without it); otherwise worked out. `agent` is refused on both: an agent's results are stored under `manual` |
| `--json` | status, gaps, map, list, triage, show, compare | Machine-readable output. On triage: single object for `--value` and `--show`, bare array for `--list` (`[]` when empty). On show: one object; control and direction characters are escaped, so decoding gives the exact text; a body, or a path from the project root, that is not valid UTF-8 is refused |
| `--raw`, `--path` | show | `--raw` prints the exact bytes of the spec file; `--path` prints its absolute path in the operating system's form, with links resolved, and refuses a path holding a control or direction character (use `--json`, which gives the path from the project root, escaped) or a byte that is not valid UTF-8 (rename the folder or file). In Windows PowerShell 5.1, redirecting output to a file re-encodes it, as for any program |
| `--show`, `--list` | triage | Read records back. Exactly one PRIMARY operation per invocation (`--value`, `--resolve`, `--show`, `--list`); under `--list`, `--value` is a filter, not a second operation, so `--list --value <key>` is one operation. `--show` returns one record active OR resolved and prints its `summary`/`defect` when present; `--list [folder|test-case-id]` returns many, active-only until `--include-resolved`. The `--list` positional is a folder OR a test-case ID (existence-first; a trailing `/` forces folder); a test-case ID lists every note for that test case, across frameworks and runs. Root and test-case-target `--list` include orphans, marked `[spec missing]` (no spec declares that id); a folder list does not. `--list <tc-id>` REFUSES a duplicated or unreadable target (nothing on stdout, not even `[]`; exit 1). A stored defect renders as a trailing `[<defect>]` marker (before `[spec missing]`). Under `--list`, `--value` filters instead of classifying, `--framework` is rejected, and `-r` is rejected with a test-case target |
| `--summary` / `--defect` | triage | Optional rationale text / defect ID stored with a `--value` classification |
| `--include-resolved` | triage | Widen a `--list` to resolved records (no resolved-only view exists) |
| `--show-triage` | status | Turn on triage presentation: folder-summary `TRIAGED` count, per-TC `TRIAGE` column, detail-card `TRIAGE:` block. WITHOUT it human status output is byte-identical to what it was before triage existed |
| `--triage <value>` | status | Filter to test cases carrying that stored value; implies `--show-triage`. REFUSED at bare root (needs a folder, TC ID, or `-r`). An empty match is exit 0 with a diagnostic, not an error -- unless a duplicated or unreadable test case in scope makes the command exit 1 |
| `--show-tools` | list | Add the TOOL column (command/script path); JSON always includes `tool` |
| `--dry-run` | delete, reset, link (refresh, repoint) | Preview without touching files, listing exactly which records would change. On link it works in either flag position, but the two modes do not share a scope set: an `--adapter` repoint takes a single TC, a folder, `-r`, or `--all`; a `--refresh` takes a single TC, a folder, `-r`, or `--framework`. `--all` is repoint-only -- `link --all --refresh` is rejected before any preview runs. `link` write mode and `--check` still REJECT it; every other command parses it but ignores it -- do not rely on it elsewhere |
| `--keep-spec` | delete | Delete pipeline artefacts, keep the test case specs |
| `--force-artefact-deletion` | delete | Also delete the test artefacts wiring and manual records point at. Without it they are preserved and named in the summary. With it, an artefact is removed only when every reference to it belongs to the deletion set. That check reads each record's declared `testcase:` identity, so a same-ID test case in another folder and a longer `tc-xxxxxxxx--variant` sibling both count as outside references and their artefacts are preserved. A record that cannot be parsed, or whose declared identity disagrees with its filename, makes the forced delete refuse rather than risk a shared file. A bare TC ID that exists in more than one folder is refused before anything is removed -- qualify it as `folder/tc-xxxxxxxx` |
| `--artefact` / `--check` / `--refresh` / `--strict` | link | Artefact path (write mode) / validate without writing / re-hash in place / reject TC IDs with no test case spec |
| `--from-adapter` / `--all` | link | Repoint only: exact-match filter on the stored adapter (MANDATORY for folder, recursive, and `--all` repoints) / project-wide repoint scope (takes no positional, no `-r`). `gtms compare --all` is a different flag: it also lists the matching pairs and the test cases with no result on either side |
| `-v, --verbose` | global | More detail on any command. On an execute change refusal it adds the recorded and current hashes, which are hidden otherwise |

---

## Workflow Sequences

### Mode 3: the inline agent spine

Mode 3 is the default operating mode for an AI agent already working in the
repo: the agent runs `gtms`, GTMS stamps files, the agent fills them, GTMS
reads them back. The filesystem is the handoff. Ground rules:

- GTMS owns every `tc-XXXXXXXX` identifier. Never generate, guess, or rename
  one. Capture the ID from the create output.
- Declare intent with `--adapter agent-*` on create, prime, and automate.
  One exception: on the automate path, run `gtms execute` **bare** -- the
  wiring record names the adapter; `--adapter agent-execute` would select the
  prime path and read a result template instead of running the script.
- Downstream commands resolve the id through the test case spec's
  `test_case_id` frontmatter, project-wide. An id declared by two test case
  specs, or a candidate test case spec that cannot be read or carries no usable
  `test_case_id`, refuses the command. A filename disagreeing with the body id
  does NOT: that is a renamed owner and it works. A test case spec without the
  `test-case/v2` header (`gtms_schema`, `type: Test Case Spec`, `test_type`)
  cannot be read, so it refuses too. Keep ids unique project-wide --
  `gtms create` validates only the files one invocation emitted, so nothing
  stops you WRITING a duplicate; you find out at the next command that has to
  act on it.

**Creating a test case is a finished job. Stop there.** Stamp the spec, fill it
in, report the allocated TC ID and file path, stop. `gtms create` does not imply
`gtms prime`, `gtms automate`, or `gtms execute` -- run those only when the
request asked for them. Running them unasked creates records the user did not
ask for, and on the prime path can mean exercising the application itself.

```sh
gtms create <folder> <name> --adapter agent-create
# fill the stamped TC spec, report the TC ID and file path, then stop
```

A request that already names a broader outcome -- "create and automate a test
case", "create a test case, run it manually and record the result" -- authorises
that path. Carry it out; do not ask again.

When the user wants to continue but has not named a path, explain both in a line
each and ask which. Do not choose for them. Neither is the default: not prime
because it is listed first, not automate because a framework is configured.

```text
Created and populated test case tc-XXXXXXXX.

Would you like to continue with:

1. Prime -- exercise it now and record a result, without creating a reusable
   automation script.
2. Automate -- create a reusable test script that can be rerun later or in CI.
```

Both paths below are user-chosen continuations, not stages of create.

**Prime path** -- record a one-time result. No script, no wiring record.
Use when you (or the user) exercise the feature directly and record the
outcome.

```sh
gtms create <folder> <name> --adapter agent-create
# fill the stamped TC spec body (title, steps, expected results); leave test_case_id alone

gtms prime <tc-id> --adapter agent-prime --run <name>
# a run name is required and is given to you -- pass the same --run on prime and
# execute. exercise the feature with your own tools, then edit the outcome into
# gtms/manual/records/<tc-id>--manual.result.yaml in place: result: pass | fail | skip
# edit in place: keep the "GTMS contract (do not edit)" block, run: line and all. GTMS
# writes run: into that block (after framework: in the shipped template); if a rewrite drops it, execute refuses with
# no --run (it names the run) rather than record under no run. Passing the same --run on
# execute records it under the run even if the line was lost.

# record under the agent's own name, not the checkout's git user.name.
# when GTMS_EXECUTED_BY is set in the environment, pass no name:
gtms execute <tc-id> --adapter agent-execute --run <name>
# otherwise name the agent yourself, quoted (it may contain spaces):
gtms execute <tc-id> --adapter agent-execute --run <name> --executed-by "<name>"
# a recorded fail exits 1: confirm it with the status line below, and do not
# repeat a recorded fail. Any other exit 1 is a refusal or an error, and the
# test's result is not recorded: fix what the message names, then run again.

gtms status <tc-id> --run <name>   # the result recorded under the run
```

`agent-execute`, `manual-execute` and their `-script` variants record a manual
result only, synchronously: omit `--framework` or pass `--framework manual`;
any other framework is refused before a task, handoff or execution record
exists. GTMS records `framework: manual` and `mode: sync` whatever a script
writes, provided it can save the corrected handoff.

If you add steps to the result file, each needs `step`, `name` and `status`
(`pass`, `fail` or `skip`). `defect` is a list, even for one entry;
`executed_by` and `skip_reason` are text. `gtms execute` refuses a file with a
faulty step or evidence field before it writes anything. The message names
the file and the field, and the step when the field is inside one. Fix the
file and run the same command again; there is no task to reset. A refusal that
says `could not be read` means the YAML reader could not take the steps or
evidence fields; it names no step. Write them as plain keys and plain values,
with no anchors, aliases, merge keys or tags.

Re-priming needs `--force`. It replaces the live result file with a fresh form:
a result typed in but never recorded is lost, recorded results keep their copies
under `gtms/execution/`, and the run name and the environment are dropped
unless you pass `--run` and `--env` again. If only the TC
spec changed and the recorded result is still valid, use
`gtms prime <tc-id> --update-hash` instead -- it refreshes the hash and
keeps the result; do not re-execute after it. The read views mark a recorded
result whose test case spec has changed since it was recorded, with the same
drift mark they show when a spec changed before the result was recorded;
`gtms prime <tc-id> --update-hash` clears that mark.

**Automate path** -- produce a repeatable script plus a wiring record.
Use when the value is re-runnability (CI, future agents, humans).

```sh
gtms create <folder> <name> --adapter agent-create
# fill the TC spec

gtms automate <tc-id> --framework bats --adapter agent-automate
# stamps a script skeleton (test/acceptance/<folder>/ for bats,
# gtms/scripts/playwright/<folder>/ for playwright, or the adapter's
# output-dir) and a wiring record with artefact-hash: pending -- fill the
# script body. An unfilled skeleton executes as skip, not pass.
# A fresh project has no bats-assert: fill BATS bodies with core checks
# ([ "$status" -eq 0 ], [[ "$output" == *text* ]]); load any shared
# helper inside setup(), not setup_file().

gtms execute <tc-id>
# bare on purpose: the wiring record names the adapter. The first run
# settles pending -> real hash (one-time bootstrap), then runs the script.

gtms status <tc-id>
```

Built-in `agent-automate` / `manual-automate` ship skeletons for BATS and
Playwright only; other frameworks need a configured adapter. Automate fails
*before writing anything* when no execute adapter is configured for the
framework -- no orphan skeleton is left on disk. The manual preset only
configures the manual execution path; before using the automate path for BATS
or Playwright, configure an execute adapter for that framework, or use the
prime path.

The two paths are siblings, not stages: prime a TC now, automate it later.
When both artefacts exist, the wired framework's result is the headline row
in `gtms status`; force the prime path past wiring with
`--adapter agent-execute`. Bare `gtms execute <tc-id>` follows the wiring
unless the adapter in effect (`--adapter`, else `defaults.execute`) is a
prime-path one (`manual-execute`, `agent-execute`, or their `-script`
variants); on the manual preset, where the default is `manual-execute`, the
bare form takes the prime path and ignores wiring. The primed result stays visible as the `manual`
entry in `gtms status --json`, and under `gtms status <tc-id> --framework agent` when an
agent recorded it (`--framework manual` when a person did).

### Discovering adapters and frameworks

Ask the project what is wired up instead of guessing or parsing `gtms.config`
yourself:

```sh
gtms list adapters --json      # command, name, tier, tool, framework, mode, default, canonical_for_wiring
gtms list frameworks --json    # each framework with its command:name adapters (e.g. execute:bats-runner)
```

`list` is the authoritative inventory: built-in Tier 0 adapters do not appear
in the YAML. Eight action built-ins resolve with no config at all:
`agent-create`, `agent-prime`, `agent-automate`, `agent-execute` and their
`manual-*` twins (same implementation today; use `agent-*` when an agent is
driving, `manual-*` for a human). Resolver precedence: `--adapter` flag ->
`defaults.<command>` -> built-in fallback (`manual-prime` on prime only;
other commands error). A `gtms.config` adapter named like a built-in
replaces that built-in. On a wired execute, the wiring record -- not
`defaults.execute` -- names the adapter; `gtms execute --adapter <name>`
overrides it for one run (same framework only), `gtms link --adapter <name>`
repoints it permanently. In `gtms list adapters --json`,
`canonical_for_wiring: true` marks the adapter automate stamps into new
wiring for that framework.

### Feature validation (configured adapters)

With AI create/automate adapters and a framework runner configured in
`gtms.config` (defaults set), the whole flow is hands-off:

```sh
gtms create <folder> --reference <req> --context-file <path>
gtms status <folder>                     # verify test cases appeared
gtms automate <folder> --framework <fw>  # generate scripts
gtms execute <folder>                    # run them (wiring routes the runner)
gtms status
```

Execute stays bare because each wiring record names its runner -- unless
`defaults.execute` or `--adapter` names a prime-path execute adapter, which
bypasses wiring. Omit `[name]` on create to let a configured AI adapter emit
one test case per behaviour; pass it to force exactly one.

### Review finding -> regression test

Convert a concrete behavioural gap from a review into a durable check: run
the Mode 3 automate path above with one focused test case
(`gtms create <folder> <finding-slug> --adapter agent-create`), then
automate, execute, and confirm on `gtms status <tc-id>`. The chain is:
finding -> TC spec -> script -> result -> dashboard proof.

### Failure investigation

```sh
gtms status <tc-id>        # detail card: which adapter ran, result, log
gtms show <tc-id>          # the TC spec itself: objective, steps, expected results
gtms show <tc-id> --json   # the same as JSON: test_case_id, path, frontmatter, body
gtms triage <tc-id> --value environment --summary "..."         # classify the latest result (opaque, project-configured value)
gtms triage <tc-id> --value app-wrong --defect <id>             # --summary and --defect are optional with any value
gtms triage <tc-id> --framework <fw> --run <name> --value <v>   # classify that run's result; one note per run (plus a no-run note)
gtms triage <tc-id> --framework <fw> --show --run <name>        # read that run's note; --no-run reads the no-run note
gtms triage <tc-id> --resolve                                   # mark the existing classification resolved (kept, not deleted)
gtms triage <tc-id> --show --json                               # read ONE record back (active or resolved)
gtms triage --list                                              # read MANY back (every record, orphans marked [spec missing])
gtms triage --list <tc-id>                                      # every note for ONE test case, across frameworks and runs (orphans included; refuses a duplicated/unreadable id; no -r)
gtms triage --list <folder> -r --value environment              # scoped + filtered; add --include-resolved for resolved ones
gtms status <folder> --show-triage                              # the same classifications on the dashboard
```

`--value` keys come from `triage.values` in `gtms.config` (built-in defaults
apply when no triage block is configured); a value carries no behaviour -- it is
just a label. A note belongs to a RUN: a test case and framework hold one note
per run, plus one note with no run name. Classification writes one note and
touches nothing else: a no-run note at
`gtms/triage/<tc-id>--<framework>.triage.yaml`, a run's note under
`gtms/triage/by-run/<run folder>/` (the run name with every `.` written `%2e`,
and a `%` in front of a Windows reserved device name such as `con` or `nul`). A
note written by an older GTMS (`version: 1`) is read as a note with no run.
`--value` needs a readable test case spec and an execution result for the
chosen framework: a wired framework proves it through its wiring record, the
`manual` framework through an execution recorded by
`gtms execute --adapter manual-execute` and needs no wiring. A primed result
file that was never executed is not enough. With no `--run`, `--value`
classifies the latest result from the local result files, so an execution whose
local evidence is gone (a fresh clone) cannot be classified: execute again
first. `--value --run <name>` reads the committed execution records instead, so
it works on a fresh clone and after `gtms reset`; a note made with `--run`
saves the execution record's `artefact_hash` when it has one (a script record),
and none for a prime-path or pre-marker record. A result that reported an
outcome can be classified, pass included. A run recorded as an error with no
result (a Tier 1 adapter that exited non-zero without `fail-exit-codes`) has no
outcome: with no `--run`, `triage --value` refuses it and names the test case,
the framework and the task ID of the errored execute -- declare
`fail-exit-codes` or execute again; with `--run <name>` it is refused the same
way when the record marks that it reported no result, while a reported
`result: error` is still classified and a record with no marker (older or
imported) classifies as an error as before. Editing the manual result file
after executing does not change what triage classifies. `--framework` is
required when more than one candidate exists -- the candidates are every wired
framework plus `manual` when a manual execution has been recorded. `manual`
covers a result an agent recorded too; `--framework agent` is refused here. `--resolve`
needs only an existing record. When one framework holds several notes, `--show`
and `--resolve` need `--run <name>` or `--no-run`.

Reads: `--show` is never lifecycle-filtered; `--list` is active-only until
`--include-resolved`. `--list --json` is a bare array ordered by test case ID,
then framework, then run, `[]` when empty; `--show --json` is a single object.
Each note carries `run` when it has one. Both carry
`result_changed_since_triage`: `true` / `false` / `null`. It compares the note
with the result of its OWN run, never a later run's; `null` means NO result to
compare against (for a named run: no execution record for that test case and
framework) -- not "unchanged". A note on a named run whose result left no
execution record still shows in plain `gtms status`, `--show` and `--list`, but
NOT in `gtms status --run`. A hand-edited record that
fails validation is refused BY PATH, and a list containing one in scope fails
whole rather than returning partial output. Read records through these flags,
never by opening `gtms/triage/*.yaml`.

A record must also BE a regular file. A symlink, directory, FIFO, socket or
device with a record-shaped name is refused by name before it is read -- a
symlink even when it points at a valid record inside the project, because the
check is on the entry, not its target. `gtms/triage/` itself may be a symlink,
but only to a target inside the project; one pointing outside fails every triage
read and write.

Two shapes to never create: a record entry that is not a regular file, and a
`gtms/triage/` link whose target leaves the project. An in-project store link is
fine. Writes refuse to replace a non-regular entry and leave it, and anything it
points at, untouched.

### Coverage gap filling

```sh
gtms gaps               # folder summary: CREATED / NOT AUTOMATED / FAILING / TRIAGED / UNTRIAGED
gtms gaps <folder>      # full category breakdown with affected TC IDs
gtms gaps -r            # full report across every folder
```

Then fill per category: `gtms create` for missing specs, the automate path
for unautomated TCs, `gtms execute` for never-run wiring, `triage` for
failures.

Folder views look one level below the folder (on screen, not `--json`). When a
folder's test cases are in subfolders, `gtms status <folder>` adds a FOLDER table
of those subfolders below the folder's own test cases (one row each, counted
through every level), and `gtms gaps <folder>` / `gtms map <folder>` name them in
one line -- so a folder of only subfolders no longer reads `No test cases found.`
`--json` is unchanged for all three: it covers only the test cases directly in
the folder and keeps its shape; use `-r` for the subfolders. A spec file in a
subfolder that cannot be read makes the on-screen view warn and exit 1, as `-r`
does.

TRIAGED / UNTRIAGED are always shown and count CLASSIFICATIONS, not failures:
`triaged + untriaged == created` for every folder row, whatever each TC's
result, so a passing TC can be triaged and a TC with several active
classifications still counts once. `skipped` is a separate RESULT count and
overlaps both columns on purpose. Detailed gaps splits its currently-failing
heading the same way: `Currently failing: N (X triaged, Y untriaged)`, with
`currently_failing_triaged` / `currently_failing_untriaged` in `--json`.

### Multi-framework validation

One test case can carry wiring for several frameworks side by side
(`<tc-id>--<fw>.wiring.yaml` per framework):

```sh
gtms automate <tc-id> --framework bats
gtms automate <tc-id> --framework playwright
gtms execute <tc-id> --framework bats          # selector, required when multi-wired
gtms status <folder> --framework playwright    # strict filter: no fallback to other frameworks
gtms status <tc-id> --framework manual         # a primed result alongside the wiring
```

`--framework` never crosses paths: it picks among wiring records. To record
a prime-path result on a wired test case, pass `--adapter agent-execute`.

On `gtms status` and `gtms map`, `--framework manual` shows a primed result a
person recorded, or one whose kind is not known. A primed result an agent
recorded shows under `--framework agent`. Only `status` and `map` take `agent`
as a framework filter. In `triage` and `compare` it is refused, and `manual`
there includes the results an agent recorded.

### Clean slate re-execution

```sh
gtms reset <folder> --dry-run   # preview
gtms reset <folder>             # clear result history (all handoffs + finished execute tasks)
gtms execute <folder>           # re-run; wiring and test case specs were untouched
```

Bare `gtms reset` covers root-level test cases only; `-r` for everything.
Reset (and its `--dry-run`) exits non-zero while any handoff under
`.gtms/results/` is refused, even another TC's; it leaves that file in place
and clears the rest. Fix the named path, then reset again. Reset does not
remove committed `gtms/execution/` records.
Wrong wiring (artefact or adapter) is not a reset problem: overwrite it with
`gtms link <tc-id> --framework <fw> --artefact <path> --force` or
`gtms automate <tc-id> --force`. When automate refuses over who owns the
script, read the refusal first: if it names a link record it cannot read,
repair that record and retry; use `gtms link` only for an existing script you
have checked belongs to this test case, and never force-link a file another
test case claims; a stray file in the way is moved or removed, not linked. Use `gtms delete <tc-id>` only to remove the
whole test case.

---

## Result Interpretation

### Status Icons

| Icon | Meaning |
|------|---------|
| `✓` (green) | Complete / pass |
| `●` (yellow) | In progress |
| `○` (grey) | Pending / not started |
| `✗` (red) | Error / fail |
| `⚠` (yellow) | Spec or script changed since the wiring was written (status key `⚠ = spec or script changed`), appended after the stage icon. Under the default `execute.on-script-change: accept`, a script-only `⚠` clears on the next execute; a spec-change `⚠`, or any `⚠` under `refuse`, needs `gtms link --refresh <tc-id> --framework <fw>` (see Stale Detection). On `gtms map` it is also the EXECUTE icon for an execute error, whether the source was a terminal result of `error` or a lifecycle status of `error`; text views of `gtms status` render both as `✗` |
| `⊘` | Skipped -- the adapter ran but the test body opted to skip |
| `—` | No data / stage not attempted. The em-dash is load-bearing CLI output, not a rendering error |
| `[fw]` on `gtms map` | When a test case is linked to two or more frameworks, the `gtms map` EXECUTE icon is the worst latest result across them (fail > error > skipped > pass). The name after the icon (`EXECUTE ✗ [beta]`, or `[alpha, beta]` for a tie, in name order) is every framework that produced that result -- from the worst-of calculation, never `selected_framework`, so it can name a different framework from the `[fw]` label `gtms status` shows. Dropped for a one-framework test case (a manual result beside one does not make it two), under `--framework`, when the icon is `—`, and when a pending, running or failed task changed the icon away from the recorded result. Cell order: icon, `⚠`, name, `[drift]`, `[not recorded]` or `[recording not known]`, `[missing file]`. Reading-view only; `gtms map --json` is unchanged |
| `[missing file]` | A linked test file has been deleted or renamed: the wiring record still points at it, but nothing is on disk. A text mark, last on the `LAST RESULT` cell (`gtms status`) or the EXECUTE cell (`gtms map`). Distinct from `⚠`, which means the spec or the script changed -- a row can carry both. Without `--framework`, a test case linked to two or more frameworks names each framework whose file is missing (`[missing file: alpha, beta]`, name order); with `--framework <fw>` it is the bare `[missing file]` for that framework only. The `gtms status <tc-id>` card ends the shown framework's `Automation:` line with ` (file missing)` and adds a `Missing file: <path> [<fw>]` line for each other missing framework. A prime-path manual or agent result never carries it (it has no linked file). Reading-view only: `--json`, `gtms gaps` ("Missing artefacts") and the folder summary are unchanged |

### Execution Results

Two orthogonal fields describe every run; do not conflate them:

| Field | Carries | Values |
|-------|---------|--------|
| `status:` | Adapter execution state | `pending`, `in-progress`, `complete`, `error` |
| `result:` | Test outcome | `pass`, `fail`, `skip`, `error` |

`status: complete` + `result: fail` means the adapter ran cleanly and the
test failed. `error` is NOT `fail`: an error means the test could not run
(infrastructure, missing artefact) -- investigate the run, not the subject.
A `fail` means the assertion ran and the subject failed -- triage it. A
latest `status: error` with no `result:` supersedes an earlier pass on the
dashboard.

In `gtms status --json`, `frameworks[]` holds one entry per framework with
evidence. A wired entry (`wired: true`) carries
`wiring_bootstrap: pending | ready` (first-execute bootstrap state) and
`wired_adapter` (the stored default runner). Once a terminal result is
joined it also carries `last_status_here` (execution state),
`last_result_here` (outcome), and `last_run_adapter` (who produced that
result) -- absent before the first result, so guard your jq. Wired and
last-run adapters differ after a one-run `--adapter` override, or after
repointing wiring that already has a result. Read those fields; do not
parse the icon column.

A manual result file adds an entry with `framework: "manual"` and
`wired: false`, on a wired TC and on a manual-only TC alike -- so a
manual-only TC no longer has `frameworks: []`. It carries `artefact` (the
manual result file), `artefact_present: true`, empty `wiring_drift` and
`wiring_bootstrap`, and never `wired_adapter`. Primed only: no `last_*`
fields. A pass or fail in the file: `last_status_here: complete`,
`last_result_here: pass | fail`. A skip in the file: both `skipped`. These
follow what is typed in the file; only `manual_result_state: recorded` says
`gtms execute` recorded it, and an entry recorded by a built-in manual or
agent execute adapter also carries `last_run_adapter`. To ask "is this TC wired?", read the TC's top-level `wired`,
never `frameworks[]` emptiness. `selected_framework` is `null` by default. It is
`"manual"` with `--framework manual` when a person recorded the result or its kind
is not known, and with `--framework agent` when an agent recorded it -- the stored
name, never the word `agent`. A manual-only TC's `triage` object
stays at the top level, not on the `manual` entry; a wired TC nests manual
triage under its `manual` entry. `gtms map --json` carries the same entries,
and `gtms map --framework manual --json` puts the manual result file in the
top-level `artefact_path`. A refused handoff is left out of every JSON view;
stdout stays valid JSON, the diagnostic goes to stderr, and the exit is
non-zero.

### Reading a previous run: `status --run`

`gtms status [target] --run <name>` shows, for each test case and framework, the
result recorded under that run in place of the latest. It works in every scope
`status` has (project summary, folder, `-r`, one test case), on screen and with
`--json`, alone or with `--framework`; the screen output names the run. An
earlier run CAN be read back this way, at any time, not only until the next run.

The results come only from the committed execution records under
`gtms/execution/` -- not from `.gtms/results/` or the manual result file. Because
those records are committed, `--run` can show results plain `status` does not:
on a fresh clone (where `.gtms/results/` is gitignored and gone) and after
`gtms reset` (which leaves the execution records in place).

Each committed execution record also carries, for audit, the small facts about
what ran: `artefact_hash` (a script's test file) or `test_case_hash` (a
prime-path spec), never both; `result_reported` on the result row (`true` for a
reported outcome, `false` for a run that errored and reported none); and
`git_commit` + `git_dirty`, the project's commit and dirty flag when GTMS
recorded the result (not when the test ran), omitted together when there is no
commit, and never a branch. An imported record carries none of these. No
`--run` or `--no-run` view and no `compare` view (screen or `--json`) shows them. Plain
`gtms status --json` and `gtms map --json` do show `git_commit`, `git_branch`
and `git_dirty` on a script framework's entry, but those come from the result
contract on this machine (`.gtms/results/`), not from the committed record.
`gtms triage --run` saves a script record's `artefact_hash` into its note.

A test case with no result under the run shows `not run` (on screen and as a
`frameworks[]` entry with no result fields in JSON) -- never a result from
another run, from a result with no run name, or from the latest. A task still in
progress under the run also shows `not run`.

A result under `--run` carries who ran it: the single test case view prints a
`Run by:` line with the name on the committed execution record, and `--json`
fills `executed_by`. It also carries the environment it ran against: the single
test case view shows `env <value>` on the EXECUTE line and `--json` fills
`environment`. It does not carry the git commit, the branch, the dirty flag, the
log excerpt, or whether the run itself errored (`last_status_here`). It carries
the result, the summary, the run, the adapter and the time the test ran (and the
recorded time when it differs).

Reading a single MANUAL test case under `--run` also shows that run's evidence:
the steps and notes recorded for the result. Each manual execute keeps a
byte-identical copy of the result file beside its execution record
(`gtms/execution/*.manual-result.yaml`); `--run` reads that copy for the one
result the run shows. On screen it prints the steps (name, status, notes,
defects), the defects, the skip reason and the copy path; in
`--json` an `evidence` object rides the `manual` framework entry and the entry's
`artefact` names the copy. (Who ran it is shown once, on the `Run by:` line from
the committed record, not from the copy's own `executed_by`.) A result with no
copy (recorded before this feature,
or whose copy was removed) says no evidence is kept (`evidence: null`) and exits
0. A copy that cannot be read (a link, invalid YAML, a missing field, or one that
disagrees with its record) is named on stderr with a non-zero exit while the
result is still shown and the JSON stays valid with `path` and `error`. Folder,
`-r`, project and plain `status` views show no evidence.

How each result was run shows in the label: `[manual]` (a person, on the prime
path), `[agent]` (an agent, on the prime path -- the `AUTOMATE` column and the
`gtms map` AUTOMATE stage read `agent`, and the single test case view reads
`agent (Agent testing (recorded))`), `[<framework>]` (a script), and
`[<framework>, imported]` (loaded by `gtms import`). `agent` is a label worked
out from the recording adapter, not a stored framework: nothing stored changes,
and `automate_status` in `gtms map --json` stays `manual`. Each `frameworks[]`
entry carries `run_kind` (`person`, `agent`, `script` or `import`); it is omitted
when the kind is not known -- a result filled in but not executed, one edited
after it was recorded, or one recorded under `manual` by an adapter outside the
prime-path set, all of which still show `[manual]` with no `Run by:` line. The
label reports which adapter recorded the result, which is not proof of who did
the work.

Whether a prime-path result is only typed into the file or has actually been
recorded by `gtms execute` shows as `manual_result_state` on the `manual`
`frameworks[]` entry (in `gtms status --json` for a single test case, a folder and
`-r`, and in `gtms map --json`); `manual_coverage` in `gtms map --json` and
`gtms gaps --json` carries the same value. It is one of four:

- `prepared` -- the file is stamped and holds no result yet.
- `filled` -- a result is typed into the file, but no execution record matches it,
  so nothing was recorded. The single view reads `Manual testing (filled in, not
  recorded)` and the folder and map rows carry `[not recorded]`.
- `recorded` -- the file matches a result `gtms execute` recorded.
- `unknown` -- a result is typed in and no kept copy matches it, but a record exists
  that could be its record and cannot settle it (typically a result recorded before
  copies were kept). The single view reads `Manual testing (recording not known)` and
  the rows carry `[recording not known]`.

A result is `recorded` only when `gtms execute` has recorded it; editing the file
after an execute makes it `filled` again. The folder summary counts each state
(`manual_prepared`, `manual_filled`, `manual_recorded`, `manual_unknown`, each left
out when zero), while `executed`, `passing` and `failing` there still count a
typed-in result, so those are not proof of recording.

A run that ended in an error and left no execution record (an async execute that
finishes as an error writes none) is not seen under `--run`: its row shows
`not run`, or an earlier result under the same run name when one exists.

With `--show-triage` or `--triage`, `--run` shows that run's note beside that
run's result, and filters on it. A bad run name is refused, and a valid name
that no execution record carries is an error naming the run (nothing on stdout
in either case). One execution record GTMS cannot read stops the whole view,
naming the file on stderr, even when it is outside the target or under another
run.

### Comparing two runs: `compare`

`gtms compare <run-a> <run-b> [target]` lines up two sets of results by test
case. A set is one run and one framework; the two sets can share the framework
(two runs) or share the run (two frameworks under one run, with `--framework-a`
and `--framework-b`). A side's framework is worked out when its run has results
in one framework only, and the command is refused -- listing the frameworks --
when it has more than one. The frameworks are counted across the whole project,
before the target narrows the rows. `agent` is refused as a side's framework:
an agent's results are under `manual`.

It reads the committed execution records under `gtms/execution/`, exactly as
`status --run` does, so it works on a fresh clone and after `gtms reset`. For
each test case the pair is `same`, `differ`, `only in A` or `only in B`; `--all`
also lists the matching test cases and those with no result on either side
(`in neither`). The counts line gives compared, same, differ, only in A and only
in B (plus in neither with `--all`).

`compare` compares result values only (`pass`, `fail`, `skipped`, `error`): no
summaries or triage, and it adds no meaning (no hit, missed, correct or wrong).
An optional folder or test case ID narrows the scope -- a folder includes
everything below it. The exit code is 0 whenever the comparison is made, even
when results differ; a refusal is non-zero with nothing on stdout.

Under each pair that differs -- and, with `--all`, under each pair that is the
same -- `compare` prints one line saying what ran each side and who: the kind of
run (`manual` for a person, `agent`, the framework's name for a script, or the
framework's name with `imported`) and the recorded name when there is one, for
example `A: agent, claude-opus-5-5     B: manual, Sam Tester`. A side whose kind
is not known shows `manual` alone. A pair only in one side gets no line. In the
header `manual` is the stored name of the prime path; in the line, `manual` means
a person. The kind and name come from the committed record only. `--all` lists
the matching pairs too, so the same result run by two different things is seen
side by side, on screen and in `--json`.

When the target is a single test case, `compare` always prints its row (every
verdict, with or without `--all`), prints the line under it by the same rule, and
shows each side's manual evidence under it, saying so for a side with none; the
evidence block no longer prints an `Executed by:` line. A folder or whole-project table is
unchanged (result values only, no evidence read). `--json` emits one object with
each side's `run` and `framework`, the counts, and a `pairs` array of
`{test_case_id, title, result_a, result_b, compare, evidence_a, evidence_b}` (a
side with no result is `null`); `evidence_a`/`evidence_b` carry that side's
manual evidence on every pair (an object, or `null` for an automated side or a
side with no copy). Each pair also carries, for every side that has a result, up
to three more keys -- `last_run_adapter`, `run_kind` (`person`/`agent`/`script`/
`import`) and `executed_by`, with `_a`/`_b` -- present with a value or absent,
never empty: a side with no result has none, an unknown kind keeps only
`last_run_adapter`, and a side with no name has no `executed_by`. The recorded
name is `executed_by_a`/`executed_by_b`; `evidence_a`/`evidence_b` keep the name
typed into the result file, which can differ. A copy that would be shown but
cannot be read is named on stderr with a non-zero exit, the pair, results and line
still printed, and the JSON valid with that side's `path` and `error`.

### Stale Detection

The wiring record stores two hashes; each drifts independently, and execute
treats them differently:

- **`testcase-hash` drift** -- the TC spec changed since the wiring was
  written. Execute refuses under every setting
  (`was not run because its test case spec changed`; bulk
  `not run (spec changed)`). Check the script still tests the spec, then
  confirm that one TC: `gtms link --refresh <tc-id> --framework <fw>`.
  Confirm changed specs one TC at a time, never with a folder refresh.
  Execute never writes `testcase-hash`.
- **`artefact-hash` drift** -- the script changed since the last settled
  hash. Under the default `execute.on-script-change: accept`, the next
  execute records the new hash and runs the script
  (`GTMS accepted the change and ran <tc-id>`, then `File updated:` and the
  wiring file) -- no refresh. Under `refuse` (set in `gtms.config`), execute
  refuses (`not run (script changed)`) until the same per-TC refresh; bulk
  offers a folder refresh only when one shared changed script is the only
  change in that folder.

`--allow-stale` runs once with both checks bypassed and accepts nothing for
later runs. A missing or unreadable script (`script missing`,
`script unreadable`) or a spec GTMS cannot read (`spec unavailable`) is not
drift: restore the file or regenerate the script
(`gtms automate <tc-id> --framework <fw> --force`); `--refresh` cannot fix
it. Refusals hide the hash values; add `-v` to see them.

Tell a `⚠` apart: the `gtms status <tc-id>` detail card says
`test case spec changed`, `automation script changed`, or both; `gtms gaps`
lists `Test case specs changed` and `Automation scripts changed` separately;
`gtms status --json` carries `wiring_drift: testcase | artefact | both` per
framework. Under `accept`, only an `artefact`-only `⚠` clears on the next
execute.

Bulk execute prints `not run (<reason>)` for each refused TC (`spec changed`,
`script changed`, `script missing`, `script unreadable`, `spec unavailable`,
`choose a framework`), with the explanation underneath, and ends with
`N passed, N skipped, N not run, N failed, N errored`. Any not run, failed,
or errored TC makes the run exit non-zero.

`artefact-hash: pending` is not drift -- it is the normal state between
`gtms automate` and the first `gtms execute`, which settles it into a real
hash. `--allow-stale` does not bypass that bootstrap, and `--refresh` leaves
`pending` as `pending`.

On the prime path, the result file carries `test_case_hash` from prime time;
a later spec edit flags drift on the manual record. Clear it with
`gtms prime <tc-id> --update-hash` (keeps the recorded result).

---

## Integration Principles

1. **Treat `gtms` as a standard CLI tool** -- invoke it the same way you invoke `git`
2. **Use `--json` for programmatic output** -- don't parse text tables
3. **Don't bypass the CLI** -- go through `gtms create` so the lifecycle is tracked, even if you could write files directly
4. **Read `gtms status` to understand state** -- single source of truth for pipeline coverage
5. **Read `gtms gaps` to find work** -- it tells you exactly what needs attention
6. **Read `gtms list` to discover adapters and frameworks** -- use `gtms list adapters --json` / `gtms list frameworks --json` / `gtms list all --json`; bare `gtms list` prints help, not data. Don't parse `gtms.config` YAML yourself. `list` is the authoritative inventory: it normalises deprecated fields, surfaces built-in Tier 0 adapters that don't appear in the YAML, and the JSON schema is stable across releases
7. **Don't reimplement GTMS commands as skills** -- GTMS commands are deterministic, not probabilistic. A thin CLI wrapper is correct; a reimplementation is not
8. **Don't edit GTMS-managed files directly** -- task files, result contracts, wiring records, and automation records have specific formats and lifecycle states. Writing directly bypasses validation

---

## AI-Specific Gotchas

| Gotcha | Detail | Workaround |
|--------|--------|------------|
| Identity comes from the body, not the filename | A test case spec's `test_case_id:` frontmatter IS its identity. A filename that disagrees is a renamed owner, NOT an error: `tc-aaaaaaaa-file.md` declaring `tc-bbbbbbbb` owns `tc-bbbbbbbb`, so `gtms prime tc-bbbbbbbb` works and `gtms prime tc-aaaaaaaa` reports not found. Every command that takes one test case refuses a duplicate id or an unreadable owner spec. An id no spec declares is refused by `automate`, `prime`, `execute`, `link`, `status <tc-id>`, `show <tc-id>` and `map <tc-id>`, but accepted by `reset` and `delete` (to clean up orphaned state) and listed by `triage --list <tc-id>` (marked `[spec missing]`) | Target the id in the BODY, not the one in the filename. If a command says a test case is not found, read the test case spec's `test_case_id:` -- that is the id to use. Still consume the pre-generated ids from `{tc_ids}` / `$GTMS_TC_IDS` when authoring: `gtms create` validates that its adapter honoured them |
| Read a spec through `gtms show`, not a file search | A pattern on file names can miss a renamed or moved spec, or quietly pick one of two that share an id (see the row above: identity is the `test_case_id:` in the frontmatter). `gtms show <tc-id>` finds the spec the way every other command does, and refuses a duplicated or unreadable one with the reason | `gtms show <tc-id>` for the text, `--json` for `frontmatter` and `body`. For the file itself, use `--path` (absolute) or `path` in the JSON (from the project root). `show` needs the true id: if you only have a file, read its `test_case_id:` first |
| `CLAUDECODE` env var | Tier 1 adapters invoking `claude` inside Claude Code fail with "cannot be launched inside another session" | Use Tier 2 script adapters, or `unset CLAUDECODE` first |
| Windows binary name | Must use `gtms.exe` not `gtms` on Windows/MINGW | Always include `.exe` suffix in scripts |
| Wrong adapter on execute | `gtms execute` uses the wiring record's adapter by default. A cross-framework override (e.g. Playwright adapter on a BATS-wired TC) is rejected before any task is created | For one run, pass `--adapter <name>` where the adapter shares the wiring's framework. To change the runner permanently, `gtms link <tc-id> --adapter <name>` repoints the wiring record. A folder, `-r` or `--all` repoint also needs `--from-adapter <current>`, and changes only the records currently using that adapter. `defaults.execute` does not change a wired test case's runner (on the manual preset, where it is `manual-execute`, a bare execute takes the prime path instead -- pass `--framework` and `--adapter` to run the wired script) |
| Result-contract orthogonal vocabulary | The handoff contract has two orthogonal axes: `status:` carries adapter-execution state (`pending \| in-progress \| complete \| error`); `result:` carries test outcome (`pass \| fail \| skip \| error`). Validation rejects `status: fail` and `status: skipped`; writing either triggers a recovery overwrite to `status: error`. `status: complete` requires a non-empty `result:` field. `status: pass` and `status: fail` are invalid contract values | When reading or writing the **contract**: `status: complete` + `result: pass` for pass, `status: complete` + `result: fail` for fail, `status: complete` + `result: skip` for skip, `status: error` for adapter crash. On the **automation record**: `result: pass/fail/skipped/error`. The pipeline maps contract `result: skip` -> record `result: skipped` |
| A renamed test case spec's artefact is named for its OWNER, not its filename | `gtms automate` names the artefact `<owner-id>-<slug>`, where the slug is the whole source filename stem. A normally named test case spec is unchanged: `tc-1a2b3c4d-login.md` owned by `tc-1a2b3c4d` gives `tc-1a2b3c4d-login.bats`. A RENAMED owner keeps the full stem as description: `tc-aaaaaaaa-file.md` whose body declares `tc-bbbbbbbb` gives `tc-bbbbbbbb-tc-aaaaaaaa-file.bats`, NOT `tc-bbbbbbbb-file.bats` | Do not rename such an artefact to look tidier. Shortening it means deciding that `tc-aaaaaaaa-` is another identity's prefix and stripping it, which the id grammar makes ambiguous -- and a sweep keyed on that guess deletes the other identity's file. The name is deliberately ugly so ownership is never inferred |
| Automate will not overwrite an artefact it cannot prove is the target's | Ownership is a wiring record whose parsed `testcase` is the target and whose `artefact` names that file. `gtms automate` refuses when the planned output path is claimed by another test case, when it is occupied by a file no wiring record accounts for, when any wiring record cannot be read or parsed, or (with `--force`) when the output-directory sweep reaches a file it cannot examine. NOT gated on `--force`: a plain run refuses on the same terms | Do not retry `gtms automate` -- it is the command refusing. Re-establish ownership with `gtms link <tc-id> --framework <fw> --artefact <path>`, remove the file by hand once you have identified it, or point the adapter at another output location. The planned-path guarantee covers built-in automate only: a `command:` / `script:` adapter picks its own output path, so keeping it inside its own test case's artefact is the adapter's job |
| `gtms create` refuses a target outside its boundary | Create checks its target before it creates a folder, writes a task or result file, or starts the adapter. Default target: the `<folder>` argument must resolve inside the active test cases directory (`gtms/test/cases/` in a default layout), and that directory must resolve inside the project, through any symlink or junction; a link that stays inside the project but leaves the test cases directory is still refused: `create target "<input>" resolves outside the test cases directory`. A create adapter's configured `output-dir` must resolve inside the project; `..`, an escaping link or a broken link is refused: `create target "<input>" resolves outside the project`. A broken link in the default target gets the test-cases phrase. Exit is non-zero with no hint line. Automate, execute and prime `output-dir` are unchanged. `{output_dir}` / `GTMS_OUTPUT_DIR` carry the checked, link-resolved folder; GTMS cannot police other paths an external adapter writes on its own | Do not retry the unchanged command -- it is refused again. Replace the link with a real folder, repoint it inside the test cases directory, or move the adapter's `output-dir` inside the project (or drop it to use the default), then rerun. Links that stay inside their boundary, and a project opened through a link or junction, work normally |
| Automate pass is not a test pass | Only an EXECUTE-command `result: pass` counts as a test pass. A successful `automate`/`prime`/`create` is pipeline progress, not a test outcome -- `gtms status`, `gtms gaps`, and bulk `gtms execute` all read an automated-but-never-executed TC as not executed | Never infer a pass from a green automate. Bulk `gtms execute <folder>` runs freshly automated TCs; it skips a TC only on a genuine prior execute pass against the current artefact. `--force` re-runs even those -- it is not needed to run never-executed tests |
| Multi-file automate output | AI adapter emits two or more `<gtms-file>` tags for a single `gtms automate` invocation. GTMS rejects the run at automate time: task moves to `gtms/tasks/error/`, result contract `status: error`, **no** wiring record is written. The streamed files remain on disk for inspection | Inspect the streamed files, fix the adapter's prompt or output so it emits exactly one `<gtms-file>` per test case, re-run `gtms automate`. `create` is unaffected -- many files per invocation is legitimate there |
| `testcase-hash` is a write-side-only field | The `testcase-hash` field on the wiring record is written by `gtms automate` (create + `--force`) and `gtms link`. `gtms execute` never writes or refreshes it, and it is barred from auto-creating a wiring record -- so testcase-hash drift between the test case spec and the wiring record persists until an explicit confirmation. An agent that "fixes" a `Test case specs changed` signal by re-running execute will see the drift remain. `artefact-hash` differs: under the default `execute.on-script-change: accept`, execute records the hash of a script-only change it accepts | Check that the script still tests the spec, then confirm that one TC with `gtms link --refresh <tc> --framework <fw>` (or regenerate with `gtms automate <tc> --framework <fw> --force`, or relink with `gtms link <tc> --framework <fw> --artefact <path> --force`) -- not `gtms execute --force`. Never confirm changed specs with a folder refresh |
| TC ID `.md` suffix auto-stripped | All commands that accept a TC ID argument (`automate`, `execute`, `prime`, `link`, `triage`, `delete`, `map`, `reset`, `status`, `show`, `import`, `compare`) silently normalise `tc-xxx.md` -> `tc-xxx`. Only TC-ID-shaped arguments are affected (base starts with `tc-`); folder names like `release.md` are never modified. Only the suffix is taken off: a file name with a slug, `tc-a1b2c3d4-login.md`, is not an ID and is reported as not found | Pass either `tc-a1b2c3d4` or `tc-a1b2c3d4.md` -- both resolve identically. From a file name, keep the `tc-` and its 8 characters and drop the rest |
| Folder arg is subfolder name (prefixes rejected) | Positional folder args must be the subfolder slug, not a prefixed path. Both `gtms/test/cases/my-feature` (long-form) and `test/cases/my-feature` (short-form) are rejected with "don't include the `gtms/test/cases/` prefix -- GTMS adds it automatically" | Pass the subfolder slug only: `gtms automate my-feature`. Same rule for create/delete/execute/gaps/map/reset/status/triage |
| CLI stream routing | Task completion, Adapter, Branch, Target folder, Processing header, summary counts -> **stdout**. Spinner, guidance, warnings, errors -> **stderr**. Bulk per-TC progress lines -> stderr (uses `\r` overwrite) | Parse `stdout` for task IDs and results. Parse `stderr` for errors only |
| PowerShell 5.1 turns GTMS stderr chrome into a fatal error | Three ingredients, all required: Windows PowerShell 5.1, `$ErrorActionPreference = 'Stop'`, and a redirect or capture of a native command's stderr inside PowerShell (`2>$null`, `2>&1`). Left alone, `gtms` stderr is just console text. The moment PowerShell captures the stream it wraps each stderr line in a `NativeCommandError` ErrorRecord, and `EAP='Stop'` promotes the first one to terminating -- so the redirect intended to silence the noise is what makes it fatal. GTMS is behaving correctly: chrome (spinner, guidance, warnings) goes to stderr by contract and the exit code is the failure signal. This never reproduces interactively, because EAP defaults to `Continue` at the prompt -- the failure appears exactly when ad-hoc commands graduate into a script | Treat `$LASTEXITCODE` as the ONLY failure signal from `gtms`; EAP governs cmdlet errors, not native tools. Then pick one: leave `gtms` stderr alone, scope `$ErrorActionPreference = 'Continue'` around the native call, or push the redirect into the child so PowerShell never sees the stream (`cmd /c "gtms.exe ... 2>nul"` survives). PowerShell 7 does not manufacture ErrorRecords from native stderr this way; 7.3+ adds `$PSNativeCommandUseErrorActionPreference`, which ties EAP to native exit codes -- different semantics, opt-in. `sh`-based adapters and shells are unaffected |
| Read-command not-found errors -> stderr | Both `gtms map tc-X` (text) and `gtms map tc-X --json` write `✗ Test case <id> not found.` to **stderr**. JSON consumers can run `gtms map tc-X --json 2>/dev/null \| jq` cleanly without scraping error chrome | Parse stdout for data and read stderr for diagnostics. When a read command prints nothing on stdout, check stderr before concluding the test case is missing |
| `gtms gaps` positional arg rejects TC IDs (existence-first) | The positional arg to `gtms gaps` is a folder/requirement scope, not a TC ID. A bare TC ID with no folder of that name -- e.g. `gtms gaps tc-a1b2c3d4` -- rejects with `✗ argument must be a folder, not a TC ID` on stderr and a non-zero exit. The check is **existence-first**: a `tc-`-prefixed name that IS a real folder (e.g. `gtms/test/cases/tc-regression/`) still scopes normally | For per-TC views use `gtms status tc-X`, and `gtms map tc-X` for traceability detail -- both accept TC IDs natively. For folder scope, pass the folder slug |
| Test case specs need the `test-case/v2` header | Every spec's frontmatter opens with `gtms_schema: "test-case/v2"`, then `type: Test Case Spec`, then `test_type: <category>`. `type` is ALWAYS the literal `Test Case Spec`; the test category (Functional, Integration, ...) goes in `test_type`. GTMS reads only v2 specs: an old spec (category in `type`, no `gtms_schema`) is refused, never guessed at, and `gtms create` fails any emitted spec without the header. The category reaches adapters as `GTMS_TEST_TYPE` (`GTMS_TC_TYPE` is gone) | Let `gtms create` stamp the header and never edit those three lines except to set the category. If a command prints `add gtms_schema: "test-case/v2" in <file>` or another `set ... in <file>` repair, make exactly that change and rerun. Converting a whole project: USER-GUIDE.md -> GTMS test case OKF profile -> Converting test case specs from an earlier version; after editing specs run `gtms link --refresh <folder> -r` |
| Read views exit 1 with partial output | `gtms status`, `map`, `gaps`, and `triage --list` over a folder, `-r`, or the whole project print every test case they can read, LEAVE OUT a duplicated id or an unreadable spec (no `test_case_id`, malformed frontmatter, invalid id, missing or wrong v2 header), name each on stderr (`✗ ... cannot be proved from <path>: <repair>.`), end with `✗ N test cases could not be read; the output above leaves them out`, and exit 1. `--json` stays valid (`[]` / zero totals when nothing is readable). `gtms status <tc-id>`, `map <tc-id>`, and `triage --list <tc-id>` refuse an affected target with nothing on stdout. When the target is fine, `map <tc-id>` still prints its requirement group but exits 1 if that group holds a duplicate or any spec in the project is unreadable. A refused handoff or results directory (see the refused-handoff row) has the same effect on `status`, `map`, `gaps` and `triage`: the refused file is left out, named on stderr, and the command exits 1 with JSON still valid | Check the exit code as well as the output: exit 1 with normal-looking rows or JSON means the result is incomplete. `jq -e` alone does not catch it. Fix the named files, then rerun |
| `gtms create` lists generated TC ids | After `gtms create`, the generated `tc-XXXXXXXX` ids and titles print on **stdout** directly under the "Task created" line (up to 10 inline; a bulk run over the threshold gets a truncated list with `...and N more. Run gtms status <folder> to see all.`). Works with both sync create and async `gtms create status`, which lists test cases on completion. The stderr guidance block carries a count summary (`N test cases created in gtms/test/cases/<target>/`), so no TC-id substrings reach stderr | To feed the next command, grep stdout for lines matching `^  tc-[0-9a-f]{8}  ` |
| Adapter warnings | Adapters can write `warnings: ["msg1", "msg2"]` to the result contract. GTMS merges these into the CLI output for `create`, `automate`, and `execute` commands, displayed with a `⚠` indicator. Adapters that don't populate this field see zero behaviour change | Surface adapter quality signals (e.g. "prompt template missing guides section") without failing the task. A warning never changes the recorded outcome -- read the `⚠` lines for advisory detail and the result contract for the outcome itself |
| Adapter stderr -> warnings | Anything an adapter writes to stderr on a **sync** invocation (Tier 1 or Tier 2) is line-split and surfaced as `⚠` warning lines on both success and failure paths. Each non-blank stderr line becomes a separate warning entry; blank lines are filtered, content is verbatim, no implicit cap. Async adapters are unaffected. Coexists with contract `warnings:` -- contract entries render first, stderr entries second, no collision | Use stderr for progress messages, deprecation warnings, and "you should know about X" diagnostics -- they surface as warnings without polluting stdout / `<gtms-file>` parsing or the captured summary. Don't write narration to stdout. An adapter that streams no `<gtms-file>` block also draws structural warnings ("Adapter ran successfully but produced 0 files." / "Adapter produced no output.") on create and automate (and the no-output one on prime), so the warning count can exceed the number of stderr lines; `gtms execute` adds neither -- a quiet execute adapter reads as a plain result |
| `log:` field YAML safety | GTMS sanitises `---` (YAML document separators) in the `log:` field, so adapters can safely write raw output there | The `log:` field is surfaced under `gtms status <tc-id>` for fail/error results. It lives on the terminal handoff / result contract (`.gtms/results/*.handoff.yaml`) -- truncated to 64 KB, with `notes-spill:` pointing at the full text under `.gtms/logs/{task-id}.log`. Execute writes the handoff plus a `gtms/execution/*.results.yaml` row, not a committed record |
| `--framework` filters TC list | `gtms execute -r --framework bats` skips TCs with no matching wiring. Bulk skip reasons read `no <framework> wiring` (e.g. `no bats wiring`) when a framework is set, and `not wired` when the TC has no wiring at all. A TC that is multi-wired with no `--framework` is not skipped: it is `not run (choose a framework)`, followed by its available frameworks, and makes the run exit non-zero. **Text output for pipeline skips renders as em-dashes** -- there is no `⚠ skipped (...)` glyph in any dashboard row; the skip is a data-layer signal, not a rendered one | Match skip reasons in bulk execute logs with `no .* wiring\|not wired`, and the multi-wired refusal with `not run (choose a framework)`. In `gtms status` / `gaps` text output, pipeline skips are indistinguishable from "no wiring anywhere" -- em-dashes either way. In `--json`, the folder-level `framework_mismatch` count reports how many TCs an explicit `--framework` filtered out. Per-TC detail view applies strict framework filtering when `--framework` is explicit |
| `--framework` strict per-TC | When `--framework X` is passed **explicitly** to `gtms status`/`gaps`/`map`, the human per-TC views (folder detail, TC detail) and categorisation select strictly -- TCs without an X record show `—` in AUTOMATE / EXECUTE / LAST RESULT instead of falling back to another framework's record. `--json` is different: it selects, it does not prune. The per-TC JSON still lists every framework under `frameworks[]`, in name order, and `selected_framework` names the one selected -- it is `null` when the TC has nothing under X. When `--framework` is **omitted**, the adapter config default is used with graceful fallback preserved. The two run-kind words select by who ran a prime-path result: `--framework agent` keeps only the test cases whose current result an agent recorded, `--framework manual` only those a person recorded or whose origin is not known, and each shows `—` on every other test case. A script framework's filter shows that framework's own results only -- a prime-path (`manual`-stored) result shows `—` under it | On a dual-framework TC, an explicit `--framework pester` against a TC that carries only a bats record shows em-dashes in all three columns, not the bats result. In `--json`, read the `frameworks[]` entry whose `framework` matches (or equals `selected_framework`), never `frameworks[0]` -- the other frameworks are still listed. With no flag, the record you see may come from either framework, so do not rely on which one appears |
| Create adapter ID-mismatch | GTMS inspects every emitted `.md` file after a `create` adapter returns. If any test case spec violates the contract -- missing or wrong `test-case/v2` header, unparseable frontmatter, no `test_case_id`, filename ID != frontmatter `test_case_id`, malformed ID, ID not in the pre-generated batch, or two test case specs sharing an ID -- the task exits non-zero, stderr shows `✗ Task failed: ...` with `    {filename}: {reason}` underneath, the result contract gets `status: error` + `validation-error: ...`, the task moves to `gtms/tasks/error/`, and the summary opens `Created spec failed validation.` A rejected file this create provably wrote (filename ID in its batch) is moved unchanged to `<gtms folder>/tasks/error/<task-id>/artifacts/` and reported as `Rejected output preserved at: <path>`; valid sibling specs stay. A file GTMS cannot prove it owns, a non-regular file, or an outside-project path stays where it is and is named; a failed move reads `Rejected output could not be preserved and remains at: <path> (<reason>)`. There is no degraded exception: unparseable frontmatter or a missing `test_case_id` fails the task too | **Authoring an adapter:** consume the pre-generated IDs via `{tc_ids}` / `$GTMS_TC_IDS` in order, one per test case spec, make each filename ID match its frontmatter `test_case_id`, and open every spec's frontmatter with the v2 header (`gtms_schema: "test-case/v2"`). **Reacting to a failure:** read the `    {filename}: {reason}` line -- it names the exact test case spec and the exact invariant that broke; inspect the quarantined copy under `artifacts/`, not the cases folder. Regenerate that test case spec with the correct ID rather than renaming the file. A header failure (no frontmatter, `gtms_schema` missing, malformed or another version) adds a producer line: for a shipped template or script it says `Run gtms init --force` (GTMS refreshes with the project's recorded or detected preset; demo script: `gtms init --force --demo`); for a custom adapter it says to emit `gtms_schema: "test-case/v2"` -- fix the adapter, do not run init. See `reference/adapter-guide.md` -> **Create Validation Contract** |
| Adapter name used as framework fallback | An execute adapter with no `framework:` field resolves its framework from the adapter's **name**. An adapter named `bats-runner` with no `framework:` set therefore resolves framework `bats-runner` and drives the wiring lookup toward `tc-XXX--bats-runner.wiring.yaml`, which won't exist if the wiring was written for framework `bats` -- so the run aborts before the adapter command runs | Under any adapter whose name doesn't equal the intended framework, set `framework: <fw>` in the adapter config: `adapters: { execute: { bats-runner: { framework: bats, mode: sync, command: '...' } } }`. Explicit `framework:` beats the adapter-name fallback |
| `gtms/test/cases/` prefix in folder args; trailing separator means "folder" | `gtms status gtms/test/cases/my-folder` is rejected -- GTMS adds the prefix itself. A trailing `/` or `\` is NOT rejected: it is the explicit "this is a folder" signal. So `gtms delete tc-abc12345/` is treated as a folder target named `tc-abc12345/` and does NOT delete the test case `tc-abc12345`. It is not a silent no-op either: when no such folder exists the command FAILS with `✗ No test cases folder found at gtms/test/cases/tc-abc12345/.` and a NON-ZERO exit | Pass just the folder slug: `gtms status my-folder`. Same rule for create/automate/execute/gaps. Never append a separator to a TC ID -- drop it to address the test case. Do not treat a trailing-separator target as harmless in a script: it exits non-zero, so an unguarded `set -e` run aborts there. When building a target string programmatically, strip any trailing separator before appending a TC ID |
| Detail view vs folder summary | `gtms status` (no arg) -> folder summary table with `TC / CREATE / AUTOMATE / EXECUTE` columns and icons (`✓ ✗ ● ○`), fraction suffix only on non-`✓` cells (e.g. `✗ 2/6`). Priority: `✗ > ● > ○ > ✓` (worst-news-wins). CREATE always `✓`. `gtms status <folder>` -> per-TC detail table with `CREATE / AUTOMATE / EXECUTE` columns and ✓/✗/— icons. `gtms status <tc-id>` -> per-stage detail view with each stage label followed by `, <timestamp>` inside its parens (CREATE/AUTOMATE show date `YYYY-MM-DD`, EXECUTE shows `YYYY-MM-DD HH:MM UTC`; never-run stages show `—` with no timestamp). For fail/error results a `Log:` block follows with the adapter's raw output (indented two spaces; header cites spill file when truncated to 64 KB). Output parsers written for one surface will not match another. **The EXECUTE icon means different things on the two surfaces.** In the folder/dashboard table it reports whether the stage RAN, so a test whose recorded result is `fail` still shows `✓` there and the failure is carried by the LAST RESULT column. In the `gtms status <tc-id>` detail view it reports the test RESULT: `✗` for a fail, `⊘` for a skip, `✗` for a run error, `✓` only for a pass. The same failing test is therefore `✓` in the table and `✗` on its own detail card -- intended, not a bug | Match your parsing to the invocation. The summary (no folder arg) carries icons, optional fractions, and a key-footer line (`Key: ✓ = all pass ...`). Folder detail carries TC IDs, icons and `[framework]` tags. TC detail adds the timestamp suffixes -- inserted BEFORE substrings like `[bats]` and `Pass`, so a substring match still hits -- and a `Log:` block on fail/error. JSON summary adds `passing`, `failing`, `errored`, `in_flight` alongside the existing counts |
| Status single-TC `--json` is flat; bulk status is a bare array; map is always a requirement-group tree | `gtms status <tc-id> --json` emits a flat **status detail** object: TC identity is top-level `testcase`, while execution state/outcome are per framework at `frameworks[].last_status_here` / `last_result_here`. Bulk status (`<folder>` / `-r`) is a bare array of status entries. `gtms map --json` uses a different contract on every target form: the document is a requirement-group tree whose entries carry `test_case_id`, `execute_status`, and `last_result`. Single-TC map remains group-preserving: the requested TC appears inside its whole requirement group, or under `unlinked[]` when it has no requirement. None of these forms has an `{entries: [...]}` wrapper. Missing result fields are normal before first execution, so CI/agent consumers must fail closed when they require one | Use `jq -e` so a missing TC/framework/field fails instead of silently reading as success. Status single: `jq -er '.frameworks[] \| select(.framework == "bats") \| .last_status_here'`; replace the final field with `.last_result_here` for outcome. Status bulk: `jq -er '.[] \| select(.testcase == "tc-XXX") \| .frameworks[] \| select(.framework == "bats") \| .last_status_here'`. Map, any target form: `jq -er '.. \| objects \| select(.test_case_id? == "tc-XXX") \| .execute_status'` (use `.last_result` for outcome). These selectors are command-specific; do not copy one from status to map or vice versa |
| Dual-framework TCs | One TC can carry wiring for several frameworks side by side: `gtms/automation/wiring/<tc-id>--bats.wiring.yaml` AND `<tc-id>--pester.wiring.yaml`. Each framework's execute runs independently; `gtms status --framework X` selects the X wiring (in `--json`, `frameworks[]` still lists every framework and `selected_framework` names X) | Automate (or `gtms link`) once per framework to produce both wiring records. Execute each framework separately -- single-command multi-framework execute is deferred |
| BATS tool-skip blind spot | BATS TAP marks skipped tests as `ok N # skip reason`, sharing the `ok` prefix with real passes, so a skip can read as a pass. CI summaries count skips separately and warn when skip > 0. If a skip appears, investigate: a tool-gated skip (e.g. `jq not available`) hides whether the test actually works | Review the "Skipped Tests" section of the CI step summary. Either install the missing tool or rewrite the test to avoid the dependency |
| Any skip demotes a BATS file to ⊘ | A `.bats` file with one passing `@test` and one skipping `@test` classifies as a skip: any `ok` line carrying the skip marker, with no `not ok` line, demotes the whole file. The marker is a space, `#`, a space, the word `skip` in any letter case, then the end of the line or a space. The word `skip` elsewhere in a test title is not a skip, but a passing test whose title itself contains the marker form (e.g. `ends with # skip`) is still read as a skip: quote the text (`'# skip'`) or reword the title. Fail still wins -- any `not ok` line classifies as fail regardless of skip count. The shipped `bats-runner` takes the skip count in the result-contract `summary:` field (e.g. `"2 passed, 1 skipped"`) from the same rule, so `result:` and the summary agree. In an older project, `gtms init --force` refreshes an unedited classifier (`gtms/adapters/lib/bats-tap.sh`) first, then an unedited runner, and only when the classifier is then current | The result contract reads `status: complete` + `result: skip`; `status: skipped` is rejected. Text views show ⊘ in both `gtms status` and `gtms map`. The JSON vocabularies differ: status exposes `frameworks[].last_status_here: "complete"` plus `last_result_here: "skipped"`; each map entry exposes `execute_status: "skipped"` plus `last_result: "skipped"` inside the surrounding traceability tree. Use the command-specific fail-closed selectors in the JSON-shape row above |
| Adapter-first dispatch | `gtms execute tc-X --framework manual` does NOT select the `manual-execute` adapter on **any** preset. The framework flag is independent of adapter resolution: dispatch keys on the resolved adapter's name or its configured framework, never on the CLI `--framework` flag as an adapter selector. A wired execute is routed by the wiring record's adapter; manual execute requires `--adapter manual-execute` or a manual execute default. To opt into manual-execute on any preset (`manual`, `bats`, `playwright`), pass `--adapter manual-execute` -- the `manual` preset already wires it as the execute default, `bats` and `playwright` do not. The four Mode 3 execute adapters (`manual-execute`, `agent-execute`, `manual-execute-script`, `agent-execute-script`) are manual-only and sync-only. When one is selected, GTMS refuses before any task, handoff or execution record, in this precedence: a non-manual `--framework` (`✗ Adapter '<adapter>' records manual results and cannot run under framework '<framework>'.` / `Omit --framework, or use --framework manual. To run the <framework> automation, use its adapter.`), then a non-manual configured `framework:` (`✗ Adapter '<adapter>' records manual results but gtms.config sets framework '<framework>'.` / `Remove the framework setting or set it to manual.`), then a configured `mode: async` (`✗ Adapter '<adapter>' records manual results but gtms.config sets mode 'async'.` / `Set its mode to sync.`). An unselected misconfigured entry does not break `status`, `gaps`, `map` or `triage`. Their errors stay on the manual view and never mark a wired framework as errored. Older handoffs and execution records are not rewritten: a wired framework's `last_run_adapter` naming one of the four marks a manual run still shown on that row | To confirm which adapter actually ran, read the `adapter:` field of the handoff under `.gtms/results/` rather than trusting the flag you passed. With a Mode 3 execute adapter, omit `--framework` or pass `--framework manual`; to run automation, use that framework's adapter. In `gtms.config`, give these adapters `framework: manual` (or none) and `mode: sync` (mode cannot be omitted). Clear a misattributed older row with `gtms reset <tc-id>`, then re-run the framework's own adapter -- reset also clears any genuine result there and leaves `gtms/execution/` records alone |
| Manual `gtms execute` missing-result-file directs to `gtms prime` | When `gtms execute` runs against a manual-execute adapter and the result file at `gtms/manual/records/{tc-id}--manual.result.yaml` is missing, the error message names `gtms prime tc-X --framework manual` -- not the generic `gtms automate` hint. The error flows through the standard `status: error` handoff path: task lands in `gtms/tasks/error/`, pipeline records are built, no silent short-circuit | Expect the prime hint on stderr and an error task on disk. If you see the generic "Re-run gtms automate" hint instead, the adapter resolved for that test case is not manual-execute -- check `defaults.execute` in `gtms.config`, or pass `--adapter manual-execute` explicitly |
| `gtms execute` bulk exits non-zero on any failure | Bulk `gtms execute` exits non-zero if any TC fails, errors, or was not run (refused: `not run (<reason>)`), even though it processed every TC -- a UNIX-style aggregate exit code. The summary reads `N passed, N skipped, N not run, N failed, N errored`. "The command completed" is not the same as "exit 0" | Read the per-TC results rather than the exit code alone when you need to know which TC failed. Bulk exits 0 only when nothing failed, errored, or was not run; a single-TC execute exits 0 for pass or skip and non-zero for fail or error |
| `gtms execute` has no `--result` / `--notes` flags | The `--result` and `--notes` flags were removed in v0.2.0; Cobra rejects them with "unknown flag" | Record a manual outcome through the prime pipeline: `gtms prime <tc-id> --framework manual` -> edit `gtms/manual/records/<tc-id>--manual.result.yaml` -> `gtms execute <tc-id> --adapter manual-execute`. Never propose `--result` or `--notes` |
| `gtms link` repoint duplicate scan depends on the target form | Repoint mode (`gtms link <tc-id> --adapter <name>`) accepts a folder-qualified target such as `feature/tc-a1b2c3d4` as well as a bare ID; the qualified form is scope-validated, not rejected. That validation is also what runs the cross-folder duplicate check, so the scan depends on how you write the target: FOLDER and RECURSIVE repoints scan every TC they touch, and a FOLDER-QUALIFIED single-TC repoint is checked too -- all three abort before any write if a targeted TC ID has more than one test case spec anywhere in the project. A BARE single-TC target and `--all` skip the scan. Repoint separately rejects the four reserved prime-path execute adapter names as targets -- execute selects those by name before consulting wiring, so a record repointed to one would never drive a run. Repoint does NOT pick a test case spec: it rewrites the flat wiring record keyed on the bare TC ID plus framework, so when duplicate test case specs share an ID they all share that one record and a repoint affects every one of them. The qualifier only decides whether the ambiguity guard runs first -- it never narrows what gets rewritten. The `.md`-suffix auto-strip applies to repoint targets: `tc-a1b2c3d4.md` resolves like `tc-a1b2c3d4` | Qualify the target (`folder/tc-XXXXXXXX`) so the duplicate check runs on a single-TC repoint. Passing the bare ID skips that check -- it does NOT limit the repoint to one test case spec, it just rewrites the shared wiring unvalidated, so only use the bare form when you already know the ID is unique. On folder, recursive, or `--all` repoints, `--from-adapter <old>` is MANDATORY. Preview bulk repoints with `--dry-run` first (works in both flag positions) |
| An unusable Tier 2 result contract is recorded as an error, not a pass | If, after a synchronous Tier 2 adapter returns, its result contract is unparseable, missing, or unreadable, GTMS writes a readable replacement handoff with `status: error` and no `result:`, files the task under `gtms/tasks/error/`, and bulk `gtms execute` counts the TC as errored, not passed. If GTMS cannot save that replacement (refused, other writers keep replacing it, or both write attempts fail), the run fails instead. Exit policy is per command: `execute`, `create` and `prime` exit non-zero; single-target `automate` renders the error and exits 0; bulk `automate` exits non-zero. Tier 1 is unchanged. The usual cause is a `log: \|` block whose indent YAML infers from the tool's first output line | Write `log: \|2` (explicit two-space indent) fed by `sed 's/^/  /'`, fix the script, and re-run the affected TCs -- a pass recorded through an unusable contract was never verified. Check the runner for bare `log: \|` headers first; if it already writes `log: \|2` the cause is elsewhere. For a runner that `gtms init` shipped, either change its two `log: \|` lines to `log: \|2` (fixes only this defect; an older Playwright runner keeps its exit-code classification), or run `gtms init --force` (GTMS uses the project's recorded or detected preset; a `--preset` that differs is refused), which refreshes a pristine recognised older runner in place and merges `gtms.config` (your file is kept; only new keys are added), writing a `gtms.config.bak` backup only when the merge changes the config (or the next free `.bak.N`). An edited runner gets a `.gtms-new` companion to merge. BATS recognises the v0.3.0 to v0.3.2 runner; its v0.2.0 runner is not recognised and takes the two-line edit or the companion. See `reference/adapter-guide.md` -> **Updating the Result Contract** |
| Where the run name shows, and run refusals in bulk | The run name shows on the `gtms status <tc-id>` EXECUTE line (`, run <name>`) and as `frameworks[].run` in `status --json`; the key is absent, not empty, when there is no run name. The folder table, `map` and `gaps` do not show it. In a bulk execute, a primed result whose `run:` differs from `--run` is `not run`, not an error: the exit is non-zero, `--fail-fast` does not stop on it, and the summary lists the test cases | Read `frameworks[].run` from `gtms status <tc-id> --json`; use `gtms status --run <name>` to read one run back. Pass `--run <name> --reassign-run` to move the mismatched results, or leave `--run` off |
| Two results recorded in the same second | "Latest" orders by the time the test ran, then the time GTMS recorded it, then a result that did not pass over a pass, then the greater task ID. File modification time is not used. Times are whole seconds, so two results with the same outcome tie when the time ran and the recorded time are both the same second (two live runs back to back), and the one shown does not follow the order they were recorded in | In a script, leave at least one second between back-to-back executes of the same test case |
| A Tier 2 execute adapter must write a terminal status | A synchronous Tier 2 `execute` adapter that exits (any code) leaving a readable contract still `pending`, `in-progress` (what GTMS stamps before invoking) or empty-status is NOT a pass: GTMS records `status: error` with no `result:`, files the task under `gtms/tasks/error/`, writes an error execution record, and exits non-zero (bulk counts it errored). The usual message is `✗ Execution result was not recorded: the adapter exited 0 without reporting a terminal outcome (result contract status: <status>)` (`exited with code N` on a non-zero exit, with stderr following), then `A Tier 2 execute adapter must write a terminal status to $GTMS_RESULT_FILE before it exits, and a result when status is complete`. On a refused handoff or a concurrency error the refusal or concurrency message replaces it and no execution record is written. GTMS sets `completed` on every execute result and replaces whatever the adapter wrote there (write `executed_at` to record when the test ran); failing to save that or another GTMS-owned field fails the run. Tier 1 stays exit-code-owned, and Tier 2 `create` / `automate` / `prime` keep the exit-code fallback -- but no outcome counts until its terminal handoff write is saved. Known edges after a failed save: an adapter-written `result: pass` can stay in the handoff and let a later bulk run skip the TC; `gtms status` can keep showing an older pass | Before the script exits, write `status: complete` plus `result: pass \| fail \| skip`, or `status: error`. If `gtms execute` failed while saving its result, run `gtms reset <tc-id>` and re-run the TC, or pass `--force` to the bulk run, before trusting that framework's row or an already-passing skip |
| A Tier 2 adapter may replace the result file with only its outcome | A Tier 2 adapter may overwrite `$GTMS_RESULT_FILE` with only its outcome (`status`, `result`, `summary`). GTMS owns `command`, `task`, `adapter`, `mode` and `created` (and `completed` on an execute result) and writes its own values back after the adapter returns, whether the adapter left them out or wrote something else; it prints no warning. This holds for `create`, `automate`, `execute` and `prime`, for an adapter that finishes straight away and for one completed later with `gtms create status`, `gtms automate status` or `gtms execute status`. Results saved without those fields by GTMS v0.4.1 or earlier are not repaired: they stay hidden, so `gtms status`, `map` and `gaps` keep showing the older result | Write only the outcome if that is simplest; the adapter needs no change. For an old hidden result, execute the test case again, or run `gtms reset <tc-id>` and then execute it |
| Refused handoffs under `.gtms/results/` | GTMS refuses, for reads and writes, a handoff that is a symlink/junction, hard link, directory, FIFO, device or socket, and a `.gtms/results` that resolves outside the project or cannot be inspected (a FIFO there is refused, not opened). In-project directory links and a project reached through a link work. Messages: `✗ refused handoff <path>: <reason>` / `remove it by hand, or replace it with an ordinary single-link regular file under .gtms/results, and retry`, and `✗ refused results directory .gtms/results: <reason>` / `make it an ordinary directory inside the project, or point its link to a directory inside the project, and retry`. Reasons: `is a link`, `has more than one hard link`, `is not a regular file`, `already exists`, `resolves outside the project`, `could not be inspected: <cause>`. Found before invocation, the adapter does not run; an adapter that replaces its own handoff is caught after it ran, the task errors, and execute (only execute) prints `<tc> started, then failed.` (bulk: `started, then failed`). A refused file is never a result, vetoes every already-passing skip in that bulk run (the exit still follows the TCs' own outcomes), makes `status`/`gaps`/`map`/`triage` exit non-zero (and a `<cmd> status` subcommand whose own task it is), and makes `triage --value` refuse. Concurrency is different: `handoff <path> kept changing during the update: other writers replaced it through <N> retries` is not a refusal and the file needs no repair. GTMS's own handoff writes are all-or-nothing (complete old or complete new document); an adapter's direct writes to `$GTMS_RESULT_FILE` are not covered. Only exact `<handoff>.tmp-<16 lowercase hex>` files are GTMS staging leftovers | Never create a link or special file in `.gtms/results/`; write `$GTMS_RESULT_FILE` in place and close it before exiting. To repair, remove the refused file or replace it with an ordinary single-link file, and make `.gtms/results` an ordinary in-project folder. `gtms reset` / `gtms delete` leave a refused file in place, finish the safe cleanup and exit non-zero (`--dry-run` too) -- use that as a pre-check. After a concurrency error on execute, re-run the TC (`--force` in bulk) |
| Triage category names are values, not flags | `--automation-wrong`, `--test-wrong`, and `--app-wrong` are not registered flags. Cobra rejects them with `Error: unknown flag: --test-wrong` and writes no GTMS project state. `automation-wrong`, `test-wrong`, and `app-wrong` remain default keys accepted through `--value` | Classify with `gtms triage <tc-id> --value <key>`, for example `--value test-wrong`. Classification records the triage decision only: it queues no automate task, edits no test case spec, and appends no history. Run any follow-up separately; read the stored decision with `--show` or `--list --json` |
| Source build output | Inside an initialised checkout, `gtms/` is the data directory. Giving `go build` the bare output name `gtms` writes `gtms/gtms` (`gtms/gtms.exe` on Windows) and exits successfully | For a local checkout build, use `gtms.exe` on Windows or `gtms-linux` on Linux/macOS/WSL, or run `make build`. Installed or downloaded Unix binaries remain correctly named `gtms` |
| `gtms import` records only linked test cases | `gtms import <file> --framework <fw> --run <name>` records a result only for a test case that has a wiring record under `<fw>`. An unlinked test case is listed under `Recorded nothing for:` as `not linked under <fw>`; it is not recorded, and the import still exits 0. `gtms link` in turn refuses a framework that has no execute adapter in `gtms.config` (`no execute adapter configured for framework "<fw>"`), even though the import never runs that adapter | Before importing: add an execute adapter entry with `framework: <fw>` if `gtms.config` has none, then run `gtms link <tc-id> --framework <fw> --artefact <path>` for each test case. After importing, read the `Recorded nothing for:` lines |
| `gtms import` exits 0 when results fail | The exit code is 0 whenever the file is imported, whatever the results in it. Non-zero means the import itself failed: a bad file or command, nothing to record, or a save that stopped partway | Never read the test outcome from the exit code. Read the first line of the summary (`N passed, N failed, N errored, N skipped`) or `gtms status --run <name>`. After a non-zero exit that says `stopped while recording`, import again only when the message says that is safe; otherwise remove the files it lists first |
| `gtms import` has two size limits | `gtms import` reads the file as a stream. The bytes outside its `<system-out>` and `<system-err>` elements must be within 10 MiB -- console output does not count, so a nightly file that is large only because of console output imports as it comes from the runner. The whole file must be within 100 MiB. Each limit has its own refusal, and nothing is written. Console output is left out only for the size count: if it is not valid UTF-8 or not well-formed XML the import is still refused | Import real runner output directly; there is no need to strip `<system-out>`/`<system-err>` first. When the refusal says the 10 MiB limit applies once console output is ignored, the non-console part of the file is itself over 10 MiB, so stripping will not help |
| The test case ID in a JUnit file must be a whole token | An ID is `tc-` plus eight hex digits, in any letter case, with no letter or digit directly before or after it. `xtc-a1b2c3d4` and `tc-a1b2c3d4ef` are not IDs; `smoke,tc-a1b2c3d4;` contains one. When `import.id-property` names a property for the framework, GTMS looks in that property, then in the test's `name`, and in no other property; with none named it looks in every property, then the `name`. A test that carries two different IDs fails the whole import | Write exactly one ID per test, in the named property. A test counted under `Tests with no test case ID` matched nothing |
| Manual evidence copies under `gtms/execution/` | Each recorded manual result keeps `gtms/execution/task-XXXXXXXX--tc-XXXXXXXX.manual-result.yaml` beside its execution record. It holds the result file as GTMS read it before the adapter ran. If the copy or the record cannot be saved, the manual execute fails and records nothing. A `...results.yaml.tmp-<16 hex>` file in that folder is a leftover from an interrupted save, and GTMS ignores it | Commit the `*.manual-result.yaml` copies with the execution records. Do not edit a copy: one that disagrees with its record makes `gtms status <tc-id> --run <name>` and a single-test-case `gtms compare` exit non-zero. Delete a `.tmp-` leftover; do not commit it |
| A suite `timestamp` with no time zone needs `import.timezone` | `gtms import` reads a suite `timestamp` like `2026-12-02T17:47:58` (no zone) as a local time in the zone `import.timezone` names in `gtms.config`, storing a UTC instant with daylight saving applied by date. Without `import.timezone` (and without `--executed-at`), an import that would record a result from such a timestamp is refused before anything is written, naming the timestamp. `--executed-at` wins over every suite timestamp, so with it no zone setting is needed. The setting takes an exact IANA zone name or `UTC`; a bad value fails every `gtms import` | Set `import.timezone` to the zone your JUnit writer's zone-less timestamps are in (e.g. `import.timezone: UTC` for a writer that logs UTC with no zone), or pass `--executed-at` with a zoned time. A file whose timestamps all carry a zone needs neither |

---

## Debugging Failures

When a test fails, always go back to the spec:

1. Read the test case spec with `gtms show <tc-id>` (`--json` for the fields and the body), not by searching for its file -- what should the test verify?
2. Read the automation artefact -- does the script correctly implement the spec?
3. Identify the gap:
   - Script doesn't match spec -> fix the script
   - Spec is wrong -> update the spec
   - Script matches spec, subject fails -> triage it

**Don't re-execute blindly.** If the root cause is a wrong adapter or broken script, re-executing produces the same failure. Investigate first.

---

## Further Reading

- USER-GUIDE.md -- the full narrative: modes, walkthroughs, file formats, configuration, command reference, troubleshooting (run gtms --help for the version-pinned URL). The `test-case/v2` format and its repair messages: USER-GUIDE.md -> GTMS test case OKF profile
- Adapter Guide -- adapter tiers, configuration, env-var and result contracts, framework notes (run gtms --help for the version-pinned URL)
- `gtms skills` -- starter agent skills: five wrap the pipeline (create, automate, execute, prime, verify-intent), gtms-okf-index adds repository navigation of the test-case index, and gtms-compare builds a page comparing two sets of results; install by copying from gtms/skills/ into your skills directory
- `gtms getting-started` -- linear quick start for a new project or a new agent: the shortest path from `gtms init` to a recorded result
- `gtms <command> --help` -- flag-level detail from the binary you are running
