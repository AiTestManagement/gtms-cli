# GTMS User Guide

**Track your testing the way git tracks your code.**

GTMS conducts the test management lifecycle. You bring the test framework, the tools, or an AI coding agent; GTMS coordinates the create, prime, automate, and execute steps, owns the artefacts on disk, and records what happened.

## Overview

### Why GTMS?

**Testing with AI coding agents is fast but chaotic.** Your agent can generate hundreds of automated tests in minutes, but how do you know what's covered? How do you know which tests are working and which need repairing? When a test fails, was it a broken test, an automation script that's gone stale, or an actual bug? Without structure, AI-generated tests become a nightmare to manage.

GTMS solves this by putting test management into git alongside your code. Every test case, wiring record, and execution result is a plain text file tracked in version control. You get visibility of what's tested, what's working, and what's broken:

```
$ gtms status login

Scope: gtms/test/cases/login/ (use -r for recursive)

TEST CASE                         CREATE  AUTOMATE  EXECUTE  LAST RESULT
--------------------------------  ------  --------  -------  -----------------
tc-a3f72b10  valid-login          ✓       ✓         ✓        pass [playwright]
tc-b2c3d4e5  remember-me          ✓       ✓         ✓        pass [bats]
tc-c5d6e7f8  invalid-password     ✓       ✓         ✓        pass [playwright]
tc-d8e9f0a1  account-lockout      ✓       ✓         ✓        fail [playwright]
tc-f6a7b8c9  password-reset-link  ✓       —         —        —

Key:
  ✓ = complete  ✗ = error  ⚠ = spec or script changed  ⊘ = skipped
  ● = in progress    ○ = pending  — = not yet attempted
```

(With guidance on, GTMS also prints a dim `Next:` hint on standard error, naming the next command to run. The hint is not part of standard output.)

**What GTMS gives you:**

- **Visibility** -- `gtms status` shows your entire test landscape at a glance: what's created, what's automated, what's passing, what's failing
- **Traceability** -- every test case can trace back to a requirement; every automation script traces back to a test case; `gtms map` shows the connections
- **Coverage gap analysis** -- `gtms gaps` tells you what's missing: unautomated test cases, currently failing tests, execution errors, and test case specs or automation scripts that changed since they were linked
- **Framework independence** -- the same test case can be automated for Playwright, BATS, Pester, or any other framework; GTMS doesn't lock you in
- **AI-ready** -- point an AI agent at a requirement and get structured test cases in seconds, then automate them across any framework you already use; swap AI tools without losing your pipeline state
- **Scale** -- one tester orchestrating what used to take an army; the pipeline handles the bookkeeping so you can focus on testing

### The Automate Pipeline

**Use this when your AI agent is configured to write and execute your automated tests**

GTMS moves test cases through three stages:

```mermaid
graph LR
    A["<b>CREATE</b><br/>Write test cases<br/>(what to test)"] -->|gtms/test/cases/| B["<b>AUTOMATE</b><br/>Generate scripts<br/>(how to test)"]
    B -->|wiring + scripts| C["<b>EXECUTE</b><br/>Run tests<br/>(did it pass?)"]
    C -->|results| D["<b>STATUS</b><br/>Dashboard"]
    D --> E{"Gaps?<br/>Failures?"}
    E -->|yes| F["<b>TRIAGE</b><br/>Classify failure"]
    F -->|rework| B
    E -->|no| G["Done ✓"]
```

1. **CREATE** -- Generate test cases from requirements, user stories, bug reports, or Jira tickets. Test cases are natural-language markdown files that describe *what* needs to be tested -- preconditions, test steps, and expected outcomes. They're human-readable, AI-readable, and framework-agnostic. This is the cornerstone artifact: a clear description of intent that all automation is built from.

2. **AUTOMATE** -- Turn test cases into executable scripts. The adapter reads a test case and produces a script for your chosen framework (Playwright, BATS, Pester, etc.). Because the test case describes *what* and the automation script describes *how*, you can automate the same test case for multiple frameworks -- and always check that your automated tests maintain the intent of the original test case.

3. **EXECUTE** -- Run the automated scripts and record the results. Pass or fail, the result is tracked in the pipeline and visible in `gtms status`. For tests that can't be automated, record manual results through the prime pipeline (`gtms prime tc-xxxxxxxx --framework manual` then `gtms execute tc-xxxxxxxx --adapter manual-execute`).

Each stage is independent. You can create test cases without automating them, automate without executing, or record manual results without any automation at all. The pipeline nudges you forward but doesn't force a path.

### The Prime Pipeline

**Use this when you (or an AI agent working in your console) run the test yourself and record the result -- manual testing, exploratory checks, or agent-driven verification**

GTMS moves test cases through three stages:

```mermaid
graph LR
    A["<b>CREATE</b><br/>Write test cases<br/>(what to test)"] -->|gtms/test/cases/| B["<b>PRIME</b><br/>Stamp result forms<br/>(where the result goes)"]
    B -->|gtms/manual/records/| C["<b>EXECUTE</b><br/>Record the result<br/>(did it pass?)"]
    C -->|results| D["<b>STATUS</b><br/>Dashboard"]
    D --> E{"Fresh run<br/>needed?"}
    E -->|yes| B
    E -->|no| F["Done ✓"]
```

1. **CREATE** -- The same stage the automate pipeline starts with; the two pipelines share their test cases. A test case created here can be primed today and automated later.

2. **PRIME** -- Stamp a result template for the test case. GTMS writes `gtms/manual/records/<tc-id>--manual.result.yaml` with the identifying fields and a snapshot of the test case filled in, and the `result:` field left empty. Then you (or the agent in your console) run the test and record the outcome: `result: pass`, `result: fail`, or `result: skip`, plus any free-form notes.

3. **EXECUTE** -- Read back the filled result file, validate it, and lock in the result. From here it shows up in `gtms status` and `gtms gaps` side by side with automated results.

The prime pipeline produces no test script and no wiring record -- each pass through it records a one-time result. Re-priming stamps a fresh form (with `--force`) and re-executing records a fresh result. When you want a repeatable run instead, switch the test case to the automate pipeline; the two are siblings, not stages.

### Key terms

| Term | What it is |
|------|------------|
| **Test case** | A markdown file describing *what* to test: preconditions, steps, expected outcomes. Lives in `gtms/test/cases/`. Framework-agnostic -- it describes intent, not implementation. |
| **Artefact** (automation script) | An executable test script (e.g. a `.spec.ts` for Playwright, a `.bats` file for BATS). Generated by an adapter from a test case. "Artefact" is the contract term GTMS uses for it -- `gtms status` reports on it and the wiring record's `artefact:` field records its exact path. Lives wherever your framework expects it (`test/acceptance/` for BATS, `gtms/scripts/playwright/` for Playwright, or the adapter's configured `output-dir`). |
| **Wiring record** | A YAML file linking a test case to its automation script: `gtms/automation/wiring/<tc-id>--<framework>.wiring.yaml`. Names the script, the adapter that runs it, and the test case and script hashes GTMS uses to detect drift. Written by `gtms automate` and `gtms link`; read by `gtms execute`, which also updates the script hash when it accepts a changed script. |
| **Adapter** | A config entry (or script) that tells GTMS how to call an external tool. Each pipeline command delegates to an adapter. |
| **Framework** | A label identifying the test framework (e.g. `playwright`, `bats`). Values are lowercase identifiers -- letters, digits, and hyphens, starting with a letter or digit (`playwright`, `bats`, `pester`, `manual-v2`); GTMS rejects anything else because the label flows into filenames and directory paths. Every command that takes `--framework` applies this rule. Controls how wiring records are named and looked up. One test case can have automation for multiple frameworks. |
| **Pipeline** | The `create` -> `automate` -> `execute` flow that carries a test case from intent to a run result. `prime` is the sibling path for recording a one-time result you produce yourself. |
| **Mode** | One of GTMS's three operating patterns: Mode 1 (Manual CLI -- you run the commands), Mode 2 (Adapter-orchestrated CLI -- a configured adapter does the work), Mode 3 (Inline agent use -- an AI agent drives `gtms`). See "The three modes". |
| **Tier** | How GTMS invokes an adapter: Tier 0 built-in (GTMS runs its own code), Tier 1 command (a command string in `gtms.config`), Tier 2 script (a script file in `gtms.config`). An invocation detail -- it does not change what a command means. |
| **Result** | The test outcome -- what the test said: `pass`, `fail`, `skip`, or `error`. |
| **Status** | How far the adapter got -- the execution state: `pending`, `in-progress`, `complete`, or `error`. Status and result are separate axes: status tracks the adapter's execution, result tracks the test outcome. A test case can be `complete` (status) with a `fail` (result) -- that is not a contradiction. |
| **Prompt template** | A markdown file with `{variable}` placeholders that GTMS fills in before passing to an AI adapter. Used by `create` and `automate` to give the AI its instructions. |
| **Guide** | A markdown file containing your test case writing standards. Lives in `gtms/test/guides/`. GTMS embeds guides into every AI adapter's prompt automatically, so the AI follows your conventions. |


**What's an adapter?** An adapter is a small config entry (or script) that tells GTMS how to call your tools. If you use Playwright to run tests, the adapter says "run `npx playwright test`". If you use Claude Code to write test cases, the adapter says "use this template with this prompt to write an automation script to cover this test case". GTMS handles everything else -- creating task files, tracking results, building the dashboard. You can start without any adapter configuration (GTMS creates skeleton test case files for manual testing by default) and add adapters as your workflow matures.

**What's a framework?** A framework is the label GTMS uses for the kind of test artefact -- `playwright`, `bats`, `pester`, or the `manual` label the prime pipeline uses. The label follows the artefact through the pipeline: it names the wiring record (`<tc-id>--<framework>.wiring.yaml`), tags the result you see in `gtms status` (`pass [playwright]`), and lets one test case carry automation for several frameworks side by side. GTMS itself never runs a framework -- the adapter does that; the framework is how GTMS files and finds what the adapter produced.

**Renaming a framework called `agent`.** `agent` is a reserved framework name. `gtms status --framework agent` and `gtms map --framework agent` use the word to select the results an agent recorded on the prime path, so GTMS does not let a project use `agent` as a framework. `gtms.config` is refused as soon as it is loaded when an adapter sets `framework: agent`, or is named `agent` with no `framework:` line (which would make it take its own name as its framework). No project is migrated automatically. If you already have a framework literally named `agent`, rename it by hand everywhere the name is stored:

- the adapters in `gtms.config` -- the `framework:` line, or the adapter's own name;
- the link records under `gtms/automation/wiring/` -- the name is in both the file name (`<tc-id>--agent.wiring.yaml`) and the `framework:` field inside;
- the committed execution records under `gtms/execution/`;
- the triage records under `gtms/triage/`;
- the local results and task files, which `gtms reset` clears.

A result stored under a framework literally named `agent` is not read as an agent's result: whether a result was recorded by an agent or a person is worked out from the adapter that recorded it, never from the framework's name.

### Framework vs Adapter -- a quick analogy

A helpful way to keep these two straight:

- **Framework = the destination.** It's *what* the tests are once they exist -- Playwright specs, Pester scripts, BATS files. The artefact type.
- **Adapter = the path to the destination.** It's *how* you get there. One adapter might use Claude Code to produce Playwright tests; a different adapter might use Codex to produce the same Playwright tests. Different paths, same destination.

Two footnotes to the analogy:

- Framework applies from `automate` onward and is carried through to `execute`; `prime` uses it too (defaulting to the `manual` label). A `create` adapter produces test case specs, which are framework-agnostic -- there's no destination framework to pick yet.
- Some adapters are framework-agnostic (you pass `--framework playwright` or `--framework pester` and the same adapter handles both); others are locked to a single framework (e.g. a BATS runner that only knows how to execute BATS). The path sometimes constrains which destinations are reachable.

## The three modes

GTMS supports three modes of use. They share the same commands and the same on-disk artefacts. The difference is who fills in the files and which adapter does the work.

**What's an adapter?** An adapter is a small config entry (or script) that tells GTMS how to call your tools. If you use Playwright to run tests, the adapter says "run `npx playwright test`". If you use Claude Code to write test cases, the adapter says "use this template with this prompt to write an automation script to cover this test case". GTMS handles everything else -- creating task files, tracking results, building the dashboard. You can start without any adapter configuration (GTMS creates skeleton test case files for manual testing by default) and add adapters as your workflow matures.


With this adapter concept in mind GTMS has three modes of operation that use adapters to coordinate your testing in different ways.


- **Mode 1: Manual CLI.** A human tester runs the commands and fills in the files. No AI in the loop. GTMS uses built-in adapters to stamp and track your testing files.

- **Mode 2: Adapter-orchestrated CLI.** GTMS calls adapters that you configure in `gtms.config`. A configured adapter can drive a framework runner, call a remote service, shell out to a custom script, or invoke an AI tool that you have set up yourself. This is the mode for CI, headless runs, and team-specific orchestration.

- **Mode 3: Inline agent use.** An AI coding agent that is already operating in your repo runs `gtms` directly, fills the files GTMS stamps, and records results through built-in `agent-*` adapters.

All three modes use the same core commands: `gtms create`, `gtms prime`, `gtms automate`, `gtms execute`, and `gtms status`. 

## Two paths after create

`gtms create` stamps a test case skeleton. After that, the choice is which of two paths to take next.

**Creating a test case is a finished piece of work.** It stamps the test case spec and fills it in, and that is the whole job. Neither path below is implied by it: `gtms create` does not run `gtms prime`, `gtms automate`, or `gtms execute`, and an AI agent asked only to create a test case should report the test case ID and file path and stop there. Ask for the next step when you want it.

- **Prime path.** Use `gtms prime` to stamp a result template. You or an AI agent exercise the feature directly and fill the template with `result: pass`, `result: fail`, or `result: skip`. You then run `gtms execute` to lock in the test result. This records the result of a test you ran yourself; it produces no reusable automation script. Useful when you are recording a result from direct testing.

- **Automate path.** Use `gtms automate` to create a test script and a wiring record. The test script will be your typical automation script (e.g. a Playwright script). You or an AI agent writes the script, then you use `gtms execute` to run it. This produces a reusable script and the wiring that lets it be run again later -- by you, by another agent, or by CI. Useful when you want a repeatable test that lives in the repo.

The two paths are siblings, not stages. The same test case can be primed now and automated later.

If you ask an agent to carry on testing without saying which path you mean, it should explain both options in a sentence each and ask you to pick, rather than choosing for you. Neither path is the default: prime is not implied by being described first, and automate is not implied by the project already having a test framework configured.

Asking once is enough, though. A request that already names the outcome -- "create and automate a test case", or "create a test case, run it manually, and record the result" -- authorises that path, and the agent should get on with it without a second confirmation.

## Install and verify

Install GTMS through one of the shipped channels:

- From source with Go:

```sh
go install github.com/aitestmanagement/gtms-cli/cmd/gtms@latest
```

- Or download a release binary from the project's GitHub Releases page and put it on your path.

After installation, confirm the binary is available:

```sh
gtms version
```

Run GTMS commands from inside a git-initialised project. `gtms init` will warn if you are not at the git root.

## Initialise the project

From your project root, scaffold the GTMS layout:

```sh
gtms init
```

`gtms init` accepts `--preset <name>` to pick a workflow preset (`manual`, `bats`, or `playwright`). Plain `gtms init` in an empty repository scaffolds the `manual` default preset; in an already-initialised project it changes nothing. When GTMS can determine the project's preset, it names the preset and the command that refreshes the project (`gtms init --force`); when it cannot, it prints the reason and how to recover. Use `--presets` to list the presets without scaffolding. The preset selector on `init` controls which scaffold files get copied into your repo; it is distinct from the `--adapter` flag on the action commands, which selects the adapter to run at the time of invocation.

Setup is mode-agnostic. Scaffolding the project does not commit you to Mode 1, Mode 2, or Mode 3. You choose your mode at the point you run an action command.

## Choosing a mode

You do not have to pick once and stick with it. A project can use more than one mode.

- If an AI coding agent is already running in your repo and will issue the commands, follow Mode 3 below.
- If you are testing by hand and want to record results yourself, follow Mode 1.
- If you want GTMS to dispatch a configured adapter (a CI runner, a custom script, a remote service, a team AI tool), follow Mode 2.

The guide walks the Mode 1 prime path next because it is the shortest end-to-end demonstration of the create, prime, execute, status flow.


## Your first walkthrough: Mode 1 prime path - Command Line Manual testing with GTMS

Three commands to get started. That's all it takes.

```bash
gtms init
gtms create my-feature 
gtms status
```

**What this does:**

1. `gtms init` created the nested pipeline directory at `gtms/` (with `test/cases/`, `automation/`, `execution/`, `tasks/`, and a `.gtms-root` sentinel file inside it) plus a `gtms.config` file at the repo root. Your git managed project is now GTMS-enabled -- the GTMS-owned footprint at your repo root is `gtms/`, `gtms.config`, and `.gtms/` (the last gitignored), plus a `.vscode/` folder for editor support and a few `.gitignore` entries GTMS manages for you.

2. `gtms create` generated a test case skeleton file in `gtms/test/cases/my-feature/`. The skeleton adapter writes a markdown file with YAML frontmatter -- a three-line format header (`gtms_schema: "test-case/v2"`, `type: Test Case Spec`, and `test_type`, the test category), then `test_case_id`, `title`, `requirement` (filled when `--reference` is passed), `priority`, and `created` -- followed by a seven-section body -- Test Objective, Preconditions, Test Data, Test Steps, Expected Final Outcome, Postconditions, Notes -- using "Expected observation:" wording for each step. You fill in the details yourself. (Configure an AI adapter later and GTMS will generate the content for you.) The accompanying authoring reference lives at `gtms/test/guides/gtms-test-case-authoring-guide.md`.

By default, `gtms init` configures `gtms create` to use the built-in `manual-create` adapter -- it runs as Go code inside the GTMS binary and stamps from the template at `gtms/test/templates/manual-testcase.template.md`. Edit that template to customise the test case shape. A script-tier alternative ships alongside at `gtms/adapters/manual-create-script.sh` as an opt-in customisation surface for adapter behaviour. On Windows, adapter scripts run through Git Bash (which provides `sh`).

3. `gtms status` showed your testing landscape -- test cases exist, nothing automated yet, nothing executed yet. The gaps are visible, like `git status` showing untracked files.

No framework needed, no adapter config needed, no AI setup needed. You're tracking your testing from the first command. The dashboard nudges you forward. Automate what you can, execute what you've automated, triage what fails.

After each command, GTMS shows guidance hints suggesting what to do next. These hints are especially helpful when you're learning the workflow. You can disable them later with `gtms init --guidance-off`.

### Recording your first result

The create step stamped an empty test case; the prime path is how you record a result against it. The create output names the new test case's `tc-XXXXXXXX` ID (it is also the filename prefix under `gtms/test/cases/my-feature/`). Three more commands complete the loop:

```bash
gtms prime tc-xxxxxxxx
# run the test yourself and enter the outcome in the stamped file, then:
gtms execute tc-xxxxxxxx
gtms status tc-xxxxxxxx
```

**What this does:**

1. `gtms prime` stamps a result template at `gtms/manual/records/tc-xxxxxxxx--manual.result.yaml`. GTMS fills in the identifying fields and a snapshot of the test case; the `result:` field is left empty for you.

2. You run the test yourself -- by hand, against whatever you are testing -- then enter the outcome in the stamped file as `result: pass`, `result: fail`, or `result: skip`, plus any free-form notes. If you edit in VSCode, the scaffolded schema mapping and snippets fill in the boilerplate (see "VSCode editor support" in the Mode 1 section).

3. `gtms execute` reads the filled file, validates it, and records the result in the pipeline. The result is not on record until this step: until then `gtms status` shows what you typed and marks it `not recorded`.

4. `gtms status tc-xxxxxxxx` shows the recorded result; bare `gtms status` rolls it into the folder summary.

Every command runs bare because the manual preset scaffolded the `manual-*` adapters as the defaults. GTMS stamps the files; you fill them in -- that is the whole Mode 1 contract. For the full Mode 1 walkthrough, including the automate path, see the Mode 1 section.

### The demo

If you want to see the full pipeline in action with pre-configured adapters and sample data:

```bash
gtms init --demo
```

This seeds a sample requirement, demo adapters, and step-by-step guidance. Follow the printed hints to run the full create -> automate -> execute pipeline against the sample; the dashboard fills in as you go.


## Your Second Walkthrough: Mode 2 automate path - AI CLI/API with GTMS Command Line

In Mode 2 you configure an AI CLI (a `claude` or `gemini` command line, or any tool you can invoke from a shell) as an adapter in `gtms.config`, and GTMS calls it for you. Where Mode 3's inline agent runs `gtms` itself, Mode 2 reverses the direction: you run `gtms`, and GTMS dispatches the AI.

With an AI adapter registered for `create` and `automate` and a framework runner for `execute` (the Mode 2 section shows the exact `gtms.config` for this setup), the whole automate path is four commands:

```sh
gtms create <folder> <name>
gtms automate <tc-id> --framework bats
gtms execute <tc-id>
gtms status <tc-id>
```

Create dispatches the AI adapter, which writes the test case content -- GTMS allocates the `tc-XXXXXXXX` ID and validates what comes back. Automate dispatches the AI again to produce a BATS script, and GTMS writes a wiring record linking the script to the test case. Execute runs bare: the wiring record names the framework runner (`bats-runner` here), so GTMS runs the script and records the outcome. Status shows the result.

No flags name an adapter anywhere -- `defaults.create` and `defaults.automate` point at your AI adapter, and the wiring record routes execute. That hands-off quality is why Mode 2 is the mode for CI and scripted runs. You control what the AI is told through your prompt template and the guides folder (see Templates and Guides).

For the configuration shape, resolver precedence, and the adapter contract, continue to the Mode 2 section.

## Your Third Walkthrough: Mode 3 prime path - AI Client Terminal Calling GTMS

You create a test case then the prime path stamps a test result record. Use it when an inline agent can exercise the feature directly and report the results.

GTMS ships a starter skill for this path, `gtms/skills/gtms-tests-prime/`. Copy that folder into your agent's own skills folder, then give the agent a folder or test case IDs and a run name. The skill has the agent run the commands below.

Create the test case. GTMS stamps an empty skeleton with an allocated `tc-XXXXXXXX` identifier. The agent fills in the spec.

```sh
gtms create <folder> <name> --adapter agent-create
```

Prime a result template, under the run name the agent was given. GTMS writes the template to `gtms/manual/records/<tc-id>--manual.result.yaml`. The agent exercises the feature and edits that file in place: it sets `result: pass`, `result: fail`, or `result: skip` and leaves the lines GTMS wrote as they are.

```sh
gtms prime <tc-id> --adapter agent-prime --run <name>
```

Execute, under the same run name and with the agent's own name. GTMS reads the filled result template and records the test result. A result is not on record until this step; until then `gtms status` marks it `not recorded`.

```sh
gtms execute <tc-id> --adapter agent-execute --run <name> --executed-by "<agent-name>"
```

Check the result. `--run` reads the committed records, so anyone with the repository can run the same command.

```sh
gtms status <tc-id> --run <name>
```

Example output (run `sprint-12`, recorded by an agent that gave the name `claude-opus-5-5`):

```text
tc-a1b2c3d4  pay-by-card: Pay by card
─────────────────────────────────────
Showing results recorded under run 'sprint-12'.
CREATE:     ✓ (REQ-42, 2026-12-15)
AUTOMATE:   agent (Agent testing (recorded))
EXECUTE:    ✓ (Pass, 2026-12-15 18:00 UTC [agent], run sprint-12)
  Run by: claude-opus-5-5
  Step 1: Pay with a valid card [pass]
    Order confirmation page shown.
  Evidence: gtms/execution/task-a0f30d29--tc-a1b2c3d4.manual-result.yaml
```

`[agent]` says the agent's adapter recorded the result, and `Run by:` is the name given at execute. A result a person records with the `manual-*` adapters reads `[manual]`, a script's reads `[<framework>]`, and an imported one `[<framework>, imported]`. See "How each test was run" under `gtms status`.

For the full Mode 3 walkthrough, including the automate path and the relationship between `agent-*` and `manual-*` adapter names, continue to the Mode 3 section.


## Guide Structure

- **Mode 3: Inline Agent Use.** Both Mode 3 paths in full, plus the adapter naming explanation.
- **Mode 2: Adapter-Orchestrated CLI.** Configured adapters, resolver precedence, and where to read more in `reference/adapter-guide.md`.
- **Mode 1: Manual CLI.** The same lifecycle without AI in the loop.
- **Visibility: Status, Gaps, Map.** Reading the dashboard and the coverage view.
- **Files And Configuration.** On-disk layout, file formats, and the `gtms.config` shape.
- **Templates and Guides.** Editing the shape of stamped artefacts, switching to script adapters, and teaching AI adapters your conventions.
- **Command Reference.** Per-command summary for the first-release surface.
- **Troubleshooting.** Recovery patterns when the dashboard surprises you.
- **Appendix: Where To Go Next.** Pointers to deeper documents.


The modes are ordered top-down by layer rather than numerically. Mode 3 leads because most readers actually arrive there already (inside an AI agent like Claude Code). Mode 2 is the layer beneath: the CLI invoking AI through configured adapters -- the most advanced of the three and, once configured, the most hands-off (ideal for CI, fleets, and scripted runs). Mode 1 is the foundation, CLI only with no AI in the loop.

## Mode 3: Inline Agent Use

Mode 3 is the path where an AI coding agent already operating in your repo runs `gtms` directly and fills the files GTMS stamps. This section walks both Mode 3 paths in turn -- the prime path first, then the automate path.

### What "inline" means

Mode 3 assumes that an AI coding agent is already present and operating in the same codebase you're working in. Unlike Mode 2, GTMS does not call the agent -- the agent calls GTMS. The agent runs `gtms create`, `gtms prime`, `gtms automate`, `gtms execute`, and `gtms status` itself, reads the files GTMS stamps, and fills them with the content GTMS expects.

The filesystem is the handoff. GTMS stamps skeletons; the agent fills them in; GTMS reads them back. Nothing else is shared between GTMS and the agent.

### Creating the test case

The first step in both the "prime" and "automate" paths is the agent executing the `gtms create` command. This stamps a markdown test case file with a unique test case ID.

GTMS owns the identifier and the skeleton file. It generates a `tc-XXXXXXXX` ID, writes it into both the spec's filename and its YAML frontmatter, and stamps an empty skeleton under `<folder>` for the agent to fill. The agent must not generate or rename the ID.

The agent then fills in the spec body -- title, requirement reference, type, priority, preconditions, steps, expected results, and any other fields the project's spec template asks for. Filling the spec is content work, not GTMS work: GTMS hands the agent an envelope, the agent writes inside it.

Before they act, `prime`, `automate`, and `execute` work out which test case spec owns the ID you named. Ownership comes from the `test_case_id` in a test case spec's frontmatter, not from its filename. If two test case specs anywhere in the project declare the same ID, or one that might declare it cannot be read or carries no usable `test_case_id`, the command stops and names what it found rather than picking one. Bulk runs over a folder make the same decision for every test case in scope before the first one is touched.

#### Where an unqualified create request stops

When the request is just "use GTMS to create a test case", the whole job is these three things:

```sh
gtms create <folder> <name> --adapter agent-create
# Fill in the stamped test case spec.
# Report the allocated test case ID and file path, then stop.
```

The agent does not go on to run `gtms prime`, `gtms automate`, or `gtms execute`. Those are separate requests. Running them unasked creates records the user did not ask for, and on the prime path it can mean exercising the application itself -- so the cost of guessing wrong is real, not just tidiness.

The rule is about what was asked, not about being cautious. When the request already names a broader outcome -- "create and automate a test case", "create a test case, run it manually, and record the result" -- that authorises the path it names, and the agent should carry it out without stopping to confirm something it has already been told.

Both Mode 3 paths -- prime and automate -- start from this point, and both are continuations the user chooses. If the user asks to keep going without saying which, explain the two in a sentence each and ask which they want:

```text
Created and populated test case tc-XXXXXXXX.

Would you like to continue with:

1. Prime -- exercise it now and record a result, without creating a reusable
   automation script.
2. Automate -- create a reusable test script that can be rerun later or in CI.
```

- **Prime path - create test cases WITHOUT test automation scripts** Where you want to run and record a test result from manual testing. Or where you want an AI agent to run a computer use scenario and then the agent records the test result. The agent exercises the feature, then fills in a result template with `result: pass`, `result: fail`, or `result: skip`. No reusable script is produced and no wiring record (linking a test case to a script) is created. Use this when you or an AI agent need to enter the test result (not when you need to capture the results of executing a deterministic repeatable script).
- **Automate path - create test cases WITH test automation scripts** Produce a reusable test script and a wiring record so the test can be rerun. In this scenario GTMS will be used to create both the test case file (which the agent then fills in) and the automation script file (which the agent then fills in too). GTMS will also create the wiring file that links the test case to the script. Use this when you have an automated script that runs deterministically and produces a test result.

A single test case can take both paths over its lifetime. Prime it now to capture a test result without a script, then automate it later when the behaviour stabilises and you write a script.

This section walks the prime path. For the automate path, see "Automate path" below.

### `agent-*` and `manual-*` adapter names

Each Mode 3 action command has a built-in adapter under an `agent-*` name: `agent-create`, `agent-prime`, `agent-automate`, and `agent-execute`. Each also has a matching `manual-*` name used by Mode 1: `manual-create`, `manual-prime`, `manual-automate`, and `manual-execute`.

Both names in a pair route to the same implementation today, but for create and prime each adapter reads its own template file (day-one content is identical; edit one and the paths diverge). They are not aliases. The two-name surface is intentional so the two names can be wired to different behaviour later without breaking either intent. Use the `agent-*` name when an AI agent is operating the command; use the `manual-*` name when a human is running `gtms.exe` from the command line. 

An AI agent using Mode 3 should use the explicit `--adapter agent-*` flags (e.g. `--adapter agent-create`). There is no automatic defaulting to `agent-*` based on which agent is active; the agent should declare its adapter intent by using the flag. One exception: on the automate path, run `gtms execute` bare -- `--adapter agent-execute` selects the prime path and reads the primed result file instead of running the wired script.

The four prime-path execute adapters -- `agent-execute`, `manual-execute`, and their script variants `agent-execute-script` and `manual-execute-script` -- always record a manual result and always run synchronously. Run them with no `--framework`, or with `--framework manual`. Any other framework is refused before anything runs. See "The manual execute adapters" under `gtms execute` in the Command Reference.

### Prime path

The prime path lets you record a test result. It is the shortest path from a fresh test case to a recorded result. The prime path usually consists of the following sequence of commands.

```sh
gtms create
gtms prime
gtms execute
gtms status
```

The following sections cover each of these commands in more detail.


#### Step 1: Create the test case

```sh
gtms create <folder> <name> --adapter agent-create
```

GTMS stamps an empty test case skeleton file under `<folder>` and allocates a `tc-XXXXXXXX` identifier. The agent does not generate the ID; GTMS owns it and writes it into the test case's frontmatter and filename.

The agent then fills the test case body: title, requirement reference, type, priority, preconditions, steps, expected results, and any other fields the project's test case template asks for. The agent must leave `test_case_id` alone -- that field is what makes the file findable. `prime` and `execute` resolve the ID through it, and they stop rather than guess if it is missing, unreadable, or shared with another spec.

#### Step 2: Prime a result template

```sh
gtms prime <tc-id> --adapter agent-prime --run <name>
```

GTMS stamps a result template at `gtms/manual/records/<tc-id>--manual.result.yaml`. The template is the recording envelope: it carries identifying fields (including the `test_case_hash`, which lets GTMS tell when the test case spec has changed since: at execute, and later, once the result is recorded), a snapshot of the test case, and an empty `result:` field for the agent to fill.

`--run <name>` names the run the result belongs to. The agent is given the run name and does not invent one. The same name goes on `gtms prime` and on `gtms execute`, and it is what lets someone else read the results back with `gtms status --run <name>` (see "The run label (`--run`)" below).

The agent now exercises the feature directly, independently of GTMS. In Mode 3 this usually means doing the same thing a tester would do, with the agent's own tools: navigating to a page, sending a request, running a script, reading state, comparing outputs. The agent uses whatever it can drive in the current session, then decides what the test result should be.

After exercising the feature, the agent edits the stamped file in place. It changes the `result:` line:

```yaml
result: pass
```

or `result: fail`, or `result: skip`. It may also add steps and notes in the fields the template offers; a step entry needs `step`, `name` and `status`. It leaves every other line as it is. An agent that writes the whole file again drops lines GTMS wrote for itself, such as the hash and the `run:` line.

#### Step 3: Execute

```sh
gtms execute <tc-id> --adapter agent-execute --run <name> --executed-by "<agent-name>"
```

`--executed-by` gives the name recorded for the result. GTMS works the name out in this order: the `--executed-by` flag, then the `GTMS_EXECUTED_BY` environment variable, then the Git user name of the checkout. An agent that passes neither of the first two is recorded under the person's Git name. A team that does not want personal names in committed files sets `GTMS_EXECUTED_BY`.

`agent-execute` reads the filled result template, validates it, and records the result. It bypasses the wiring lookup that the automate path depends on. The explicit flag matters on projects whose default execute adapter is not a prime-path adapter (the bats and playwright presets); under the manual preset, `defaults.execute: manual-execute` means bare `gtms execute <tc-id>` records from the primed file too. On the automate path, bare `gtms execute <tc-id>` lets the wiring record name the adapter.

The execute step is where the test result becomes durable. A result typed into the template is not on record until `gtms execute` has recorded it; until then `gtms status` marks it `not recorded`. A handoff result is written to `.gtms/results/*.handoff.yaml` (gitignored local state) and the visible result moves into the pipeline.

#### Step 4: Check the result

```sh
gtms status <tc-id> --run <name>
```

`gtms status <tc-id> --run <name>` shows the result recorded under the run, with an `[agent]` label and a `Run by:` line carrying the recorded name. Plain `gtms status <tc-id>` shows the test case's latest result, and bare `gtms status` rolls it into the folder summary alongside every other test case in the project pipeline.

#### A folder of test cases

The agent does each test case of the folder in turn -- prime, exercise, fill, execute -- all under the one run name. `gtms status <folder> --run <name>` then shows which test cases have a result under the run. The `gtms-tests-prime` starter skill (`gtms/skills/gtms-tests-prime/`) carries the detail, including how to carry on with a folder that was started. Copy it into the agent's own skills folder and give the agent the folder and the run name.

### What the prime path does not produce

The prime path does not write a reusable test script. It does not write a wiring record (a wiring record links the test case to the automated script). If you re-prime (with `--force` -- prime refuses to overwrite an existing result file) and re-execute the same test case, you are recording a fresh test result (not replaying an automated run). Re-priming with `--force` replaces only the live result file: a result you already recorded keeps its steps and notes in its copy under `gtms/execution/`.

This is intentional. The prime path is for the situations where YOU or an AI agent need to enter the test result. For example, exploratory feature checks, ad-hoc verification, agent-driven sanity passes, anything where you want a result recorded but do not yet have or want a repeatable script.

### The run label (`--run`)

`gtms execute` and `gtms prime` take an optional `--run <name>` flag. It names the run a result belongs to -- for example the change a result was recorded for, or the CI run it came from. GTMS records the name on the result's records and passes it to the adapter as `{run}` / `GTMS_RUN`; it never chooses an adapter or a framework, and GTMS does not route on it. (`gtms automate` has no `--run`.)

A run name is 1 to 64 characters of lower-case letters, digits, dot, hyphen and underscore, and must start with a letter or a digit (for example `pr-481`, `2026-11-29`, `ci.12345`). An invalid name is refused before anything is written.

On `gtms prime --run <name>`, GTMS writes a `run:` line into the stamped result file, in the `# -- GTMS contract (do not edit)` block; in a file stamped from the shipped template it comes directly after `framework:`. (Files stamped by an older GTMS carry the line at the end of the file instead; GTMS reads those exactly as before and never moves the line.) Keeping the line inside the contract block means an agent or tool that rewrites the file but keeps that block keeps the run, and steps added at the end of the file no longer land after the `run:` line. On `gtms execute`, the `run:` line in that file is the run the result belongs to, and a `--run` you pass must agree with it or be left off:

| Primed with | Executed with | Result |
|---|---|---|
| `--run a` | no `--run` | recorded under `a` |
| `--run a` | `--run a` | recorded under `a` |
| `--run a` | `--run b` | refused -- the message names the file and three ways out (below) |
| no `--run` | `--run b` | recorded under `b`; the result file is not changed |
| no `--run` | no `--run` | no run name, as before |

When the file says `a` and you want `b`, you have three ways out: leave `--run` off to record it under `a`; edit the `run:` line in the result file to `b` yourself; or re-run with `--reassign-run`, which has GTMS change that one line for you. In a bulk execute, `--run b --reassign-run` moves every primed result to `b` and reports each file it changed; without the switch, results primed for another run are reported as "not run" and the rest still execute.

In a bulk execute, `--run X` also decides which earlier passes count as already passing: a test case is skipped only when its latest result under run `X` is a pass. A pass under another run, or with no run name, does not count, so the first bulk execute under a new name runs everything. With no `--run`, skipping is unchanged.

GTMS records the run name in four places: the task file, the handoff, the committed execution record under `gtms/execution/`, and, for a primed result, the manual result file. `gtms status <tc-id>` shows it on the EXECUTE line, and `--json` carries it as `run` on the `frameworks[]` entry (see `gtms status` in the Command Reference).

GTMS reads the `run:` line when execute runs. So an edit you make to the result file between prime and execute counts.

If a result file loses its `run:` line (an agent or tool rewrote the file and dropped the line), `gtms execute` with no `--run` does not quietly record the result under no run. When GTMS can see that the test case's latest completed prime was under a run -- from the prime task file under `gtms/tasks/complete/` on this machine -- it refuses before writing anything and names the run: pass `--run <that name>` to record it under that run. (`gtms prime` writing the line inside the contract block, above, makes this loss far less likely in the first place.) Where GTMS has no such prime task file -- a fresh clone that does not carry task files, or one removed by hand -- it cannot know, and records under no run as before. A `gtms reset` leaves prime task files in place, so the refusal still applies after a reset. In a bulk execute such a test case is counted `not run` (non-zero exit, does not trip `--fail-fast`) and named at the end with the `--run` to give.

Three combinations are refused before anything is written:

- **`gtms prime --update-hash --run <name>`.** `--update-hash` changes only the hash. Prime a fresh result file with `--run` instead.
- **`--reassign-run` without `--run`.** Name the run to move the result to.
- **`--reassign-run` on an automated (wired) test case.** There is no primed result file to change.

`gtms prime --force` with no `--run` is not refused, but it writes a fresh file with no run name. The old name is not carried over, so pass `--run` again if you want to keep it.

In a bulk execute, a test case refused for a run mismatch counts as `not run`, not as an error. The exit code is non-zero, and `--fail-fast` does not stop on it. The summary lists the refused test cases and says how to move them:

```text
$ gtms execute checkout --adapter manual-execute --run b --fail-fast
Processing 3 test cases in gtms/test/cases/checkout/...
  ⚠ tc-0c69e7f6      not run: primed for run "a", not "b"  (1/3)
  ⚠ tc-9b6ac152      not run: primed for run "a", not "b"  (2/3)
  ✓ tc-b2971eae      pass       (3/3)

  2 test case(s) were primed for a different run and not run under "b":
    tc-0c69e7f6
    tc-9b6ac152
  Re-run with --reassign-run to move them to this run, or execute them without --run.

  1 passed, 0 skipped, 2 not run, 0 failed, 0 errored

  Key: ✓ = passed  ✗ = failed/error  ⊘ = skipped  ⚠ = warning
```

With `--reassign-run --fail-fast`, a real failure or error still stops the run. Result files after that point are not changed. Files GTMS already moved stay moved.

To read one run's results back later, use `gtms status --run <name>` (see "Reading a previous run (`--run`)" under `gtms status`). To line two runs up against each other, use `gtms compare`.

### The environment (`--env`)

`gtms prime` and `gtms execute` take an optional `--env <name>` flag. It names the environment a result was recorded against, for example `staging` or `prod`. GTMS records the name and passes it to the adapter; it never chooses an adapter or a framework by it.

On the prime path the environment belongs to the prepared result file, as the run name does. You choose it at prime, the file carries it, and `gtms execute` records it:

```sh
gtms prime tc-a1b2c3d4 --run nightly --env staging
# carry out the steps, then set result: in the stamped file
gtms execute tc-a1b2c3d4 --adapter manual-execute --run nightly
```

`gtms prime --env` writes an `environment:` line into the contract block of the stamped file, after `run:`, or after `framework:` when the file has no `run:` line:

```yaml
# -- GTMS contract (do not edit) ------------------------------------------
test_case_id: tc-a1b2c3d4
test_case_hash: 6986a518cb0fce75
framework: manual
run: "nightly"
environment: "staging"
```

GTMS writes the line; you do not edit it. The name goes into files you commit, so it must not hold a secret.

`gtms execute` takes the environment from the file, so it needs no `--env`. A `--env` you do pass must agree with the file:

| Primed with | Executed with | Result |
|---|---|---|
| `--env staging` | no `--env` | recorded under `staging` |
| `--env staging` | `--env staging` | recorded under `staging` |
| `--env staging` | `--env prod` | refused before anything is written |
| no `--env` | `--env prod` | recorded under `prod` |
| no `--env` | no `--env` | no environment |

The refusal names both values and the file:

```text
$ gtms execute tc-a1b2c3d4 --adapter manual-execute --run nightly --env prod
✗ tc-a1b2c3d4 was primed for environment "staging", but --env "prod" was given.
    Leave --env off to record it under "staging", or prime again with --force --env prod. (The environment is set in the contract block of gtms/manual/records/tc-a1b2c3d4--manual.result.yaml.)
```

In a folder run, a test case primed for another environment is not run. The others are, and the exit code is not zero:

```text
$ gtms execute checkout --adapter manual-execute --env prod
Processing 3 test cases in gtms/test/cases/checkout/...
  ⚠ tc-a1b2c3d4      not run: primed for environment "staging", not "prod"  (1/3)
  ⚠ tc-b2c3d4e5      not run: primed for environment "staging", not "prod"  (2/3)
  ✓ tc-c3d4e5f6      pass       (3/3)

  2 test case(s) were primed for a different environment and not run under "prod":
    tc-a1b2c3d4
    tc-b2c3d4e5
  Execute them without --env to record each under the environment it was primed for.

  1 passed, 0 skipped, 2 not run, 0 failed, 0 errored

  Key: ✓ = passed  ✗ = failed/error  ⊘ = skipped  ⚠ = warning
```

To record the same test case against a second environment, prime it again. `--force` replaces the live result file; the first result keeps its own record and its copy under `gtms/execution/`:

```sh
gtms prime tc-a1b2c3d4 --run nightly-prod --env prod --force
# carry out the steps against production, then set result: in the stamped file
gtms execute tc-a1b2c3d4 --adapter manual-execute --run nightly-prod
```

Each result can be read back by its run. The first one still says `staging`:

```text
$ gtms status tc-a1b2c3d4 --run nightly
tc-a1b2c3d4  pay-by-card: Pay by card
─────────────────────────────────────
Showing results recorded under run 'nightly'.
CREATE:     ✓ (REQ-42, 2026-12-12)
AUTOMATE:   manual (Manual testing (recorded))
EXECUTE:    ✓ (Pass, 2026-12-15 17:38 UTC [manual], run nightly, env staging)
  Run by: Priya Tester
  Evidence: gtms/execution/task-0a9a40d0--tc-a1b2c3d4.manual-result.yaml
```

`--env` and `--run` are different things. A run is a name shared by a set of results, used to read them back and compare them. An environment is a fact about one result. A run does not have an environment; each result in it does.

The `environment:` line is treated differently from the `run:` line in two ways:

- **A removed line is not refused.** If the result file loses its `environment:` line, `gtms execute` records the result with no environment, or under the `--env` you pass.
- **A value that is not text is refused.** A list, a map, a number, `true` or `false` stops `gtms execute` before anything is written, with a message that names the file. Put a name that reads as one of these in quotes.

Two combinations are refused at prime: `--env` with `--update-hash`, and `--env` with a prime adapter that runs in the background.

GTMS writes the environment to the committed execution record under `gtms/execution/`, so it survives `gtms reset` and a fresh clone. `gtms status <tc-id>` shows it on the EXECUTE line, after the run. The folder table, the folder summary and `gtms map` do not show it. `--json` carries it as `environment` on the `frameworks[]` entry in `gtms status` and `gtms map`.

### Recording when a test ran (`--executed-at`) and loading past results

GTMS keeps two times for an execute result, and keeps them apart:

- **when the test ran** -- shown as `last_executed_here` in `status`/`map` JSON and as the timestamp on the `EXECUTE:` line;
- **when GTMS recorded the result** -- always GTMS's own time. An execute adapter cannot set it (what it writes in `completed` is replaced); this makes the recorded time trustworthy evidence.

For a live run the two are the same and nothing changes. To load a past result -- for example a nightly run from two days ago -- pass `gtms execute ... --executed-at <time>`. The time is a full RFC3339 time with a zone (`Z` or an offset), stored in UTC; a past time is fine, and a time more than 5 minutes in the future is refused. GTMS records that as the time the test ran, keeps its own recorded time separately, and the two then differ:

```
gtms execute tc-a1b2c3d4 --run e2e-2026-11-26 --executed-at 2026-11-26T17:07:00Z
```

Every "latest result" choice -- `status`, `map`, `gaps`, triage, and the bulk already-passing skip -- then follows the time the test **ran**, as an instant, so loading nights out of order still leaves the night that ran latest as the current result. When a result's two times differ, `gtms status <tc-id>` shows the time it ran followed by `loaded <recorded-time> UTC`, and `status`/`map` JSON add `last_recorded_here`; the folder table, `gtms map` on screen and `gtms gaps` show only the time it ran. A Tier 2 adapter can instead write its own `executed_at` per test (its value wins over the flag) -- see the adapter guide. `gtms prime` has no `--executed-at`.

When two results compete to be the latest, GTMS orders them by:

1. the time the test ran;
2. then the time GTMS recorded the result;
3. then the outcome: a result that did not pass outranks a pass;
4. then the task ID: the greater one wins.

File modification time plays no part. GTMS stores times to whole seconds. So two results with the same outcome tie on the first three when they ran in the same second and were recorded in the same second -- two live runs back to back, for example. Which one is shown is fixed, but it does not follow the order they were recorded in. In a script that runs the same test case twice in a row, leave at least one second between the runs.

GTMS ignores a stored time it cannot trust. That means a value that is not a time, or an `executed_at` more than 5 minutes later than the recorded time beside it (a hand-edited file, for example). A result with such a time is never chosen as the latest, and it never makes a test case already passing. If that result did not pass, it still stops the bulk skip, so the test case runs again.

An error GTMS records itself carries no supplied time. These are the errors from an invalid, unreadable or unfinished result file, or from a bad `executed_at`. The time such a result ran is the time GTMS recorded it. So a failed import shows as the latest result, and it cannot hide behind an older pass.

A manual result takes its outcome from the manual result file. Among the execution records with that same outcome, the one whose test ran latest supplies the times and the run name shown. Records with a different outcome are not considered. To load history out of order, use a wired framework, which follows the "latest" rule in full.

### Importing results from a JUnit XML file

`gtms import` records results that already exist: from a pipeline that ran the tests somewhere else, or from an agent that decided a result for each test case. It runs no test. It reads a JUnit XML file and records one result for each linked test case, under the run and the framework you name.

GTMS writes the same three kinds of record for an imported result as for an executed one, under the adapter name `import-junit`. So `gtms status`, `gtms gaps`, `gtms map`, `gtms compare` and `gtms triage` read it with no extra step. An imported result leaves out what the import does not know, such as the git commit and who ran the test; `gtms import` in the Command Reference lists what is left out.

The steps below record results under a framework called `pytest`. Use your own framework name.

**Step 1: link the test cases under the framework.** GTMS records an imported result only for a test case that has a wiring record for that framework. `--artefact` names the test file:

```sh
gtms link tc-65fd953e --framework pytest --artefact tests/tc-65fd953e.sh
```

`gtms link` needs an execute adapter configured for the framework in `gtms.config`, even when you never run that adapter. Without one, `gtms link` refuses and writes no wiring record:

```text
$ gtms link tc-65fd953e --framework pytest --artefact tests/tc-65fd953e.sh
✗ no execute adapter configured for framework "pytest" -- add one in gtms.config under adapters.execute with `framework: pytest` (configured: agent-execute-script(framework=manual), manual-execute-script(framework=manual))
    Configure a compatible execute adapter in gtms.config (adapters.execute with a matching framework), or correct the link's --framework/--artefact.
```

The smallest entry that satisfies it is an adapter under `adapters` -> `execute` with a mode, the framework and a command:

```yaml
adapters:
  execute:
    pytest-results:
      mode: sync
      framework: pytest
      command: "echo results for pytest are imported, not run here"
```

Add it beside the execute adapters already in the file, then run `gtms link` again for each test case.

**Step 2: put the test case ID in each test.** The usual way is one property on each test. Name that property under `import.id-property` in `gtms.config`, so GTMS reads the ID from that property and ignores the test's other properties:

```xml
<testcase classname="checkout" name="test_empty_basket">
  <properties>
    <property name="gtms" value="tc-69449006"/>
  </properties>
  <failure message="expected 0 items, got 1">assert basket.count == 0</failure>
</testcase>
```

```yaml
import:
  id-property:
    pytest: gtms
```

**Step 3: import the file.** Name the framework and the run:

```text
$ gtms import results.xml --framework pytest --run nightly-2026-12-03
Recorded 3 result(s) under run "nightly-2026-12-03", framework "pytest": 1 passed, 1 failed, 0 errored, 1 skipped.
Recorded nothing for:
  tc-79c466d9: not linked under pytest
Tests with no test case ID: 1
Results dated at the import: 0
```

GTMS holds the file to two size limits. The bytes outside its `<system-out>` and `<system-err>` elements must be within 10 MiB. The whole file must be within 100 MiB. Console output does not count towards the first limit, so a file that is large only because of console output imports as it comes from the runner, and you do not need to strip it. `gtms import` in the Command Reference has the full rules.

**Step 4: read the summary.** It always has three lines: the first line, `Tests with no test case ID` and `Results dated at the import`. Two more parts appear only when they have something to say: the `Recorded nothing for:` list, and the line about suite timestamps with no zone.

- **The first line** counts the results GTMS recorded, by result.
- **`Recorded nothing for:`** appears only when a test case in the target got no result. It lists each one, with the reason: `not in the file`, or `not linked under <framework>`. Link those test cases and import again if you want them recorded.
- **`Tests with no test case ID`** counts the tests in the file that GTMS could not match to a test case.
- **`Results dated at the import`** counts the results that had no time of their own, from `--executed-at` or from a suite timestamp.
- **`Suite timestamps with no zone read as <zone>`** appears only when a suite `timestamp` had no time zone and `import.timezone` supplied one; it names the zone and counts those results. See "Suite timestamps with no time zone" below.

The exit code is 0 whenever the file is imported, even when the results in it are fails. Read the summary or the run, not the exit code, to learn how the tests did.

**Suite timestamps with no time zone.** A JUnit `<testsuite>` may carry a `timestamp` with no time zone, such as `2026-12-02T17:47:58`; some common writers (for example one widely used .NET JUnit logger, which logs UTC with no zone) do. GTMS cannot tell which zone such a time is in, so you name it once for the project with `import.timezone` in `gtms.config`:

```yaml
import:
  timezone: Europe/London   # an exact IANA zone name, or UTC
```

GTMS then reads a zone-less suite timestamp as a local time in that zone and stores a UTC instant, applying daylight saving by the timestamp's date. With `import.timezone: UTC`, `2026-12-02T17:47:58` stays `2026-12-02 17:47:58Z`.

Without the setting (and without `--executed-at`), an import that would record a result from a zone-less suite timestamp is **refused before anything is written**, naming the timestamp and both ways out. `--executed-at` wins over every suite timestamp, so with it no zone setting is needed, and a file whose timestamps all carry a zone imports the same way with the setting or without it. A local time that daylight saving makes impossible (the hour the clocks skip) or ambiguous (the hour they repeat) is refused too, rather than guessed; pass `--executed-at` with an explicit offset for those. The zone is read from the time zone data built into GTMS, so the conversion is the same on every machine and needs nothing installed. The zone rules applied are those built into the `gtms` release you are running.

**Already imported with the wrong date?** Results imported before you set `import.timezone` were dated at the import, which is later than the night they belong to, so importing the same file again with the right time does not replace them (the later-dated result still wins). GTMS does not repair them. Two routes, each starting with a `gtms reset` on the affected target (commit or back up first):

- **Keep the run names.** Run `gtms reset`, then remove only the wrongly dated execution records from `gtms/execution/` by hand, and import again under the original run names.
- **No manual deletion.** Run `gtms reset`, then import under new run names and stop using the old ones.

**Step 5: read the run back.** Use `gtms status --run <name>`, or `gtms compare` to line it up against another run.

Example output (`gtms status checkout --run nightly-2026-12-03`):

```text
Scope: gtms/test/cases/checkout/ (use -r for recursive)

Showing results recorded under run 'nightly-2026-12-03'.

TEST CASE                   CREATE  AUTOMATE  EXECUTE  LAST RESULT
--------------------------  ------  --------  -------  ----------------
tc-65fd953e  apply-voucher  ✓       ✓         ✓        pass [pytest]
tc-69449006  empty-basket   ✓       ✓         ✓        fail [pytest]
tc-76c9654c  pay-by-card    ✓       ✓         ⊘        skipped [pytest]
tc-79c466d9  add-to-basket  ✓       —         —        —

Key:
  ✓ = complete  ✗ = error  ⚠ = spec or script changed  ⊘ = skipped
  ● = in progress    ○ = pending  — = not yet attempted  not run = no result under this run
```

For the flags, the rules for finding the ID, and everything `gtms import` refuses, see `gtms import` in the Command Reference. If an import stops before it finishes, see "`gtms import` stopped partway" under Troubleshooting.

### When to switch to the automate path

When the situation shifts from AI/human entering the result to automated script, switch from prime to automate. Use the automate path when you want the test to be re-runnable in CI, by another agent, or by a human running the script directly. The next subsection, "Automate path", walks the same lifecycle with `gtms automate` in place of `gtms prime`. It introduces the wiring record, the framework constraint, the runner the automate path needs before it will write anything, and the bare `gtms execute <tc-id>` form that the wiring path enables.

### Automate path

The automate path is the other side of the post-create fork. Where the prime path records a one-time test result from a test case you run, the automate path produces something the team can replay: a reusable test script and a wiring record that ties the test case to it.

Use the automate path when the value of the test is its repeatability. The agent still writes the test case content, but also creates a script that can be re-run by another agent, a human, or CI, against future builds.

The automate path needs a runner: an execute adapter configured for the framework you ask for. The `manual` preset does not ship one -- it configures the manual execution path only -- so on a manual-preset project `gtms automate <tc-id> --framework bats` stops before writing anything. See "If automate refuses" below.

#### Prime versus automate, in one line

*The Prime path expects someone (you or an AI agent) to be recording the test result. The Automate path creates a test result from running a repeatable script.*

Both paths start with the same `gtms create` step and both end with `gtms execute` and `gtms status`. The difference is the middle step. Prime stamps a result template that the agent fills with `result: pass | fail | skip`. Automate stamps a test script and a wiring record; the agent fills the script.

A single test case can take both paths over its lifetime. The fork is a choice about what you want next, not a permanent path for the test case.

#### What automate produces

`gtms automate` produces two artefacts:

- **A reusable test script** for the framework you ask for. The script is a skeleton at first; the agent fills in the script's code. Until it is filled in, executing it records `skip`, not `pass`: the shipped Playwright runner reads Playwright's own report and a skeleton whose tests all skip is recorded as skipped, which is the intended signal that the test has not been written yet. The BATS skeleton's one placeholder test calls `skip` in the same way. A project scaffolded by `gtms init` has no BATS assertion library such as `bats-assert`, so fill a BATS script with core BATS checks (see Templates and Guides). By default the built-in automate adapters stamp it in the framework-native directory -- `test/acceptance/` for BATS, `gtms/scripts/playwright/` for Playwright. Set `output-dir` on the automate adapter to redirect it (for example, into an existing framework harness so the framework discovers the spec where it already looks); the wiring record's `artefact:` path follows wherever it lands, so `gtms execute` still finds it.
- **A wiring record** that links the test case to the script and to the adapter that should run it. The wiring record is what makes `gtms execute <tc-id>` work later without you having to name the adapter again.

The wiring record is the reason the automate path can run bare `gtms execute <tc-id>`: the wiring record names the adapter. The prime path has no wiring record to consult -- it relies on the execute adapter being a prime-path one, either named explicitly (`--adapter agent-execute`) or set as the project default (the manual preset ships `defaults.execute: manual-execute`).

#### If automate refuses

`gtms automate` checks for a runner before it writes anything. If none is configured for the framework you asked for, it stops and names both ways forward:

```text
✗ No execute adapter configured for framework "bats"
    Configured execute adapters: agent-execute-script(framework=manual), manual-execute-script(framework=manual).
    To automate bats test cases, add an execute adapter for framework "bats" under adapters.execute (framework: bats) in gtms.config,
    or stay on the manual prime path: gtms prime tc-abc12345 --framework manual
```

Nothing is written for the test case -- no script, no wiring record -- so you can pick either route without cleaning up first:

- **Configure a runner.** Add an execute adapter for the framework under `adapters.execute` in `gtms.config`, then re-run the same automate command. The "Configured execute adapters" line tells you what the project already has, which is usually enough to see what is missing.
- **Stay on the manual prime path.** Run `gtms prime tc-abc12345 --framework manual`, fill in the result, then `gtms execute`. This is the path the `manual` preset is set up for.

Re-running `gtms init` with a different preset is not a third option: GTMS records the project's preset (in `gtms.config` as `project.preset`) and refuses a `--preset` that differs from it, so the preset is a choice you make once, at project creation. A bare `gtms init --force` refreshes the project with its recorded or detected preset, and plain `gtms init` names that preset.

This is a different problem from asking for a framework the built-in automate path does not support at all. A missing runner means "GTMS can stamp this, but nothing is configured to run it" -- adding an adapter fixes it. An unsupported framework means the built-in path has no skeleton to stamp, and adding an adapter will not help; see "Framework choice and the BATS dogfood example" above for what the built-in path covers and how to go beyond it.

Over a folder, the check runs once up front. A batch that cannot be automated reports the problem and stops, rather than failing test case by test case.

#### Framework choice and the BATS dogfood example

Built-in `agent-automate` ships skeleton support for BATS and Playwright in the first release. Other frameworks (Cypress, Pester, etc.) are not shipped as built-in worked examples; if you ask `agent-automate` for them, it rejects the request with a diagnostic. Configured Mode 2 adapters can target other frameworks, but that is a Mode 2 story; this section stays inside the built-in path.

The worked example below uses BATS. BATS is shown because the GTMS project uses BATS for its own CLI acceptance tests, so this is the verified dogfood path. BATS is not the default user framework. The framing of every step is otherwise framework-neutral; only the concrete command line names BATS.

To target a framework beyond the shipped BATS and Playwright templates through the built-in automate path, copy whichever is closer and adapt it -- both are meant to be readable as worked examples. Edit it for your framework, then wire it through a configured automate adapter (Mode 2). The user-facing recipe for editing templates and guides is covered in the "Templates and Guides" section later in this document.

#### Worked flow

The automate-path worked flow starts from `gtms create` so you can read this subsection on its own. It mirrors the shape of the prime-path walkthrough, with `gtms automate` in the middle step instead of `gtms prime`.

The automate path usually consists of the following sequence of commands.

```sh
gtms create
gtms automate
gtms execute
gtms status
```

The following sections cover each of these commands in more detail.

##### Step 1: Create the test case

```sh
gtms create <folder> <name> --adapter agent-create
```

GTMS stamps an empty test case skeleton under `<folder>` and allocates a `tc-XXXXXXXX` identifier. The agent then fills the test case body (title, requirement reference, type, priority, preconditions, steps, expected results) and leaves `test_case_id` untouched. `automate` and `execute` find the test case through that field, and stop rather than guess if it is missing, unreadable, or shared with another spec.

##### Step 2: Automate the test case

```sh
gtms automate <tc-id>
```

On a `bats`-preset project this bare form is all you need -- the preset already points `automate` at `agent-automate` with `framework: bats`. The explicit form (`gtms automate <tc-id> --framework bats --adapter agent-automate`) selects the same route by hand; reach for `--framework` or `--adapter` only to override the preset default for one run.

`agent-automate` stamps two things in one step:

- A BATS test script skeleton in the framework's output directory -- `test/acceptance/<folder>/` for BATS, `gtms/scripts/playwright/<folder>/` for Playwright -- unless the automate adapter's `output-dir` setting redirects it.
- A wiring record that points at the new script and records the execute adapter future runs should use. GTMS resolves that adapter from the execute side of `gtms.config` (the execute adapter declaring the same framework); if no execute adapter is configured for the framework, automate refuses to stamp anything. The wiring record is created with `artefact-hash: pending` and stays pending until the first `gtms execute`.

The agent now fills the BATS script. In Mode 3 the agent reads the test case spec it filled in Step 1, translates the steps into BATS, and writes the assertions. Filling the script is AI coding work, not GTMS work; GTMS does not enforce a particular structure on the script body. You will get better results if you can point your coding agent at examples, patterns, framework structures, etc.

##### Step 3: Execute

```sh
gtms execute <tc-id>
```

This is the deliberately bare form. There is no `--adapter` flag because the wiring record from Step 2 already names the adapter. The execute command reads the wiring record, resolves the adapter, and runs the test.

The first execute is also where the wiring record's `artefact-hash: pending` placeholder is replaced. On first execute, GTMS computes the real hash of the script the agent just wrote and stores it in the wiring record. Subsequent executes compare the script against that hash to detect drift.

The pending bootstrap is not optional. Even `--allow-stale`, which normally lets execute proceed past a stale wiring record, does not bypass the pending bootstrap. A wiring record is only useful once it has a real hash to drift against, so the first run always settles it.

##### Step 4: Check the result

```sh
gtms status <tc-id>
```

`gtms status <tc-id>` shows the recorded result for the test case. The wiring record is now fully established; further executes will run the same script and either pass or fail. If the agent edits the script later, the next execute accepts the change and runs it by default; if the test case spec changes, execute stops until you confirm it (see `gtms execute` in the Command Reference).

#### Pending wiring in plain terms

The wiring record stores a hash of the test script so GTMS can detect drift -- if the script on disk no longer matches the hash recorded at the last run, the wiring record is stale and the next run cannot be trusted as a like-for-like comparison. But `gtms automate` writes the wiring record before the agent has filled in the script, so there is no real script content to hash yet. `pending` is the explicit "not settled" marker for that gap. The first `gtms execute` computes the real hash and writes it into the wiring record; from that point on, drift checking applies normally.

Pending wiring is the state of a freshly-stamped automate record between the moment `gtms automate` writes it and the moment the first `gtms execute` settles it. While the wiring record is pending:

- The wiring record carries `artefact-hash: pending` in its on-disk YAML.
- `gtms status`, `gtms gaps`, and `gtms map` treat the test case as wired, not as stale or missing. The pending state is normal, not an error.
- The first `gtms execute` bootstraps the pending hash into a real hash before drift checking begins.
- `--allow-stale` does not bypass that bootstrap.

The pending state also shows up in the JSON surfaces: each wired `frameworks[]` entry in `gtms status --json` (and the detail and map JSON) carries `wiring_bootstrap: pending | ready`, so scripts can key on it. (The synthesized `manual` entry has no wiring and leaves the field empty.)

#### When you might need `gtms link`

`gtms link` exists as a wiring-write utility for situations where you already have a script and a test case that need to be tied together outside the normal `gtms automate` flow. It is not part of the default Mode 3 automate path. The automate path produces a wiring record automatically as the automation script is created; reach for `gtms link` only when you need to write or repair a wiring record by hand. The Visibility and Command Reference section documents `gtms link` in full.

#### Switching between paths

Choosing automate over prime for one test case does not commit the project to automate-only. You can prime a test case to record a test result you've decided on, or come back to a primed test case later and automate it. The relationship between prime and automate is a per-test-case choice about what you want next, not a project-wide mode setting.

**Can a single test case have both a primed result template and a wiring record at the same time?** On disk, yes -- neither `gtms prime` nor `gtms automate` rejects the other's artefact. `gtms status` treats the wiring record as the authoritative path: the wired framework's result is what the headline row shows. Bare `gtms execute <tc-id>` runs the wired script provided the project's execute default is a runner adapter (as in the bats and playwright presets); if `defaults.execute` names one of the prime-path execute adapters (as in the manual preset), the bare form takes the prime path and ignores wiring.

To force the prime path even when a wiring record exists, pass the explicit Mode 3 execute adapter:

```sh
gtms execute <tc-id> --adapter agent-execute --run <name> --executed-by "<agent-name>"
```

This is the same form the prime-path Step 3 uses; it bypasses wiring lookup and reads the primed result template directly. `--framework` does not cross paths -- it only disambiguates between multiple wiring records on the automate side.

Practically, the typical lifecycle for a test case that takes both paths is sequential, not parallel:

1. Prime and execute the test case to record an early result while the behaviour is still being shaped.
2. Once the behaviour stabilises, run `gtms automate` to stamp the test script and wiring record.
3. From that point on, the bare `gtms execute <tc-id>` runs the wired script (subject to the preset caveat above). The earlier primed result stays on disk and remains visible -- `gtms status --json` lists it as a `manual` entry alongside the wired framework, and `gtms status <tc-id> --framework agent` selects it when an agent recorded it (`--framework manual` when a person did) -- but the wired framework's result is what the headline row shows. Re-executing with `--adapter agent-execute` updates the manual record without changing that headline.

## Mode 2: Adapter-Orchestrated CLI

Mode 2 is the path where GTMS uses adapters that you configure in `gtms.config` rather than the built-in `agent-*` or `manual-*` adapters. The CLI surface is the same; the difference is that `--adapter` points at a name you have defined, and that adapter does the work.

Mode 2 is the right shape for CI runs, headless pipelines, remote orchestration, team-specific scripts, and integrations with framework runners or AI tools that you set up yourself. This section is a short orientation. Adapter depth (tiers, contracts, prompt templates, guide directories, env-var contracts) lives in `reference/adapter-guide.md`.

### What a configured adapter is

A configured adapter has an entry in `gtms.config` under one of the action-command buckets (`create`, `automate`, `prime`, `execute`). The entry gives the adapter a name and describes how GTMS should invoke it: either as a command line GTMS shells out to, or as a script GTMS executes with a defined contract of environment variables and output files.

A cut-down example showing one of each shape:

```yaml
adapters:
  create:
    local-claude:                  # Tier 1: command-line adapter
      mode: sync
      command: 'claude -p "..." --append-system-prompt-file {prompt_file} --allowedTools ""'
  execute:
    bats-runner:                   # Tier 2: script adapter
      mode: sync
      script: gtms/adapters/bats-runner.sh
      framework: bats

defaults:
  create: local-claude             # no --adapter flag needed on create
```

The `adapters:` block is keyed by command bucket, then by adapter name; each entry carries at most one of `command:` (Tier 1), `script:` (Tier 2), or `module:` (Tier 3, future). An entry with none of these attaches configuration (for example a `framework:`) to a Tier 0 built-in -- the shipped presets use this shape. The `defaults:` block lets you register one configured adapter as the no-flag default for a command. The same shape extends to `automate` and `prime` buckets.

"Tier" here is GTMS shorthand for how the adapter plugs in: **Tier 0** is built-in Go code in the binary, **Tier 1** is a `command:` line GTMS shells out to, **Tier 2** is a `script:` GTMS executes via an env-var / result-file contract. Full tier semantics live in `reference/adapter-guide.md`.

**In a Tier 1 `command:`, write placeholders bare -- do not put shell quotes around them.** GTMS escapes each value into one complete shell token before substituting it, so `{output_dir}` already arrives as a single argument even when the path contains spaces. Quote it yourself and those escaping quotes become literal characters inside the value: the tool writes to a path that does not exist, exits 0, and GTMS records a pass. Note that quoting the whole `command:` scalar is YAML syntax and is correct -- it is only shell quotes *around a placeholder* that break. GTMS prints a warning when it spots one, but does not block the run. Because a bare placeholder is always its own token, there is no Tier 1 way to interpolate a value into a multi-word argument; use a prompt template for prose, or a Tier 2 adapter for shell composition. `reference/adapter-guide.md` covers the rule and both routes. The Tier 1 example above follows it -- `{prompt_file}` is bare.

GTMS does not care what the adapter is on the other side. It can drive a framework runner, an in-house harness, a remote API, or a tool that wraps an AI agent you set up yourself. As long as the adapter honours the contract, GTMS reads the result back from the filesystem and treats it the same way it would treat any other run.

Every sync-adapter invocation is bounded: GTMS runs it with the adapter's configured `timeout:` if set, otherwise a 30-minute default, and never waits on an adapter indefinitely. If the bound fires, GTMS cancels the adapter and terminates the entire descendant process tree -- not just the immediate child -- so a wedged grandchild or leftover server process cannot strand the run. The containment mechanics live in `reference/adapter-guide.md`.

The adapter contract itself, the tiered ways of plugging in (command-line, script, future module), and the env-var / result-file shape are documented in `reference/adapter-guide.md`. This section names them but does not go into detail about how to create them.

If the configured adapter is an AI tool (e.g. a `claude` or `gemini` CLI wrapped in a Tier 1 `command:` entry), the prompt-template and `gtms/test/guides/` surface described in the "Templates and Guides" section of this document applies. The guides folder was built primarily for this case -- teaching a configured AI create adapter your project's conventions through embedded `.md` files.

### Resolver precedence

When you run an action command, GTMS picks the adapter to invoke through a fixed precedence:

1. The `--adapter <name>` flag on the command line, if present.
2. The `defaults.<command>` entry in `gtms.config`, if set for that command.
3. The built-in fallback, where one exists.

All four action commands ship Tier 0 built-ins (`manual-*`, `agent-*`) you can select via `--adapter` or `defaults.<command>`. Only `prime` has an implicit fallback at step 3 (`manual-prime`); the others error unless step 1 or step 2 picked one. `gtms init` scaffolds defaults for all four action commands (`defaults.create`, `defaults.prime`, `defaults.automate`, `defaults.execute`), so a freshly initialised project resolves every action command via step 2 without a flag.

Config-defined adapters with the same name as a built-in take precedence over the built-in. That means a project can give an adapter the name `agent-create` (or `manual-execute`, or any other built-in name) in its `gtms.config` and that configured adapter will be used instead of the shipped built-in. Unknown adapter names still error; the built-in adapter table is closed.

This precedence is the same regardless of mode. Mode 1, Mode 2, and Mode 3 all resolve adapters through the same rules, with one carve-out: on the wired execute path, the wiring record (not `defaults.execute`) names the default adapter. Passing `--adapter` selects a same-framework adapter as the runner for that invocation -- the adapter must share the wiring's framework or the command errors before any task is created. Cross-framework overrides are rejected. Mode 3 names (manual-execute, agent-execute) always take the prime path and never enter the wiring override branch.

### A representative configured-adapter flow

A typical Mode 2 setup pairs a Tier 1 command adapter for `create` and `automate` (an AI CLI wrapped in one config line) with a framework runner for `execute`. The `gtms.config` for this scenario:

```yaml
adapters:
  create:
    local-claude:
      mode: sync
      command: 'claude -p "..." --append-system-prompt-file {prompt_file} --allowedTools ""'
  automate:
    local-claude:
      mode: sync
      command: 'claude -p "..." --append-system-prompt-file {prompt_file} --allowedTools ""'
  execute:
    bats-runner:
      mode: sync
      script: gtms/adapters/bats-runner.sh
      framework: bats

defaults:
  create: local-claude
  automate: local-claude
```

With that config in place, the flow is:

```sh
gtms create <folder> <name>
gtms automate <tc-id> --framework bats
gtms execute <tc-id>
gtms status
```

Three things to notice:

- `gtms create` and `gtms automate` need no `--adapter` flag because `defaults.create` and `defaults.automate` are set. Drop the defaults and you'd add `--adapter local-claude` on each.
- `gtms execute <tc-id>` is bare for a different reason: `gtms automate` wrote a wiring record naming the execute adapter (`bats-runner` here), and execute selects the adapter from the wiring record rather than from `defaults.execute` -- unless `defaults.execute` (or `--adapter`) names one of the prime-path execute adapters (`manual-execute` / `agent-execute` and their `-script` variants), in which case wiring is bypassed. In this example `defaults.execute` is unset, so the wiring alone is what makes bare execute work. Setting `defaults.execute` also acts as the tie-break automate uses when several execute adapters match a framework.
- `--framework bats` is a different axis from `--adapter`: `--adapter` picks *what runs*; `--framework` tells it *what to produce*. The automate adapter is `local-claude` (from `defaults.automate`); the `--framework bats` flag tells it to generate a BATS script. Configured automate adapters set their own framework support; `local-claude` is framework-agnostic. (The built-in `agent-automate` and `manual-automate` ship skeleton support for BATS and Playwright in the first release.)

In Mode 2, adapters are your way of customising what GTMS does when you run the `create`, `automate`, `prime`, and `execute` commands. Each command gets its own adapter (or its own default), and you can pick a different tool for each one -- an AI CLI for `create`, a shell command (Tier 1) for `automate`, a script runner for `execute`. GTMS handles the orchestration around them; the adapter does the work.

### Where Mode 2 fits next to Mode 3

Mode 2 and Mode 3 are not alternatives in the sense that you have to pick one. A project can use Mode 3 (inline `agent-*` adapters) where an agent writes test cases directly, and Mode 2 (configured adapters) for the same test cases when they run in CI. The on-disk artefacts, the wiring record, and the lifecycle are the same; what changes is the adapter that gets called at the moment a command runs.

The boundary worth keeping in mind: Mode 3 is the inline path used in an agent coding terminal/session. The agent is already working in the repo session, and the `agent-*` adapters are built-in. Mode 2 is the path you reach for when GTMS needs to dispatch something that is not built-in, whether that is your existing test framework, a remote runner, or an AI tool you have set up yourself.

### Where to read more

For adapter tiers, full configuration shapes, environment variables, result-contract details, prompt-template assembly, guide directories, framework notes, and deployment patterns, see `reference/adapter-guide.md`. The user guide is deliberately a short orientation for Mode 2; the adapter guide is where the contract lives.

For the visibility surface that Mode 2 runs feed, see the Visibility section (status, gaps, map) later in this guide; `gtms list` and `gtms link` are covered in the Command Reference.

## Mode 1: Manual CLI

Mode 1 is GTMS without an AI agent in the loop. A human tester runs the commands and fills in the files.

For example, when you run `gtms create`, GTMS stamps a correctly formatted test case from a template. That stamped test case is then ready for you, as the tester, to write up and complete. The same pattern holds at each step: GTMS produces the file, you fill it in.

After `gtms create` writes the test case spec, the lifecycle forks. Choose one of two paths:

- **Prime path.** Record the result of a one-time test execution you complete yourself. Good for exploratory checks and ad-hoc verification. The value is the recorded result, not a repeatable run.
- **Automate path.** Produce a reusable test script and a wiring record that ties the test case to it. Good when the value is the repeatability -- the test can be replayed by CI or by another tester against a future build.

A single test case can take both paths over its lifetime. The fork is a choice about what you want next, not a permanent label on the test case.

### The `manual-*` adapters

Mode 1 uses a set of built-in `manual-*` adapters, one per lifecycle step. Each has an `agent-*` counterpart used by the inline-agent workflow in Mode 3:

| Step | Mode 3 adapter | Mode 1 adapter |
|---|---|---|
| Create the test case | `agent-create` | `manual-create` |
| Prime a result template | `agent-prime` | `manual-prime` |
| Automate the test case | `agent-automate` | `manual-automate` |
| Execute (prime path) | `agent-execute` | `manual-execute` |

Today the two names in each pair route to the same implementation, but they are not aliases. The two-name surface exists so the pairs can be wired to different behaviour later without breaking either intent. If you are running commands by hand, always pick the `manual-*` name.

`manual-execute`, and its script variant `manual-execute-script`, only ever record a manual result. Run them with no `--framework`, or with `--framework manual`; GTMS refuses any other framework before anything runs. See "The manual execute adapters" under `gtms execute` in the Command Reference.

Each adapter reads a template file when it stamps its artefact. `manual-create` reads `gtms/test/templates/manual-testcase.template.md`; `manual-prime` reads `gtms/manual/templates/manual-result.template.yaml`. Edit these templates to change the shape of the files GTMS stamps -- for example, if your test cases need extra frontmatter fields, or your result records need an environment-notes section. See Templates and Guides for the editing recipe.

### Prime path

The prime path is the shortest route from a fresh test case to a recorded result. With the `manual` preset installed, all three prime-path commands run bare:

```sh
gtms create <folder> <name>        # runs manual-create (scaffolded default)
# tester fills in the TC spec

gtms prime <tc-id>                  # runs manual-prime (scaffolded default)
# tester exercises the feature and fills the result template
# with result: pass | fail | skip

gtms execute <tc-id>                # runs manual-execute (scaffolded default)
# records the result you entered in the step above; it is not on
# record until this step

gtms status
```

The commands are bare because the `manual` preset scaffolded `defaults.create: manual-create`, `defaults.prime: manual-prime`, and `defaults.execute: manual-execute` in `gtms.config` (see Files And Configuration).

In a project scaffolded with `--preset bats` or `--preset playwright`, `defaults.execute` points at a framework runner (`bats-runner` or `playwright-runner`) instead of `manual-execute`. In that case, bare `gtms execute` looks for an automation wiring record and fails on a prime-path TC. Name the manual adapter explicitly: `gtms execute <tc-id> --adapter manual-execute`.

What each step does:

- `gtms create` stamps an empty test case skeleton with a GTMS-allocated `tc-XXXXXXXX` identifier. The tester fills in the title, preconditions, steps, expected results, and any other fields the template asks for.
- `gtms prime` stamps a result template at `gtms/manual/records/<tc-id>--manual.result.yaml`. The tester runs the test, then enters the outcome in the template as `result: pass`, `result: fail`, or `result: skip`, plus any free-form notes.
- `gtms execute` reads the filled template, validates it, and records the result in the pipeline. A result is not on record until this step. It also keeps a byte-identical copy of the filled template beside that result's execution record (`gtms/execution/*.manual-result.yaml`), so a later `prime --force` and re-execute never lose an earlier result's steps and notes. The copy and the execution record are saved together or not at all: if either cannot be saved, the execute fails and records nothing.
- `gtms status` shows the recorded result alongside every other test in the project. Read a single manual test case with `gtms status <tc-id> --run <name>`, or line two runs up with `gtms compare`, to see the steps and notes behind an earlier result (see "Reading a previous run (`--run`)").

`prime`, `automate`, and `execute` each resolve the ID to its owning test case spec before doing anything else. A `test_case_id` that is missing, unreadable, or declared by more than one test case spec anywhere in the project stops the command, with the candidates named. A filename that disagrees with `test_case_id` does not: that is a renamed test case, and it works.

The prime path does not produce a reusable test script and does not write a wiring record. If you re-prime and re-execute the same test case, you are recording a fresh one-time result, not replaying an automated run. When you want a repeatable run instead of a one-time result, switch to the automate path.

### VSCode editor support

`gtms init` scaffolds three files under `.vscode/` to help you author manual result files in VSCode. They apply to any preset, but they matter most in Mode 1 because Mode 1 result files are hand-edited YAML.

- `.vscode/settings.json` -- maps the manual-result JSON schema (`gtms/schemas/manual-result.schema.json`) to `gtms/manual/records/*.result.yaml`. VSCode validates the YAML against the schema as you type, catching typos in field names and invalid values before `gtms execute` does.
- `.vscode/extensions.json` -- recommends the Red Hat YAML extension (`redhat.vscode-yaml`). This is the extension that actually applies the schema mapping; VSCode prompts to install it the first time you open the project.
- `.vscode/gtms.code-snippets` -- a snippet library that fills in the boilerplate for common result-file edits.

Snippet prefixes:

| Prefix | Where to expand | Stamps |
|---|---|---|
| `gtms-pass` / `gtms-fail` / `gtms-skip` | after `result: ` in the frontmatter | the result value plus `executed_by:`, `executed_at:`, and (for `fail`) `defect:` or (for `skip`) `skip_reason:` |
| `gtms-step-pass` / `gtms-step-fail` / `gtms-step-skip` | on a blank line under `steps:` | a per-step entry with `step`, `name`, `status`, `notes` (and a `defect:` list for `fail`) |

`defect:` is a YAML list, so one result can carry multiple ticket IDs.

An `executed_by:` typed into the result file is kept with that result's evidence. It is not the name `gtms status` shows on the `Run by:` line: that name is the one GTMS works out at execute and writes to the committed execution record (see `executed_by` under "Execution result files").

Date placeholders expand to the current timestamp automatically. Tab through the highlighted fields to fill them in.

If your project already has `.vscode/settings.json` or `.vscode/extensions.json`, `gtms init` writes a companion `.snippet` file next to it (`.vscode/gtms-settings.json.snippet`, `.vscode/gtms-extensions.json.snippet`) instead of overwriting, and prints a warning. Merge the snippet contents into your existing file to enable schema validation.

### Automate path

The automate path produces a reusable test script and a wiring record. The wiring record ties the test case identifier to the script and to the adapter that should run it -- that is what lets you later run bare `gtms execute <tc-id>` without naming the framework or the adapter again.

Built-in `manual-automate` ships skeleton support for BATS and Playwright in the first release. Other frameworks (Cypress, Pester, etc.) are reachable through configured adapters (a Mode 2 story).

The automate path requires a preset that supports a framework. The preset is chosen when you first set up the project with `gtms init`:

```sh
gtms init --preset bats          # scaffolds a BATS-ready project
gtms init --preset playwright    # scaffolds a Playwright-ready project
```

The `manual` preset (plain `gtms init`) does not support the automate path -- `gtms automate` fails with an error that redirects you to the prime path (the manual framework has no automation artefact to produce).

The shipped BATS skeleton is self-contained: it needs no helper file, so it runs on a fresh project and records `skip` until you fill it in. Fill it with core BATS checks such as `[ "$status" -eq 0 ]`, because a fresh project has no `bats-assert` library. To adapt the skeleton (shared setup, helper imports, team conventions), edit `gtms/automation/templates/bats.template.bats`. Load a shared helper inside `setup()`, not `setup_file()`. The next `gtms automate` picks up the change. For Playwright, the equivalent template is `gtms/automation/templates/playwright.template.spec.ts`; edit it the same way. See Templates and Guides for the full editing recipe.

A tester using the automate path in a `--preset bats` project:

1. Runs `gtms automate <tc-id>`. On this `bats` preset the bare form is enough -- the preset supplies the framework and the automate adapter. The explicit form (`gtms automate <tc-id> --framework bats --adapter manual-automate`) selects the same result by hand and shows what each flag does: `--framework` labels the artefact family -- it becomes the framework value shown in `gtms status` and appears in the wiring record filename (`<tc-id>--bats.wiring.yaml`); `--adapter manual-automate` picks the built-in Mode 1 automate route, which uses the framework name to choose the BATS or Playwright template it stamps from. GTMS stamps a BATS skeleton under `test/acceptance/` and a wiring record with `artefact-hash: pending`.
2. Writes the BATS test body by hand.
3. Runs `gtms execute <tc-id>` (bare) to run it. On this first run, GTMS reads the wiring record to resolve the framework, artefact, and runner adapter; computes the real hash of the script; and stores that hash in the wiring record.

From then on, `gtms execute <tc-id>` reads the same wiring record and re-runs the script. On subsequent runs, GTMS compares the current script and test case hashes against the stored ones to detect drift.

The hashes are there to keep the pipeline honest, and GTMS treats the two differently. The test case hash is about intent: if the test case spec changed, the script may no longer test what the test case now says, so GTMS does not run it until you confirm it. The script hash is about implementation: fixing a selector, tightening an assertion, or adding a step is ordinary work, so by default the next `gtms execute` accepts the changed script, records its new hash in the wiring record, and runs it. GTMS says so, prints the old and the new hash, and names the file it updated:

```text
Script changed: test/acceptance/tc-1a2b3c4d-login-happy-path.bats
Hash: 596cf055f2534626 -> 24fefb29e870dc71
GTMS accepted the change and ran tc-1a2b3c4d.

File updated:
gtms/automation/wiring/tc-1a2b3c4d--bats.wiring.yaml
```

Accepting the change and running the test are separate facts. If the test could not start, GTMS says `Script change accepted:` and `GTMS could not start <tc-id>: <reason>` instead, with the same `Hash:` line between them; the acceptance stands either way, and a failing run does not undo it. A project that wants every script edit confirmed by hand sets `execute.on-script-change: refuse` in `gtms.config` (see Configuration).

When the test case spec changed, GTMS stops and prints the command that confirms that one test case:

```text
tc-1a2b3c4d was not run because its test case spec changed.

Check that the automation script still tests the current spec, then confirm it with:
gtms link --refresh tc-1a2b3c4d --framework bats
```

The recovery options run from safest to most destructive. `gtms link --refresh <tc-id> --framework <framework>` recomputes both hashes in that one wiring record and leaves the script untouched -- the usual confirmation once you have checked that the script still tests the current test case spec. Confirm changed test case specs one test case at a time; GTMS never suggests a folder-wide refresh for them. `gtms execute <tc-id> --framework <framework> --allow-stale` runs once with the change checks bypassed; it accepts nothing for later runs, so the next run stops again. Re-running `gtms automate` with `--force` regenerates the script through the automate adapter and overwrites the current script content -- reach for it only when the test case spec change needs a fresh script.

A refresh cannot fix a missing or unreadable script, or a test case spec GTMS cannot read. The message names the file; restore it, make it readable, or regenerate the script. The recorded and current hash values stay out of a refusal unless you add `-v`; only an accepted script change prints its `Hash:` line without it.

`gtms automate --force` is the recovery for a stale script the test case owns. It is not the recovery for an ownership refusal -- see "Automate will not write over a script it cannot prove is yours" in the command reference.

The pending-hash bootstrap runs on every first execute, even with `--allow-stale`. `--allow-stale` lets execute proceed past a stale wiring record, but a wiring record with no real hash is not yet stale -- it is uninitialised. The first run always settles it.

For Playwright, the same lifecycle applies with `--framework playwright` in place of `--framework bats`. The stamped `.spec.ts` file lands under `gtms/scripts/playwright/` by default, or under the automate adapter's `output-dir` when one is set; bare `gtms execute <tc-id>` runs it through the `playwright-runner` named in the wiring record.

### When Mode 1 is the right choice

Mode 1 is useful when no AI agent is operating in the repo, when the value of the work is the tester's domain expertise, or when you want a recorded result without any tooling between you and the feature. Mode 1 test cases appear in the same `gtms status` view as automated ones; a project can mix manual and automated results without partitioning them.

If you later want an agent to take over a Mode 1 test case, the test case itself does not need to change -- point future invocations at the `agent-*` adapter names (see Mode 3), or keep the test case on Mode 1 indefinitely. Switching is a choice about the next command, not about the test case.

## Visibility: Status, Gaps, Map

GTMS records every run in plain text files in your Git repo. Three commands read those records and turn them back into a picture: what state your test cases are in, what is still missing, and how the whole thing traces back to requirements.

- **`gtms status`.** The pipeline dashboard. It answers "what is the current state of my test cases?" With no argument, it summarises the folder tree; with a folder or `tc-XXXXXXXX` argument, it drops into a scoped or single-test-case view. Reach for it when you want to see what has been done.
- **`gtms gaps`.** The coverage view. It lists the gaps that block a clean pipeline: test cases without automation, currently failing tests, execution errors, changed test case specs and automation scripts, and more. Reach for it when you want to find what to work on next; reach for `status` when you want to see progress.
- **`gtms map`.** The requirement-traceability view. It joins test cases back to the requirements they cover, so you can see which requirements have full coverage and which do not. Reach for it when someone asks "is REQ-42 tested?" or when you want to see coverage grouped by requirement rather than by folder.

All three show every test case they can read. If a test case ID is duplicated or a test case spec cannot be read, they leave it out, name it on stderr, and exit 1. For arguments, flags, and example output, see the Command Reference entry for each.

To read what one test case says -- its objective, steps and expected results -- rather than where it is in the pipeline, use `gtms show <tc-id>`. It prints the test case spec from its ID, so you do not have to find its file. See `gtms show` in the Command Reference.

Three everyday uses:

- **Read it.** Run `gtms show tc-a1b2c3d4`. To page through a long one, pipe it to the shell's pager: `gtms show tc-a1b2c3d4 | less` in Git Bash, `gtms show tc-a1b2c3d4 | more` in PowerShell.
- **Open it in an editor.** Run `code "$(gtms show tc-a1b2c3d4 --path)"`, in Git Bash or in PowerShell. `--path` prints the full path of the file. The quotes keep a path that holds a space in one piece.
- **Hand it to a program.** Run `gtms show tc-a1b2c3d4 --json` for the ID, path, frontmatter and body as one JSON object. To take out the title, use `gtms show tc-a1b2c3d4 --json | jq -r .frontmatter.title` in Git Bash (with `jq` installed), or `(gtms show tc-a1b2c3d4 --json | ConvertFrom-Json).frontmatter.title` in PowerShell.

`gtms cat` and `gtms type` are the same command as `gtms show`, so the habit from either shell works.

### Narrowing the view: who ran it, and which run

The label on a row says who ran the test: `[manual]` for a person, `[agent]` for an agent, the framework's name for a script. Three flags of `gtms status` narrow the view, and they combine:

- **`--framework agent` or `--framework manual`.** One kind of prime-path result: the ones an agent recorded, or the ones a person recorded. `gtms map` takes the same two words.
- **`--run <name>`.** The results recorded under one run, in place of the latest.
- **`--no-run`.** The results recorded with no run name, for example the ones recorded before a team began naming its runs.

Every test case keeps its row under a filter. One with nothing to show has dashes.

In this folder a person recorded the latest result for two test cases, an agent for one, and a script ran the fourth:

```text
$ gtms status checkout
TEST CASE                    CREATE  AUTOMATE  EXECUTE  LAST RESULT
---------------------------  ------  --------  -------  -------------
tc-a1b2c3d4  pay-by-card     ✓       manual    ✓        pass [manual]
tc-b2c3d4e5  pay-by-voucher  ✓       manual    ✓        pass [manual]
tc-c3d4e5f6  empty-basket    ✓       agent     ✓        pass [agent]
tc-d4e5f6a7  order-total     ✓       ✓         ✓        pass [shell]
```

What did the agent record?

```text
$ gtms status checkout --framework agent
TEST CASE                    CREATE  AUTOMATE  EXECUTE  LAST RESULT
---------------------------  ------  --------  -------  ------------
tc-a1b2c3d4  pay-by-card     ✓       —         —        —
tc-b2c3d4e5  pay-by-voucher  ✓       —         —        —
tc-c3d4e5f6  empty-basket    ✓       agent     ✓        pass [agent]
tc-d4e5f6a7  order-total     ✓       —         —        —
```

What did people record?

```text
$ gtms status checkout --framework manual
TEST CASE                    CREATE  AUTOMATE  EXECUTE  LAST RESULT
---------------------------  ------  --------  -------  -------------
tc-a1b2c3d4  pay-by-card     ✓       manual    ✓        pass [manual]
tc-b2c3d4e5  pay-by-voucher  ✓       manual    ✓        pass [manual]
tc-c3d4e5f6  empty-basket    ✓       —         —        —
tc-d4e5f6a7  order-total     ✓       —         —        —
```

(Each block is trimmed to the table; the `Scope:` line and the key are left out.)

`--framework manual` also shows a prime-path result whose kind GTMS cannot work out, such as one marked `[not recorded]`. It does not call such a result a person's. A script framework's name, such as `--framework shell`, shows that framework's results only, so a prime-path result shows dashes under it.

The plain view holds one current prime-path result for a test case. When a person recorded a result and an agent recorded one later, the agent's is the current one, and `--framework manual` shows dashes for that test case. Add the run to read the person's result back:

```sh
gtms status checkout --framework manual --run review-pass-1
```

For the labels and the marks, see "How each test was run" under `gtms status`. For results with no run name, see "Reading the results with no run name (`--no-run`)" there.

### Comparing two sets of results: `gtms compare`

`gtms compare <run-a> <run-b> [target]` answers the everyday question "what changed?" -- what broke since last night, where two testers or two AI agents disagree on the same test cases, or how one set of results did against another. All of them are the same operation: take one set of results, take another, line them up by test case, and say which pairs are the same and which differ.

A set is one run and one framework. The two sets can share the framework (two runs, `gtms compare nightly-a nightly-b`) or share the run (two frameworks under one run, `gtms compare pr-616 pr-616 --framework-a manual --framework-b bats`). A side's framework can be left off when that run has results in one framework only; when it has more than one, the command is refused and lists them. The same run and framework on both sides is refused -- there is nothing to compare.

A side can also be the results recorded with **no run name**, with `--no-run-a` or `--no-run-b` (`gtms compare batch-1 --no-run-a` lines the unnamed results up against run `batch-1`). The results with no run name are not a run; a side given its no-run flag takes no run name, so that run name is left out of the arguments. The header shows `(no run)` for that side and `--json` gives its `run` as `null`. Both sides can be unnamed when their frameworks differ (`gtms compare --no-run-a --no-run-b --framework-a manual --framework-b bats`); both unnamed with the same framework is the same set, and refused.

`compare` reads the committed execution records under `gtms/execution/`, exactly as `gtms status --run` does, so it works on a fresh clone and after `gtms reset`, where the local result files are gone. For each test case the pair is `same`, `differ`, `only in A` or `only in B`; `--all` also lists the matching test cases and the ones with no result on either side (`in neither`). The counts line gives compared, same, differ, only in A and only in B, plus in neither with `--all`.

It compares result values only -- `pass`, `fail`, `skipped`, `error` -- and adds no meaning: it does not say hit, missed, correct or wrong, and it treats neither side as before or after. No summaries or triage are shown. An optional folder or test case ID narrows the scope; a folder includes everything below it. GTMS works each side's framework out from the whole project, before it applies that scope, so narrowing the scope never changes which framework a side uses. The exit code is 0 whenever the comparison is made, even when results differ.

Under each pair that differs, `compare` prints one line saying what ran each side and who: the kind of run (`manual` for a person, `agent`, the framework's name for a script, or the framework's name with `imported`) and the recorded name when there is one, for example `A: agent, claude-opus-5-5     B: manual, Sam Tester`. So a difference that is only "a different model, or a person instead of an agent, ran it" no longer looks like a change in the application. A side whose kind is not known shows `manual` alone. A pair only in one side gets no line; `--all` lists the pairs that are the same too, so the same result run by two different things is seen side by side. The kind and the name come from the committed execution record only, so an edited, damaged or missing kept copy does not change them. In the header `manual` is the stored name of the prime path; in the line under a pair, `manual` means a person ran that side.

When the target is a single test case, `compare` always prints its row -- for every verdict, with or without `--all` -- the line under it by the same rule, and under that each side's recorded steps and notes (the manual evidence GTMS keeps for that result), saying so for a side with none. The evidence block no longer prints an `Executed by:` line: the one name on screen is the recorded one on the line under the row. A folder or whole-project table is unchanged: result values only, with matching and in-neither pairs hidden unless `--all` is given, and no evidence read. `--json` prints one object with each side's run and framework, the counts, and a `pairs` array of `{test_case_id, title, result_a, result_b, compare, evidence_a, evidence_b}` -- a side with no result is `null`, and `evidence_a`/`evidence_b` carry that side's manual evidence (an object, or `null` for an automated side or a side with no copy) on every pair, for a script to build on. Each pair also carries, for every side that has a result, up to three more keys -- `last_run_adapter`, `run_kind` (`person`/`agent`/`script`/`import`) and `executed_by`, with the side added (`_a`/`_b`) -- present with a value or absent, never empty: a side with no result has none, a side of unknown kind keeps only `last_run_adapter`, and a side with no name has no `executed_by`. The name in `executed_by_a`/`executed_by_b` is the recorded one; `evidence_a`/`evidence_b` keep the name typed into the result file, which can differ. If a copy that would be shown cannot be read, `compare` still prints the pair, its results and the line, names the file on stderr and exits non-zero; the JSON stays valid with that side's `path` and an `error`.

GTMS ships a starter skill, `gtms-compare`, that turns a `gtms compare --all --json` reading into a self-contained HTML page: the two sets side by side, each pair labelled, saved under `gtms/compare/`. When one side is named as the reference, the page labels each pair plainly -- `both fail`, `reference fail, measured pass`, `reference pass, measured fail`, `both pass` -- and totals each label, with no rate, ratio or percentage. It is scaffolded by `gtms init` and listed by `gtms skills`; copy it into your agent's skills directory to use it. See "The `gtms-compare` starter skill" below.

For the flags, the refusals and example output, see `gtms compare` in the Command Reference.

#### Reading a comparison between an agent and a person

An agent ran the `checkout` folder under run `agent-pass-1`. A person then ran two of its test cases again under run `review-pass-1`:

```text
$ gtms compare agent-pass-1 review-pass-1 checkout --all
A: manual, run agent-pass-1     B: manual, run review-pass-1

3 compared   1 same   1 differ   1 only in A   0 only in B   1 in neither

TEST CASE                    A     B     COMPARE
---------------------------  ----  ----  ----------
tc-a1b2c3d4  pay-by-card     pass  pass  same
    A: agent, claude-opus-5-5     B: manual, Sam Tester
tc-b2c3d4e5  pay-by-voucher  fail  pass  differ
    A: agent, claude-opus-5-5     B: manual, Sam Tester
tc-c3d4e5f6  empty-basket    pass  —     only in A
tc-d4e5f6a7  order-total     —     —     in neither
```

The header says `manual` for both sides because both runs are stored under the prime path. The line under a pair says who ran each side. It lets you read a pair in one of three ways:

- **Same result, different runner** (`pay-by-card`). An agent and a person ran the test and recorded the same result. Only `--all` shows this pair: without it, pairs that are the same are not listed.
- **Different result, different runner** (`pay-by-voucher`). The results differ, and so does what ran the test. The difference may come from the application or from the runner; `compare` does not say which.
- **Different result, same runner.** The line shows the same kind and the same name on both sides, so a change of runner does not explain the difference.

The same reading works for two models: run the folder once with each, under two run names, and compare the runs with `--all`.

A side can also be the results recorded with no run name. Here two of the test cases had been recorded by a person before the team began naming its runs, and `--no-run-a` puts those results on side A:

```text
$ gtms compare agent-pass-1 checkout --no-run-a
A: manual, (no run)     B: manual, run agent-pass-1

3 compared   1 same   1 differ   0 only in A   1 only in B

TEST CASE                    A     B     COMPARE
---------------------------  ----  ----  ---------
tc-b2c3d4e5  pay-by-voucher  pass  fail  differ
    A: manual, Sam Tester     B: agent, claude-opus-5-5
tc-c3d4e5f6  empty-basket    —     pass  only in B
```

#### The `gtms-compare` starter skill

`gtms compare` is the GTMS command: it prints a comparison and writes nothing. `gtms-compare` is an agent workflow that GTMS ships as a file. An AI agent follows it to turn that comparison into one HTML page you can pass on. GTMS never runs the skill.

- **Install it.** Copy `gtms/skills/gtms-compare/` into your agent's skills folder, as for the other starter skills. `gtms init` scaffolds it in a new project. In an existing project that does not have it, `gtms init --force` adds it.
- **Ask for a page.** Give the run for each side. A side can also be the results recorded with no run name; the file name then has `no-run` where that side's run name would be. Name a framework for a side only when that run has results in more than one. You can also give a folder or a test case ID to limit the comparison, and say which side is the reference.
- **What the agent reads.** One GTMS read: `gtms compare <run-a> <run-b> [target] --all --json`. It runs no command that writes a result or a note.
- **What the page holds.** A heading that names each side (framework and run), what was compared, which side is the reference if there is one, and when the page was made. Below it, a total for each label. Then one row for each test case: its ID, its title, each side's result, who ran each side, and the label. On the rows that stand out, a folded evidence row follows it, holding each side's recorded steps and notes. Test cases with no result on either side are left out.
- **Where the page is saved.** In a `compare` folder inside the GTMS folder (`gtms/compare/` by default), which the agent creates when it is missing. The file name is `gtms-compare-<framework-a>-<run-a>-vs-<framework-b>-<run-b>.html`. When that name would be longer than 120 characters, the file is `gtms-compare.html`. The folder or test case you compared is in the page heading, never in the file name.
- **An existing page is not replaced without your say-so.** When the name is taken, the agent asks: replace the page, or save beside it as `-2`, `-3` and so on.
- **When `gtms compare` refuses.** The agent shows you the GTMS message and writes no page. When the refusal is that a run has results in more than one framework, it shows the frameworks listed and asks which to use.

The labels depend on whether you named a reference side:

- **No reference side.** The page uses the labels of `gtms compare`: `same`, `differ`, `only in A`, `only in B`.
- **One side is the reference.** The other side is the measured side, and each pair is `both fail`, `reference fail, measured pass`, `reference pass, measured fail` or `both pass`. A pair with an `error` or a `skipped` result, or with no result on one side, is counted apart from those four.

Either way the page gives totals only: no rate, ratio or percentage, and no score for a single test.

For example, ask the agent to "compare run `nightly-2026-12-03` with run `nightly-2026-12-04` for `checkout`". With both runs recorded under the `pytest` framework, the page is saved as `gtms/compare/gtms-compare-pytest-nightly-2026-12-03-vs-pytest-nightly-2026-12-04.html`. The layout is the agent's own; the heading and totals of that page read:

```text
A: pytest, run nightly-2026-12-03
B: pytest, run nightly-2026-12-04
Compared: checkout
Made: 2026-12-04T09:00:00Z

same 0   differ 2   only in A 1   only in B 1
```

The skill writes the page and nothing else: no result, no triage note, no GTMS record. On the rows that stand out, the page shows the manual evidence behind each result -- the recorded steps and notes -- and who ran each side, as `gtms compare --json` carries them. It still carries no summary and no triage note, and the skill does not offer to execute anything.

The skill is a starting point, and your project can edit its copy. `gtms init --force` upgrades an untouched `gtms-compare` copy in place to the current shipped version; if you have edited your copy, it is left untouched and the shipped version is written beside it as `SKILL.md.gtms-new` to merge by hand. Whether you commit the pages under `gtms/compare/` or gitignore them is your project's choice, as with `gtms/triage/`.


## Files And Configuration

GTMS keeps its state in Markdown and YAML files in your Git repo. Test case specs and guides are Markdown; `gtms.config`, wiring records, manual result files, and per-run handoffs are YAML. All of them are plain text you can read, edit, and commit. This section walks the directory layout, the file formats you're likely to open by hand, the `gtms.config` surface, and the guidance-messages feature. For the recipe on editing templates and scripts to customise what GTMS stamps, see Templates and Guides below.

The layout has two anchors. `gtms.config` at the repo root marks the project boundary -- GTMS walks up from your current directory to find it, so any GTMS command works from anywhere under that root. Inside `gtms/`, a `.gtms-root` sentinel marks the parent directory. Renaming the parent (`git mv gtms/ testing/`) is transparent because GTMS finds it by the sentinel, not by the name.

The shape this section follows is paths, then formats, then the full definition of the test case spec format, then config, then guidance.

### Directory layout

`gtms init` scaffolds this at the repo root (fresh install, `manual` preset):

```
gtms.config                    project configuration
.gitignore                     excludes .gtms/ and gtms/execution/{logs,attachments}/
.gtms/
  guidance.yaml                editable copy of the "Next:" hints GTMS prints
.vscode/                       editor support for manual result authoring
  settings.json                maps manual-result schema to *.result.yaml
  extensions.json              recommends the Red Hat YAML extension
  gtms.code-snippets           gtms-pass / gtms-fail / gtms-skip snippet library
gtms/
  .gtms-root                   sentinel; GTMS uses it to find the project root
  adapters/                    script-tier adapter alternatives (six .sh files)
  automation/
    specs/                     default output slot for custom automate adapters
                                 (shipped presets stamp scripts into framework dirs)
    wiring/                    wiring records (tc-XXXXXXXX--<framework>.wiring.yaml)
  execution/                   per-test results YAMLs land here after execute;
                                 a manual result also keeps a .manual-result.yaml
                                 copy beside its record; logs/ and attachments/
                                 subdirs are reserved
  manual/
    records/                   stamped manual result files (tc-XXXXXXXX--manual.result.yaml)
    templates/                 manual-result.template.yaml, agent-result.template.yaml
  schemas/
    manual-result.schema.json  JSON Schema for manual result files
  scripts/                     output area for generated test scripts
                                 (playwright stamps under scripts/playwright/)
  skills/                      starter agent skills: README.md and one folder per skill,
                                 each with a SKILL.md (gtms-tests-create, gtms-tests-prime,
                                 gtms-tests-automate, gtms-tests-execute,
                                 gtms-tests-verify-intent, gtms-okf-index, gtms-compare)
  tasks/
    .README.md                 GTMS-managed; don't edit
    pending/  in-progress/  in-review/  complete/  error/
                               task files (one per action-command invocation)
  test/
    cases/                     test case specs (per work item or feature)
    guides/                    guide docs embedded into AI create prompts
                                 (ships with gtms-test-case-authoring-guide.md)
    prompts/                   reserved slot for Tier 1 adapter prompt templates
    templates/                 manual-testcase.template.md, agent-testcase.template.md
```

Three distinctions to hold in mind:

- The `gtms/` parent is committed. Test case specs, wiring records, manual records, generated scripts, task files, schemas, adapters, guides, and templates are all part of the repo. Four exceptions are called out below: two gitignored execution subdirectories, and `gtms/triage/` and `gtms/compare/`, each of which is a per-project choice to commit or ignore.
- The `.gtms/` directory is local-only and gitignored. It carries execution state that does not survive across machines: terminal handoff results, the guidance config file, and other per-run scratch. Because it is per-machine, a customised `.gtms/guidance.yaml` is not shared with the rest of the team.
- Two subdirectories under `gtms/` are also gitignored via `.gitignore`: `gtms/execution/logs/` and `gtms/execution/attachments/`. They are reserved for future execution artefacts and are not created at init; no current command writes them (per-task log spill lands in the gitignored `.gtms/logs/`).

Preset differences:

- `--preset bats` additionally scaffolds `gtms/automation/templates/bats.template.bats`, a `bats-runner` adapter and its `lib/bats-tap.sh` helper under `gtms/adapters/`, and sets `defaults.execute: bats-runner`.
- `--preset playwright` scaffolds `gtms/automation/templates/playwright.template.spec.ts`, a `playwright-runner` adapter, and `defaults.execute: playwright-runner`. Its stamped `.spec.ts` files land under `gtms/scripts/playwright/`.

Two directories are missing from the tree above because `gtms init` does not create them: `gtms/triage/` and `gtms/compare/`.

`gtms/compare/` appears the first time an agent using the `gtms-compare` starter skill saves a comparison page. It holds those HTML pages and nothing else, and no GTMS command reads or writes it. Whether you commit it or gitignore it is a project choice -- see "The `gtms-compare` starter skill" under Visibility.

`gtms/triage/` appears the first time you classify a result. It holds one `tc-XXXXXXXX--<framework>.triage.yaml` per triage note. A note with no run name sits directly in `gtms/triage/`; a note for a run sits under `gtms/triage/by-run/<run folder>/`. The run folder is the run name with every `.` written `%2e`, and with a `%` in front when the first part of the name is a Windows reserved device name such as `con` or `nul`. Whether you commit it or gitignore it is a project choice -- see the `gtms triage` command reference.

### File formats

A GTMS project uses a small vocabulary of file formats:

- **Test case specs** -- Markdown with YAML frontmatter that starts with the `test-case/v2` format header. What to test.
- **Wiring records** -- YAML linking a test case to an automation script and the adapter that runs it.
- **Manual result files** -- YAML capturing a one-time result recorded via the prime path (`gtms/manual/records/`).
- **Execution result files** -- YAML written after each `gtms execute` (`gtms/execution/`). Carries the per-test outcome. The committed audit record of a run -- not what `gtms status` reads for results (that is the handoff results below).
- **Handoff results** -- YAML written by every action command's adapter to `.gtms/results/`. The transient GTMS-to-adapter protocol; gitignored and local-only.
- **Task files** -- Markdown with YAML frontmatter. One per action-command invocation; GTMS-managed.

The subsections below describe each in turn.

#### Test case spec

**Always let `gtms create` stamp the test case file.** Filling in the content -- preconditions, steps, expected results -- is the tester's or an AI agent's job, and Mode 3 is built around exactly that flow. What must come from `gtms create` is the file itself: the identifier, the initial template shape, and the placement in `gtms/test/cases/`. Do not create the file by hand, and do not ask an AI agent to spawn a new test case from scratch outside GTMS.

`gtms create` does three things that hand-stamping skips:

- Pre-generates a batch of unique `tc-XXXXXXXX` identifiers and rejects any test case spec whose frontmatter ID is not in the batch.
- Reads every `.md` guide at the top level of `gtms/test/guides/` (or the adapter's configured `guide-dir`) and hands them to the adapter -- as `{guides}` in a prompt-template adapter's prompt, or as `GTMS_GUIDES` for script adapters -- so the agent writes content that follows your project's authoring conventions.
- Validates the files it just produced: each carries a valid `test-case/v2` header, each ID is well formed, each comes from the batch GTMS handed the adapter, each matches its filename, and no two of those files share an ID. A file that fails any of these -- including one whose frontmatter cannot be parsed or which carries no `test_case_id` -- fails the run, and GTMS names the file and the reason. The check covers that one invocation's output -- not the rest of the folder, and not the project.

A hand-stamped test case spec lands on disk but has skipped all three. Downstream commands still find it -- they resolve it through its `test_case_id` like any other test case spec. There is no later check that an ID was ever issued by GTMS, so a unique, well-formed hand-stamped ID simply works. What is not caught at write time is a DUPLICATE: stamp an ID that another spec already claims, and nothing complains until the first command that has to act on it refuses, naming both files.

A test case spec is a markdown file with YAML frontmatter, stored under `gtms/test/cases/<folder>/`. Filename convention: `tc-XXXXXXXX-<slug>.md`. The body holds the test case content (preconditions, steps, expected results).

The frontmatter opens with a three-line format header, and GTMS reads only test case specs that carry it:

- `gtms_schema: "test-case/v2"` names the format version.
- `type: Test Case Spec` says what kind of document the file is. It is always exactly `Test Case Spec`.
- `test_type` holds the test category (`Functional`, `Integration`, `Security`, or your own). The category is an open value, not a fixed list.

After the header come `test_case_id` (the identity), `title`, `requirement`, `priority`, and `created`, plus any other fields the project's test case spec template declares. A test case spec without the header is refused, not guessed at: the command names the file and the line to add. A complete example, the rules for every field, and how to convert test case specs written by an earlier GTMS version are in GTMS test case OKF profile below.

Two identity rules to hold in mind:

- The `test_case_id` in the frontmatter is the identity. The `tc-XXXXXXXX` in the filename is a convenience for reading a folder listing and for tab completion. `gtms create` writes both and keeps them in step; if they later disagree, the frontmatter wins and the test case spec goes on working.
- Every `tc-XXXXXXXX` identifier must be unique across the entire project. Two checks bear on that, at different moments and with different reach.

**The two checks, kept apart.** They are separate mechanisms and it is worth knowing which one you are relying on:

- **When `gtms create` finishes**, it validates the test case specs the adapter just wrote: each ID came from the batch GTMS handed out, each is well formed, each matches its filename, and no two of those files share an ID. The scope is that one invocation's output. Files already sitting in the folder before the run are not part of it, and nothing scans the rest of the project. This is a contract with the adapter, not a uniqueness guarantee.
- **When a command is about to act on or show one test case** -- `automate`, `prime`, `execute`, `delete`, `reset`, `link`, and the single-test-case views `gtms status <tc-id>`, `gtms show <tc-id>`, `gtms map <tc-id>`, and `gtms triage --list <tc-id>` -- GTMS works out who owns the ID across the whole project. If two test case specs declare it, wherever they sit, the command stops before doing anything and names them:

```text
$ gtms delete login/tc-abc12345
✗ test case ID 'tc-abc12345' is ambiguous -- it exists in 2 places:
    gtms/test/cases/checkout/tc-abc12345-sample.md
    gtms/test/cases/login/tc-abc12345-sample.md
    Resolve the duplicate IDs (or use a form that targets a single spec) before targeting 'login/tc-abc12345'.
```

A folder-qualified target such as `login/tc-abc12345` is checked the same way, and `gtms map` applies that qualified check too.

"Not found" means one thing only: no test case spec body claims that ID. It is never how GTMS reports a problem it could not settle. If two test case specs claim the ID, or one that might claim it cannot be read, you get a refusal that says so and names the files -- not a report that the test case is missing.

One gap is worth knowing about. Nothing stops you WRITING a duplicate: hand-stamp a test case spec with an ID that already exists, or create one beside an existing test case spec, and no command complains at the time -- you find out at the next command that has to act on it. The folder and project views (`gtms status`, `gtms map`, `gtms gaps`, and `gtms triage --list`) find test case specs by the ID inside them too. They show every test case they can read, leave out a duplicated ID or a test case spec they cannot read, name each one on stderr, and exit 1 (see Troubleshooting). The commands that ACT on a single test case -- `automate`, `prime`, `execute`, and `triage --value` -- all resolve through the body ID and refuse the duplicate.

One related rule to know when you type a target: a trailing `/` or `\` always means "folder". `gtms delete tc-abc12345/` targets a folder named `tc-abc12345/`, which probably does not exist -- it does not delete the test case `tc-abc12345`. Drop the trailing separator to address the test case.

#### Reorganising test cases

The `test_case_id` in the frontmatter is the identity. You can move a test case spec between folders or rename the file with normal tools such as `git mv`, and it keeps working as long as that field stays the same.

Keep the `tc-XXXXXXXX-<slug>.md` filename convention where you can -- it is what makes a folder listing readable. It is a convention, not a rule GTMS enforces: `tc-1a2b3c4d-login-happy-path.md` can become `tc-1a2b3c4d-login-primary-flow.md`, or move to another case folder, and `gtms automate`, `gtms prime`, and `gtms execute` all still reach it as `tc-1a2b3c4d`. `gtms status`, `gtms map`, `gtms gaps`, and triage lists show it under that ID too.

One consequence to expect if you rename a file so that its filename carries a different `tc-XXXXXXXX` from its frontmatter. The ID in the filename is no longer an address. Targeting it reports the test case as not found, and that is the right answer -- no test case spec body claims it. Read the test case spec's `test_case_id:` and use that instead. The stamped artefact is named for the owning ID, so it can end up repeating the old one as part of its descriptive slug; the wiring record section below explains why that is deliberate.

Do not duplicate a `tc-XXXXXXXX` identifier in the same project. If you need a second scenario, create a new test case so GTMS gives it a new ID.

#### Wiring record

The wiring record ties a test case to a stamped automation script and to the adapter that should run it. Stored under `gtms/automation/wiring/`. Filename convention: `{tc-id}--{framework}.wiring.yaml`.

The file is plain YAML you can open in an editor to inspect, but don't hand-edit it: `gtms automate` and `gtms link` write it. `gtms execute` touches only `artefact-hash`: it settles a `pending` value on first run and, under the default `execute.on-script-change: accept`, records the hash of a changed script it accepts. A hand-edited hash will drift out of sync with the file it tracks. A freshly stamped wiring record looks like this:

```yaml
testcase: tc-1a2b3c4d
testcase-hash: 4f2e6b7c9a1d8f30
framework: bats
adapter: bats-runner
artefact: test/acceptance/login/tc-1a2b3c4d-login-happy-path.bats
artefact-hash: pending
```

The six fields:

- `testcase`: the `tc-XXXXXXXX` identifier.
- `testcase-hash`: a 16-character lowercase hex hash of the test case spec, captured when the wiring is stamped. `gtms link --refresh` recomputes it in place to confirm a deliberate test case spec edit. `gtms execute` never changes it.
- `framework`: the framework the script targets.
- `adapter`: the adapter to dispatch when `gtms execute <tc-id>` runs (bare form). This is what makes the bare execute possible.
- `artefact`: relative path to the test script the record links to.
- `artefact-hash`: a 16-character lowercase hex hash of the script content used for drift detection. When the built-in automate adapters stamp the record it starts as the literal string `pending` until first execute settles it; `gtms link` and external automate adapters record the real hash immediately, so an external adapter that stamps a skeleton records the skeleton's hash; under the default, the first execute after you fill it in accepts the change. `gtms execute` also records the new hash when it accepts a changed script. `gtms link --refresh` recomputes it to confirm a script edit, which only a project set to `execute.on-script-change: refuse` needs; a `pending` value stays `pending` so the first-execute bootstrap still applies.

When `gtms automate` first stamps a wiring record via the built-in `agent-automate` or `manual-automate` adapters, `artefact-hash` starts as the literal string `pending`. The wiring is fully valid in this state -- `gtms status` and `gtms gaps` treat it as wired. The first `gtms execute` reads the artefact, hashes it, and replaces `pending` with the real value. `--allow-stale` does not bypass that bootstrap.

In the wiring file itself, `pending` is a YAML literal in the `artefact-hash` field, not a separate status field. The status JSON does surface it: each per-framework entry carries `wiring_bootstrap: pending` until first execute flips it to `ready`.

How the artefact gets its name. `gtms automate` names it after the test case that OWNS the spec, followed by a descriptive slug taken from the spec's filename. For a normally named spec these are the same thing: `tc-1a2b3c4d-login-happy-path.md` gives `tc-1a2b3c4d-login-happy-path.bats`. If you rename a spec file without changing its `test_case_id:`, the identity still comes from the frontmatter, so the artefact is named for that -- `tc-aaaaaaaa-file.md` declaring `tc-bbbbbbbb` produces `tc-bbbbbbbb-tc-aaaaaaaa-file.bats`. That looks redundant, and it is deliberate: shortening it to `tc-bbbbbbbb-file.bats` would mean GTMS guessing which part of your filename belongs to some other test case, and a wrong guess lets one test case's cleanup delete another's script.

The reason `pending` exists: at stamp time the artefact (the test script the wiring points at, e.g. `tc-1a2b3c4d-login-happy-path.bats`) is still a template skeleton, and the agent or tester has not yet filled it in. Deferring the hash to first execute lets that authoring happen before GTMS captures the value it will drift-check against later.

#### Manual result files

The prime path stamps a result file at `gtms/manual/records/<tc-id>--manual.result.yaml`. It is the file the human or the agent fills with `result: pass`, `result: fail`, or `result: skip`. Along with the outcome, the file carries a hash of the test case spec at prime time (so GTMS can flag drift if the test case is edited afterwards) and metadata snapshots captured from the test case.

A freshly stamped manual result file looks like this (this one was primed with `--run nightly`):

```yaml
# yaml-language-server: $schema=../../schemas/manual-result.schema.json
# -- GTMS contract (do not edit) ------------------------------------------
test_case_id: tc-1a2b3c4d
test_case_hash: 4f2e6b7c9a1d8f30
framework: manual
run: "nightly"

# -- OVERALL RESULT -------------------------------------------------------
result:

# -- Optional metadata ----------------------------------------------------
title: "Login page rejects empty password"
requirement: "REQ-42"
priority: "high"
test_type: "functional"
branch: feature/login

# -- Steps (optional) -----------------------------------------------------
steps:
```

The comment lines are part of the stamped file: the `yaml-language-server` directive wires up editor validation against the schema, and the "do not edit" marker fences the contract block.

The key fields:

- `test_case_id`: the `tc-XXXXXXXX` identifier the result is anchored to.
- `test_case_hash`: 16-character lowercase hex hash of the test case spec at prime time. Lets GTMS flag a test case spec that changed between prime and execute, and mark a recorded result whose test case spec was edited later.
- `framework`: always `manual` for prime-path results.
- `run` (optional): the run name, present when the file was primed with `--run`. GTMS writes the line at prime. To move the result to another run, see "The run label (`--run`)".
- `environment` (optional): the environment name, present when the file was primed with `--env`. It sits in the contract block on the line after `run`. GTMS writes it and you do not edit it (see "The environment (`--env`)", which shows the block with both lines).
- `result`: the outcome the tester or agent enters -- `pass`, `fail`, or `skip`. Empty on a freshly stamped file.
- `title`, `requirement`, `priority`, `test_type`, `branch`: metadata snapshots captured at prime time.
- `steps` (optional): per-step results. Each step you write needs three fields -- `step`, `name` and `status` -- and `status` must be exactly `pass`, `fail` or `skip`. `gtms execute` refuses a result file whose step is missing one of the three (or whose `executed_by`, `skip_reason` or `defect` is the wrong shape), names the file, and the step when the message is about one field of a step, and records nothing, so you can fix it and run again. Leaving `steps` out entirely is fine. Full schema in `gtms/schemas/manual-result.schema.json`.

The source templates GTMS uses to stamp these files live in `gtms/manual/templates/`. Two ship per project: `manual-result.template.yaml` (read by `manual-prime`) and `agent-result.template.yaml` (read by `agent-prime`). Day-one content is identical; the two files exist so the manual and agent paths can diverge later without you having to touch the adapter. The stamped per-test-case files live in `gtms/manual/records/`.

The file under `gtms/manual/records/` is the live file: the working sheet for the next result. Each time `gtms execute` records a manual result (`pass`, `fail` or `skip`), GTMS also keeps a copy of the file as it read it, beside that result's execution record: `gtms/execution/<task-id>--<tc-id>.manual-result.yaml`. There is one copy for each recorded result, and GTMS finds it from the execution record's name (`.results.yaml` becomes `.manual-result.yaml`). Commit the copies with the execution records. `gtms status <tc-id> --run <name>`, and `gtms compare` when its target is a single test case, show the copy of the result they are showing, never the live file. A folder or whole-project `gtms compare` table shows results only; with `--json` it carries each pair's evidence. So a later `gtms prime --force` changes the live file and leaves every copy as it was.

Two things to know about a copy:

- **It holds what GTMS read before the adapter ran.** Anything a script adapter changes in the live file during the execute is not in the copy. With `--reassign-run`, the copy carries the new run name.
- **On screen, GTMS prints it as plain text.** Control characters are replaced, tabs become spaces, and line breaks in notes and skip reasons are kept as separate lines. `--json` carries the text unchanged. An unquoted number, `true`/`false` or date in the file (`step: 1`, for example) is read as text.

#### Execution result files

Each `gtms execute` writes a per-test result file at `gtms/execution/<task-id>--<tc-id>.results.yaml` (e.g. `task-dc2d838e--tc-1a2b3c4d.results.yaml` -- the IDs carry their own prefixes). This is the committed pipeline record: the answer to "what exactly ran?" that a reader on another clone gets from the file alone.

The execution result file for a script's result looks like this:

```yaml
schema_version: "0.1"
task_id: task-dc2d838e
framework: bats
adapter: bats-runner
executed_by: Priya Tester
started_at: "2026-12-15T17:37:15Z"
completed_at: "2026-12-15T17:37:15Z"
artefact: test/acceptance/tc-1a2b3c4d-login-happy-path.bats
artefact_hash: 596cf055f2534626
git_commit: e0a2d559a2cd2e19bae3e8b9ed4559f1732f9192
git_dirty: false
results:
    - tc_id: tc-1a2b3c4d
      outcome: pass
      result_reported: true
      message: All 1 tests passed
      adapter: bats-runner
```

The file for a prime-path result, primed with `--run nightly --env staging`, looks like this:

```yaml
schema_version: "0.1"
task_id: task-0a9a40d0
framework: manual
adapter: manual-execute
run: nightly
executed_by: Priya Tester
environment: staging
started_at: "2026-12-15T17:38:13Z"
completed_at: "2026-12-15T17:38:14Z"
artefact: gtms/manual/records/tc-a1b2c3d4--manual.result.yaml
test_case_hash: 6986a518cb0fce75
git_commit: 75d51ef63a83de0e273704e61239c57c31267f93
git_dirty: false
results:
    - tc_id: tc-a1b2c3d4
      outcome: pass
      result_reported: true
      message: 'Manual execute recorded: tc-a1b2c3d4 -> pass'
      adapter: manual-execute
```

GTMS writes each fact only when it knows it. A missing field means "not known", not "no".

The key fields:

- `schema_version`: version stamp for the file format.
- `task_id`: the `task-XXXXXXXX` identifier for the run.
- `framework`, `adapter`: what produced the result.
- `run` (optional): the run name. Present when the execute was given one with `--run`, or the primed result file carried one.
- `environment` (optional): the environment the result was recorded under. Present only when one was given: with `--env`, or by the primed result file.
- `executed_by` (optional): who ran the test. GTMS works this name out when the execute starts -- the `--executed-by` flag, then the `GTMS_EXECUTED_BY` environment variable, then the checkout's git `user.name` -- and writes it here so it travels with the repository (a fresh clone or a reset still has it). It is free text and is omitted when no name can be worked out. An adapter cannot change it: a name an adapter writes into its handoff is replaced by the one GTMS worked out. To control which name is recorded, set `--executed-by` or `GTMS_EXECUTED_BY`.
- `artefact`: relative path to the test artefact that was executed. For a script result it is the test file the test case is linked to (the wiring record names it), so it always matches the hash below; a path an adapter happens to report is not written here. For a prime-path result it is the manual result file.
- `artefact_hash` (optional): for a script result, the 16-character hash of the test file that ran. It says which version of the test file produced this result, so a run of a temporarily edited file can be told from the next run's -- and because the record is committed, that survives a fresh clone and `gtms reset`. A prime-path result has `test_case_hash` instead (never both). When GTMS could not tell which version of the linked file ran, it leaves out both `artefact` and `artefact_hash`, still records the result, and prints a warning.
- `test_case_hash` (optional): for a person's or an agent's result (the prime path), the 16-character hash of the test case spec the result was recorded against, as the manual result file held it at execute. There is no `artefact_hash`. It is absent when the manual result file had no `test_case_hash` line.
- `git_commit`, `git_dirty` (optional): the commit the project was at when GTMS recorded the result, and whether git reported uncommitted changes at that moment -- not the state the test ran against. `git_dirty` is `true` when the repository has any uncommitted change *outside* the folders GTMS writes into (`.gtms/`, and `tasks/`, `execution/`, `manual/records/` and `triage/` under your GTMS data folder): a changed, staged, deleted or conflicted file, or a new file that is not ignored. A link record under `automation/wiring/` counts, so the first run after `gtms link` or `gtms automate` reads `true` until the link record is committed. `git_dirty` is `false` when the only uncommitted files are GTMS's own. When GTMS could not tell, only `git_commit` is written. In a repository with no commit yet the record carries neither, and it never carries a git branch.
- `started_at`, `completed_at`: ISO 8601 timestamps for the run.
- `results`: one entry per test case (in v1, always exactly one). Each entry carries `tc_id`, `outcome` (`pass`, `fail`, `skip`, `error`), an optional `message`, the `adapter` that ran, and an optional `result_reported`. `result_reported` is `true` when the run reported an outcome (`pass`, `fail`, `skip`, or a real `result: error`) and `false` when the run errored and reported no outcome at all -- an adapter that crashed, for example. Both leave `outcome: error`, so `result_reported` is the only way to tell "the test reported an error" from "the run never reported" (and `gtms triage --run` refuses the second). The schema reserves additional per-test fields (`stdout`, `stderr`, `duration_ms`, `stack_trace`, `steps`, `retries`, `attachments`, `links`, among others) for richer framework output; in v1 GTMS writes only the fields shown.

Attachment files themselves (screenshots, videos, traces) live under `gtms/execution/attachments/` and are gitignored -- the paths in the result file survive the commit but the binary artefacts stay local.

A record written by `gtms import`, and a record written before these fields existed, has none of these six fields: `artefact_hash`, `test_case_hash`, `git_commit`, `git_dirty`, `result_reported` and `environment`. An imported record has no `executed_by` either. GTMS reads such a record as before.

Which commands read these files depends on the view:

- **The by-run views** -- `gtms status --run`, `gtms status --no-run`, `gtms compare`, and `gtms triage --run` -- take their results from these files and nothing else. They work on a fresh clone and after `gtms reset`.
- **The plain views, for a script's result** -- `gtms status`, `gtms map` and `gtms gaps` without `--run` -- do not read these files. They take the result from the wiring record and the latest finished execute handoff in `.gtms/results/` (see Handoff results below). That folder is gitignored, so on a fresh clone the plain view shows a script's test case as not yet executed until it is executed there.
- **The plain views, for a prime-path result** read these files to tell whether the result in the manual result file is recorded, who ran it, and under which run and environment. Those files are all committed, so a prime-path result shows on a fresh clone.

#### Handoff results

Every action command's adapter writes a handoff result to `.gtms/results/<task-id>.handoff.yaml` (e.g. `task-0051f589.handoff.yaml`). This is the GTMS-to-adapter protocol file: GTMS pre-populates the identity fields at handoff time, the adapter fills in the outcome and summary, and GTMS reads that back to build the pipeline record.

A completed handoff result looks like this:

```yaml
task: task-0051f589
command: create
target: extend-mode3-execute-wiring-bypass
adapter: agent-create
mode: sync
created: "2026-06-13T07:30:22Z"
completed: "2026-06-13T07:30:22Z"
status: complete
result: pass
artefact: gtms/test/cases/extend-mode3.../tc-258d807e-explicit-agent-script-bypasses-wiring.md
attempts: 1
summary: "Captured 1 file(s): tc-258d807e-explicit-agent-script-bypasses-wiring.md"
```

The example groups the keys for reading; GTMS rewrites a completed handoff with its keys alphabetised.

The key fields:

- `task`: the `task-XXXXXXXX` identifier for the run.
- `command`, `target`: the command that ran and what it targeted (a folder, a `tc-XXXXXXXX`, etc.).
- `adapter`, `mode`: which adapter ran and whether it was `sync` or `async`.
- `created`, `completed`: ISO 8601 timestamps for when GTMS stamped the file and when the adapter finished.
- `status`: adapter execution state -- `pending`, `in-progress`, `complete`, or `error`.
- `result`: test outcome -- `pass`, `fail`, `skip`, or `error`. Orthogonal to `status`: a `status: complete` handoff with `result: fail` means the adapter ran cleanly and reported a failing test. How an adapter chooses the outcome is its own business; the shipped Playwright runner reads Playwright's JSON report rather than the process exit code, so a run in which every selected test skipped, or in which some passed and some skipped with none failing, is `result: skip`, while no tests discovered, an interrupted run, or a report that is missing, malformed or unrecognised is `status: error` with no result. The exit code still appears in the summary as diagnostic context.
- `artefact`: relative path to the file the adapter produced.
- `attempts`, `summary`, `log`: adapter-supplied detail. When `log` is truncated by GTMS, `notes-spill` points to the full log.
- `git-branch`, `git-commit`, `git-dirty`: git context stamped by GTMS when the handoff is created.

Because `.gtms/` is gitignored, handoff files do not travel with the repo -- they are local execution state. Each run writes its own file, and the latest terminal execute handoff per test case and framework is what `gtms status` reads for the result column; `gtms delete` and `gtms reset` prune them.

GTMS replaces a handoff in one step. After a crash, a full disk or a write error, the file is the complete old document or the complete new one, not a partial one. A failure just after the new file lands can leave the complete new file in place while the command still reports an error. This covers the writes GTMS makes. A script adapter that writes its handoff itself is responsible for its own writes.

Keep `.gtms/results/` an ordinary folder inside the project, or a link to a folder inside the project, and keep each handoff an ordinary file. GTMS refuses to read or write a handoff that is a symbolic link, a hard link, a folder, a FIFO, a device or a socket. It also refuses a `.gtms/results/` that resolves outside the project or that it cannot inspect. A refused handoff is never shown as a result. A project you reach through a link works normally. See "GTMS refuses a handoff or the results directory" under Troubleshooting for the messages and the fixes.

While GTMS replaces a handoff, it stages the new version beside it as `<handoff filename>.tmp-<16 lowercase hexadecimal characters>`. An interrupted write can leave that staging file behind. Readers ignore it, and `gtms reset` and `gtms delete` remove it along with its handoff. Other files with `.tmp-` in their names are not GTMS staging files, and GTMS leaves them alone.

The durable pipeline record for an automate-path run lives in Execution result files above; for a prime-path run, in Manual result files. The handoff file is the protocol handshake between the two.

#### Task files

Each action-command invocation stamps a task file at `gtms/tasks/<state>/task-XXXXXXXX-<command>-<target>.md`. The file is Markdown with YAML frontmatter -- the frontmatter records the identity of the run, and the body is where an adapter or a human can attach notes if the command needs them.

A completed task file looks like this:

```markdown
---
id: task-0007f342
type: execute
target: tc-1a2b3c4d
adapter: bats-runner
status: complete
created: "2026-05-08T05:57:13Z"
branch: integration
framework: bats
---
```

The key fields:

- `id`: the `task-XXXXXXXX` identifier.
- `type`: the command that ran -- `create`, `automate`, `prime`, or `execute`.
- `target`: what the command targeted (a folder name, a `tc-XXXXXXXX`, or a requirement ID depending on the command).
- `adapter`: the adapter that ran.
- `status`: where the task is in its lifecycle -- `pending`, `in-progress`, `in-review`, `complete`, or `error`. The file lives in the subdirectory that matches this value.
- `created`: ISO 8601 timestamp for when GTMS stamped the file.
- `branch`: the git branch the task ran on.
- `framework` (automate, execute, and prime): the framework label for the run.
- `error` (optional): populated when the task ends in the `error` state.
- `executed_by`, `environment` (optional): identity and environment metadata that ride the task through to the pipeline record.
- `reference` (optional): the create `--reference` value or the automate source path; recorded on the task only.

Files move between the state subdirectories as the task progresses. The status subcommands (`gtms create status`, `gtms automate status`, `gtms execute status`) read these files.

### GTMS test case OKF profile

A GTMS test case spec follows the `test-case/v2` format. That format is GTMS's profile of the Open Knowledge Format (OKF) v0.2: each test case spec GTMS creates is also a valid OKF concept, so other OKF tools can read it. This section is the full definition of the format and of what GTMS promises about it.

#### Exact schema

A test case spec is a UTF-8 Markdown file: a YAML frontmatter block, then a Markdown body. This is the frontmatter GTMS writes for a new test case:

```yaml
---
gtms_schema: "test-case/v2"
type: Test Case Spec
test_type: Functional
test_case_id: tc-12345678
title: Example
requirement: REQ-001
priority: Medium
created: 2026-09-19
---
```

The three header keys follow exact rules:

- **`gtms_schema`.** Required. Its value must be the string `test-case/v2` exactly. GTMS writes it as the first key; only YAML comment lines straight after the opening `---` may come before it. When reading, GTMS accepts it anywhere in the frontmatter, but never works out a missing `gtms_schema` from the other fields.
- **`type`.** Required. It must be exactly `Test Case Spec`, including case and spaces. It says what kind of document the file is. It is not the test category.
- **`test_type`.** Required. The test category, as a non-empty string. GTMS checks only that it is not empty or blank, and otherwise keeps it exactly as written. Any category is allowed. `Functional` is what GTMS writes when it has no category to use; it is a default, not a list of allowed values.

The other fields GTMS reads are:

| Field | Required | Kind | Meaning |
|-------|----------|------|---------|
| `test_case_id` | Yes | single value | The test case identity, and the key every other record joins on |
| `title` | No | single value | Human-readable title |
| `requirement` | No | single value | The requirement this test case covers; absent or empty means unlinked |
| `priority` | No | single value | GTMS priority |
| `created` | No | single value | When the test case was created |
| `tags` | No | list of single values | Your own categorisation |
| `updated` | No | single value | A timestamp you maintain yourself |
| `status` | No | single value | Older GTMS lifecycle field, kept for compatibility; not an OKF lifecycle field |
| `meta` | No | mapping | Free-form annotations; GTMS keeps their contents as they are |

For a new test case, let GTMS allocate the `test_case_id`. The form GTMS allocates is `tc-` followed by eight lowercase hexadecimal characters. An existing ID is valid if it is `tc-` followed by lowercase letters and digits, optionally followed by further groups of lowercase letters and digits, each introduced by one or two hyphens -- for example `tc-77777777--legacy`. Upper-case letters, underscores, dots, spaces, path separators, and shell characters are not valid. When you convert an existing test case spec, keep its valid ID unchanged so the records that point at it still match.

A few rules settle edge cases:

- **Empty values.** These rules apply to `test_case_id` and the optional fields; the three header keys have their own reasons, listed in the next section (an empty `gtms_schema`, for example, is reported as malformed, not missing). A key with no value, `~`, or `null` counts as absent. For a single-value field, an empty string (`""` or `''`) also counts as absent, never as the wrong kind. An empty `requirement` still means unlinked.
- **Values are kept as written.** A number, `true`/`false`, or a date is a valid single value, and GTMS keeps it exactly as you wrote it.
- **Lists and mappings.** Each `tags` entry must be a single value; an empty entry is the wrong kind. An empty string is the wrong kind for `tags` and `meta`, but an empty list (`[]`) or empty mapping (`{}`) is valid.
- **Key order.** GTMS writes `gtms_schema`, `type`, `test_type`, `test_case_id`, `title`, `requirement`, `priority`, `created`, then any other keys as you wrote them. `priority: Medium` and the `created` date are defaults GTMS fills in, not requirements. `name` is not a field GTMS reads; if present, it is kept as an unknown key.
- **Start of file.** One UTF-8 byte order mark (BOM) is allowed as the very first bytes. After it, the opening `---` must be the first line. Blank lines before it, a second BOM, or any other text before it make the frontmatter malformed. A `---` line may end with spaces, tabs, or a Windows line ending.
- **Aliases in keys.** Under `meta` you can use YAML anchors and aliases (`&name`, `*name`), merge keys (`<<: *name`), and list or mapping keys. GTMS limits how far it follows aliases inside keys. Across one test case spec, the keys may expand to at most 100,000 YAML nodes in total, nest at most 64 levels deep, and expand to at most 1 MiB (1,048,576 bytes) in total. A key over any of these limits makes the frontmatter malformed. So does a key whose alias refers back to itself (`? &k [1, *k]`). An alias that refers back to itself is still valid in a value (`a: &a [1, *a]`). Ordinary keys use a tiny fraction of these limits. For a test case spec already in your project, a key over a limit is reported like any other frontmatter that cannot be parsed.
- **Unknown keys.** You can add your own keys, and OKF keys such as `description` or `resource`. GTMS does not reject a test case spec for having them, and anything that rewrites the frontmatter keeps them.

#### What happens when a test case spec does not match

GTMS checks a test case spec in two places, and names the file both times.

**When `gtms create` finishes**, it checks the files the adapter just wrote. A file that fails is reported under a `Task failed` line as `    <file>: <reason>`, and the create task fails. The reasons for a format problem are:

- No frontmatter block:
  `no frontmatter block: expected a leading YAML frontmatter block`
- `gtms_schema` missing:
  `missing schema discriminator: key 'gtms_schema' is absent`
- `gtms_schema` empty or not a single value:
  `malformed or empty schema discriminator: key 'gtms_schema' has <kind> value`
  where `<kind>` is `null`, `empty string`, `sequence`, or `mapping`.
- `gtms_schema` names another version:
  `unsupported schema version: key 'gtms_schema' has value '<value>'; expected 'test-case/v2'`
- `type` wrong or missing:
  - `wrong concept type: key 'type' has value '<value>'; expected 'Test Case Spec'`
  - `wrong concept type: key 'type' has value absent; expected 'Test Case Spec'`
  - `wrong concept type: key 'type' has <kind> value; expected scalar 'Test Case Spec'` where `<kind>` is `sequence` or `mapping`.
- `test_type` missing or empty:
  - `missing or empty test category: key 'test_type' has value absent; expected a non-empty scalar string`
  - `missing or empty test category: key 'test_type' has empty string value; expected a non-empty scalar string`
  - `missing or empty test category: key 'test_type' has whitespace-only value; expected a non-empty scalar string`
  - `malformed YAML: key 'test_type' has <kind> value; expected a non-empty scalar string` where `<kind>` is `sequence` or `mapping`.
- The same key twice:
  `duplicate YAML key: key '<key>' appears more than once`
- A field of the wrong kind:
  `wrong-type retained field: key '<key>' is declared <declared-kind> but has <found-kind> value`
  where `<declared-kind>` is `scalar`, `sequence of non-null scalars`, or `mapping`, and `<found-kind>` is `scalar`, `sequence`, `mapping`, `null element`, or `empty scalar`.

Those are all the format reasons. `gtms create` also checks each file's ID and filename, and those checks keep their own reasons:

- `could not parse frontmatter: <parser error>`. A key that breaks the alias limits above is reported here, with one of these in place of `<parser error>`:
  - `a mapping key contains a cyclic alias reference`
  - `a mapping key nests deeper than the 64-level limit`
  - `mapping key identities exceed the 100000-node expansion budget`
  - `mapping key identities exceed the 1048576-byte rendered-identity budget`
- `frontmatter is missing required field 'test_case_id'`
- `frontmatter test_case_id '<id>' does not match expected format tc-{8hex}`
- `frontmatter test_case_id '<id>' does not match filename ID '<id>'`
- `frontmatter test_case_id '<id>' is not in the pre-generated batch`
- `duplicate test_case_id '<id>' (also used by <file>)`
- `filename matches tc-{8hex} prefix but is not a valid shape (expected tc-{8hex}.md or tc-{8hex}-slug.md)`

A create that fails this check prints `Created spec failed validation.` under the `Task failed` line, and GTMS keeps the rejected output out of the test cases folder:

- **A file GTMS can prove this create wrote** -- its filename uses an ID GTMS generated for this create -- is moved, unchanged, to `<gtms folder>/tasks/error/<task-id>/artifacts/`. `<gtms folder>` is `gtms/` unless you renamed it. GTMS prints `Rejected output preserved at: <path>` for each one.
- **Valid test case specs from the same create stay** in the test cases folder.
- **Any other rejected file stays where it is**, and GTMS names it with the reason: a file it cannot prove this create owns, a file that is not a regular file (a symbolic link, for example), or a path outside the project.
- **A move that fails** is reported as `Rejected output could not be preserved and remains at: <path> (<reason>)`.

A file GTMS cannot prove it owns is reported as `Rejected output was left in place because GTMS could not prove this create owns it: <path>. Inspect concurrent create activity, then repair or remove the file if appropriate.` Because the files GTMS owns leave the test cases folder, `gtms status`, `gtms map`, and `gtms gaps` keep working after a failed create.

When the reason is a missing or out-of-date format header -- no frontmatter block, or a `gtms_schema` that is missing, empty or malformed, or names another version -- GTMS also names what produced the file:

- **A template or create script that `gtms init` shipped.** The hint reads `the invalid header was produced by <file>. Run gtms init --force to refresh this project's scaffold with its recorded or detected preset.` A project created with an earlier GTMS version still holds the earlier templates and scripts; the refresh is described under `gtms init` in the Command Reference.
- **The demo create script.** The hint ends `refresh it with gtms init --force --demo.`
- **Your own create adapter.** GTMS names the adapter (and its script, if it has one) and tells you to update it so its output declares `gtms_schema: "test-case/v2"`. Running `gtms init` does not change your adapter, so GTMS does not suggest it.

**For a test case spec already in your project**, commands that act on a test case (`prime`, `automate`, `execute`, `link`, `reset`, `delete`, and the single-test-case views such as `gtms status <tc-id>`) refuse when a test case spec they need does not match. The folder and project views (`gtms status`, `gtms gaps`, `gtms map`, and `gtms triage --list`) still show the valid test cases, name each one that does not match on stderr, and exit 1. A bad test case spec affects a command only when it is in that command's folder, its filename names the ID you asked for, or it declares that ID; a bad file elsewhere does not block you. The one exception is `gtms map <tc-id>`: an unreadable test case spec cannot be placed in a requirement group, so map checks for them across the whole project and exits 1 if it finds one, even though the target's group still prints.

The stderr line takes one of two forms. When GTMS can read a valid `test_case_id`:

```text
✗ ownership of test case ID '<id>' cannot be proved from <path>: <repair>.
```

When it cannot:

```text
✗ ownership of a candidate spec under <folder>/ cannot be proved from <path>: <repair>.
```

The `<repair>` part tells you exactly what to change:

| Problem | Repair |
|---------|--------|
| No frontmatter block | `add a leading YAML frontmatter block in <path>, or remove the file` |
| `gtms_schema` missing (a test case spec from an earlier GTMS version) | `add gtms_schema: "test-case/v2" in <path>, or remove the file` |
| `gtms_schema` empty, malformed, or another version | `set gtms_schema to "test-case/v2" in <path>, or remove the file` |
| `type` wrong, including a `type` that still holds the category | `set type to Test Case Spec in <path>, or remove the file` |
| `test_type` missing or empty | `set test_type to a non-empty category in <path>, or remove the file` |
| The same key twice | `remove duplicate YAML key '<key>' in <path>, or remove the file` |
| A field of the wrong kind | `set '<key>' to its declared <declared-kind> in <path>, or remove the file` |
| No `test_case_id` | `add a test_case_id to <path>, or remove the file` |
| Frontmatter that cannot be parsed | `repair the malformed YAML frontmatter in <path>, or remove the file` |
| An invalid `test_case_id` | `correct the invalid test_case_id in <path> so it matches tc-<hex>[--suffix], or remove the file` |
| A file GTMS cannot read | `restore readability (permissions/encoding) of <path>, or remove the file` |

#### What the format covers

The folder `gtms/test/cases/` is the OKF bundle, and its subfolders only organise it; a subfolder is not itself a test case. GTMS guarantees this format for the `tc-*.md` test case specs it creates.

The `test_case_id` in the frontmatter is the identity; the filename is a convenience. If two test case specs declare the same ID, or a file that may declare an ID cannot be read well enough to tell, the command stops and names what it found rather than picking one. A renamed file that carries a `test_case_id`, or a malformed `tc-*.md` file, still counts in those checks.

At every level under `gtms/test/cases/`, a file named exactly `index.md` or `log.md` is reserved for your own bundle notes. GTMS ignores both: it does not read, check, or repair them, and adding a `test_case_id` to one does not make it a test case. GTMS also does not check or repair a `README.md`, notes, or any other file of yours that is not a test case spec. GTMS does not create or maintain `index.md` or `log.md`.

GTMS does ship an optional starter skill for the `index.md` half of that work, `gtms-okf-index`, scaffolded into `gtms/skills/` by `gtms init` and listed by `gtms skills`. It is an agent workflow, not a GTMS command: an AI agent you install it into writes and refreshes the `index.md` navigation files itself, with its own file tools, so GTMS still never creates or maintains them. The skill reconciles membership against `gtms status -r --json` and `gtms map --json` (both must exit zero first), discovers the active cases tree from the single `.gtms-root` sentinel, rebuilds the whole qualifying tree, and only ever touches an `index.md` it owns -- one that begins with the marker `<!-- gtms-okf-index: generated -->` and keeps your summary between `<!-- gtms-okf-index: summary -->` and `<!-- gtms-okf-index: /summary -->`. It never edits a test case spec or `log.md`, and GTMS's own reads are unchanged: `index.md` stays reserved and ignored.

A second non-pipeline starter skill, `gtms-compare`, is scaffolded the same way and listed by `gtms skills`. It builds a shareable HTML page from `gtms compare` that shows two sets of results side by side (see "Comparing two sets of results: `gtms compare`"). Like `gtms-okf-index` it is an agent workflow, not a GTMS command: it reads what GTMS recorded and writes only the page.

For a large repository, or one whose index is refreshed often, the agent workflow gets slow, and a project-owned deterministic script is the better long-term strategy. GTMS does not ship that script -- it is your project's own code. Such a script should declare and check its runtime rather than assume Python or another interpreter is present; discover the single regular direct-child `.gtms-root` and use its `test/cases` tree instead of hard-coding `gtms/test/cases`; reconcile membership with GTMS's admitted-case JSON views and require every GTMS read to exit zero before writing; never follow a linked directory while scanning; rebuild the whole qualifying graph idempotently and link only to indexes it creates; preserve the marked summary block and touch only marked `index.md` files, never a test case spec or `log.md`; refuse linked, hard-linked, non-regular or escaping destinations and write atomically; report every partial failure with a non-zero exit; and be tested on every platform the project supports.

GTMS makes no promise about OKF conformance for your own files. For the whole `gtms/test/cases/` tree to conform, every other Markdown file there needs its own frontmatter with a non-empty `type`; GTMS does not add or check it.

Wiring records, results, task files, handoffs, adapters, and automation scripts are not part of the bundle.

#### Optional fields

The optional fields in the table above keep their usual GTMS meaning. `status` is an older GTMS field, not an OKF lifecycle field. GTMS writes no OKF provenance, trust, lifecycle, freshness, or attestation field, and does not check those fields if you add them.

GTMS accepts and keeps unknown keys, including OKF keys such as `description` and `resource`. Keeping a key does not mean GTMS checks, interprets, or maintains it.

#### Compatibility

This format targets OKF v0.2. GTMS promises that each test case spec it creates conforms on its own: it has frontmatter that parses and the required non-empty OKF `type`. GTMS does not promise that the whole bundle conforms.

GTMS reads only `test-case/v2` test case specs. The unversioned format written by earlier GTMS versions (v0.3.3 and before) is not read, and there is no compatibility mode. No command converts a test case spec for you: reading, executing, linking, resetting, deleting, priming, automating, and listing all leave the file as it is. There is no `gtms validate --okf` command.

Adapters and templates see the test category under its new name: `GTMS_TEST_TYPE` in an adapter's environment, `${TEST_TYPE}` in the built-in manual result template and the scaffolded prime scripts, and `test_type` in result metadata. The old `GTMS_TC_TYPE`, `${TC_TYPE}`, and a category-valued result `type` are gone.

#### Converting test case specs from an earlier version

Commit or back up the project before you convert it, so you can compare or roll back if anything goes wrong.

Before you upgrade, run `gtms status -r` with your current GTMS version and resolve anything it shows as stale. The last step below refreshes the stored hashes, so it would otherwise quietly accept an unrelated change to an automation script.

To convert one test case spec by hand:

1. Open the file (`gtms/test/cases/<folder>/tc-XXXXXXXX-*.md`). Keep the Markdown body and the existing fields.
2. Add `gtms_schema: "test-case/v2"` and `type: Test Case Spec` as the first two lines of the frontmatter, straight after the opening `---` (and after any YAML comment lines there).
3. Change the old category line from `type: <category>` to `test_type: <category>`, keeping the value exactly, and move it straight after the two new lines. If there was no category, add `test_type: Functional` or your own category.
4. If the file has no `title` but has a `name`, copy the `name` value into a new `title` field. `name` can stay; GTMS keeps it as an unknown key.
5. Check the rest: one valid `test_case_id`, no key written twice, every field of the kind shown in the table above, and the opening `---` on the first line.
6. After converting the test case specs in a folder, refresh their wiring records, because editing a test case spec changes its hash. `gtms link --refresh` honours `--dry-run`, so preview first:

   ```bash
   gtms link --refresh <folder> -r --dry-run   # preview
   gtms link --refresh <folder> -r
   ```

To convert many test case specs at once, give an AI coding agent these steps as the rule and ask it to apply them across `gtms/test/cases/`. It is a mechanical edit of the first lines of each file. Review the `git diff` before you commit: only the header lines of each test case spec and the `testcase-hash` lines of the wiring records should change. Then run `gtms status -r` to confirm nothing is refused or stale.

Converting the test case specs is half the upgrade. A project created with an earlier GTMS version also holds the templates and scripts `gtms init` wrote back then, and they still produce the old header, so the next `gtms create` fails. Refresh them after converting:

1. Run `gtms init --force`. GTMS uses the preset it recorded for the project, or detects it, so you do not name one. For a project created with `gtms init --demo`, run `gtms init --force --demo` instead.
2. Read the output. A `Note: Upgraded <file> to the current shipped version.` line means that file was replaced. A warning that names a `.gtms-new` file means you had edited that file: GTMS kept your copy and wrote the current version beside it, so merge the two by hand.
3. Your `gtms.config` is kept and merged, not rewritten: the refresh adds only genuinely new keys and leaves your own entries, comments and unknown keys in place. If the merge changes the config it names the backup it wrote (`gtms.config.bak`); with today's presets a customised config is usually left unchanged, so there is often no backup.
4. Run `gtms create` again.

The same command works in a project whose GTMS folder you renamed: GTMS refreshes the files in that folder and does not create a second `gtms/` folder. The `gtms init` entry in the Command Reference lists every file the refresh covers.

If you need help migrating an existing project, contact us through [www.TestManagement.com](https://www.testmanagement.com).

#### Timestamps

GTMS writes no OKF timestamp field. `created` and `updated` are GTMS fields, not OKF timestamp fields, and GTMS keeps any value in them as written. The built-in and scaffolded create adapters fill `created` with the current date as `YYYY-MM-DD`; that is a default, not a requirement.

OKF itself requires every OKF timestamp field (such as `last_modified`, `usage_window`, `stale_after`, and `generated.at`) to be an ISO 8601 date and time with an explicit time-zone offset. That rule would apply if GTMS ever mapped `created` or `updated` to an OKF timestamp field.

#### Sources

This format targets OKF version 0.2, as published in two upstream repositories:

- [GoogleCloudPlatform/knowledge-catalog](https://github.com/GoogleCloudPlatform/knowledge-catalog), file `okf/SPEC.md`, commit `3fcbb9f828c2f23d109c855ee403c3a4c81f3a96`, retrieved 2026-08-11.
- [GoogleCloudPlatform/open-knowledge-format](https://github.com/GoogleCloudPlatform/open-knowledge-format), file `SPEC.md`, commit `ad30107c31c06aec8a7d5636e0d1058118604e6f`, committed 2026-08-21.

Where the two differ on timestamps, the later `open-knowledge-format` commit applies.

### Configuration

`gtms.config` is the project's configuration file. It is committed to the repo (it is written at the repo root, alongside the `gtms/` parent) and is plain YAML.

The file has three main surfaces:

- `project`: identifying metadata -- `name` and `repo` (a path like `org/repo`). Both are required; GTMS ignores any other keys you add here. When `gtms init` cannot work out a repository path, it writes the reserved value `no-origin-remote` into `repo` rather than inventing one -- see `gtms init` in the Command Reference.
- `adapters`: configured adapters, keyed by command (`create`, `automate`, `prime`, `execute`) and then by adapter name. The shipped presets register script-tier alternatives here as opt-in slots; Mode 2 configured adapters also live here.
- `defaults`: per-command default adapter names. `defaults.prime`, `defaults.create`, `defaults.automate`, and `defaults.execute` are supported.

The shape `gtms init --preset manual` scaffolds (abbreviated):

```yaml
project:
  name: "my-project"
  repo: "org/repo"

guidance: true

adapters:
  create:
    manual-create-script:          # add as default to start using script
      mode: sync
      script: gtms/adapters/manual-create-script.sh
    agent-create-script:           # add as default to start using script
      mode: sync
      script: gtms/adapters/agent-create-script.sh
  # ... similar slots for prime and execute (each carries framework: manual);
  # automate registers a single manual-automate entry instead

# Switch role: change each value to its agent-* equivalent.
# Switch tier: change each value to its *-script equivalent.
# Examples:
#   create: agent-create            (switch role only)
#   create: manual-create-script    (switch tier only)
#   create: agent-create-script     (switch both)
#   automate: agent-automate        (switch role; framework stays manual until you add a runner)
defaults:
  create: manual-create              # built-in
  prime: manual-prime                # built-in
  automate: manual-automate          # built-in
  execute: manual-execute            # built-in
```

Two things to read off this shape:

- The `defaults:` block points at the **built-in adapters** (`manual-create`, `manual-prime`, etc.) by default. These are Go-code adapters inside the GTMS binary; no shell is involved.
- The `adapters:` block pre-registers the **script-tier alternatives** (`manual-create-script`, `agent-create-script`, and the matching slots for prime and execute) but leaves them dormant. To opt into a script, change the relevant `defaults.X` line. The automate stage is the exception: the manual preset registers a single `manual-automate` entry carrying the `framework: manual` label, with no script slots. Templates and Guides covers the customisation story end-to-end.

For configured adapters beyond the shipped slots (Mode 2 territory -- framework runners, in-house adapters, AI-tool wrappers), see `reference/adapter-guide.md` for the contract shape. This guide does not reproduce the adapter contract; resolver precedence (Mode 2 section) decides which adapter wins at run time.

Other top-level fields:

- `execute` holds one setting, `on-script-change`, described below.
- `import` holds two settings that only `gtms import` reads, `id-property` and `timezone`, described below.
- `triage` holds `values`, the keys `gtms triage` accepts when you record a classification. `gtms triage` in the Command Reference describes it.
- `guidance` (boolean, default `true`): when `true`, GTMS prints a short guidance block after the lifecycle commands (see Guidance messages). `gtms init --guidance-off` sets this to `false`; `gtms init --guidance-on` sets it to `true`. There is no per-invocation flag; the toggle lives in `gtms.config`.
- `demo_seeded` (boolean): written by `gtms init --demo` to record that demo content was seeded. While it is `true`, a later `gtms init --demo` refreshes the demo guidance and seeds nothing. To seed the demo again, delete `_demo/`, set `demo_seeded: false`, and run `gtms init --demo`; GTMS seeds the demo and sets the field back to `true`.

`execute.on-script-change` decides what `gtms execute` does when only a test case's automation script changed since its wiring record was written. It takes one of two values:

- **`accept`** (the default). GTMS records the new script hash in the wiring record and runs the test.
- **`refuse`**. GTMS does not run the test until you confirm the script with `gtms link --refresh <tc-id> --framework <framework>`, or run it once with `--allow-stale`.

Any other value is a config error that names the setting. A changed test case spec stops execute under both values. The setting applies only to wired, automated execution; manual and agent execution ignore it.

To require a confirmation after every script edit:

```yaml
execute:
  on-script-change: refuse
```

A project created before this setting existed gets `accept` without any change to its `gtms.config`; add the block above to keep the stricter behaviour. `gtms init` writes the block commented out in every preset, so a new project also starts on `accept` until you uncomment it.

The `import` block tells `gtms import` how to read a results file. It has two settings:

- **`import.id-property`.** For each framework, the name of the JUnit property that carries the test case ID.
- **`import.timezone`.** The zone that a suite `timestamp` with no time zone is in. The value is an exact IANA zone name such as `Europe/London`, or `UTC`.

```yaml
import:
  id-property:
    bats: gtms
  timezone: Europe/London
```

`import.timezone` applies only to a suite timestamp that has no zone. A suite timestamp that carries its own zone never uses the setting. The setting does not apply to `--executed-at` either: a value with no zone there is still refused.

Only `gtms import` checks these two settings. A bad value fails every `gtms import`, and no other command reports it. `gtms import` in the Command Reference has the full rules.

### Guidance messages

After the five lifecycle commands below, GTMS prints a dimmed guidance block to standard error: a "What happened" summary of what the command just did, a "Next:" suggestion for the next command in the lifecycle, and a one-line reminder of how to turn guidance off. The block prints on failure too, with failure wording. Dimming applies only when stderr is a terminal; piped output is plain text.

`gtms status`, `gtms gaps` and `gtms map` print a short dimmed "Next:" hint of their own, and it is guidance too. It follows the same switch and the same stream. With guidance on, the hint is printed on standard error, after one empty line. With guidance off, it is not printed. It is never on standard output, so the standard output of these commands is the data and nothing else. None of the three prints a hint with `--json`. `gtms status` also prints none with `--run` or `--no-run`, and neither `gtms status` nor `gtms map` prints one for a single test case.

The five guidance events that ship today are keyed by command name: `init`, `create`, `prime`, `automate`, `execute`. The guidance block never appears after `status`, `gaps`, `map`, `list`, `link`, `delete`, `reset`, or `triage`. The short hints of `status`, `gaps` and `map` are fixed text in plain ASCII: they are not read from the guidance file and cannot be reworded there. The `status` hint under a list of test cases names the framework you asked for with `--framework`.

Default messages live in the GTMS binary, and `gtms init` scaffolds `.gtms/guidance.yaml` pre-filled, so you edit an existing file rather than create one. To customise the messages, edit that file. It is a flat YAML map: each key is a command name, and each value is the body GTMS prints under the "Next:" header for that command.

```yaml
init: |
  Try gtms create <folder> to stamp your first test case.
create: |
  Try gtms prime <tc-id> to record a result.
```

When `.gtms/guidance.yaml` is missing or malformed, GTMS falls back to the built-in defaults. An empty file, or one that holds only comments, counts as missing: GTMS prints the built-in defaults, so emptying the file does not turn guidance off. A valid file with only some keys is merged per key: your values win, the defaults fill the gaps. Note the file lives in the gitignored `.gtms/` working directory, so customisations stay local to your checkout and revert to the defaults if you delete `.gtms/`.

The `prime` and `create` hints are a special case: their "Next:" text follows the adapter that actually ran rather than being fixed. After an agent's prime the hint names the agent's execute adapter, carries the `--run` the prime was given, and leaves a place for the agent's name; after a person's prime it names `manual-execute`; after a project's own prime adapter it names no execute adapter. On a project whose default automate adapter is for a script framework, the create hint points at `gtms automate`, whichever create adapter ran; otherwise it points at the prime that goes with the create adapter. GTMS only re-works a `prime` or `create` block whose text it shipped itself (the two blocks are judged separately); a block you have edited is printed exactly as you wrote it, with nothing added. Delete an edited block, or the whole file, to get the built-in hint back.

To turn guidance off entirely, run `gtms init --guidance-off`. To turn it back on, run `gtms init --guidance-on`. Both flags update the `guidance` field in `gtms.config`. There is no environment variable or per-invocation flag for the toggle today.

## Adapter Execution Model

Every pipeline command (`create`, `prime`, `automate`, `execute`) delegates to an adapter. GTMS invokes that adapter in one of three tiers, and it runs adapter scripts the same way on every operating system. The full adapter contract lives in `reference/adapter-guide.md`; this section is the short version.

### Cross-platform adapter execution

Scaffolded adapter scripts end in `.sh`, but they are not a Windows hazard. GTMS runs `.sh` adapters through a POSIX shell it resolves for you, so the same scaffolded adapter runs identically on Windows, macOS, and Linux. On Windows, GTMS detects a standard Git for Windows install automatically -- you do not set a shell path or rewrite the scripts. Write one `.sh` adapter, commit it, and it works for every contributor regardless of their OS.

### Adapter tiers

GTMS invokes an adapter at one of three tiers. The tier is an invocation detail -- it changes how GTMS calls the tool, not what the command means.

- **Tier 0: built-in.** GTMS runs its own Go code -- no config and no shell needed. This is what a plain `gtms init` scaffolds for `create`, `prime`, and `automate` (and, under the manual preset, `execute`).
- **Tier 1: command.** GTMS runs a command string from `gtms.config`, substituting `{variable}` placeholders (the prompt file, the framework, the output directory) before the command runs. This is the tier for wiring an AI CLI or any one-line tool.
- **Tier 2: script.** GTMS runs a script file from `gtms.config`, passing context through `GTMS_*` environment variables. This is the tier for a framework runner or any adapter that needs more than a single command.

A Tier 2 script can write only its outcome to the result file. GTMS writes back the fields it owns, the ones that tie the result to its run.

For the full contract -- the result contract an adapter writes back, the complete `GTMS_*` environment-variable reference, and multi-framework adapters -- see `reference/adapter-guide.md`.

## Templates and Guides

Out of the box, `gtms init` points `create`, `prime`, and `automate` at **built-in adapters** -- Go code inside the GTMS binary that needs no shell and no extra config and produces sensible default artefacts. The manual preset (the plain `gtms init` default) uses a built-in for `execute` too; the bats and playwright presets point `execute` at their shipped runner script instead. You can use GTMS productively without ever editing a script.

When you want to customise what GTMS stamps or how an adapter behaves, three layers are editable, in increasing order of investment:

| Layer | What it controls | Edit when |
|---|---|---|
| Templates | The shape of stamped artefacts (test cases, result forms, framework files) | You want a different section, a new field, a different default body |
| Scripts | Adapter behaviour | You want logic the built-in doesn't do (compute fields from git, call an external service, write extra outputs) |
| Guides | What an AI adapter sees in its prompt | You want to teach the AI your team's conventions |

You can stay on the built-in adapters and edit only templates. You can also graduate to **script adapters** when behaviour customisation is what you need. Both layers exist side by side in your project; switching is a one-line edit in `gtms.config`.

### Default: built-in adapters

After `gtms init` with the manual preset, your `gtms.config` `defaults:` block points every stage at a built-in adapter name:

```yaml
defaults:
  create: manual-create              # built-in
  prime: manual-prime                # built-in
  automate: manual-automate          # built-in
  execute: manual-execute            # built-in
```

The bats and playwright presets differ in two slots: `automate: agent-automate` (still a built-in) and `execute: bats-runner` or `execute: playwright-runner` (the preset's shipped runner script).

Run `gtms create` or `gtms prime` and the built-in reads the matching template described in the next section, substitutes the values GTMS owns (for create: the test case ID, name, requirement reference, and created date; for prime: the test case ID and hash, the branch, and a snapshot of the test case frontmatter), and stamps the artefact. Built-in automate stamps the framework skeleton the same way under the bats and playwright presets. Under the manual preset it stops with a hint to use the prime path instead -- manual test cases have no automate stage. Built-in execute stamps nothing: it reads the result you filled in and records the outcome.

The shipped presets register both `manual-*` and `agent-*` script adapters as opt-in slots alongside the built-ins for `create`, `prime`, and `execute`. The automate stage has no script slots -- its only entries are the built-ins. In the manual preset, a comment block above `defaults:` documents how to switch role and tier in one line.

### Templates: editing the shape of stamped artefacts

Templates are plain text files GTMS reads at stamping time. Edit the file, re-run the command, see the new shape. GTMS substitutes only the `${...}` placeholders each template carries and passes everything else through verbatim -- keep the placeholders when you edit. Both the built-in and the script adapter read the same template, so customisations carry across the graduation boundary.

**Test case template.** Used by `gtms create`.

- `gtms/test/templates/manual-testcase.template.md` -- the shape `manual-create` stamps.
- `gtms/test/templates/agent-testcase.template.md` -- the shape `agent-create` stamps.

Day one, the two files are identical. They are separate files so the manual and agent paths can diverge over time without you having to touch the adapter -- e.g. richer prose guidance for human authors, structured hints for AI authors.

To add a new section to every test case ("## Risk Assessment"), open the relevant template, add the heading, save. The next `gtms create` picks it up.

**Result form template.** Used by `gtms prime`.

- `gtms/manual/templates/manual-result.template.yaml` -- the shape `manual-prime` stamps.
- `gtms/manual/templates/agent-result.template.yaml` -- the shape `agent-prime` stamps.

To add a custom field to every primed result (`tester:`, `environment:`, `evidence_url:`), edit the template, save. The schema at `gtms/schemas/manual-result.schema.json` declares the required fields; adding optional fields is safe. Removing required ones breaks `gtms execute`, which rejects the filled result file.

**Framework artefact templates.** Used by `gtms automate`.

- `gtms/automation/templates/bats.template.bats` (shipped with the BATS preset).
- `gtms/automation/templates/playwright.template.spec.ts` (shipped with the Playwright preset).

The manual preset does not ship an automate template -- the manual framework has no automate stage. Manual test cases are wiring-free; running `gtms automate` on one stops with a hint to use `gtms prime` and `gtms execute --adapter manual-execute` instead.

To add a team-standard helper import or describe-block convention to every new BATS or Playwright file, edit the template once. The next `gtms automate` stamps the customised shape.

The shipped BATS template is self-contained. It has a `setup_file()` that exports `PROJECT_ROOT` (the project folder, so a test can find project files) and one placeholder test that calls `skip`; it loads no helper file. A stamped script looks like this:

```bash
#!/usr/bin/env bats

# Auto-generated by gtms automate --adapter agent-automate
# Test case: tc-1a2b3c4d

setup_file() {
    export PROJECT_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/../../.." && pwd)"
}

@test "tc-1a2b3c4d: <describe what this test validates>" {
    # TODO: fill in the test body
    skip "skeleton -- not yet implemented"
}
```

A project scaffolded by `gtms init` has no BATS assertion library: `bats-assert` and `bats-support` are not installed. Fill the test body with core BATS checks -- `run`, `[ "$status" -eq 0 ]`, `[ "$output" = "..." ]`, `[[ "$output" == *text* ]]`:

```bash
@test "tc-1a2b3c4d: greeting is printed" {
    run echo "hello"
    [ "$status" -eq 0 ]
    [ "$output" = "hello" ]
}
```

If your project has a shared helper, add it to your template and load it inside `setup()`, not `setup_file()`. BATS runs `setup_file()` in a separate shell from each test, so a function loaded there is not available to `setup()` or the test body. Exported variables, such as `PROJECT_ROOT`, do carry over. For a project that provides `test/test_helper/common-setup.bash`:

```bash
setup_file() {
    export PROJECT_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/${PROJECT_ROOT_DEPTH}" && pwd)"
}

setup() {
    load "$PROJECT_ROOT/test/test_helper/common-setup.bash"
    _common_setup
}
```

`${PROJECT_ROOT_DEPTH}` and `${TESTCASE_ID}` are placeholders GTMS fills when it stamps the script; keep them in your template. Your edited BATS template survives a later `gtms init --force`: GTMS leaves it untouched and writes the current shipped version beside it as a `.gtms-new` file. The same applies to an edited test case template, result template, create, prime or execute script, or authoring guide, on any preset.

The built-in automate adapters (`agent-automate`, `manual-automate`) support only BATS and Playwright. That set is intentionally narrow for the first release, not a permanent ceiling: it will expand in later releases, and a declarative path for adding a framework through configuration and template files is on the roadmap. To use a different framework today (Cypress, Pester, etc.), write your own Tier 1 or Tier 2 automate adapter -- `reference/adapter-guide.md` covers the how. You can still copy the closest shipped template into `gtms/automation/templates/` and adapt the syntax, but your adapter must read that file itself -- GTMS does not pass automate adapters a template path.

If a template file is missing at stamping time, GTMS falls back to a built-in default shape and prints a one-line warning naming the expected path. Commands still succeed.

### Scripts: editing adapter behaviour

Scripts live under `gtms/adapters/`. Every preset scaffolds both the `manual-*` and `agent-*` script for the create, prime, and execute stages, registered in `gtms.config` but dormant by default. The automate stage has no script pair -- its adapters are built-ins in every preset.

Stage-by-stage:

- `gtms/adapters/manual-create-script.sh`, `agent-create-script.sh`
- `gtms/adapters/manual-prime-script.sh`, `agent-prime-script.sh`
- `gtms/adapters/manual-execute-script.sh`, `agent-execute-script.sh`

Day-one behaviour of each `agent-*-script.sh` is identical to its `manual-*-script.sh` sibling -- the only differences are the role names in comments and log lines and the adapter identity each writes into its result contract. The two files exist so the two paths can diverge later.

Framework runner scripts also live under `gtms/adapters/` but are preset-specific:

- `bats-runner.sh` and `lib/bats-tap.sh` -- shipped with the BATS preset.
- `playwright-runner.sh` -- shipped with the Playwright preset.

Unlike the role scripts, the runners are live defaults: in the bats and playwright presets, `defaults.execute` points at the runner out of the box, so editing the runner changes your execute behaviour immediately. On the automate path, `gtms execute` invokes the adapter named in the test case's wiring record: the runner takes the test script the wiring record names, runs it through the framework, interprets the outcome (TAP parsing for BATS, the JSON report for Playwright), and emits the result contract GTMS reads back. `bats-runner.sh` sources `lib/bats-tap.sh` at run time -- if you copy or move one, take both. Both runners write the contract's log block as `log: |2`, so a tool's own indentation is recorded as content; a runner scaffolded before v0.3.3 wrote `log: |` instead, and the `gtms init` section describes how `--force` refreshes it.

**Graduating to a script adapter.** Change the relevant `defaults.X` line in `gtms.config` to the script adapter's name:

```yaml
defaults:
  create: manual-create-script    # was: manual-create
```

Next `gtms create` runs the script. The script reads the same templates as the built-in did, so any template customisations you already made carry through. You can also point `defaults.create` at `agent-create-script` to switch role at the same time.

One caveat on the execute stage: `gtms execute` dispatches on the effective adapter name (the `--adapter` flag, or `defaults.execute` when the flag is absent). The four `manual-execute` / `agent-execute` names, built-in or `-script`, take the prime path; any other name reads the test case's wiring record, and the wiring record -- not `defaults.execute` -- names the adapter that runs. Graduating `defaults.execute` to a `*-execute-script` name therefore routes bare `gtms execute` to the prime path even for wired test cases -- run those with an explicit `--adapter` naming their wired runner.

Script adapters use the GTMS adapter contract -- environment variables in, result-contract file out. The shipped scripts are deliberately readable worked examples of that contract; you can copy them as starting points for your own configured adapters. The contract itself is documented in `reference/adapter-guide.md`.

### Guides: teaching AI adapters your conventions

The guides folder, `gtms/test/guides/`, is read at prompt-assembly time on every adapter invocation. Every top-level `.md` file in the directory gets embedded as part of the `{guides}` substitution into a configured adapter's prompt; script adapters receive the same content in the `GTMS_GUIDES` environment variable. The built-in adapters never read guides, so with the shipped preset defaults the folder is inert until you wire up an AI adapter that uses them: `{guides}` in a configured adapter's command or prompt template, or the `GTMS_GUIDES` environment variable in a script.

The default shipped guide is `gtms/test/guides/gtms-test-case-authoring-guide.md` -- an authoring reference describing the test case shape. Any additional `.md` file you drop into the folder gets picked up automatically. Common additions:

- Project-specific test case examples ("here is how we structure login tests").
- Domain conventions ("always include accessibility assertions for new pages").
- Coding standards for the automate stage -- these only reach the agent if your automate adapter embeds them (`{guides}` in its prompt or command template, or `GTMS_GUIDES` in a script); the built-in automate adapter does not read guides.

There is no naming convention beyond `.md`, but subdirectories are skipped -- keep guides at the top level. Changes take effect on the next invocation; nothing is cached.

**How guides resolve.** Guides come from exactly one directory: an adapter's `guide-dir` config key if it is set, otherwise the default `gtms/test/guides/`. GTMS reads every top-level `.md` in that one directory -- there is no merging across directories, and no CLI flag (guides are config-only). Setting a custom `guide-dir` **replaces** the default; it does not add to it. Point `guide-dir` at your own directory and the shipped `gtms-test-case-authoring-guide.md` is no longer read -- if you still want it, either leave `guide-dir` unset or copy the default guide's content into your directory. To layer more guidance, add `.md` files to the same directory rather than pointing at a second one.

**Guides vs prompt templates.** Keep authoring standards in the guide and task or output mechanics in the prompt template. The guide is the reusable standard for how a good test case should look, shared across adapters; a configured adapter's prompt template carries the task instructions and the output mechanics for that one adapter (which IDs to use, how generated files are marked). Mechanism belongs in the prompt template, never the guide.

### Editing summary

| Surface | Path | Edit when |
|---|---|---|
| Test case shape | `gtms/test/templates/manual-testcase.template.md` (and the agent equivalent) | Changing the default test case body or fields |
| Result form shape | `gtms/manual/templates/manual-result.template.yaml` (and the agent equivalent) | Adding fields to primed result forms |
| BATS file shape | `gtms/automation/templates/bats.template.bats` | Adding team-standard imports or wrappers to new BATS files (load shared helpers in `setup()`) |
| Playwright file shape | `gtms/automation/templates/playwright.template.spec.ts` | Same, for Playwright |
| Adapter behaviour | `gtms/adapters/<role>-<stage>-script.sh` (create, prime, execute) | Changing how a script adapter acts (logic, side effects) |
| Runner behaviour | `gtms/adapters/bats-runner.sh`, `gtms/adapters/playwright-runner.sh` | Changing how execute runs BATS or Playwright tests |
| Adapter selection | `defaults.<stage>` in `gtms.config` | Switching between built-in / script tier or manual / agent role |
| AI prompt conventions | `gtms/test/guides/*.md` | Teaching an AI create adapter your project conventions |

## Command Reference

This is the lookup table for action and lifecycle commands the first-release reader needs. The mode sections show how to put them together; this is the per-command summary.

### `gtms init`

Scaffolds the GTMS layout in a git-initialised project.

- `--preset <name>` selects a workflow preset. Available presets: `manual` (the default for a plain `gtms init` in an empty repository), `bats`, `playwright`.
- `--presets` lists the available presets and exits without scaffolding.
- `--name <name>` overrides the project name, which otherwise defaults to the name of the directory you run `gtms init` in. It is independent of `--repo`.
- `--repo <org/repo>` records a repository path in the scaffolded `gtms.config`. Without it, GTMS reads the remote named `origin` and uses what it finds there.
- `--force` refreshes an existing project, or initialises inside an ancestor GTMS project. A refresh merges new keys into `gtms.config` (your file is kept; a backup is written only when the merge changes it) and brings the files `gtms init` scaffolded up to date; see Refreshing an existing project below. A bare `gtms init --force` refreshes with the project's recorded or detected preset, so you do not name one.
- `--demo` seeds demo content for learning the pipeline. Mutually exclusive with `--preset`.
- `--guidance-off` / `--guidance-on` control the guidance-messages surface (see Files, Configuration, and Troubleshooting).

`gtms init` warns when run outside the git root and refuses to initialise inside an ancestor GTMS project unless `--force` is passed. In an already-initialised project, a plain `gtms init` changes nothing and exits 0. When GTMS can determine the project's preset, it names the preset and the refresh command:

```text
This project is already initialized (preset: bats).

Run 'gtms init --force' to refresh it.

To choose a different preset, remove gtms.config and generated scaffold assets, then re-run 'gtms init --preset <name>'.

○ Wire your AI agent in: paste gtms/AGENTS-SNIPPET.md into your CLAUDE.md / AGENTS.md
```

When GTMS cannot determine the preset, plain `gtms init` still changes nothing and exits 0, but the first lines differ. A `gtms.config` it cannot read or parse gives `The project's preset could not be determined:` followed by the reason. A `preset:` value it cannot use, or a project shape that points to more than one preset or to none, gives the same message and recovery command that `gtms init --force` prints for that case (described below).

**GTMS records the project's preset.** `gtms init` writes the preset into `gtms.config` as `preset:` in the `project:` section, on the line after `repo:`. The value is `manual`, `bats` or `playwright`; a project created with `gtms init --demo` records `manual`. Only `gtms init` reads the field. Every other command ignores it.

- **A project created before GTMS recorded the preset.** The first refresh detects the preset from the project's shape: the runner adapter in `gtms.config`, checked against the runner file under `gtms/adapters/`. GTMS then writes the field into `gtms.config` and names the backup it saved. Later refreshes read the recorded value.
- **A preset GTMS cannot tell.** If the project's shape points to more than one preset, or to none, `gtms init --force` stops before changing anything and names the `--preset` values to choose from. A config that declares both a bats runner and a playwright runner is one example. Run `gtms init --force --preset <name>` once; GTMS refreshes with that preset and records it. `gtms init --force --demo` cannot take `--preset`, so settle the preset with `gtms init --force --preset <name>` first, then run `gtms init --force --demo` again.
- **A `--preset` that differs from the project's preset.** GTMS refuses it before changing anything, and the message names both presets. Changing an existing project to a different preset is not supported; to start over with another preset, remove `gtms.config` and the generated scaffold, then run `gtms init --preset <name>`. `gtms init --force --preset <name>` works only when `<name>` is the project's own preset.
- **A `preset:` value GTMS cannot use.** A list, a mapping, or a non-empty value that is not one of the three preset names stops the refresh; set it to `manual`, `bats` or `playwright`, or delete the line to have the preset detected. A missing `preset:` line, a `preset:` with no value, `null`, `~` and an empty string all mean "no preset recorded", and GTMS detects the preset as it does for an older project. GTMS also stops when it has to write the field and the `project:` section is written inline (`project: {...}`) or uses a YAML anchor, alias or merge key. Rewrite the section in plain block style and run the command again.

The "cannot tell" refusal looks like this:

```text
✗ Cannot tell this project's preset: the config declares both a bats runner and a playwright runner.
    Run 'gtms init --force --preset <bats|playwright>' to say which.
```

`gtms init` keeps its scaffold writes inside the project, with or without `--force` or `--demo`, on every platform. Symbolic links, Windows directory junctions and hard links are handled like this:

- **The GTMS folder itself.** If `gtms/` (or your renamed GTMS folder) is a link or junction that resolves outside the project, init stops with an error and exits non-zero before it changes anything.
- **A folder link that stays inside the project.** A link or junction such as `gtms/skills/` pointing at another folder in the project works as an ordinary folder.
- **A path that leads outside, or a linked file.** Init skips a scaffold file that would land outside the project through a folder link or junction, a scaffold file that is itself a symbolic link (even one pointing inside the project), and a hard-linked file that init would otherwise overwrite. Each skipped path gets its own warning that names it and says it `was left untouched`.

Init still writes the rest of the scaffold and exits 0 when the only problems were skipped paths. `Created:` lists only the files it actually wrote. If GTMS cannot inspect a destination at all, init stops with an error and exits non-zero; files and folders it wrote earlier in that run stay in place.

`init` has no `--adapter` flag. The preset selector is `--preset`; `--adapter` belongs to the action commands, where it selects the adapter to invoke at run time.

#### Refreshing an existing project

`gtms init` writes templates, scripts, a guide, a schema, and starter skills into your project, and a new GTMS version does not change those copies by itself. `gtms init --force` brings them up to date, using the project's recorded or detected preset. For a project created with `gtms init --demo`, run `gtms init --force --demo`; the demo refresh adds the three demo scripts, and installs no BATS or Playwright files.

These are the files the refresh can upgrade (paths shown under the default `gtms/` folder):

| File | Refreshed by |
|---|---|
| `gtms/test/templates/manual-testcase.template.md`, `agent-testcase.template.md` | every preset and `--demo` |
| `gtms/manual/templates/manual-result.template.yaml`, `agent-result.template.yaml` | every preset and `--demo` |
| `gtms/adapters/manual-create-script.sh`, `agent-create-script.sh`, `manual-prime-script.sh`, `agent-prime-script.sh`, `manual-execute-script.sh`, `agent-execute-script.sh` | every preset and `--demo` |
| `gtms/test/guides/gtms-test-case-authoring-guide.md` | every preset and `--demo` |
| `gtms/schemas/manual-result.schema.json` | every preset and `--demo` |
| `gtms/skills/gtms-tests-create/SKILL.md`, `gtms-tests-prime/SKILL.md`, `gtms-tests-execute/SKILL.md`, `gtms-compare/SKILL.md` and `gtms/skills/README.md` | every preset and `--demo` |
| `gtms/adapters/bats-runner.sh`, `gtms/adapters/lib/bats-tap.sh` and `gtms/automation/templates/bats.template.bats` | the `bats` preset |
| `gtms/adapters/playwright-runner.sh` | the `playwright` preset |
| `_demo/adapters/create-demo.sh`, `_demo/adapters/automate-demo-sh.sh`, `_demo/adapters/automate-demo-cmd.sh` | `--demo` |

Each of those files gets one of three outcomes:

- **An unedited copy of an older shipped version** is upgraded in place. The run prints `Note: Upgraded <file> to the current shipped version.` on stderr.
- **A copy that already matches the current version** is left alone. The `--preset` route lists it under `Skipped (already exist):`.
- **A copy you have edited, or one GTMS does not recognise,** is left exactly as it is. GTMS writes the current shipped version beside it as `<file>.gtms-new` and prints a warning telling you to merge the two by hand. Writing the companion is not an upgrade: your copy stays in use until you merge or replace it.

GTMS ignores line endings when it compares, so a copy that Git checked out on Windows with CRLF line endings counts as unedited. Upgraded files are written with LF line endings.

The warnings look like this:

```text
⚠ gtms/automation/templates/bats.template.bats differs from the shipped version and was left untouched. The current shipped version was written to gtms/automation/templates/bats.template.bats.gtms-new; review and merge the files manually.
```

A later refresh reuses a `.gtms-new` file that already holds the current version, and repeats the warning. If the `.gtms-new` file holds anything else -- your half-finished merge, for example -- GTMS leaves it alone, writes the shipped version to the next free name (`<file>.gtms-new.2`, then `.3`, and so on), and adds a second warning naming the file it kept:

```text
⚠ gtms/automation/templates/bats.template.bats.gtms-new already existed and differs from the shipped version, so it was left untouched; the current version was written to gtms/automation/templates/bats.template.bats.gtms-new.2 instead.
```

The authoring guide follows the same rules: an edited guide is kept and the new version is offered as a `.gtms-new` file. Earlier versions overwrote it on every `gtms init --force`.

The bats runner and its TAP classifier, `gtms/adapters/lib/bats-tap.sh`, are refreshed together. The classifier decides whether a BATS result line is a pass, a fail or a skip, and the runner depends on it. GTMS refreshes the classifier first, and upgrades or installs the runner only when the classifier is then current. If the classifier is not current after the refresh -- you kept an edited one, for example -- the outcome depends on the runner. An older or missing runner is left as it is and gets a `.gtms-new` companion: apply the classifier's companion first, then the runner's. A runner that is already current is left unchanged, with no companion.

Projects created with v0.2.0 are the deliberate exception. The bats runner and classifier that v0.2.0 shipped are not recognised versions, so the project keeps both and GTMS writes the current files beside them as `.gtms-new` for you to apply by hand; the bats runners and classifiers shipped by v0.3.0 through v0.4.1 are recognised. A v0.2.0 project's `manual-prime.sh` and `manual-execute.sh` are not refreshed either; the release notes list the steps that move the project to the current scripts. The BATS template is refreshed only in a `bats` project. Any of these paths that is not a regular file, or that resolves outside the project, is left untouched and reported.

Other scaffolded files are added when they are missing and otherwise left as they are. That includes the starter skills that are not in the table: the refresh adds one your project does not have yet, and does not change one it has. The four skills in the table and the skills `README.md` get the three outcomes above, so an edited `SKILL.md` is kept with the shipped version beside it as `SKILL.md.gtms-new`. The refresh changes only the catalogue under `gtms/skills/`. A skill you copied into your agent's own skills directory (for example `.claude/skills/`) is never updated; copy it again if you want the new version.

**Your `gtms.config` is kept and merged, not rewritten.** A refresh reads your `gtms.config`, adds only keys that are genuinely new to it, and leaves every other byte -- your own adapters, changed defaults, comments, unknown keys, and line endings -- exactly as you wrote it. A key GTMS shipped in an earlier release and you removed is treated as deleted on purpose and is not added back; a commented-out shipped setting is not a key and is never added. With the presets GTMS ships today no preset key is new, so refreshing a customised project leaves `gtms.config` unchanged apart from recording `project.preset` the first time, in a project created before GTMS recorded the preset (one added key, one backup). A later refresh changes nothing. The `gtms init` entry above describes how GTMS records and detects the preset.

A backup is written **only when the merge changes `gtms.config`**. When it does, GTMS copies the previous file to `gtms.config.bak` (then `gtms.config.bak.2`, `gtms.config.bak.3`, and so on, never overwriting an earlier backup) and names the backup it wrote in the output. A refresh that changes nothing writes no backup. Every backup any `gtms init` run creates is named in its output. A `gtms.config` that cannot be read or fails validation, or that is a symbolic link or other non-regular file, is refused before anything changes; rename it if you want a fresh config. The write is atomic (the new file is written beside the original in the same directory, then renamed over it), and on Linux and macOS it keeps the live file's permission bits.

- On Linux and macOS, the backup's permission bits are capped at `0600` (owner read and write at most).
- On Windows, the backup gets the folder's normal inherited permissions.
- GTMS adds `/gtms.config.bak*` to `.gitignore`, creating the file if it is missing, so backups are not committed by accident. It does this only when `.gitignore` is absent or a regular file. A `.gitignore` that is a link or another special file is left untouched, with a warning listing the entries to add by hand.
- If `gtms.config` itself is a symbolic link or another non-regular file, init stops with an error before changing anything.

**What the run prints about `gtms.config`.** When the merge changes the file, the run prints an `Updated: gtms.config` block. The block lists each key GTMS added, each value it changed, and the backup it saved:

```text
  Updated: gtms.config
    added project.preset
    Saved your previous gtms.config to gtms.config.bak before updating it.
```

A refresh that leaves `gtms.config` unchanged prints no such block. A `Note:` line names a `defaults` entry whose value was once the shipped default and has since been replaced by a newer one. GTMS keeps your value and asks you to review it:

```text
  Note: defaults.create keeps a value that matches an old shipped default which has since changed; review whether you still want it.
```

**`--name` and `--repo` on a refresh.** Without them, the refresh keeps the project's name and repo. Pass either flag and GTMS writes the new value into `gtms.config` and reports it in the `Updated: gtms.config` block:

```text
  Updated: gtms.config
    project.name -> Shop Tests
    project.repo -> acme/shop
    Saved your previous gtms.config to gtms.config.bak before updating it.
```

**A `gtms.config` GTMS cannot merge in place.** Some valid YAML cannot take a new key unless GTMS rewrites lines you wrote. For two of those shapes GTMS writes a proposal file: an empty inline section, such as `adapters: {}`, and an `adapters:` section that carries a YAML anchor (`adapters: &name`). GTMS then leaves `gtms.config` untouched and writes no backup. It writes the merged result beside your file as `gtms.config.gtms-new`, or as the next free name (`gtms.config.gtms-new.2`, and so on) when a different `.gtms-new` file is already there, and prints a warning that gives the reason:

```text
⚠ gtms.config was left unchanged because adapters is written as a flow mapping and cannot be merged in place; the merged configuration was written to gtms.config.gtms-new for you to review and apply.
```

Your project keeps using the live `gtms.config`. Compare the two files. To adopt the merged result, replace `gtms.config` with the `.gtms-new` file. To keep your own file, copy across the entries you want and delete the `.gtms-new` file.

Other shapes are refused, with no proposal file and no change. They include an `adapters:` section that is an alias (`adapters: *name`) or a non-empty inline mapping, and a command section under it, such as `adapters.create`, that is anchored, aliased or a non-empty inline mapping. The message names the section and tells you to rewrite it in plain block style:

```text
✗ planning demo config merge: gtms.config cannot be refreshed in place: adapters.create is an anchored mapping, which gtms cannot merge into without rewriting your file; gtms.config was left unchanged.
    Rewrite adapters.create in plain block style (no flow mapping, anchor, alias or merge key there) and run the command again.
```

**Seeding the demo again.** `gtms init --demo` in a project whose `gtms.config` holds `demo_seeded: true` seeds nothing. To seed the demo again, delete `_demo/`, set `demo_seeded: false` and run `gtms init --demo`. GTMS seeds the demo, sets the field back to `true`, and reports `changed demo_seeded` in the `Updated: gtms.config` block.

**A renamed GTMS folder is refreshed in place.** If you renamed `gtms/` (for example to `testing/`), run the same command. GTMS refreshes the files under that folder, points the GTMS-folder paths in the new `gtms.config` at it, and does not create a second `gtms/` folder. Paths outside the GTMS folder, such as `test/acceptance`, stay as they are. If GTMS cannot tell which folder is the GTMS folder -- two folders hold a `.gtms-root` marker, for example -- it stops before changing anything.

#### When there is no `origin` remote

A repository you have just `git init`-ed has no `origin` yet, so there is nothing for GTMS to read a repository path from. Rather than invent a plausible-looking one, GTMS writes the reserved value `no-origin-remote`:

```yaml
project:
  name: "my-project"
  repo: "no-origin-remote"
```

It says so once, at the end of init:

```text
Project: my-project (no origin remote configured)
Set project.repo to org/repo after configuring an origin remote.
```

Those are two different strings and it is worth keeping them apart. `no-origin-remote` is the literal value stored in `gtms.config`, and it is what adapters receive in `{repo}` and `GTMS_REPO`. `(no origin remote configured)` is only how GTMS phrases it when printing the project name to you. Later `--verbose` runs keep showing the friendly parenthetical, but they do not repeat the setup line -- that is a one-time message from `gtms init`.

To fix it, either configure an `origin` remote and edit `project.repo` in `gtms.config`, or set the value you want directly. You can also skip the whole situation by passing the identity up front:

```bash
gtms init --repo acme/my-project
```

GTMS never adds or changes a git remote for you. It only reads `origin`.

If you have an older project whose `gtms.config` says `repo: "org/repo-name"`, that is a placeholder from an earlier release. GTMS does not rewrite existing configs, so edit it by hand -- to the real repository path, or to `no-origin-remote` if the project genuinely has no `origin` yet.

### `gtms create`

Creates test cases through an adapter. The built-in adapters stamp a test case skeleton; a prompt-driven configured adapter generates filled test case specs from your requirements.

- Positional arguments: `<folder>` (required) and optional `[name]`.
- `--adapter <name>` selects the adapter. Built-ins: `agent-create`, `manual-create`.
- `--focus <text>` focuses the assembled prompt on a specific area within the source document. Prompt-driven adapters use it; the built-in skeleton adapters ignore it.
- `--context-file <path>` supplies a context file to the adapter.
- `--reference <ref>` records a requirement reference in the test case.

`create` has no built-in default adapter. A bare `gtms create <folder>` needs either `--adapter` or a `defaults.create` entry in `gtms.config`; every scaffolded preset sets one.

One `gtms create` can produce many test cases. With a configured AI create adapter, omitting `[name]` lets a single invocation generate one test case per distinct behaviour the source describes; supplying `[name]` forces exactly one case with that name. The built-in `agent-create` and `manual-create` skeleton adapters always stamp exactly one, whether or not you pass `[name]`.

`gtms create` checks where it is about to write before it creates the target folder, writes a task or result file, or starts the adapter. There are two boundaries:

- **Without `output-dir`.** The test case lands in `<folder>` under the active test cases directory (`gtms/test/cases/` in a default project). `<folder>`, including any symbolic link or Windows junction in its path, must resolve inside that directory. A link that stays inside the project but leads out of the test cases directory is still refused.
- **With `output-dir` on the create adapter.** The output folder must resolve inside the project. A value that escapes with `..` or through a link is refused.

A target that fails either check stops the command with a non-zero exit and one of these errors, where `<input>` is the folder, test cases directory or `output-dir` value that failed:

```text
✗ create target "<input>" resolves outside the test cases directory
✗ create target "<input>" resolves outside the project
```

A broken link gets the same error for its boundary. Running the same command again is refused again, so fix the cause first: replace the link with a real folder, point it inside the test cases directory, or move the adapter's `output-dir` inside the project. Links that stay inside their boundary keep working, and so does a project you reach through a link or junction. An invalid `[name]` is refused before the target folder is created, so it leaves nothing behind.

### `gtms prime`

Stamps a manual result template for the prime path.

- Positional argument: `<test-case-id>` (exactly one).
- `--adapter <name>` selects the prime adapter. Built-ins: `agent-prime`, `manual-prime`. Resolver precedence is `--adapter` flag, then `defaults.prime` in config, then the built-in `manual-prime` fallback.
- `--framework <name>` names the framework to prime for (default: `manual`).
- `--executed-by <name>` records the operator identity on the `executed_by` field.
- `--context-file <path>` supplies a context file to the adapter.
- `--run <name>` writes a `run:` line into the stamped result file (see "The run label (`--run`)").
- `--env <name>` writes an `environment:` line into the stamped result file's contract block (after `run:` when there is one, else after `framework:`) and passes the value to the adapter as `{environment}` / `GTMS_ENVIRONMENT`. The environment the result is executed under is then recorded on the committed execution record and shown by `gtms status` for the test case. GTMS writes the line itself: any `environment` key a prime adapter wrote is replaced by GTMS's value, or removed when no `--env` was given. The value is committed to a file, so it must not hold a secret. It is refused together with `--update-hash`, and with an asynchronous prime adapter (the line is written after the adapter produces the file).
- `--force` overwrites the live result file with a fresh template. Content you have not yet recorded with `gtms execute` is lost. A result you already recorded keeps its evidence: its copy under `gtms/execution/` is not touched. Contrast with `--update-hash`, which preserves the filled content. With no `--run`, the fresh file has no run name; the old name is not carried over.
- `--update-hash` refreshes only the `test_case_hash` on the existing result template, strips drift fields, and preserves both the recorded `result:` and the prior execute history. Useful when the underlying test case spec has been edited but the result is still valid. It is refused together with `--run`, because it changes only the hash. The read views (`gtms status`, `gtms map`, `gtms gaps`) mark a recorded result whose test case spec has changed since it was recorded -- with the same drift mark they already show for a spec changed before the result was recorded -- and `--update-hash` is how you clear that mark when the result still stands.

### `gtms automate`

Stamps a reusable test script and a wiring record. On a project scaffolded with the `bats` or `playwright` preset, bare `gtms automate <tc-id>` works with no flags -- the preset's automate adapter supplies the framework, so you do not choose an adapter or framework to make the command run. The flags below override that default. On the `manual` preset there is no automate stage: `gtms automate` stops with a hint pointing you to `gtms prime` then `gtms execute --adapter manual-execute` (see the manual-framework note under Templates and Guides).

- Positional argument: `[test-case-id | folder]`. With no argument, automate runs every test case across all folders (recursion is forced on).
- `--adapter <name>` selects the automate adapter. Built-ins: `agent-automate`, `manual-automate`. Built-in automate ships skeleton support for BATS and Playwright; other frameworks are reachable through configured adapters.
- `--framework <name>` overrides the framework the preset's automate adapter would use for the stamped skeleton and the wiring record. You do not need it on a configured preset; supply it to stamp a different framework for one run, such as in a multi-framework project.
- `--env <name>` records an environment label on the task file and result contract and passes it to the adapter. The adapter may act on it; GTMS does not route on it. It is not part of the wiring record.
- `--executed-by <name>` records the operator identity.
- `--context-file <path>` supplies a context file to the adapter.
- `--force` reprocesses the test case and replaces automation scripts it provably owns. It also sweeps the output directory for the test case's own stale scripts. It does not switch off the ownership rule below.
- `--fail-fast` stops a bulk run on the first failure.
- `-r` / `--recursive` runs across subfolders when given a folder argument.

Choosing the `agent-automate` or `manual-automate` role does not change the generated skeleton in the first release -- both stamp the same starter file for a given framework. Distinct per-role automate templates are planned for a later release.

#### Automate will not write over a script it cannot prove is yours

Ownership of an automation script is proved by a wiring record: one whose `testcase:` is your target and whose `artefact:` names that file. A name that looks right is not proof, because one test case ID can be the leading part of another.

Every `gtms automate` run, with or without `--force`, stops before writing or deleting anything when:

- the file it is about to write is claimed by a different test case;
- the file it is about to write is there but no wiring record accounts for it;
- a wiring record cannot be read or parsed, so the claim that would have vetoed the write might be the one GTMS could not read.

**Those three are not something `--force` turns on or off.** `--force` changes what may be replaced once ownership is proved; it never substitutes for the proof.

`--force` adds a fourth, which a plain run does NOT perform: a sweep of the output directory for stale files this test case owns. If that sweep reaches an entry it cannot examine at all -- a symbolic link that loops, say -- the run stops there. Unlike the three above, this happens after the task and result records exist, so it is recorded as a failed attempt rather than leaving no trace.

One boundary on all of this: it governs what GTMS ITSELF writes and replaces. A Tier 1 or Tier 2 adapter chooses its own output paths, and GTMS cannot police files it never planned.

Three ways out, safest first:

- `gtms link <tc-id> --framework <name> --artefact <path>` records that the file belongs to this test case. It rewrites the wiring record and leaves the file alone.
- Inspect the file and remove it by hand, once you know what it is.
- Point the automate adapter at a different output location.

Re-running `gtms automate` is not one of them, with or without `--force`. That is the command doing the refusing, so it cannot also be the way out.

**Where the guarantee stops.** GTMS can only reserve an output path it chose itself, which means the built-in automate adapters: they work out the script's path from the test case that owns the test case spec. An automate adapter you configure with `command:` or `script:` picks its own output path, and GTMS does not learn it until after the write -- so GTMS cannot stop that adapter overwriting a script another test case owns. Keeping the adapter inside its own test case's file stays your responsibility, as it was before. The other half of the rule holds whatever adapter runs: `--force` cleanup removes only files the target's own wiring record names, and never a file that merely resembles the target's.

### `gtms execute`

Runs a wired test or records a manual result, depending on the adapter.

- Positional argument: `[test-case-id | folder]`. With no positional argument, recursion is implied across the whole project.
- `--adapter <name>` selects the execute adapter. Which of the two branches runs is decided by the effective adapter: the `--adapter` value, or `defaults.execute` from config when no flag is given.
  - **Wiring path** (the effective adapter is a runner adapter): execute reads the wiring record, runs the test script through the resolved adapter, and records the outcome. A supplied `--adapter` selects a same-framework adapter as the runner for this invocation -- cross-framework overrides are rejected before any task is created.
  - **Result-template path** (the effective adapter is one of the four Mode 3 execute adapters: `manual-execute`, `agent-execute`, or their `-script` variants): execute reads the filled prime result template, validates it, and records the result. The wiring record is not consulted on this path. On a manual-preset project this is the default, so no flag is needed.
- `--framework <name>` selects which wiring record to run when a test case is wired for more than one framework (required in that case). In bulk mode, test cases without a wiring record for that framework are skipped. With one of the four manual execute adapters, only `manual` is accepted (see "The manual execute adapters" below).
- `--env <name>` records an environment label on the run and passes it to the adapter. The adapter may act on it; GTMS does not route on it. The value is written to the committed execution record and shown by `gtms status` for the test case, so it survives `gtms reset` and a fresh clone. On the prime path it is reconciled with the `environment:` line the result file was primed with: a `--env` that matches (or is left off) records the file's environment; a different `--env` is refused, naming both values and the file. The value is committed to a file, so it must not hold a secret.
- `--executed-by <name>` records the operator identity (default: the `GTMS_EXECUTED_BY` environment variable, then git `user.name`).
- `--run <name>` names the run the result belongs to. In a bulk run it also decides which earlier passes count as already passing. See "The run label (`--run`)".
- `--reassign-run` (with `--run`) moves a primed result to the named run by rewriting the `run:` line in its result file. It is refused without `--run`, and on an automated test case.
- `--executed-at <time>` records when the test ran, apart from the time GTMS records the result. See "Recording when a test ran (`--executed-at`) and loading past results".
- `--force` (bulk mode only) re-runs test cases the bulk loop would otherwise skip because their latest result is already a pass. The change checks still apply, and an automated test case with an active execute task is still skipped (`skipped (active task exists)`). Manual and agent execution are unchanged.
- `--fail-fast` stops a bulk run on the first failure.
- `-r` / `--recursive` runs across subfolders.
- `--allow-stale` bypasses the test case spec and script change checks for this run only. GTMS prints `Ran <tc-id> with change checks bypassed for this run only.` and `GTMS did not accept any spec or script changes for future runs.` It does not update the wiring record, so the next run without the flag checks again. It does not bypass a missing or unreadable script, or the pending-wiring bootstrap on a first execute; the first execute still settles `artefact-hash: pending` into a real hash.
- `-v` (global) adds the recorded and current hash values under a changed-spec or changed-script refusal. Without it they are left out.

Only an execute result counts as a test pass. A successful `gtms automate`, `gtms prime`, or `gtms create` means that stage completed -- it does not mean the test passed. So bulk `gtms execute <folder>` runs a test case that has been automated but never executed; it skips a test case only when that test case has a genuine prior execute pass against the current artefact (`--force` re-runs even those). `gtms status`, `gtms gaps`, and bulk `gtms execute` agree on this: a test case that has been automated but never executed reads as not executed on all three.

While GTMS is refusing any handoff in the project (see "GTMS refuses a handoff or the results directory" under Troubleshooting), bulk `gtms execute` does not skip any test case as already passing: it runs them, because the refused file could be the newest result. The refused file does not change the exit code on its own; the test cases' own outcomes decide it, as usual.

#### The manual execute adapters

`manual-execute`, `agent-execute`, `manual-execute-script` and `agent-execute-script` read the primed result file and record a manual result. They are manual-only and synchronous-only:

- **No `--framework`, or `--framework manual`.** The run records a manual result.
- **Any other `--framework` value.** Refused before GTMS creates a task or a handoff or starts the adapter, for a single test case and for a folder.
- **A non-manual `framework:` on the adapter's entry in `gtms.config`.** Refused when the adapter is selected for execute, by `--adapter` or by `defaults.execute`.
- **`mode: async` on the adapter's entry in `gtms.config`.** Refused in the same way.

The three refusals read as follows. `<adapter>` is the adapter you selected and `<framework>` is the framework GTMS refused, in both lines:

```text
✗ Adapter '<adapter>' records manual results and cannot run under framework '<framework>'.
    Omit --framework, or use --framework manual. To run the <framework> automation, use its adapter.

✗ Adapter '<adapter>' records manual results but gtms.config sets framework '<framework>'.
    Remove the framework setting or set it to manual.

✗ Adapter '<adapter>' records manual results but gtms.config sets mode 'async'.
    Set its mode to sync.
```

When more than one applies, GTMS reports only the first, in that order: a non-manual `--framework`, then a non-manual configured framework, then `mode: async`. So `--framework manual` with a configured `framework: bats` still gets the second message.

These checks run only when the adapter is selected for execute. A misconfigured entry that you are not using does not stop `gtms status`, `gtms gaps`, `gtms map` or `gtms triage`.

GTMS, not the script, decides the framework and mode these adapters record. If an edited `manual-execute-script.sh` or `agent-execute-script.sh` writes another framework, or `mode: async`, into its handoff, GTMS records `manual` and `sync` -- but only when it can save the corrected handoff. If GTMS cannot save it, the run fails, the task moves to `gtms/tasks/error/`, and no execution record is written. GTMS does not rebuild over a refused handoff, or over one that other writers keep replacing. After an ordinary save failure, the script's original handoff stays on disk; see "`gtms execute` failed while saving its result" under Troubleshooting.

An error from one of these adapters stays on the manual result. It does not mark a wired framework's result as errored in `gtms status`, `gtms map`, `gtms gaps` or `gtms triage`. You see it with `--framework manual`, and on a test case that has no wiring.

**Upgrading.** If a script or `gtms.config` relied on the earlier behaviour:

- Drop a non-manual `--framework` from calls to these adapters, or use `--framework manual`. To run an automated test, use that framework's own adapter.
- In `gtms.config`, remove the `framework:` setting from these adapters or set it to `manual`, and set `mode: sync`. The mode cannot simply be removed, because every adapter needs one.
- A custom definition for one of these names with no `framework:` setting used to fail. It now records a manual result.

**Earlier results are not rewritten.** Handoffs and execution records written by an earlier GTMS version keep the framework they recorded. If one named a wired framework, that framework's row can still show the manual run. In `gtms status --json`, the sign is that framework's `last_run_adapter` naming one of these four adapters. Earlier error task files are different: a manual error from these adapters no longer marks a wired framework as errored, whenever it was recorded. To clear a misattributed row, run `gtms reset <tc-id>`, then run the framework's own adapter again. Reset also clears any genuine result for that framework, and it does not remove the committed records under `gtms/execution/`.

#### When execute does not run a test case

Before it runs a wired, automated test case, GTMS checks the wiring record against the files on disk. These cases stop the run under either `execute.on-script-change` value:

- **The test case spec changed.** Check that the script still tests the current test case spec, then confirm it with `gtms link --refresh <tc-id> --framework <framework>`.
- **The script is missing.** Restore it, or regenerate it with `gtms automate <tc-id> --framework <framework> --force`.
- **The script cannot be read** (for example, a folder sits at its path). Make the path a readable file, then retry.
- **The script path points outside the project.** Repoint the wiring record with `gtms link <tc-id> --framework <framework> --artefact <path> --force`.
- **The script changed, but GTMS cannot read the test case spec** to confirm it is unchanged. Restore the test case spec or make it readable, then retry.
- **An execute task for the test case is already active.** Wait for it to finish.
- **The script or the wiring record changed while GTMS was preparing the run.** GTMS names the file and asks you to retry.

Under `execute.on-script-change: refuse`, a changed script also stops the run. Review it, then confirm it with `gtms link --refresh <tc-id> --framework <framework>`, or run it once with `--allow-stale`.

A refresh confirms a change you have reviewed. It cannot repair a missing or unreadable file, so GTMS never suggests one for those cases.

In bulk mode, each refused test case gets a `not run (<reason>)` line with its explanation directly underneath. The reasons are `spec changed`, `script changed` (only under `refuse`), `script missing`, `script unreadable`, `spec unavailable`, and `choose a framework` (the test case is wired for more than one framework and the run gave no `--framework`). The run ends with a five-part summary in this order:

```text
  1 passed, 1 skipped, 1 not run, 0 failed, 0 errored
```

A test case that was not run makes the command exit non-zero, like a failure or an error, so a run that executed nothing never reads as a success. A not-run test case does not stop a `--fail-fast` run.

Bulk runs group explanations by script:

- **Under `accept`**, a changed script shared by several test cases gets one notice: `<script> changed.`, `Hash: <old> -> <new>`, `GTMS accepted the change and ran <n> test cases.`, and the `Files updated:` list. The first run after a script edit runs those test cases even when their latest result is a pass, without `--force`; later runs skip them as already passing again.
- **Under `refuse`**, the test cases that share one changed script get one explanation. GTMS offers a single folder command, `gtms link --refresh <folder>` (with the run's `--framework` and `-r`), only when every affected test case in that folder changed because of that same script and nothing else changed. Otherwise it lists one `gtms link --refresh <tc-id> --framework <framework>` per test case, plus `gtms link --refresh <folder> --dry-run` and `gtms status` to inspect first.

A bulk run across the whole project that finds changed test case specs ends with a hint to run `gtms status -r` and confirm each one with `gtms link --refresh <tc> --framework <fw>`.

Execute is time-bounded. A sync execute adapter with no `timeout:` set is cancelled after a 30-minute default; set `timeout:` on the adapter (Go duration, e.g. `10m`) to choose a different bound. When the bound fires, GTMS terminates the whole descendant process tree, records `status: error` on the result contract with a timeout summary, moves the task file to `gtms/tasks/error/`, and exits non-zero -- so a re-run starts clean without manual task cleanup. See "When execute times out" under Troubleshooting, and `reference/adapter-guide.md` for the containment detail.

#### When a run fails after the adapter started

Some failures happen only after the adapter has run. The adapter may have replaced its handoff with a link or a folder, or GTMS may be unable to save the outcome. The test may already have had side effects, so `gtms execute` says it ran: a single test case prints `<tc-id> started, then failed.`, and a bulk run prints `started, then failed` under that test case's line. If GTMS has already said that it ran the test -- after accepting a script change, or with `--allow-stale` -- it does not repeat it. The task moves to `gtms/tasks/error/` and the command exits non-zero. Only `gtms execute` prints this line; `gtms create` and `gtms automate` do not.

GTMS accepts an outcome only once it has saved it. If it cannot save it, the command fails instead of reporting the outcome. A pass the adapter wrote into its own handoff can still be left behind in that case; see "`gtms execute` failed while saving its result" under Troubleshooting.

A script adapter that exits without writing a final outcome to its handoff is not a pass either. GTMS records the run as an error, prints `Execution result was not recorded: ...` with the reason, and exits non-zero; a bulk run counts it as errored. `reference/adapter-guide.md` covers what a script adapter must write.

### `gtms link`

A wiring record connects a test case to its automation script. `gtms link` writes or repairs one by hand. It has three repair modes, one question each:

- **Write / relink** (`--artefact`) -- *what does it run?* Points the wiring at a test script file.
- **Refresh** (`--refresh`) -- *is what it runs still what I reviewed?* Re-acknowledges a test case spec or script edit by recomputing the hashes.
- **Repoint** (`--adapter`) -- *who runs it?* Changes which execute adapter the wiring names, and nothing else.

Records are written to `gtms/automation/wiring/<tc-id>--<framework>.wiring.yaml`.

Positional:

- `<tc-id | folder>` -- the test case in write or `--check` mode; the test case or a folder to scan in `--refresh` mode; the test case (bare ID only) or a folder in repoint mode. Repoint also accepts `--all` in place of a positional for project-wide scope.

Flags:

- `--framework <name>` names the framework whose wiring record is being written or checked. Required in write and `--check` modes. Optional with `--refresh`: omit it to refresh every framework's record for the target. In repoint mode the new adapter's framework selects the wiring record on its own; an explicit `--framework` is an assertion that must agree with that adapter's framework, and a mismatch stops the command before anything is written -- it never filters or overrides.
- `--artefact <path>` names the test script file to link. Required in write mode; not valid with `--refresh` or `--adapter`.
- `--check` validates without writing. It confirms the artefact file exists (using the path stored in the wiring record when `--artefact` is omitted) and reports whether the record exists. It does not compare hashes -- spotting a changed test case spec or script is `gtms status`'s job.
- `--refresh` recomputes the testcase-hash and artefact-hash on an existing wiring record without retyping the artefact path. Use it to confirm a deliberate test case spec edit, or a script edit in a project set to `execute.on-script-change: refuse`. After `gtms execute` refuses a test case, confirm that one test case with `gtms link --refresh <tc-id> --framework <framework>`.
- `--adapter <name>` repoints the wiring record to a different execute adapter. GTMS rewrites only the adapter field: the artefact path and both hashes are preserved, so nothing goes stale and a pending first-execute stays pending. A missing artefact file warns and proceeds -- repoint fixes who runs the test, not what it runs. The old adapter does not need to exist in `gtms.config`.
- `--from-adapter <name>` narrows a repoint to records whose stored adapter is exactly this value. Optional for a single test case; required for folder, recursive, and `--all` repoints, so a bulk repoint can never touch wiring you did not mean to change.
- `--all` repoints across the whole project (requires `--from-adapter`; takes no positional and no `-r`).
- `--dry-run` is honoured in repoint mode and in `--refresh` mode: it previews exactly which records would change and writes nothing. Write mode and `--check` reject it. Works in both positions: `gtms link ... --dry-run` and `gtms --dry-run link ...`.
- `--force` overwrites an existing wiring record in write mode. Not valid with `--adapter`.
- `--strict` rejects a link or check whose target test case ID has no test case spec under `gtms/test/cases/`. In write mode the spec is required regardless (the `testcase-hash` is computed from it), so `--strict` mainly sharpens `--check`.
- `-r` / `--recursive` includes subdirectories when `--refresh` or a folder repoint targets a folder.

Repoint stops before writing anything when the request is unsafe: the four built-in prime-path execute adapters (`manual-execute`, `agent-execute`, and their `-script` variants) are rejected as targets, because `gtms execute` selects those by name before it consults wiring -- a record repointed to one would never drive a run. A repoint also aborts if a targeted test case ID has more than one test case spec anywhere in the project. Folder and recursive repoints scan for that across every test case they touch; a single-TC repoint checks it when you write the target with a folder in front of it (`gtms link login/tc-a1b2c3d4 --adapter ...`). A bare single-TC target and `--all` do not run the scan. Any repoint aborts if the new adapter's framework does not match the wiring's. After a bulk repoint, the summary reports how many records were repointed, skipped, warned, or errored; re-running the same command is safe -- zero remaining matches reports success.

The common repoint scenario is a decommissioned runner machine. Its adapter entry is deleted from `gtms.config`, a replacement is configured, and one command moves the whole tranche:

```bash
gtms link my-suite -r --from-adapter old-machine --adapter new-machine --dry-run   # preview
gtms link my-suite -r --from-adapter old-machine --adapter new-machine            # repoint
```

Repoint changes the stored default permanently; `gtms execute --adapter <name>` overrides the runner for one invocation without touching the record. `gtms status` shows both sides -- the wired default and the runner that produced the latest result.

#### Previewing a refresh

`--refresh` rewrites hashes on records you may not have looked at recently, and a folder or recursive refresh can touch a lot of them at once, so refresh mode honours `--dry-run`. Add it to see the scope first -- nothing is written:

```text
$ gtms link checkout --refresh --dry-run
  ✓ [dry-run] Would refresh: tc-00000001 (bats) -- testcase-hash
  ⊘ [dry-run] Current: tc-00000002 (bats)

  [dry-run] 1 would refresh, 1 current, 0 failed
```

Then run the same command without the flag:

```text
$ gtms link checkout --refresh
  ✓ Refreshed: tc-00000001 (bats)
  ⊘ Current: tc-00000002 (bats)

  1 refreshed, 1 current, 0 failed
```

The preview is the real refresh with the writes switched off. It selects records the same way and validates them the same way, including the check that the writer would accept each record -- so on unchanged inputs a clean preview predicts a clean refresh: the records it lists are the records the refresh acts on, and the failures it reports are the failures the refresh reports. That is what makes it worth reading rather than just running the refresh twice.

What the preview cannot promise is the write itself. It stops before touching the filesystem, so anything that only goes wrong at write time -- a read-only file, a full disk, or someone editing the same records in between -- can still fail a refresh that previewed clean. Read a clean preview as "nothing here is stale or malformed", not as a guarantee the run will exit zero.

The `[dry-run]` label marks the preview's outcome lines -- the per-record results and the summary -- and it is on failures as well as successes. Two kinds of line do not carry it. The first is anything GTMS turns down before it starts refreshing at all: a missing or malformed positional target, a malformed `--framework` value, or a flag-compatibility rejection (`--check`, `--force`, or `--strict` combined with `--refresh`). Those read identically whether or not you asked for a preview, so there is no real-refresh output to confuse them with. The second is the indented remediation hint printed underneath an error, which stays unlabelled even when the error line above it is labelled. So the rule works in one direction only: an unlabelled *outcome* line means a real refresh ran. Do not read an unlabelled line as proof of that on its own.

A malformed framework and an unknown one are not the same thing. `--framework bad/fw` is rejected outright, because that is not a valid framework name. `--framework cypress` is accepted even when nothing in the project is wired for cypress -- and from there, what you see depends on whether you named a folder or a single test case.

On a folder, refresh honours the flag as usual: the preview runs, matches nothing, and succeeds.

```text
$ gtms link checkout --refresh --framework cypress --dry-run

  [dry-run] No wiring records in scope.

  [dry-run] 0 would refresh, 0 current, 0 failed
```

That exits zero, so a typo in a framework name reads as "nothing to do" rather than as a failure. When you filter a folder by framework, check the summary counts and not just the exit code.

On a single test case the flag is honoured too, but the same typo is an error rather than an empty result, and there is no summary line at all:

```text
$ gtms link tc-00000001 --refresh --framework cypress --dry-run
✗ [dry-run] No wiring record found for 'tc-00000001' (framework: cypress).
    Run 'gtms link tc-00000001 --framework cypress --artefact <path>' to create it.
```

That exits non-zero. So an unmatched framework filter is an empty success on a folder and a failure on a single test case -- worth knowing if you script the same filter across both.

Two summary lines are worth telling apart. `[dry-run] Nothing to refresh -- all wiring is current.` means the records exist and are up to date. `[dry-run] No wiring records in scope.` means there are none to refresh at all -- the fix there is `gtms link <target> --framework <name> --artefact <path>` to create them, not a refresh.

A validation failure shows up in the preview and sets a non-zero exit code, so a preview in a script fails the same way the refresh would. A record whose `artefact-hash` still reads `pending` previews only `testcase-hash`, because that is all a real refresh would change.

`gtms automate` writes wiring records automatically. Reach for `gtms link` only when you need to author or repair one outside the automate flow: `--artefact` to change what a record runs, `--refresh` to acknowledge an edit, `--adapter` to change who runs it.

### `gtms status`

`gtms status` is the pipeline dashboard. It answers "what is the current state of my test cases?"

- With no argument: folder summary (test-case counts per folder).
- With a folder name: scoped view of the test cases in that folder.
- With a `tc-XXXXXXXX` argument: detail view for that single test case.

When the folder's test cases are held in subfolders, the scoped view adds a FOLDER table of those subfolders below the folder's own test cases -- one row per direct subfolder, counted through every level, with the same columns the project summary uses. A folder whose test cases are all in subfolders shows that table instead of "No test cases found." `--json` is not changed: it lists only the test cases directly in the folder and keeps its shape; use `-r` for a flat list through the subfolders. A spec file in a subfolder that cannot be read makes the scoped view name it on stderr and exit 1, as `-r` does.

Example output (`gtms status shop`, a folder with one test case of its own and two subfolders):

```text
Scope: gtms/test/cases/shop/ (use -r for recursive)

TEST CASE               CREATE  AUTOMATE  EXECUTE  LAST RESULT
----------------------  ------  --------  -------  -----------
tc-a1b2c3d4  gift-wrap  ✓       —         —        —

Key:
  ✓ = complete  ✗ = error  ⚠ = spec or script changed  ⊘ = skipped
  ● = in progress    ○ = pending  — = not yet attempted

FOLDER    TC  CREATE  AUTOMATE  EXECUTE  SKIP
--------  --  ------  --------  -------  ----
checkout  2   ✓       ○ 0/2     ○ 0/2    —
search    1   ✓       ○ 0/1     ○ 0/1    —

Key: ✓ = all pass  ✗ = some failing  ● = in progress  ○ = not yet attempted  ⊘ = skipped
```

A folder with test cases only of its own prints the first table alone. A folder with only subfolders prints the second table alone.

Flags:

- `--json` emits a machine-readable JSON representation of the same data the table shows.
- `-r` / `--recursive` includes test cases from subfolders. With no positional argument and `-r`, status flattens the whole project into one list.
- `--framework <name>` selects which results are shown per test case. A framework name shows that framework's own results; `agent` shows the results an agent recorded on the prime path, and `manual` shows the results a person recorded or whose origin is not known. `agent` and `manual` are selectors here only -- a prime-path result is always stored under the framework `manual`, so a script framework's filter (such as `bats` or `shell`) does not show prime-path results. Test cases with nothing the chosen word selects show em-dashes in the AUTOMATE, EXECUTE, and LAST RESULT columns instead of falling back to another framework's record. If the framework comes from a config default rather than this flag, the older fallback behaviour still applies -- GTMS may show a wiring record for a different framework instead.
- `--show-triage` adds triage classification to the human output: a `TRIAGED` count column on the folder summary, a `TRIAGE` column on a per-test-case table, and a `TRIAGE:` block on a detail card.
- `--triage <value>` narrows the view to test cases carrying that stored triage value. It implies `--show-triage`, so you do not need both.
- `--run <name>` shows the result recorded under that run in place of the latest. See "Reading a previous run (`--run`)" below.
- `--no-run` shows the results recorded with no run name in place of the latest, in every view `--run` works in. The results with no run name are not a run. Cannot be used with `--run`. See "Reading the results with no run name (`--no-run`)" below.

Triage presentation is opt-in. Without `--show-triage` or `--triage`, `gtms status` prints exactly what it printed before triage existed, so anything scripted against its text output is unaffected.

When some test cases cannot be read, a folder, `-r`, or bare `gtms status` still prints every test case it can read. It leaves out a test case whose ID two test case specs declare, and a test case spec it cannot read (no `test_case_id`, malformed frontmatter, an invalid ID, or a missing or wrong format header). Those are left out of the rows and out of every count, named on stderr, and the command exits 1:

```text
$ gtms status checkout
Scope: gtms/test/cases/checkout/ (use -r for recursive)

TEST CASE          CREATE  AUTOMATE  EXECUTE  LAST RESULT
-----------------  ------  --------  -------  -----------
tc-03451376        ✓       —         —        —
tc-11111111  good  ✓       —         —        —
...
✗ test case ID 'tc-33333333' is ambiguous -- it has 2 project-wide owners:
    gtms/test/cases/checkout/tc-33333333-a.md
    gtms/test/cases/search/tc-33333333-b.md
    Resolve the duplicate IDs before targeting 'tc-33333333'.
✗ ownership of a candidate spec under gtms/test/cases/checkout/ cannot be proved from gtms/test/cases/checkout/tc-55555555-no-id.md: add a test_case_id to gtms/test/cases/checkout/tc-55555555-no-id.md, or remove the file.
✗ 2 test cases could not be read; the output above leaves them out
    Repair the files named above and rerun.
```

A duplicate counts across the whole project: a folder view reports one of its test cases if a second copy sits in any other folder. A test case spec that cannot be read is reported only by a view that covers its folder. When every test case in scope is affected, the usual "No test cases found." line is not printed, because the folder is not empty. `--json` stays valid JSON either way -- `[]` or an object with zero totals when nothing could be read -- so a script must check the exit code as well as the JSON. `gtms status <tc-id>` on an affected test case prints nothing on stdout, names the problem on stderr, and exits 1. See Troubleshooting for the fixes.

A refused handoff, or a refused `.gtms/results/` folder, also makes the output incomplete. `gtms status` still prints every result it can read safely, names each refused path on stderr, and exits 1. The refused file is never shown as a result. `--json` output on stdout stays valid JSON with no warning text in it. See "GTMS refuses a handoff or the results directory" under Troubleshooting.

Example output (folder summary, bare `gtms status`):

```text
FOLDER      TC  CREATE  AUTOMATE  EXECUTE  SKIP
login        8  ✓       ✓         ✓        —
payments     6  ✓       ○ 4/6     ✗ 2/6    —
onboarding   3  ✓       ○ 0/3     ○ 0/3    —
platform     5  ✓       ✓         ⊘ 3/5    ⊘ 2
```

A folder scope (`gtms status login`) drops into a per-test-case table with a `LAST RESULT` column showing the recorded result and its framework annotation. A test case ID (`gtms status tc-a3f72b10`) shows a detail card instead: one line each for CREATE, AUTOMATE, and EXECUTE, with the recorded result on the EXECUTE line, plus paths to the automation script and last run.

When a test case is linked to more than one framework and you do not pass `--framework`, `gtms status` shows **one** framework's result and names it in the `LAST RESULT` label, for example `pass [alpha]`. It picks the first framework, in this order: one whose spec and test file are both unchanged since they were linked, then one where either has changed, then one whose linked file is missing; a tie is broken by framework name. This is a different question from the one `gtms map` asks -- `map` shows the worst result across the linked frameworks and names whichever produced it -- so the two views can name different frameworks, and show different results, for the same test case. To see every framework's own result, use `gtms status --json` or pick one with `--framework <name>`.

The two views ask different questions of the EXECUTE column, so the same failing test shows a different icon on each. That is deliberate, and worth knowing before it surprises you.

In the table, the EXECUTE icon answers **did the stage run?** A test that ran to completion gets `✓` even when it failed, because the run itself finished; the failure is reported next to it in `LAST RESULT`:

```text
TEST CASE            CREATE  AUTOMATE  EXECUTE  LAST RESULT
-------------------  ------  --------  -------  -----------
tc-00000001  sample  ✓       ✓         ✓        pass [bats]
tc-00000002  sample  ✓       ✓         ✓        fail [bats]
```

In the detail card, the EXECUTE icon answers **what was the result?** The same failing test reads `✗`, on the same line as the word that says so:

```text
tc-00000002  sample: Sample tc-00000002
───────────────────────────────────────
CREATE:     ✓ (REQ-1)
AUTOMATE:   ✓ (bats, 2026-08-11)
EXECUTE:    ✗ (Fail, 2026-08-11 17:34 UTC [bats])
```

A skipped test shows `⊘` on the detail card, and a run that errored shows `✗`. So pick the view that answers your question: the table to see how far the pipeline has got, the detail card to see how one test actually did. For a wired test case with a result, the detail card also shows a `Runner:` line naming the adapter that produced that result; whenever that differs from the adapter the wiring currently names, the wired default appears in parentheses beside it -- after a one-run `gtms execute --adapter` override, or right after a repoint until the next run. The JSON carries the same pair on each `frameworks[]` entry as `wired_adapter` and `last_run_adapter`.

#### How each test was run

There are three ways a test gets run, and `gtms status` says which. The label in the `LAST RESULT` column, and in the EXECUTE line of a single test case, reports it:

- `[manual]` -- a person ran the test by hand and recorded the result on the prime path.
- `[agent]` -- an agent ran the test from the test case and recorded the result on the prime path. The `AUTOMATE` column (and the `gtms map` AUTOMATE stage) reads `agent` for such a result, where a person's reads `manual`; the single test case view reads `agent (Agent testing (recorded))`.
- `[<framework>]` -- a script ran the test under that framework, for example `pass [bats]`.
- `[<framework>, imported]` -- the result was loaded from a report by `gtms import`, for example `pass [playwright, imported]`. A result GTMS executed under the same framework keeps the plain `[<framework>]`.

A person and an agent both record on the prime path, under the stored framework `manual`; `agent` is a label GTMS works out from the adapter that recorded the result, not a stored framework. Nothing about where or how the result is stored changes.

**Who ran it.** The single test case view prints one `Run by:` line with the name recorded when the test was executed -- a person's name, or the model an agent gave. The line is absent for an imported result and for any result with no recorded name; there is no "not recorded" placeholder. A script's result keeps its `Runner:` line as well. In `--json` each framework entry gains `run_kind` (`person`, `agent`, `script` or `import`) and fills `last_run_adapter` and `executed_by` (`executed_by` is left out when no name was recorded).

**One current result on the prime path.** A test case has one prime-path result file. Whoever recorded last -- a person or an agent -- gives the current result and its label in the plain view; earlier results and their labels are read with `--run <name>`. If a person and an agent both record for one test case under the same run name, the by-run view shows the later one only, so the guidance is: one recorder for each test case under a run.

**What the label does and does not say.** It reports which adapter recorded the result. It is not proof of who did the work: an agent that uses the manual adapter shows `[manual]`, a person who uses the agent adapter shows `[agent]`, and the name is whatever was given at execute time. Where GTMS cannot work out the kind -- a result file filled in but not yet executed, a result whose file was edited after it was recorded, or one with no matching committed record -- the result still shows `[manual]`, with no `Run by:` line and no `run_kind` in `--json`. The first two also carry the `not recorded` mark described next. These results, and a result file that is stamped and has no result yet, show under `--framework manual` and not under `--framework agent`.

**Typed in versus recorded.** A prime-path result passes through four states, shown as `manual_result_state` on the `manual` entry in `gtms status --json` (single test case, folder and `-r`) and in `gtms map --json`, and as `manual_coverage` in `gtms map --json` and `gtms gaps --json`:

- `prepared` -- the file is stamped and has no result yet.
- `filled` -- a result is typed into the file but no execution record matches it, so `gtms execute` has not recorded it. The single test case view reads `Manual testing (filled in, not recorded)` and its EXECUTE line ends `[manual], not recorded)`; the folder and `gtms map` rows carry `[not recorded]` after the result.
- `recorded` -- the file matches a result `gtms execute` recorded.
- `unknown` -- a result is typed in and GTMS cannot tell whether it was recorded (typically a result recorded before GTMS began keeping per-run copies of the result file). The mark shows in the same three places: the single view reads `Manual testing (recording not known)`, its EXECUTE line ends `[manual], recording not known)`, and the folder and `gtms map` rows carry `[recording not known]`. Recording the result again clears it.

A `filled` result on the single test case view and on its folder row:

```text
tc-a1b2c3d4  pay-by-card: Pay by card
─────────────────────────────────────
CREATE:     ✓ (REQ-42, 2026-12-12)
AUTOMATE:   manual (Manual testing (filled in, not recorded))
EXECUTE:    ✓ (Pass [manual], not recorded)
```

```text
TEST CASE                   CREATE  AUTOMATE  EXECUTE  LAST RESULT
--------------------------  ------  --------  -------  ----------------------------
tc-a1b2c3d4  pay-by-card    ✓       manual    ✓        pass [manual] [not recorded]
```

A result is on record only when `gtms execute` has recorded it. An edit to the result file after it was recorded drops it back to `filled`, because the file no longer matches what was recorded. The one exception is `gtms prime --update-hash`, which leaves a result `recorded`. A `filled` result shows under `--framework manual`, never under `--framework agent`, and does not exist under `--run`.

The folder summary counts each state as `manual_prepared`, `manual_filled`, `manual_recorded` and `manual_unknown` (each omitted when zero), while `executed`, `passing` and `failing` there still count a typed-in result and so are not proof that it was recorded. The `--run` and `--no-run` views read the committed execution records, so every result they show is already recorded and they carry no `manual_result_state`.

**A test case edited after its result was recorded.** A recorded result is a statement about the test case as it was. When the test case spec is edited afterwards, the plain views mark the result and leave the decision to you:

```text
EXECUTE:    ✓ (Pass, 2026-12-15 17:38 UTC [manual], run nightly, env staging)
  Drift detected: test case spec changed since this result was recorded
  Run by: Priya Tester
```

The folder row and the `gtms map` row show `[drift]`, and `gtms gaps` lists the test case under `Manual results with TC drift`. In `--json` the fact is `drift_detected: true` in `gtms status <tc-id> --json` and `gtms map --json`, and `gtms gaps --json` lists the test case under `drift_detected`. To clear the mark, run the test case again, or run `gtms prime <tc-id> --update-hash` when the result still stands. `--update-hash` keeps the result, its label and its `Run by:` line.

The mark has an older form. When the test case spec had already changed between prime and execute, `gtms execute` records the result with a warning, and the line reads `Drift detected: <time>` with the time the change was found; `--json` then also carries `drift_detected_at`. A spec edited after the result was recorded has no time, on screen or in `--json`.

GTMS does not give this later-edit mark to a `filled` or `unknown` result, to a result file with no `test_case_hash` line, or to a script's result on the same test case. A row can still carry two marks: a result recorded with a drift warning and then edited reads `pass [manual] [drift] [not recorded]`. The order on a row is fixed: `[drift]`, then `[not recorded]` or `[recording not known]`, then `[missing file]`.

**The two meanings of `manual`.** The word does two jobs, and the context says which:

| Where | `manual` means |
|---|---|
| The `LAST RESULT` label and the `AUTOMATE` column | A person ran the test; or, as the fallback, a prime-path result whose kind is not known |
| `--framework manual` on `gtms status` and `gtms map` | A filter word: the results a person recorded, and those whose kind is not known. Its partner is `--framework agent` |
| The line under a pair in `gtms compare` | The kind of run: a person ran that side. `manual` alone, with no name, can also be a side whose kind is not known |
| Everywhere a framework is a stored name you type back -- `gtms compare`, `gtms triage`, `gtms execute`, `gtms prime`, `gtms link`, `gtms gaps` | The prime path: results a person or an agent recorded |

| Shown on screen | In `--json` (`run_kind`) | Recorded by |
|---|---|---|
| `[manual]` | `person` | the manual adapter |
| `[manual]` | left out | not known: no committed record matched, or an adapter outside the prime-path set recorded under `manual` |
| `[agent]` | `agent` | the agent adapter |
| `[<framework>]` | `script` | any other execute adapter |
| `[<framework>, imported]` | `import` | the import path |
| `Run by:` | `executed_by` | the name given at execute |

When the result shown has a run name, the EXECUTE line adds `, run <name>` after the `[framework]` tag. A result with no run name prints the line exactly as above:

```text
EXECUTE:    ✓ (Pass, 2026-12-03 07:24 UTC [bats], run pr-481)
```

When the result has an environment, the line adds `, env <value>` after the run. An ordinary name is shown as typed:

```text
EXECUTE:    ✓ (Pass, 2026-12-15 17:38 UTC [manual], run nightly, env staging)
```

When the time the test ran differs from the time GTMS recorded the result -- a past result loaded with `--executed-at` -- the line adds `loaded <recorded-time> UTC`. The order inside the brackets is fixed: the outcome and the time the test ran, the `[framework]` tag, `run <name>`, `env <value>`, the `loaded` marker, then `not recorded` or `recording not known` for a result that is not on record:

```text
EXECUTE:    ✗ (Fail, 2026-11-26 17:07 UTC [bats], run e2e-2026-11-26, loaded 2026-12-03 07:24 UTC)
```

For a `filled` result whose file was edited after an earlier execute, the run, the time and the environment on the line can be those of that earlier recorded execute, not of what is now typed in. The `not recorded` ending is what tells you:

```text
EXECUTE:    ✓ (Pass, 2026-12-15 17:38 UTC [manual], run nightly, env staging, not recorded)
```

On screen, the run name and the environment show on the detail card only. The folder table, `gtms map` and `gtms gaps` do not show them, and `map` and `gaps` cannot filter by them. In `--json`, `gtms status` carries both, and `gtms map` carries the environment but not the run name. To see one run's results, use `gtms status --run <name>`.

A `⚠` after the EXECUTE icon means the test case spec or the automation script changed since the wiring record was written. The detail card names which: `-- test case spec changed`, `-- automation script changed`, or `-- test case spec and automation script changed`. In `--json`, the `wiring_drift` field on each `frameworks[]` entry carries the same fact as `testcase`, `artefact`, or `both`. Under the default `execute.on-script-change: accept`, a `⚠` caused only by a script change clears on the next `gtms execute`. A test case spec change, or any change under `refuse`, needs `gtms link --refresh <tc-id> --framework <framework>`.

A `[missing file]` mark at the end of the `LAST RESULT` cell means the test file a test case is linked to has been deleted or renamed -- the wiring record still points at it, but nothing is there on disk. This is a separate signal from `⚠`: `⚠` means the spec or the script changed, `[missing file]` means a linked file is gone, and a row can carry both. The mark covers every framework the view is looking at, not only the one whose result the row shows: without `--framework` a test case linked to more than one framework names each framework whose file is missing, as `[missing file: alpha]` or `[missing file: alpha, beta]`; with `--framework <fw>` it covers that framework only and reads the bare `[missing file]`. On the detail card the shown framework's `Automation:` line ends ` (file missing)`, and each other linked framework whose file is missing adds a `Missing file: <path> [<framework>]` line directly beneath it. A prime-path manual or agent result never carries the mark, because it has no linked test file. Restore the file and the mark goes. The mark is a reading-view signal only: `--json`, `gtms gaps` (which lists the same test cases under "Missing artefacts") and the folder summary are unchanged by it.

In `--json`, `frameworks[]` lists the evidence GTMS holds for a test case, one entry per framework. An entry from a wiring record has `wired: true`. A manual result file is an entry with `framework: "manual"` and `wired: false`, whether or not the test case is also wired. So a manual-only test case -- a manual result file and no wiring -- has one `manual` entry. Only a test case with neither has `frameworks: []`. To ask "does this test case have automation wiring?", read the test case's own `wired` field, not whether `frameworks[]` is empty.

An entry has a `run` key when its latest finished result has a run name. With no run name the key is absent, not empty. `last_executed_here` is the time the test ran. `last_recorded_here` is added only when the time GTMS recorded the result differs from it.

`selected_framework` names the framework the view is showing for a test case. Without `--framework` it follows the usual selection; with a framework's name, `--framework <fw>`, it is `<fw>`, or `null` when the test case has nothing under `<fw>`. The flag selects, it does not prune: `frameworks[]` still holds every framework, in name order, under `--framework`. So a script must read the entry whose `framework` matches the one it asked for (or equals `selected_framework`), never `frameworks[0]` -- after asking for one framework, `frameworks[0]` may be a different framework's result.

Under the filter words `agent` and `manual`, `selected_framework` is the stored name, never the word `agent`. With `--framework agent` it is `manual` for a test case whose prime-path result an agent recorded, and `run_kind` on that entry says `agent`. With `--framework manual` it is `manual` for a result a person recorded and for one whose kind is not known. A test case with nothing the word selects has `null`.

The `manual` entry carries `artefact` (the manual result file), `artefact_present: true`, and empty `wiring_drift` and `wiring_bootstrap`. Its `manual_result_state` is `prepared`, `filled`, `recorded` or `unknown` (see "Typed in versus recorded" above). Its result fields follow what is in the manual result file, whether or not `gtms execute` has recorded it:

- **No result in the file (`prepared`).** No `last_status_here` or `last_result_here`.
- **A pass or a fail in the file.** `last_status_here: complete`, and `last_result_here: pass` or `fail`.
- **A skip in the file.** `last_status_here: skipped` and `last_result_here: skipped`.

Only `manual_result_state: recorded` says the result is on record. A `recorded` entry also carries `last_run_adapter` and `run_kind` when one of the built-in manual or agent execute adapters recorded it, plus `executed_by`, `run` and `environment` when the result has them. A result recorded by an adapter of your own under the `manual` framework is `recorded` too, but its kind is not known, so it has no `last_run_adapter`, `run_kind` or `executed_by`.

It never carries `wired_adapter`. It carries `last_executed_here` and `last_recorded_here` only when the manual result's two times differ; both come from the matching committed execution record, and the EXECUTE line on the detail card then shows the `loaded` marker. `selected_framework` stays `null` in the default view. It is `"manual"` with `--framework manual` when a person recorded the result or its kind is not known, and with `--framework agent` when an agent recorded it. A script framework's name never selects the manual result.

Example output (`gtms status tc-a1b2c3d4 --json`, a manual-only test case with a recorded pass, trimmed):

```json
{
  "testcase": "tc-a1b2c3d4",
  "wired": false,
  "manual_ready": true,
  "frameworks": [
    {
      "framework": "manual",
      "wired": false,
      "wiring_drift": "",
      "artefact_present": true,
      "artefact": "gtms/manual/records/tc-a1b2c3d4--manual.result.yaml",
      "last_run_adapter": "manual-execute",
      "wiring_bootstrap": "",
      "last_status_here": "complete",
      "last_result_here": "pass",
      "executed_by": "Priya Tester",
      "environment": "staging",
      "run": "nightly",
      "run_kind": "person",
      "manual_result_state": "recorded"
    }
  ],
  "selected_framework": null
}
```

**Upgrading.** If a script calls `gtms status`, `gtms map`, `gtms gaps` or `gtms compare`, or reads their `--json`:

- `--framework manual` on `gtms status` and `gtms map` no longer selects an agent's results. A script that used it to list every prime-path result now misses them. Use both filter words, or no filter and the `run_kind` key of `--json`.
- Under `--framework`, the folder summary `--json` counts only what the filter selects: `executed`, `passing`, `failing`, `errored`, `skipped`, `in_flight` and the `manual_*` counts. It used to count everything. Under `--framework agent`, `manual_recorded` counts the agent's results and the other `manual_*` counts are absent. Under a script framework's name all the `manual_*` counts are absent. `created` and `draft_count` do not change with the filter.
- Each pair in `gtms compare --json` has new keys for each side: `last_run_adapter_a`, `run_kind_a` and `executed_by_a`, and the same three with `_b`. A script that checks for an exact set of keys sees them. A new key is present with a value or absent, never empty or `null`, and no existing key changed name, type or meaning.
- A project with a framework named `agent` is refused until the framework is renamed (see "Renaming a framework called `agent`" in Key terms).
- `manual_coverage` (in `gtms map --json` and `gtms gaps --json`) takes four values: `prepared`, `filled`, `recorded` and `unknown`. It used to take two, and `recorded` meant "the file has a result". It now means "`gtms execute` recorded it". `manual_result_state` carries the same value on the `manual` entry in `gtms status --json` and `gtms map --json`; `gtms gaps --json` has `manual_coverage` only.
- `manual_recorded` in the folder summary counts only recorded results, so it is smaller where results were typed in and not executed. The difference is in `manual_filled` and `manual_unknown`.
- `drift_detected` can be `true` with no `drift_detected_at` beside it. A test case spec edited after the result was recorded has no time.
- A result recorded before GTMS kept a copy of the result file for each recorded result shows `[recording not known]` until it is recorded again.
- The upgrade changes no stored file.

#### Reading a previous run (`--run`)

By default `gtms status` shows the latest result, so a later run replaces an earlier one in every view. `gtms status [target] --run <name>` shows, for each test case and framework, the result recorded under that run. An earlier run can be read back at any time.

- It works in every scope: the project summary, a folder, `-r`, and a single test case.
- It works on screen and with `--json`, alone or with `--framework`.
- On screen, one line names the run: `Showing results recorded under run '<name>'.` The JSON has no such line.

**Where the results come from.** Only the committed execution records under `gtms/execution/`. For this view GTMS does not read the local handoffs under `.gtms/results/` or the editable manual result file. Because the execution records are committed, `--run` shows results that plain `gtms status` cannot:

- on a fresh clone, where `.gtms/results/` is gitignored and absent;
- after `gtms reset`, which leaves the execution records in place.

Example output (`gtms status regression --run nightly-2026-11-25`, after a later run named `nightly-2026-11-26`):

```text
Scope: gtms/test/cases/regression/ (use -r for recursive)

Showing results recorded under run 'nightly-2026-11-25'.

TEST CASE                          CREATE  AUTOMATE  EXECUTE  LAST RESULT
---------------------------------  ------  --------  -------  -----------
tc-37fe5416  reset-password        ✓       ✓         ✓        pass [bats]
tc-a5fef2c9  export-csv            ✓       ✓         —        not run
tc-e55fde17  login-valid           ✓       ✓         ✓        pass [bats]
tc-e6ca994e  login-wrong-password  ✓       ✓         ✓        fail [bats]

Key:
  ✓ = complete  ✗ = error  ⚠ = spec or script changed  ⊘ = skipped
  ● = in progress    ○ = pending  — = not yet attempted  not run = no result under this run
```

**`not run`.** A test case or framework with no result under the run shows `not run`. GTMS never fills the gap with a result from another run, from a result with no run name, or from the latest result. A task still in progress under the run also shows `not run`.

**What comes from the run, and what stays current.** The result, the summary counts and the result columns come from the run. The CREATE and AUTOMATE state, drift, the automation path and the wiring show the project as it is now. On a single test case, a `Last run:` line under `Automation:` names the test file that ran. It is printed only when that file is not the one now linked.

**What the by-run views do not mark.** Every result they show is one `gtms execute` recorded, so they carry no `not recorded` mark and no `manual_result_state`. They also do not show the mark for a test case spec edited after its result was recorded; plain `gtms status` does.

**What a by-run result carries.** It carries the result, the summary, the run, the adapter, who ran it (shown as `Run by:` and as `executed_by` in `--json`), the environment it ran against (shown as `env` on the EXECUTE line and as `environment` in `--json`) and the time the test ran, plus the recorded time when that differs. It does not carry the git commit, the branch, the dirty flag, the log excerpt, or whether the run itself errored.

**Manual evidence (single test case).** When you read a single manual test case under `--run`, the detail view also shows the steps and notes of the result that run shows -- the manual evidence GTMS kept when the result was recorded. Each time `gtms execute` records a manual result, GTMS keeps a byte-identical copy of the result file beside that result's execution record (`gtms/execution/task-XXXXXXXX--tc-XXXXXXXX.manual-result.yaml`), so a later run never overwrites an earlier run's steps and notes. The detail shows the steps (name, status, notes and defects), the defects and the skip reason when present, and the path of the copy; who ran it is shown once, on the `Run by:` line above the steps, taken from the committed execution record (not from a name typed into the result file). `--json` carries the steps as an `evidence` object on the `manual` framework entry, and the entry's `artefact` names the copy. A result recorded before this feature, or one whose copy was removed, shows its result and says no evidence is kept for it (`evidence: null`), and exits 0. A copy that cannot be read as evidence (a link, not valid YAML, a missing field, or one that disagrees with its record) is reported on stderr with the file named and a non-zero exit, while the result itself is still shown and the JSON stays valid with the copy's `path` and an `error`. Folder, `-r`, project and plain `gtms status` views are unchanged and show no evidence.

Example output (`gtms status tc-821dd0c5 --run night-2`, a manual result with two steps):

```text
tc-821dd0c5  locked-account-sign-in: locked-account-sign-in
───────────────────────────────────────────────────────────
Showing results recorded under run 'night-2'.
CREATE:     ✓ (Complete, 2026-12-04)
AUTOMATE:   manual (Manual testing (recorded))
EXECUTE:    ✗ (Fail, 2026-12-04 08:54 UTC [manual], run night-2)
  Step 1: Open the sign-in page [pass]
  Step 2: Sign in with a locked account [fail]
    Signed in; a session cookie was set.
    Defects: SHOP-212
  Evidence: gtms/execution/task-949cbd03--tc-821dd0c5.manual-result.yaml
```

GTMS reads only the copy of the result it is showing. A broken copy that belongs to another result changes neither the output nor the exit code. For what to do about a copy GTMS cannot read, see "The evidence for this result could not be read" under Troubleshooting.

Example output (`gtms status tc-d4e5f6a7 --run nightly-1 --json`, a script's result under a framework named `shell`, trimmed to the `frameworks[]` entry):

```json
  "frameworks": [
    {
      "framework": "shell",
      "wired": true,
      "wiring_drift": "",
      "artefact_present": true,
      "artefact": "tests/tc-d4e5f6a7-order-total.sh",
      "wired_adapter": "shell-runner",
      "last_run_adapter": "shell-runner",
      "wiring_bootstrap": "ready",
      "last_executed_here": "2026-12-15T18:04:58Z",
      "last_result_here": "pass",
      "summary": "order total ok",
      "executed_by": "Sam Tester",
      "run": "nightly-1",
      "run_kind": "script"
    }
  ],
```

`run_kind` says what ran the result: `script` here, and `person` or `agent` for a prime-path result.

**Triage.** With `--show-triage` or `--triage`, the triage note shown is the one recorded for that run, beside that run's result. A note made against a run that left no execution record is not visible in this view. To list the notes recorded for a run, including one whose run left no execution record, use `gtms triage --list --run <name>`. Add `--include-resolved` to list resolved notes too (see `gtms triage`).

**Refusals and errors.** Each of these prints nothing on stdout and exits non-zero:

- A run name that breaks the naming rule, or an empty `--run`.
- A valid name that no execution record carries. The message names the run.
- One broken execution record. It stops the whole view, and the message names the file. A record is broken when GTMS cannot read it, when it has the wrong shape, when it holds more than one YAML document, or when its `run:` value is not a valid run name written as text (an unquoted `5` reads as a number, for example). The same holds for a value of the wrong kind in `environment`, `artefact_hash`, `test_case_hash`, `git_commit`, `git_dirty` or `result_reported`. This applies even when the broken file is outside the target or belongs to another run.

The message for a name no execution record carries:

```text
$ gtms status --run no-such-run
✗ no result is recorded under run "no-such-run".
    Check the run name, or run gtms status without --run to see the latest results.
```

**Known gap.** A run that ended in an error and left no execution record is not seen. An asynchronous execute that errors writes none. Its row shows `not run`, or an earlier result under the same run name.

Views without `--run` are unchanged. To line two runs up against each other, use `gtms compare`.

#### Reading the results with no run name (`--no-run`)

A `gtms execute` run with no `--run` records a result with no run name. `gtms status [target] --no-run` reads those results back, in the same way `--run <name>` reads a named run, from the same committed execution records under `gtms/execution/`. So they can be read on a fresh clone and after `gtms reset`, which plain `gtms status` cannot do.

The results with no run name are **not a run**: they are every result recorded without a name, whenever that was. For each test case and framework `--no-run` shows the latest of them, by the same order GTMS uses everywhere. A result recorded under any named run is never shown under `--no-run`.

- It works in every scope that `--run` does: the project summary, a folder, a folder of subfolders, `-r`, a single test case, and `--json` of each, alone or with `--framework`.
- On screen, one line names it: `Showing results recorded with no run name.` In the single-test-case view the EXECUTE line has no `, run <name>` part. The key under a table of test cases ends `not run = no result with no run name`. In `--json` a result has no `run` key (it is absent, never `null` or empty).
- Unlike `--run <name>`, `--no-run` is not refused when nothing was recorded without a name: "nothing was recorded without a name" is a true answer, so each row simply shows `not run` (or a dash for a test case that is neither primed nor linked) and the summary counts no result.
- A record whose `run:` value cannot be read stops `--no-run` exactly as it stops `--run`. A record counts as having no run name when it has no `run:` key, a bare `run:`, `run: null`, `run: ~` or `run: ""`; a quoted number such as `run: "5"` is a valid run name, not no-run.
- With `--show-triage` or `--triage`, the note shown is the one recorded with no run name, beside the unnamed result; a note recorded for a named run is not shown.
- `--no-run` cannot be used with `--run`; the two together are refused. `gtms status --run ""` is refused and points you at `--no-run`.

#### Seeing triage on the dashboard

`--show-triage` turns the classifications recorded by `gtms triage` into columns on the views you already use. On the folder summary it adds a `TRIAGED` count -- the number of test cases in that folder carrying an active classification:

```text
FOLDER    TC  CREATE  AUTOMATE  EXECUTE  SKIP  TRIAGED
--------  --  ------  --------  -------  ----  -------
checkout  3   ✓       ○ 0/3     ○ 0/3    —     1
```

On a folder or `-r` view it adds a `TRIAGE` column carrying the stored value, and on a detail card a `TRIAGE:` block with the value, the optional summary and defect, and the snapshot result. Both show the classification for the framework that row has selected. A manual-only test case, one whose result came from `gtms execute --adapter manual-execute` with no wiring, selects the `manual` framework and shows its classification like any other. The cell shows an active triage record that the current framework selection exposes; `—` means no active classification is visible for that selection, whether because none was recorded, the record is resolved, or an explicit `--framework` names a framework the record does not belong to. Asking for a framework the test case does not have shows nothing: on a manual-only test case, `--framework bats --show-triage` prints no triage, `--framework bats --triage <value>` does not match it, and `--framework bats --json` carries no `triage` key. With no `--framework`, the note shows. It also shows under the filter word that matches the kind of the result the note is on: `--framework manual` for a person's result, `--framework agent` for an agent's. An agent's note does not show under `--framework manual`. The folder-summary `TRIAGED` count reads no wiring, so it still counts that test case; it narrows by framework only when `--framework` is passed explicitly. A configured automate default does NOT narrow it -- the root summary is deliberately handed the flag value only, so an unset flag counts every framework.

A resolved classification is treated as untriaged in per-test-case output: the `TRIAGE` column reads `—` and the detail card prints no `TRIAGE:` block. Use `gtms triage <tc-id> --show` to read a resolved record back.

An active note shows only beside the result of its own run. Plain `gtms status --show-triage` shows each test case's latest result, so it shows the note recorded for that result's run. When that run has no note, the `TRIAGE` cell shows no value: GTMS shows no note from another run, and gives no hint that one exists. Here `tc-a1b2c3d4` carries notes for two earlier runs, and its latest result comes from a third run that has none:

```text
$ gtms status checkout --show-triage
TEST CASE             CREATE  AUTOMATE  EXECUTE  LAST RESULT  TRIAGE
--------------------  ------  --------  -------  -----------  ---------
tc-a1b2c3d4  payment  ✓       ✓         ✓        fail [bats]  —
tc-b2c3d4e5  basket   ✓       ✓         ✓        fail [bats]  app-wrong
tc-c3d4e5f6  refund   ✓       ✓         —        —            —
tc-d4e5f6a7  voucher  ✓       ✓         ✓        fail [bats]  blocked
```

Reading an earlier run back with `--run` shows that run's note beside that run's result:

```text
$ gtms status checkout --run nightly-2026-11-25 --show-triage
Showing results recorded under run 'nightly-2026-11-25'.

TEST CASE             CREATE  AUTOMATE  EXECUTE  LAST RESULT  TRIAGE
--------------------  ------  --------  -------  -----------  -----------
tc-a1b2c3d4  payment  ✓       ✓         ✓        fail [bats]  environment
tc-b2c3d4e5  basket   ✓       ✓         —        not run      —
tc-c3d4e5f6  refund   ✓       ✓         —        not run      —
tc-d4e5f6a7  voucher  ✓       ✓         —        not run      —
```

The `--triage <value>` filter and the `TRIAGED` count follow the same rule: a test case matches, or counts, on the note for the run of the result shown.

A `⚠` next to a value means the result VALUE of the note's own run now differs from the value recorded in the snapshot -- you classified a `fail`, the test ran again under the same run name, and it now reports `pass`. That is the whole comparison: raw result against raw result, within one run. A later `fail` after the classified `fail` is UNCHANGED and carries no warning, however much later it ran, and the task id, the completion timestamp, and the snapshot hashes take no part in the decision. A result from another run never marks the note. A footer line spells that out whenever a row carries it. No warning appears when there is no result to compare against -- that is "comparison unavailable", not "unchanged".

`--triage <value>` filters to test cases carrying that stored value. It needs a scope, because the root view is a per-folder rollup and a value filter would have to expand it into a row per test case:

```text
$ gtms status --triage environment
✗ --triage requires a folder, test-case ID, or --recursive scope.
    Try 'gtms status -r --triage environment'.
```

Give it a folder, a test case ID, or `-r` instead. A filter that matches nothing is a success, not an error -- it exits zero and names the value it looked for, unless a duplicated or unreadable test case in scope makes the command exit 1 as described above:

```text
$ gtms status checkout --triage environment
Scope: gtms/test/cases/checkout/ (use -r for recursive)

No test cases match triage value 'environment'.
```

The value you filter on is the stored key, so a classification whose key was later removed from `triage.values` is still findable.

In JSON, triage is not opt-in. Per-test-case JSON carries a `triage` object whenever an active record is exposed by the current framework selection, nested inside the `frameworks[]` entry it belongs to, so a classification can never be attributed to a sibling framework. The one exception is a manual-only test case. It has a `manual` entry in `frameworks[]`, but its `triage` object sits at the top level of the test-case object, with the same fields, not on that entry. Wired nesting is unchanged; a wired test case that also carries a recorded manual result nests the manual classification under its `manual` framework entry. It holds `value`, `status`, `classified_at`, the `snapshot`, an optional `label`, `summary`, `defect`, `resolved_at`, and `result_changed_since_triage`. That last field is `true`, `false`, or `null`. It compares the note with the result of its own run; `null` means there is no result to compare against, which is not the same as unchanged.

`--framework` selects, it does not prune. With `--framework bats`, human output shows only the bats classification, but the JSON still carries every `frameworks[]` entry with its own `triage` object. A playwright object under the playwright entry is correct attribution, not a leak. The manual-only top-level `triage` object is the exception: a `--framework` that does not select the test case's manual result drops it, in human output, filtering, and JSON alike. A script framework's name never selects that result. `--framework agent` selects it when an agent recorded it, and `--framework manual` when a person did or its kind is not known.

A `--triage` filter does narrow JSON: it drops non-matching rows and attaches only matching classifications. On the list-shaped views (a folder or `-r`) an empty match is `[]`, not `null` and not no output. On a single test case it is the usual object with no `triage` member.

### `gtms show`

`gtms show <tc-id>` prints the test case spec of one test case: the whole file, frontmatter included, as it is on disk. GTMS finds the file from the ID inside it, the way `gtms status <tc-id>` does, so it does not matter which folder the file is in or what it is called. `gtms cat <tc-id>` and `gtms type <tc-id>` are the same command, so the habit from either shell works.

It takes the forms `gtms status` takes for one test case: `tc-a1b2c3d4`, `TC-A1B2C3D4`, `tc-a1b2c3d4.md` and `login/tc-a1b2c3d4`. It takes one test case ID only: a folder, more than one ID, and no ID are refused. Use `gtms status <folder>` to see the test cases in a folder.

Flags (use one at most; any two together are refused):

- `--raw` prints the exact bytes of the file. Send it to a file or another program rather than to the screen.
- `--path` prints the full path of the file, on one line: absolute, in the form your operating system uses (backslashes on Windows, in PowerShell and in Git Bash alike), with links resolved. It is meant for handing to another program, for example `code "$(gtms show tc-a1b2c3d4 --path)"`.
- `--json` prints one JSON object with four keys: `test_case_id`; `path`, the path from the project root with forward slashes; `frontmatter`, holding those of `gtms_schema`, `type`, `test_type`, `test_case_id`, `title`, `requirement`, `priority`, `created`, `updated`, `status` and `tags` that have a value; and `body`, the text after the frontmatter, exactly. The `meta` mapping and any key of your own are left out.

Without a flag, characters that could change what a terminal shows are printed as `?`, one `?` for each: control characters other than a tab and a line ending, a carriage return with no line feed after it, a byte that is not valid UTF-8, and the characters that change the direction of text (U+061C, U+200E, U+200F, U+202A to U+202E and U+2066 to U+2069). Everything else is printed as it is, text in any language included, so an ordinary test case spec prints byte for byte. When anything was replaced, one line on stderr says so and names `--raw`.

`--json` escapes control and direction characters, so a program that reads the JSON gets the text exactly and a terminal that shows it gets no control character. A test case spec whose body is not valid UTF-8 is refused under `--json`; `gtms show` with no flag and `--raw` still print it. `--path` is refused when the path holds a control character, a line break or a direction character; the refusal does not repeat the path. The two flags check different paths: `--path` the full path, with links resolved, and `--json` the path from the project root, in which it escapes such a character. So a folder above the project can make `--path` refuse while `--json` still answers. A path that is not valid UTF-8 is refused by whichever flag has to print the bad byte; rename the folder or file.

An unknown ID, an ID that two test case specs share, and a test case spec that cannot be read are refused with the same message `gtms status <tc-id>` gives, and nothing is printed on stdout. A test case spec that is a link out of the test cases folder is passed over, as it is by every other command. A folder, two flags together, and the `--json` and `--path` refusals above have messages of their own. `gtms show` changes no file in a project on the current folder layout. On a project with an old `gtms/cases/` layout it runs the same start-up check as `gtms status`, which may move that layout to the current one.

In Windows PowerShell 5.1, redirecting the output to a file re-encodes it, as it does for any program. Use Git Bash or `cmd` when the exact bytes of `--raw` matter.

### `gtms gaps`

`gtms gaps` is the coverage view. It analyses the project for the gaps that block a clean dashboard: test cases without automation, currently failing tests, execution errors, runtime-skipped tests, changed test case specs, changed automation scripts, missing artefacts, and manual test cases with test case spec drift.

- `gaps` accepts a folder argument or no argument, never a single `tc-XXXXXXXX` ID. If you pass a test case ID, `gaps` errors and points you at `gtms status <tc-id>` for the detail view.
- `-r` / `--recursive` includes test cases from subdirectories. With no folder argument, `-r` replaces the folder-summary table with the full gaps report across all test cases.
- `--json` emits the same data as JSON: the full gap report when scoped, the folder-summary entries when bare.
- `--framework <name>` restricts the report to one automation framework. The run-kind words `agent` and `manual` that `status` and `map` accept do not apply here: `gtms gaps` does not report prime-path results by kind, so `agent` is refused, and `manual` restricts to the prime-path framework exactly as any name does.

When the folder's test cases are held in subfolders, the folder-scoped view names those subfolders in one line -- how many test cases sit in which subfolders -- in place of "No test cases found." for a folder whose test cases are all in subfolders, or after the report, as a "Not shown:" line, for a folder with test cases of its own. `--json` is not changed: it covers only the test cases directly in the folder and keeps its shape; use `-r` to include the subfolders. A spec file in a subfolder that cannot be read makes the scoped view name it on stderr and exit 1, as `-r` does.

The line in its two forms, first for a folder with only subfolders, then at the end of the report for a folder with test cases of its own:

```text
No test cases directly in this folder. 3 test cases in 2 subfolders: account, login.
Not shown: 3 test cases in 2 subfolders: checkout, search. Use -r to include them.
```

With more than five subfolders, the line names the first five in sorted order and ends the list with `and N more.`

Duplicated and unreadable test cases are handled the same way as in `gtms status`: the report and every count leave them out, stderr names each one, the command exits 1, and `--json` stays well-formed. A refused handoff or results folder is handled the same way too: the report leaves the refused file out, names it on stderr, and exits 1.

The folder-scoped report prints one section per category, listing the affected test case IDs and titles, so you can see exactly which test cases carry each gap.

Example output (folder-scoped, `gtms gaps login`):

```text
Scope: gtms/test/cases/login/ (use -r for recursive)

GAPS REPORT
───────────
Test cases without automation: 3
  tc-00d0eec7  Password reset link expiry
  tc-079259ae  Account lockout after N failed attempts
  tc-a3f72b10  Session timeout enforced

Currently failing: 0 (0 triaged, 0 untriaged)
Execution errors: 0
Runtime-skipped tests: 0
Test case specs changed: 0
Automation scripts changed: 0
Missing artefacts: 0
Manual results with TC drift: 0
```

A test case under `Test case specs changed` needs review and a `gtms link --refresh <tc-id> --framework <framework>`. Under the default `execute.on-script-change: accept`, a test case listed only under `Automation scripts changed` clears on its next `gtms execute`; under `refuse` it needs the same refresh.

A test case under `Manual results with TC drift` has a prime-path result and a test case spec that no longer matches it. There are two causes: the test case spec changed between prime and execute, or it was edited after the result was recorded. Either way, run the test case again, or run `gtms prime <tc-id> --update-hash` when the result still stands.

In `--json`, a test case with a manual result file carries `manual_coverage`: `prepared`, `filled`, `recorded` or `unknown` (see "Typed in versus recorded" under `gtms status`). The bare folder summary counts them as `manual_prepared`, `manual_filled`, `manual_recorded` and `manual_unknown`, each left out when zero. If a script reads these, see the "Upgrading" note under `gtms status`.

The currently-failing heading splits its count into triaged and untriaged, so a failure campaign can see how much classification work is left. A failing test case counts as triaged only when it carries an active classification on the same framework whose latest result is the failure, recorded for that result's run. A resolved record, a classification on a different framework, or a note from another run leaves it on the untriaged side. The entry lines underneath are unchanged. In `--json`, the same two numbers are `currently_failing_triaged` and `currently_failing_untriaged`.

Bare `gtms gaps` (no folder) emits a folder-summary table instead, with per-folder CREATED, NOT AUTOMATED, FAILING, TRIAGED, and UNTRIAGED counts:

```text
FOLDER    CREATED  NOT AUTOMATED  FAILING  TRIAGED  UNTRIAGED
--------  -------  -------------  -------  -------  ---------
checkout  3        3              0        1        2
```

The triage columns are always shown -- there is no flag to turn them on -- and they count classifications, not failures. TRIAGED plus UNTRIAGED always equals CREATED for a row, whatever each test case's result, so a passing test case can be triaged. A test case counts as triaged on an active note for the run of its latest result; a note from another run does not count, and neither does a resolved note. A test case with several active classifications still counts once. In `--json` the two numbers are `triaged` and `untriaged`; both were added alongside the existing keys, and no existing key changed name, type, or meaning.

The `SKIPPED` count on the JSON folder summary is a result count and deliberately overlaps these two. A skipped test case appears there and in exactly one of TRIAGED or UNTRIAGED; the columns partition the created population, they do not subtract from each other.

Run `gtms gaps <folder>` on a hotspot for the full category breakdown.

### `gtms map`

`gtms map` is the requirement-traceability view. It joins test cases back to the requirements they cover.

Flags:

- `--detail` switches each row to a two-line format showing the full title instead of the slug.
- `--json` emits the same data in JSON.
- `-r` / `--recursive` includes subfolders.
- `--framework <name>` selects which results are shown per test case, exactly as in `gtms status`: a framework name shows that framework's own results, `agent` the results an agent recorded, and `manual` the results a person recorded or whose origin is not known. A script framework's filter does not show prime-path results.

`map` accepts the same `[test-case-id | folder]` shape as `status`.

When the folder's test cases are held in subfolders, the folder-scoped view names those subfolders in one line -- how many test cases sit in which subfolders -- in place of "No test cases found." for a folder whose test cases are all in subfolders, or after the map, as a "Not shown:" line, for a folder with test cases of its own. `--json` is not changed: it covers only the test cases directly in the folder and keeps its shape; use `-r` to include the subfolders. A spec file in a subfolder that cannot be read makes the scoped view name it on stderr and exit 1, as `-r` does.

The line reads the same as in `gtms gaps`, in both forms; the `gtms gaps` entry above quotes them.

Duplicated and unreadable test cases are handled the same way as in `gtms status`: the map and its SUMMARY counts leave them out, stderr names each one, the command exits 1, and `--json` stays well-formed. `gtms map <tc-id>` refuses a target that is duplicated or cannot be read -- nothing on stdout, the reason on stderr, exit 1. When the target is fine, its requirement group prints as usual, but the command still exits 1 if a duplicate appears in that group or an unreadable test case spec exists anywhere in the project. A refused handoff or results folder also makes `gtms map` leave the refused file out, name it on stderr and exit 1, with `--json` still valid on stdout.

Map JSON carries the same `frameworks[]` entries as status JSON, including the `manual` entry for a manual-only test case. `gtms map --framework manual --json` also shows the manual result file as the test case's top-level `artefact_path`, as it already does for a wired test case that has a manual result. Under `--framework`, map JSON behaves like status JSON: it selects, it does not prune. Each test case keeps every `frameworks[]` entry (and `available_frameworks` every wired framework), `selected_framework` names the selected framework or is `null` when the test case has nothing under it, and a wired test case's own `last_result` and `execute_status` follow the selection. A manual-only test case is the exception: under a `--framework` that does not select its manual result, its `selected_framework` is `null` but its top-level `last_result` and `execute_status` still show its manual result, so do not read them as the requested framework's result. A script reads the `frameworks[]` entry whose `framework` matches, never the first.

Under the filter words, map JSON gives the stored name as status JSON does. With `--framework agent`, a test case whose prime-path result an agent recorded has `selected_framework: "manual"` and the manual result file as its `artefact_path`. A test case linked only to a script reads `none` in `automate_status`, `execute_status` and `last_result` under `--framework agent` and under `--framework manual`.

Example output (folder-scoped, `gtms map login`):

```text
Scope: gtms/test/cases/login/ (use -r for recursive)

TRACEABILITY MAP

REQ-42 (3 test cases)
  tc-a3f72b10  valid-login            CREATE ✓  AUTOMATE —  EXECUTE —
  tc-c5d6e7f8  invalid-password       CREATE ✓  AUTOMATE —  EXECUTE —
  ...

REQ-43 (2 test cases)
  tc-d8e9f0a1  account-lockout        CREATE ✓  AUTOMATE —  EXECUTE —
  tc-f6a7b8c9  password-reset-link    CREATE ✓  AUTOMATE —  EXECUTE —

KEY: ✓ complete  ● in progress  ○ pending  — not started  ✗ failed  ⊘ skipped  ⚠ error or spec or script changed

SUMMARY: 2 requirements, 5 test cases, 0 automated (0%), 0 executed (0%), 0 unlinked
```

Test cases without a `requirement` frontmatter field appear under an `UNLINKED TEST CASES (no requirement in frontmatter)` heading at the bottom of the report and contribute to the `unlinked` count in the SUMMARY line.

A `gtms map` row carries the prime-path marks after the EXECUTE icon: `[drift]` for a test case spec that no longer matches its result, then `[not recorded]` or `[recording not known]` for a result that is not on record -- for example `EXECUTE ✓ [drift] [not recorded]`. "How each test was run" under `gtms status` explains each mark. In `--json`, a test case carries `manual_coverage` and its `manual` entry carries `manual_result_state`, with the same four values. If a script reads them, see the "Upgrading" note under `gtms status`.

`gtms map` carries the same `[missing file]` mark as `gtms status`, last on the EXECUTE cell, when a linked test file has been deleted or renamed; it names the frameworks the same way and, like `⚠`, is a reading-view signal that leaves `--json` and the SUMMARY line unchanged.

When a test case is linked to two or more frameworks, the EXECUTE icon is the **worst** latest result across all of them -- fail, then error, then skipped, then pass -- so a passing framework never hides a sibling failure. Because the icon can come from any of the linked frameworks, the row names the framework it came from in square brackets after the icon, for example `EXECUTE ✗ [beta]`. Every framework that has that same result is named, in name order: `EXECUTE ✗ [alpha, beta]` when both failed, `EXECUTE ✓ [alpha]` when `alpha` passed and `beta` has never run. This is not the framework `gtms status` picks for its own label -- `map` names whichever framework produced the result it is showing, so the two views can name different frameworks for the same test case. The name is left off a test case linked to only one framework (a manual result beside one linked framework does not make it two), a manual-only or agent-only test case, every row under `--framework`, and a row whose EXECUTE cell is `—` because no linked framework has a result yet. It is also left off when a task that is running or has errored changes the icon away from the recorded result; a recorded error keeps the name. The order of the EXECUTE cell is icon, then `⚠`, then the framework name, then `[drift]`, then `[not recorded]` or `[recording not known]`, then `[missing file]`: `EXECUTE ✓ ⚠ [alpha, beta]`, or `EXECUTE ✗ [alpha] [missing file: alpha]`. Like `⚠`, the name is a reading-view signal only -- `map --json` and the SUMMARY line are unchanged.

### `gtms compare`

`gtms compare` lines up two sets of results by test case and says which pairs are the same and which differ. A set is one run and one framework. For when to reach for it, see "Comparing two sets of results: `gtms compare`" under Visibility.

Usage: `gtms compare <run-a> <run-b> [test-case-id | folder]`

- `<run-a>` and `<run-b>` are run names; both are required unless a side is given its no-run flag. They can be the same name when the two frameworks differ.
- A side given `--no-run-a` or `--no-run-b` is the results recorded with no run name and takes no run name, so that name is left out of the arguments: with one no-run flag the command takes one run name, with both it takes none, each with an optional target.
- `[test-case-id | folder]` limits the comparison. A folder includes every folder below it, and there is no `-r` flag. With no target, GTMS compares the whole project.

Flags:

- `--framework-a <name>` names the framework for side A.
- `--framework-b <name>` names the framework for side B.
- `--no-run-a` makes side A the results recorded with no run name (its run name is left out of the arguments). The results with no run name are not a run.
- `--no-run-b` makes side B the results recorded with no run name.
- `--all` also lists the `same` pairs and the test cases with no result on either side (`in neither`), and adds an `in neither` count.
- `--json` emits one JSON object in place of the table.

A side's framework can be left off when that run has results in one framework only. When the run has results in more than one, the command is refused and the message lists them. GTMS works each side's framework out from the whole project, before it applies the target, so narrowing the target never changes which framework a side uses. An unnamed side (`--no-run-a` / `--no-run-b`) shows `(no run)` in the header and `null` for its `run` in `--json`; everything else is as for a named run.

`compare` reads only the committed execution records under `gtms/execution/`, the same way `gtms status --run` does. So it works on a fresh clone and after `gtms reset`. It compares the results `gtms status --run` would show: a deleted test case, or a framework whose wiring was removed, is left out. A test case target resolves exactly as it does for `gtms status --run <tc-id>`. `compare` writes nothing.

Example output (`gtms compare nightly-2026-11-25 nightly-2026-11-26`):

```text
A: bats, run nightly-2026-11-25     B: bats, run nightly-2026-11-26

4 compared   1 same   2 differ   0 only in A   1 only in B

TEST CASE                          A     B     COMPARE
---------------------------------  ----  ----  ---------
tc-37fe5416  reset-password        pass  fail  differ
    A: bats     B: bats
tc-a5fef2c9  export-csv            —     pass  only in B
tc-e6ca994e  login-wrong-password  fail  pass  differ
    A: bats     B: bats
```

Each pair is `same`, `differ`, `only in A` or `only in B`. The table lists the pairs that are not `same`; the counts line still counts the `same` ones. A side with no result shows the dash `gtms status` uses. Results are compared as values only (`pass`, `fail`, `skipped`, `error`). The exit code is 0 whenever the comparison is made, even when results differ.

Under each pair that differs -- and, with `--all`, under each pair that is the same -- `compare` prints one line saying what ran each side and who: the kind of run and the recorded name when there is one. The kind is the same word `gtms status` uses -- `manual` for a person, `agent`, the framework's name for a script, or the framework's name with `imported` -- so a difference that is only "a different thing ran it" no longer looks like a change in the application. Here both sides ran under `bats` with no recorded name, so each shows the framework alone; a person's and an agent's result would read, for example, `A: agent, claude-opus-5-5     B: manual, Sam Tester`. In the header `manual` is the stored name of the prime path (the results a person and an agent both record under); in the line under a pair, `manual` means a person ran that side. A side whose kind is not known -- an adapter outside the four, recording under `manual` -- shows `manual` alone and is not called a person's. A pair that is only in one side gets no line; `--all` lists the pairs that are the same, so the same result run by two different things is seen side by side, on screen and in `--json`. The name on the line is the one on the committed execution record, made safe for the terminal; it never depends on the kept copy, so an edited, damaged or missing copy does not change it.

When the target is a single test case, `compare` always prints its row, whatever the pair and with or without `--all`. The line follows the same rule (printed for a differing pair, and for a matching pair with `--all`), and under it `compare` shows each side's evidence (the recorded steps and notes of a manual result), saying so for a side with none. The evidence block no longer prints an `Executed by:` line: the one name on screen is the recorded one on the line under the row.

Example output (the same command with `--json`, `pairs` trimmed to two):

```json
{
  "a": {
    "run": "nightly-2026-11-25",
    "framework": "bats"
  },
  "b": {
    "run": "nightly-2026-11-26",
    "framework": "bats"
  },
  "counts": {
    "compared": 4,
    "same": 1,
    "differ": 2,
    "only_in_a": 0,
    "only_in_b": 1
  },
  "pairs": [
    {
      "test_case_id": "tc-37fe5416",
      "title": "reset-password",
      "result_a": "pass",
      "result_b": "fail",
      "compare": "differ",
      "last_run_adapter_a": "bats-runner",
      "run_kind_a": "script",
      "last_run_adapter_b": "bats-runner",
      "run_kind_b": "script",
      "evidence_a": null,
      "evidence_b": null
    },
    {
      "test_case_id": "tc-a5fef2c9",
      "title": "export-csv",
      "result_a": null,
      "result_b": "pass",
      "compare": "only_in_b",
      "last_run_adapter_b": "bats-runner",
      "run_kind_b": "script",
      "evidence_a": null,
      "evidence_b": null
    }
  ]
}
```

In JSON a side with no result is `null`. `evidence_a` and `evidence_b` carry each side's manual evidence on every pair, or `null` for an automated side or a side with no copy; both are `null` here because these results are automated. The `compare` values are `same`, `differ`, `only_in_a`, `only_in_b` and `in_neither`. `counts.in_neither` appears only with `--all`.

Each pair also carries, for every side that has a result, up to three keys that say what ran it and who: `last_run_adapter_a` (the recording adapter), `run_kind_a` (`person`, `agent`, `script` or `import`) and `executed_by_a` (the recorded name), and the same three with `_b`. They are the keys `gtms status --json` uses. A key is present with a value or absent, never empty or null: a side with no result has none of the three; a side of unknown kind keeps `last_run_adapter` and drops `run_kind` and `executed_by`; a side with no recorded name drops `executed_by`. Here the bats results have no recorded name, so `executed_by_a` and `executed_by_b` are absent. The name in `executed_by_a` / `executed_by_b` is the one on the committed record; `evidence_a` / `evidence_b` keep the name typed into the result file, which can differ. Use `--all --json` to read the same result run by two different things on a matching pair.

`compare` refuses each of these, with a non-zero exit and nothing on stdout:

- a run name that breaks the naming rule, or a run that no execution record carries;
- a run with no result that can be compared;
- a framework name that is not valid, or a framework the run has no result under;
- a run with results in more than one framework, when that side's framework flag is not given;
- the same run and framework on both sides;
- a folder that does not exist;
- a test case that cannot be found, or a test case ID that is duplicated;
- a broken execution record, which the message names;
- `agent` as a side's framework, because an agent's results are stored under `manual`.

A side with no run name (`--no-run-a` or `--no-run-b`) adds these refusals:

- the wrong number of run names: one no-run flag takes one run name, and both take none;
- both sides the results with no run name, under the same framework;
- no result recorded with no run name at all, or none under that side's framework;
- results with no run name in more than one framework, when that side's framework flag is not given.

The messages, in that order:

```text
Error: a no-run flag replaces one side's run name, so the command takes 1 run name and an optional folder or test case ID; received 3
Error: --no-run-a and --no-run-b replace both run names, so the command takes 0 run names and an optional folder or test case ID; received 2
✗ both sides are the results with no run name and the same framework (framework "manual"); there is nothing to compare.
✗ no result is recorded with no run name.
✗ side B: no result with no run name can be compared under framework "shell".
✗ side A: the results with no run name are in more than one framework (manual, shell); choose one with --framework-a.
```

### `gtms import`

`gtms import` records the results in a JUnit XML file as if they had been executed. It reads the file and, for each linked test case in the target, stores the result the file holds for it under the given run and framework. No test is run: the results come from the file. For each recorded result GTMS writes the same three kinds of record a finished `gtms execute` writes: a task file, a handoff and a committed execution record, under the adapter `import-junit`. So `gtms status`, `gaps`, `map`, `compare` and `triage` read it as they read an executed result.

An imported result leaves out what the import does not know. Its handoff has no git commit, branch or dirty flag, no environment, no name of who executed the test, no log, and no test file path or hash. Its execution record names no test file.

This is for results that exist before GTMS hears about them: a pipeline that already ran the tests somewhere else, or an agent that decided a result for each test case. A team whose tool does not write JUnit XML converts its output to JUnit XML first.

Usage: `gtms import <file> --framework <name> --run <name> [test-case-id | folder]`

- `<file>` is the JUnit XML file. It may be relative to where you run the command or absolute, and inside or outside the project; it is only read, never changed. A symbolic link to a file is followed. The file must be UTF-8 (a leading UTF-8 byte-order mark is accepted); a UTF-16 file, or one that declares another encoding, is refused. Two size limits apply: the file's bytes outside its `<system-out>` and `<system-err>` elements must be within 10 MiB (console output does not count towards this limit, so a nightly file that is large only because of console output imports as it comes from the runner), and the whole file must be within 100 MiB. Console output is left out only for the size count: if it is not valid UTF-8 or not well-formed XML the import is still refused.
- `[test-case-id | folder]` limits what is recorded: a single test case, a folder (which includes every folder below it), or nothing for the whole project.

The target follows the same two rules as `gtms execute`:

- **A test case ID with a folder in front of it is scoped to that folder.** `gtms import results.xml smoke/tc-a1b2c3d4 ...` is refused when that test case's spec is not under `smoke/`.
- **A link inside the target folder that leads to a test case spec outside it is skipped.** GTMS records no result for that test case spec, and the import does not fail.

Flags:

- `--framework <name>` (required) names the framework these results are recorded under.
- `--run <name>` (required) names the run these results are recorded under (lower-case letters, digits, dot, hyphen and underscore; 1 to 64 characters).
- `--executed-at <time>` records the time the tests ran, as a full RFC3339 time with a zone (for example `2026-11-26T17:07:00Z`). When it is not given, GTMS uses the timestamp of the nearest `<testsuite>` that has one; a suite timestamp with no zone needs `import.timezone` (see below). Failing that, the result is dated at the time of the import. GTMS still records its own time separately. A time more than five minutes in the future is refused. `--executed-at` wins over every suite timestamp, so with it no `import.timezone` is needed.

GTMS finds each test case's ID in the file. Where it looks depends on `gtms.config`:

- **A property is named for the framework** (see below). GTMS looks in that property, then in the test's `name`. It does not look in the test's other properties.
- **No property is named for the framework.** GTMS looks in every property of the test, then in the test's `name`.

An ID is `tc-` and eight hexadecimal digits, matched whole and in any letter case. "Whole" means no letter or digit sits directly before or after it: `smoke,tc-a1b2c3d4;` holds an ID, and `xtc-a1b2c3d4` and `tc-a1b2c3d4ef` do not.

```yaml
# gtms.config -- name the property that carries the test case ID, per framework
import:
  id-property:
    playwright: test_id
    bats: gtms
```

`import.timezone` names the zone a suite `timestamp` with no time zone (such as `2026-12-02T17:47:58`) is in. GTMS then reads such a timestamp as a local time in that zone and stores a UTC instant, with daylight saving applied by the timestamp's date; the zone comes from the time zone data built into GTMS, so the result is the same on every machine. The value is an exact IANA zone name (such as `Europe/London`) or `UTC` -- `Local`, a fixed offset such as `+01:00`, and a name in the wrong letter case are not accepted.

```yaml
# gtms.config -- the zone a zone-less suite timestamp is read in
import:
  timezone: Europe/London
```

Without `import.timezone` (and without `--executed-at`), an import that would record a result from a zone-less suite timestamp is refused before anything is written, naming the timestamp. A local time that daylight saving makes impossible or ambiguous is refused rather than guessed; pass `--executed-at` with an offset for those. A file whose suite timestamps all carry a zone imports the same way with the setting or without it.

Both `import.id-property` and `import.timezone` are checked only by `gtms import`. A block with the wrong shape -- `id-property` given as a single name, say, where GTMS expects a framework-to-property list, or a bad `import.timezone` value -- makes `gtms import` fail (a bad `import.timezone` fails every import, whether or not it is needed). Other commands do not read the block, so `gtms status` gives no warning about it.

If results were imported with the wrong date before `import.timezone` was set, GTMS does not repair them (the later-dated result still wins when you re-import). Commit or back up first, then either run `gtms reset` on the affected target and remove only the wrongly dated records from `gtms/execution/` by hand before importing again under the original run names, or run `gtms reset` and import under new run names, leaving the old ones unused.

Outcomes map from the file: a `<failure>` is a `fail`, an `<error>` is an `error` (the outcome is not known, counted apart from fails), a `<skipped>` is a `skip`, and a test with none of these is a `pass`. Several tests carrying one ID give one result: a `fail` if any failed, otherwise an `error` if any errored, otherwise a `skip` if all were skipped, otherwise a `pass`.

The import prints a summary: how many results it recorded by result, the test cases in the target it recorded nothing for and why (not in the file, or not linked under the framework), how many tests carried no test case ID, and how many results were dated at the import. The exit code is 0 whenever the file is imported, whatever the results in it, so a step that imports the results of a failed test run does not itself fail. It is non-zero only when the import fails: a bad file or command, or a write that fails part-way. After a write that fails part-way, the results recorded before it stay, and the message says whether importing again is safe; see "`gtms import` stopped partway" under Troubleshooting.

Each recorded result stores a one-line summary, which `gtms status` shows:

- **A fail, an error or a skip** takes the `message` attribute of its `<failure>`, `<error>` or `<skipped>` element. When there is no message, it takes the first non-blank line of that element's text.
- **A pass, or a result with no message and no text,** takes the file's name without its folder.
- **Long text is cut** to the same length as an execute summary, and control characters are replaced with spaces.

A test case whose test case spec has changed, or whose test file has changed or is missing, is still imported. The change checks `gtms execute` makes before a run do not apply, because an import runs nothing.

Importing a second file under the same run records each result again; it does not replace the first. `gtms status --run` then shows the newer result when the time its test ran is the same or later. Otherwise the earlier result stays shown.

The import fails and writes nothing when the file is missing, unreadable, not a file, larger than the 10 MiB limit on the bytes outside `<system-out>` and `<system-err>`, larger than the 100 MiB whole-file limit, nested more than 100 elements deep, not well-formed XML, or has no JUnit root; when a test carries two different IDs; when no test carries an ID; when a test case in the target has an owner that cannot be settled or a broken link record; when the chosen time ran is more than five minutes in the future; when a flag or the `import` setting is bad; or when it would record nothing at all.

### `gtms list`

`gtms list` exposes registered adapters, frameworks, and tools. The data views live on its subcommands; a bare `gtms list` prints its help text:

- `gtms list adapters` lists every adapter the project has.
- `gtms list frameworks` lists frameworks known to the project.
- `gtms list all` combines the views.

The `adapters` view groups adapters by the command they configure (`create`, `automate`, `execute`, `prime`, in that order), with the built-in reader adapters (`gaps`, `map`, `status`, `triage`) listed last in the same table. The Tier 0 action built-ins (`agent-create`, `manual-create`, `agent-automate`, `manual-automate`, `agent-prime`, `manual-prime`, `agent-execute`, `manual-execute`) appear under their respective commands even when no project adapter is configured for that command.

Persistent flags:

- `--json` for machine-readable output.
- `--show-tools` adds a TOOL column showing each adapter's command template or script path.

When one of the pipeline commands (`create`, `automate`, `execute`) has no project-configured adapter, `list adapters` emits a placeholder row for that command with a hint pointing at `gtms init --preset bats`. The Tier 0 built-ins for the command still appear alongside the hint.

### Status subcommands

Every `gtms create`, `gtms automate`, and `gtms execute` run that reaches its adapter writes a task file recording the run (see Files And Configuration -> Task files); runs that fail a preflight check or are skipped in bulk mode write nothing. Three thin subcommands list those task files in a table, one row per task, with a status column:

- `gtms create status`
- `gtms automate status`
- `gtms execute status`

Pass a target for detail on one run (`gtms execute status tc-a1b2c3d4`). On the automate and execute detail views, `-v` adds a `Handoff:` line pointing at the result contract under `.gtms/results/`.

Reach for them when a run has not shown up on `gtms status` and you want to know whether the adapter is still running or already failed.

If one of their tasks has a refused handoff, the subcommand names it on stderr, carries on with the other tasks, and exits non-zero. While an asynchronous task is still running, GTMS caps the size of its growing log and summary. If GTMS cannot save that cap, it only warns, and the task stays pollable, so a later status check can still record the real result.

### `gtms delete`

Deletes the pipeline state GTMS owns for a test case or a folder of test cases. Your test scripts are kept unless you ask for them to go.

- Positional argument: `<test-case-id | folder>` (exactly one). A test case ID deletes that test case's records; a folder name deletes every test case under `gtms/test/cases/<folder>/`.
- `--keep-spec` preserves test case specs and deletes only the pipeline records.
- `-r` / `--recursive` includes test cases from subdirectories in folder mode.
- `--dry-run` lists what would be deleted without removing anything.
- `--force-artefact-deletion` also deletes the test scripts the records point at. Without this flag those files stay on disk.

Removed: test case specs (unless you pass `--keep-spec`), wiring records, manual result records, result files, task files, and result contracts.

Kept by default: the test scripts themselves -- the `.bats`, `.spec.ts`, or other files named by the records' `artefact:` and `executed_artefact:` fields. A wiring record pointing at a file is not a claim to own it, so `gtms delete` leaves those files alone and names them in its summary. Pass `--force-artefact-deletion` when you do want them removed.

Also kept: the committed execution records under `gtms/execution/`, and the manual evidence copies (`*.manual-result.yaml`) beside them. `gtms delete` does not remove either, and does not list them.

Duplicate IDs are refused, not guessed. `gtms delete` first resolves the target to the one test case that physically owns that ID. If the same ID exists in more than one folder, the delete stops with a non-zero exit and names the candidates, so a bare `gtms delete tc-abc12345` can no longer take out another folder's spec. Qualify the target -- `gtms delete my-feature/tc-abc12345` -- to say which one you mean. Naming a folder grants authority only over the specs that really live in it: a spec symlinked in from somewhere else is not deletable through the link.

The shared-script check is keyed on identity, not on the filename. With `--force-artefact-deletion`, a script is removed only when every record referencing it belongs to the deletion set, and each record's identity is read from its own `testcase:` field. So a same-ID test case in another folder, or a longer `tc-abc12345--variant` sibling, counts as an outside reference: its script is preserved and named in the summary. If any wiring or manual record cannot be parsed, or its declared identity disagrees with its filename, the forced delete refuses outright rather than risk removing a file that is still shared.

`delete` removes files from the repo only. Reader commands like `gtms status` re-derive pipeline state on their next run, so no separate cleanup step is needed. If a record-declared artefact path resolves outside the project root, delete refuses with a non-zero exit before removing anything for that test case; fix the offending path in the automation record first. In folder mode the check runs per test case, so test cases processed before the offending one are already deleted when the run stops.

A refused handoff is left exactly where it is: `gtms delete` never removes it or anything through it. Delete finishes the rest of the safe cleanup, names the refused path with how to fix it by hand, and exits non-zero. If the `.gtms/results/` folder itself is refused, delete removes no handoffs, but still finishes the cleanup outside that folder. `--dry-run` reports the same way: it lists the safe plan, names what would be left behind, changes nothing, and exits non-zero, so a dry run works as a pre-check. GTMS staging leftovers (`<handoff filename>.tmp-<16 lowercase hexadecimal characters>`) are removed with their handoff; other `.tmp-` files are left alone.

### `gtms reset`

Clears execute results to return the dashboard to a clean state. Useful when re-running from scratch or when a sequence of partial results has left the dashboard in a misleading state.

- Positional argument: `[test-case-id | folder]` (optional). A test case ID clears that test case; a folder name clears that folder. With no argument, only root-level test cases are cleared.
- `-r` / `--recursive` includes test cases from subdirectories. `gtms reset -r` with no argument clears results across all folders.
- `--dry-run` previews what would be cleared without changing anything.

For each matched test case, reset removes its handoff records under `.gtms/results/` -- all stages, not just execute, so the test case can be re-run from scratch -- and deletes its completed and errored execute task files. It also removes GTMS staging leftovers for those handoffs (`<handoff filename>.tmp-<16 lowercase hexadecimal characters>`); other `.tmp-` files are left alone. Wiring records, test case specs, and the committed execution records under `gtms/execution/` are untouched, and so are the manual evidence copies (`*.manual-result.yaml`) beside those records. Because the execution records survive, `gtms status --run <name>` still shows a run after a reset (see "Reading a previous run (`--run`)" under `gtms status`) -- so a run name you reuse after a reset still carries the old result of any test case you do not run again. If nothing matches, reset reports "Nothing to clear." and exits successfully.

A refused handoff anywhere in `.gtms/results/` makes reset incomplete, even when it belongs to a different test case: GTMS cannot read it safely, so it cannot tell which test case it belongs to. Reset leaves the refused file untouched, finishes the safe cleanup, names the refused path with how to fix it by hand, and exits non-zero. If the `.gtms/results/` folder itself is refused, reset removes no handoffs. `--dry-run` reports the same way and also exits non-zero, while changing nothing:

```text
$ gtms reset tc-1a2b3c4d --dry-run
[dry-run] Would clear execute results for 1 test case(s):
  Automation records: 2
  Task files: 2
✗ refused handoff .gtms/results/task-f8144b9a.handoff.yaml: has more than one hard link
    remove it by hand, or replace it with an ordinary single-link regular file under .gtms/results, and retry
```

### `gtms triage`

Records why a test case is in the state it is in, and reads those records back. Triage is a label on the evidence: it never changes an execution result, queues work, or edits a test case spec, a wiring record, or an automation record.

- Positional argument: `<test-case-id>` (exactly one) for `--value`, `--resolve`, and `--show`. Under `--list` the positional is optional and names a folder OR a test-case ID (`[folder|test-case-id]`): an existing folder wins (a trailing `/` forces folder interpretation), otherwise a test-case-shaped argument lists that test case's records.
- Required: exactly one PRIMARY OPERATION -- `--value <key>`, `--resolve`, `--show`, or `--list`. Under `--list`, `--value` is not a second operation but a filter on the stored key, so `gtms triage --list --value environment` is valid and is one operation, not two.
- `--value <key>` classifies the latest terminal result for the resolved (test case, framework) pair. Under `--list` it is a filter on the stored key instead.
- `--resolve` marks the existing record resolved without deleting it; the value, context, and snapshot are retained. Repeating it is idempotent.
- `--show` prints one record for a test case, active or resolved.
- `--list [folder|test-case-id]` prints many records. With no positional it covers every record in the project; with a folder it covers the test cases in that folder; with a test-case ID it lists every note for that one test case, across every framework and every run (no `--framework` needed). `-r` recurses a folder scope and is rejected with a test-case target.
- `--include-resolved` widens a list to include resolved records. Lists are active-only without it.
- `-r` / `--recursive` recurses into subfolders when listing.
- `--defect <id>` records a defect identifier. Optional, and valid with any value.
- `--summary <text>` records your rationale or notes. Optional, and valid with any value.
- `--framework <name>` selects which framework's result to classify; required when more than one candidate exists. The candidates are every wired framework plus `manual` when a manual execution has been recorded, so a test case wired for bats that also has a recorded manual result must say `--framework bats` or `--framework manual`. Here `manual` is the stored name of the prime path, so it covers a result an agent recorded too, and `--framework agent` is refused. A single candidate is selected on its own. For `--resolve` and `--show` it picks an exact record when more than one exists. It is not valid with `--list`.
- `--run <name>` records (or reads, or resolves) the note for one run. With `--value` the result classified is the one that run holds -- chosen from the committed execution records exactly as `gtms status --run` chooses it, so it works on a fresh clone and after `gtms reset`, and the note carries the run. With `--value` and no `--framework`, the framework is taken from the one framework that has a result under the run (several are refused, naming them). A run name that breaks the run-name rule, a run no execution record carries, and a run under which the test case has no result are each refused and write nothing. With `--show` or `--resolve`, `--run` acts on that run's stored note and needs no execution record. With `--list`, `--run <name>` lists only the notes recorded for that run.
- `--no-run` selects the note with no run name, for `--show` or `--resolve`. It cannot be combined with `--run`, and cannot be used when classifying with `--value`. With `--list`, `--no-run` lists only the notes with no run name, and `--list --no-run --value <key>` lists the no-run notes with that value. With neither `--run` nor `--no-run`, `--show` and `--resolve` act on the sole note; when a test case and framework hold several notes (one per run, plus a no-run note), they are refused and the message names the runs to choose from and `(no run)`.
- `--json` prints machine-readable JSON: a single object for `--show`, a bare array for `--list`. A note's `run` is present only when it has one.

A note records the run of the result it explains, so a test case can carry one note per run (plus one note with no run name), each in its own file under `gtms/triage/`. Without `--run`, a classification still records the latest result as before, and now stores that result's run. Notes written by this version are schema version 2; a note written by an older GTMS is read as a note with no run. Do not run an older GTMS against a store that holds version 2 notes.

#### Configuring the values

The permitted keys come from `triage.values` in `gtms.config`. `gtms init` scaffolds the built-in defaults so a new project can classify immediately:

```yaml
triage:
  values:
    app-wrong: ""
    test-wrong: Test definition problem
    automation-wrong: Automation implementation problem
    environment: Environment failure
    intermittent: Intermittent or order-dependent failure
    blocked: ""
```

Edit or replace that block with your own vocabulary. The rules:

- A key must match `^[a-z][a-z0-9-]*$` -- a lowercase letter, then lowercase letters, digits, or hyphens. Spaces are not allowed.
- The text after the colon is an optional friendly label. It may be empty.
- Commands, mutation output, and the stored record all use the key. The label is decoration: it appears only in JSON, and only when it is non-empty.
- A non-empty `values` map replaces the defaults; it does not extend them. List every key you want, including any default you are keeping.
- No `triage` block at all, a bare `triage:`, `triage: {}`, or `values: null` all fall back to the built-in defaults.
- An explicit `values: {}` is a refusal, not an empty set. GTMS reports it rather than guessing:

```text
✗ gtms.config: 'triage.values' is empty, so no triage classification is permitted. Add at least one 'key: label' entry under triage.values, or remove the triage block to use the built-in defaults.
```

A value is opaque. GTMS stores and displays the key and attaches no behaviour to any name: nothing queues an automate task, rewrites a test case spec, amends wiring, or changes a result. The scaffolded names read like instructions, but a value called `automation-wrong` does exactly as much as one called `banana` -- it is a label you can filter on. Deciding what happens next is your workflow, not GTMS's.

An already-stored value stays valid data if you later remove its key from `gtms.config`. Configuration governs new classifications only; it never migrates or erases what is already recorded, and a record with a removed key stays readable and filterable, just without a label.

#### Classifying and resolving

```bash
# Each block below is an independent example on its own test case.

# tc-a1b2c3d4, one framework wired: --framework is not needed
gtms triage tc-a1b2c3d4 --value environment --summary "Shared sandbox credentials expired"

# tc-b2c3d4e5, manual-only: prime, enter the result, execute, then classify. manual is
# the only candidate, so --framework manual is optional here
gtms prime tc-b2c3d4e5 --framework manual
# edit gtms/manual/records/tc-b2c3d4e5--manual.result.yaml: result: fail
gtms execute tc-b2c3d4e5 --adapter manual-execute
gtms triage tc-b2c3d4e5 --value environment --summary "Shared sandbox credentials expired"

# tc-c3d4e5f6, wired for bats and playwright: say which result you are classifying
gtms triage tc-c3d4e5f6 --framework bats --value app-wrong --defect JIRA-789

# tc-d4e5f6a7, wired for bats AND a recorded manual execution: name the one you mean
gtms triage tc-d4e5f6a7 --framework manual --value app-wrong --defect JIRA-789
gtms triage tc-d4e5f6a7 --framework bats --value environment

# Machine-readable
gtms triage tc-a1b2c3d4 --value environment --json

# Close it out, and reopen it later by classifying again
gtms triage tc-a1b2c3d4 --resolve
gtms triage tc-a1b2c3d4 --value intermittent
```

The two operations do not need the same things. `--value` needs a readable test case spec and an execution result for the chosen framework. A wired framework proves its result through its wiring record; the `manual` framework proves it through the execution that `gtms execute --adapter manual-execute` recorded, and needs no wiring. A primed result file that has not been executed is not enough, and neither is an execution whose local evidence is gone, as after a fresh clone: execute again first, or classify a named run with `--run <name>`, which reads the committed execution records instead. `manual-execute` is an adapter name, not a framework: `--framework manual-execute` on a manual-only test case is refused as having no execution result and writes nothing; use `--framework manual`. When a test case has both a recorded manual execution and wired frameworks, omitting `--framework` is refused and the message names every candidate, `manual` included. A test case with no classifiable evidence at all is refused with:

```text
✗ no wiring record found for 'tc-a1b2c3d4' and no manual execution recorded. Automate and execute the test case, or record a manual result with 'gtms execute tc-a1b2c3d4 --adapter manual-execute'.
```

Editing the manual result file after executing does not change what triage classifies: `gtms status` reads the editable file and shows the edited value, while triage classifies the execution that actually ran. Execute again to classify the new result.

Classification needs a run that reported an outcome. A result that recorded one -- pass, fail, skip, and `result: error` alike -- can be classified, so a passing test case can carry a classification.

A run recorded as an error with no result has no outcome to classify. A Tier 1 command adapter that exits non-zero without `fail-exit-codes` leaves one. With no `--run`, `triage --value` refuses it, writes nothing, and exits non-zero. The message names the test case, the framework, and the task ID of the errored execute:

```text
$ gtms triage tc-c3d4e5f6 --value environment
✗ the latest execute for 'tc-c3d4e5f6' (framework: bats) errored and reported no result (task: task-823ad9c9); there is no outcome to classify. Have the adapter report a result -- for a command (Tier 1) adapter, declare fail-exit-codes so a failing exit is recorded as a result -- or execute 'tc-c3d4e5f6' again.
```

Have the adapter report a result -- for a Tier 1 adapter, declare `fail-exit-codes` so a failing exit is recorded as a result -- or execute again. `triage --run <name>` now agrees: a run whose execution record marks that it reported no result is refused the same way, naming the test case and the errored execute's task, and writes nothing. A run that reported a real `result: error` is still classified. A record written before this marker existed, or an imported record, carries no marker and is classified as an error as before.

`--resolve` needs only an existing triage record, so a fresh clone whose transient handoffs under `.gtms/` are gone can still close a tracked classification, and it does not care whether the old value is still configured.

When `--framework` is omitted on `--resolve` or `--show`, GTMS selects the sole note for that test case. When the notes belong to more than one framework, it asks you to name the framework. When several notes remain for one framework -- one per run, plus a note with no run name -- it asks for `--run <name>` or `--no-run` and names the runs to choose from:

```text
$ gtms triage tc-a1b2c3d4 --show
✗ multiple triage notes exist for 'tc-a1b2c3d4' across runs: night.2, nightly-2026-11-25. Specify --run <name> or --no-run.
```

While GTMS is refusing a handoff or the `.gtms/results/` folder, `--value` classifies nothing: the refused file could be the newest result. It prints the refusal, changes nothing, and exits non-zero. Fix the refused path (see Troubleshooting), then classify again.

#### Reading classifications back

`--show` prints one record. It is never filtered by lifecycle: ask for a specific record and you get it, active or resolved.

```bash
gtms triage tc-a1b2c3d4 --show --run nightly-2026-11-25
gtms triage tc-b2c3d4e5 --show
gtms triage tc-b2c3d4e5 --framework bats --show --json
```

```text
$ gtms triage tc-a1b2c3d4 --show --run nightly-2026-11-25
  ✓ tc-a1b2c3d4 [bats] run nightly-2026-11-25 active -- environment
    Snapshot result: fail (unchanged since triage)
    Summary: Shared sandbox credentials expired
    Defect:  JIRA-789
```

The first line carries the note's run, or `(no run)` for a note with no run name. The `Summary:` and `Defect:` lines appear only when the record carries those fields, so a record classified with neither still prints just the identity and snapshot lines. Both are the values you supplied when classifying with `--summary` / `--defect`.

The `Snapshot result:` line compares the note with the result of its own run and says one of three things: `unchanged since triage`, `latest execution result has changed since triage`, or that there is nothing to compare against. This is a note with no run name, read after `gtms reset` cleared the test case's results:

```text
$ gtms triage tc-b2c3d4e5 --show
  ✓ tc-b2c3d4e5 [bats] (no run) active -- app-wrong
    Snapshot result: fail (result comparison unavailable -- no latest execution result)
    Defect:  JIRA-801
```

`--list` prints many. Scope decides which:

```bash
gtms triage --list                                    # every record in the project
gtms triage --list checkout                           # scoped to one folder's test cases
gtms triage --list checkout -r                        # and its subfolders
gtms triage --list tc-a1b2c3d4                        # every note for one test case
gtms triage --list --value environment                # filter by stored value
gtms triage --list --value environment --include-resolved --json
gtms triage --list --run nightly-2026-11-25            # only that run's notes
gtms triage --list --no-run                            # only the notes with no run name
```

```text
$ gtms triage --list
  ✓ tc-a1b2c3d4 [bats] run night.2 active -- intermittent
  ✓ tc-a1b2c3d4 [bats] run nightly-2026-11-25 active -- environment [JIRA-789]
  ✓ tc-b2c3d4e5 [bats] (no run) active -- app-wrong [JIRA-801]
  ✓ tc-d4e5f6a7 [bats] (no run) active -- blocked [spec missing]
```

Each row is one note and carries its run, or `(no run)` for a note with no run name. A stored defect is appended to its row as a trailing `[<defect>]` marker; a record without one is unchanged. When a record is both an orphan and carries a defect, the order is `[<defect>] [spec missing]`, with `[spec missing]` last. The summary is never printed in `--list` (use `--show` or `--json`).

The `--list` positional is a folder or a test-case ID, and GTMS decides which the same way `gtms status` does: an existing directory wins even when its name is shaped like a test-case ID, and a trailing `/` always means a folder. A test-case target lists every note for that test case, across every framework and every run, so `--framework` is not needed. `-r` is rejected with a test-case target, because recursion applies to folder scopes only.

`--run <name>` and `--no-run` filter the list to one run. `--run <name>` keeps only the notes recorded for that run; `--no-run` keeps only the notes with no run name. The filter is one more filter on the same list: it combines with any target (a folder, a folder and `-r`, or a test-case ID) and with `--value`, `--include-resolved` and `--json`, and leaves every other note out. Each kept row is the row the unfiltered list prints, run and all, and the JSON is the same array with the other notes removed. The filter narrows what is listed, not what is read: a damaged note anywhere in the target's scope still stops the list, whichever run it is filed under. The notes are the source, so GTMS does not check whether the run exists anywhere else, and a filter that matches no note is an empty list that names the filter and exits 0, printing `[]` under `--json`:

- `--run <name>` with no note: `No triage records for run "<name>".`
- `--no-run` with no note: `No triage records with no run name.`
- neither: `No triage records.`

Stored text is rendered safely. Control characters in a stored summary or defect render as `?` in every human surface; JSON returns the stored text unchanged. Inside the `--list` marker only, GTMS also escapes the defect so it cannot fake or close a marker: every backslash is doubled first, then every `[` and `]` gets a backslash in front of it. `--show` and the status card print the defect as stored. For a stored defect of `JIRA-[42]\x`, `--show` prints `Defect:  JIRA-[42]\x` and the list row ends `[JIRA-\[42\]\\x]`.

A record can outlive its test case. Records are keyed on test case, framework and run, and survive when the test case spec is deleted, so the root list marks an orphan `[spec missing]`. `[spec missing]` means no test case spec in the project declares that ID. A test case spec that was moved or renamed is still found through the `test_case_id` inside it, so its records are not orphans. A test-case-target list of an orphan behaves the same way as the root list: it finds the record, marks it, and exits 0. A folder or recursive list is scoped by test case spec, so an orphan never appears in one.

Duplicated and unreadable test cases are handled the same way as in `gtms status`. A root, folder, or `-r` list prints the records it can attribute, names each problem on stderr, and exits 1. `gtms triage --list <tc-id>` refuses a target that two test case specs declare, or whose test case spec cannot be read: nothing on stdout (not even `[]` under `--json`), the reason on stderr, exit 1.

Lists are ordered by test case ID, then framework, then run, so repeated runs and diffs are stable. A note with no run name comes before the notes for named runs.

A note on a named run can exist without an execution record for that run. Such a note still shows in plain `gtms status`, `--show` and `--list`. It does not show in `gtms status --run`, which has no result to put it beside.

In JSON, `--show` prints a single object and `--list` prints a bare array -- `[]` when nothing matches, never `null` and never no output. Both add a `result_changed_since_triage` field to the stored record:

- `true` -- the result of the note's own run differs from the one that was classified.
- `false` -- it still matches.
- `null` -- there is no result to compare against. For a note on a named run, that run has no execution record for the test case and framework. For a note with no run name, there is no latest result without a run name. That is "comparison unavailable", which is not the same as unchanged.

The comparison stays inside the note's run. A later run's result never marks an earlier run's note as changed.

Human output says the same thing in words rather than leaving you to read a glyph.

Reads never change anything. They do not create, repair, or normalise a record, and a problem in `triage.values` does not suppress one -- an unusable label configuration just means no labels.

#### What is stored, and whether to commit it

Classification writes one file per note. A test case and framework can hold one note for each run, plus one note with no run name:

- A note with no run name is `gtms/triage/<tc-id>--<framework>.triage.yaml`.
- A note for a run is `gtms/triage/by-run/<run folder>/<tc-id>--<framework>.triage.yaml`. GTMS creates `by-run/` the first time you classify a result that has a run name.

The run folder is the run name with two changes, which keep every run name a valid folder name on every platform:

- Every `.` is written `%2e`.
- A name whose first part, up to the first `.`, is a Windows reserved device name gets a `%` in front. The reserved names are `con`, `nul`, `aux`, `prn`, `com1` to `com9`, and `lpt1` to `lpt9`.

A run name with no dot and no reserved first part is the folder name unchanged. The notes for runs `night.2` and `nightly-2026-11-25` are stored at:

```text
gtms/triage/by-run/night%2e2/tc-a1b2c3d4--bats.triage.yaml
gtms/triage/by-run/nightly-2026-11-25/tc-a1b2c3d4--bats.triage.yaml
```

The second of those files:

```yaml
# gtms/triage/by-run/nightly-2026-11-25/tc-a1b2c3d4--bats.triage.yaml
version: 2
test_case_id: tc-a1b2c3d4
framework: bats
run: nightly-2026-11-25
status: active
value: environment
summary: Shared sandbox credentials expired
defect: JIRA-789
classified_at: "2026-12-04T08:29:23Z"
snapshot:
    task: task-19f3d551
    result: fail
    completed_at: "2026-12-04T08:29:23Z"
    testcase_hash_at_triage: d730331d166b5aee
```

The example is a note made with `--run`. The `run` key is present only when the note has a run name. Notes are written as `version: 2`; a `version: 1` file, written by an older GTMS, is read as a note with no run.

`artefact_hash` is optional. A note made with `--run` copies the hash from the execution record it classified, when that record carries one -- a script record does, so the note says which version of the test file the triaged result came from; a prime-path record and a record written before this field existed carry none, and the note then has none. A note made with no `--run` copies the hash from the result it classified, when that result carries one. A classification recorded through the built-in `manual-execute` path normally has no `artefact_hash` key, because that path records no script hash, and its `artefact` is the manual result file at `gtms/manual/records/<tc-id>--manual.result.yaml`. If a manual execution does carry a hash, it is copied as-is.

The record is the current classification, not a history. `--resolve` sets `status: resolved` and stamps `resolved_at`; reclassifying makes it active again and replaces the value and the snapshot. The snapshot records which execution was classified. Its hashes are provenance only, and provenance means WRITTEN, not read: GTMS records them so you can see which execution and which spec were in play at classification time, and reads none of them back. The result-changed warning compares `snapshot.result` against the raw result of the note's own run and consults nothing else. For a note with no run name, that is the latest result that also has no run name. No staleness state is derived from the hashes.

Committing `gtms/triage/` makes classification shared, reviewable state, and Git supplies the history GTMS deliberately does not keep. Adding it to `.gitignore` keeps classifications local; that is a supported choice, but it gives up both the collaboration and the Git-backed audit trail.

Whichever you choose, `gtms/triage/` must be a real directory inside your project, or a symbolic link to one. Pointing it at a directory outside the project is refused, and every triage read and write fails while it stays that way -- GTMS creates, changes and removes nothing outside the project. An in-project alias is fine: link `gtms/triage` to `gtms/triage-store` and records land in the real directory. Reaching your project through a symbolic link is unaffected, because only the store's own target is judged, not the route you took to the project.

`by-run` is stricter: it must be a real folder inside the triage store. A link there is refused by name, even when it points inside the store:

```text
✗ refusing triage by-run directory /repo/gtms/triage/by-run: it is a symbolic link, not a real directory
```

Reads validate what they find. A record with a missing required field, an unrecognised status or result, contradictory lifecycle fields, or a filename that disagrees with its body identity is reported as malformed, with its path:

```text
✗ malformed triage record /repo/gtms/triage/tc-44444444--bats.triage.yaml: required field 'value' is empty
```

A list containing a malformed record in scope fails outright rather than returning partial output. That matters if you have edited a `.triage.yaml` by hand: correct the file, or delete it and record the classification again.

Reads also check what each entry **is**, not only what it says. A triage record must be a regular file -- an ordinary file, not a link, directory, pipe, socket or device. Anything else with a record-shaped name is refused by name rather than read:

```text
✗ refusing triage record /repo/gtms/triage/tc-a1b2c3d4--bats.triage.yaml: it is a symbolic link, not a regular file; GTMS will not read it
```

A link is refused because it is not a direct regular entry, so the refusal stands even when it points at a valid record inside your project. GTMS checks where an entry is and what kind of entry it is; it does not track which program wrote it, which is why a record you corrected by hand reads back normally.

The refusal is consistent across `--show`, `--list`, `--value`, `--resolve` and the triage overlays on `gtms status` and `gtms gaps`. An in-scope record-shaped entry is refused rather than skipped, so the scope you asked for is either complete or an error -- a forged entry cannot sit in the store while a listing reports success. On the write side, `--value` and `--resolve` refuse to replace a non-regular entry: the entry and anything it points at are left exactly as they were.

#### Upgrading from the old triage

- Existing projects need no config change. Without a `triage.values` block the built-in defaults apply, so classification works immediately.
- Newly initialised projects get the default block and can replace it with their own vocabulary.
- The old `--automation-wrong`, `--test-wrong`, and `--app-wrong` flags no longer exist. They are not registered and are not aliases: a script still passing one gets Cobra's unknown-flag error and writes nothing. Use `--value <key>` with a configured value instead.

```text
Error: unknown flag: --test-wrong
```

- The three names survive only as ordinary `--value` keys. `--value app-wrong`, `--value test-wrong`, and `--value automation-wrong` still classify, since those names remain in the built-in default value set and in the scaffolded config.
- There is no category-action model to fall back on. If a script relied on triage creating a task, editing a test case spec, or appending Markdown history, that workflow now lives outside GTMS and runs after classification.
- Legacy `gtms/triage-history/*.md` files written by earlier versions are left untouched. They are not read as current state and are not imported.
- Notes written before notes recorded a run are read as notes with no run name.
- A note about a result that had a run name is no longer shown beside that result on the dashboard, because it now reads as a note with no run name. It stays in `gtms triage --show` and `--list`. Classify that run again with `--run <name>` to record a note for the run.
- Do not use an older `gtms` on a project that holds `version: 2` notes.

### `gtms version`

Reports the version of the installed binary. Both forms exist:

- `gtms version` (subcommand): the canonical form.
- `gtms --version` (flag): the Cobra convenience form.

Both forms print a single line: `gtms <version>`. Use the subcommand in scripts and documentation; the flag is kept for compatibility. Note that `-v` is the global `--verbose` flag, not a version shorthand.

### Global flags

- `-v` / `--verbose` works on every command and increases output detail. It is the only global flag shown in help.
- `--dry-run` is honoured in four places: `gtms delete`, `gtms reset`, `gtms link` in repoint mode, and `gtms link --refresh`. It previews what would be deleted, cleared, repointed, or refreshed without touching any files.

On the other commands, `--dry-run` parses but does nothing: the adapter still runs and artefacts are still written. The exception is `gtms link` in write mode or `--check` mode, which rejects the flag outright rather than ignoring it. Do not rely on `--dry-run` outside `delete`, `reset`, link repoint, and link refresh.

### Commands deferred from this guide

The following surfaces exist but are not first-release-essential for the reader profiles this guide serves. They are documented in code help (`gtms <command> --help`) and in `reference/adapter-guide.md`. Anything not listed here that is shipped today is covered above; nothing in this guide silently invents a command.

- Lifecycle and utility commands beyond those listed above (deeper task and pipeline internals).
- Adapter-tier configuration and prompt-template assembly: see `reference/adapter-guide.md`.
- Configured-adapter framework matrices beyond the built-in BATS surface.

### Output you might wonder about

A short note on a literal that shows up in `gtms list adapters` output. The `FRAMEWORK` column uses an em-dash (`—`, a single Unicode dash character) to mean "this adapter has not set a framework". The same em-dash appears in other columns and dashboards where a field is intentionally empty. It is load-bearing in the CLI output and is not a missing value or a parsing error.

## Troubleshooting

Most GTMS troubleshooting traces back to one of four patterns: the wrong adapter ran, a stale task file is overriding a newer result, the dashboard is reading state from the wrong directory, or a file `gtms init` scaffolded is out of date. Walk the symptoms in the order below.

### The dashboard shows a result that does not match the latest run

Start with `gtms status <tc-id>` to see the detail view, then check which adapter actually ran:

1. Run `gtms status <tc-id> --json` and read the `frameworks[]` entry for your framework: `last_status_here` is the adapter execution status and `last_result_here` is the recorded test outcome. A manual result is the entry with `framework: "manual"` and `wired: false`; it is on record only when its `manual_result_state` is `recorded`. `last_status_here: error` with no `last_result_here` means the latest run was an adapter failure -- it supersedes any earlier recorded pass on the dashboard.
2. Look at the task files under `gtms/tasks/`. Find tasks with that `tc-XXXXXXXX` in their filename and check which state subdirectory they sit in. The most recent execution state wins: an error task from a later aborted run can override an older recorded pass. Compare the `created` timestamps of the error and complete tasks to see which run the dashboard is reflecting.
3. Read the task frontmatter: the `adapter` field tells you which adapter actually ran, and the `created` timestamp tells you whether this is the most recent task.
4. For automate-path results, read the wiring record under `gtms/automation/wiring/{tc-id}--{framework}.wiring.yaml` and confirm `artefact` and `adapter` point where you expect.

A common root cause is a wiring record that names the wrong runner or artefact: execute runs what the record says, so the dashboard shows the failure even though an earlier correct run passed.

If the latest `gtms execute` failed while saving its result, the dashboard can still show an older result for that framework. See "`gtms execute` failed while saving its result" below.

### `gtms execute` refuses the manual result file and records nothing

`gtms execute` on the prime path checks the result file before it records anything. If a step is missing one of its three required fields -- `step`, `name` and `status` -- or `status` is not exactly `pass`, `fail` or `skip`, or `executed_by`, `skip_reason` or `defect` is written in the wrong shape (a list where text is expected, a single value where a list is expected), it stops with a message that names the file, and the step when the message is about one field of a step. For example:

```text
✗ gtms/manual/records/tc-11111111--manual.result.yaml: step 2: name is missing
    Each step needs step, name and status.
```

A fault outside the steps names no step:

```text
✗ gtms/manual/records/tc-11111111--manual.result.yaml: defect must be a list
```

GTMS also refuses a file whose steps or evidence fields its YAML reader cannot take. That message says `steps could not be read` or `evidence could not be read`, and the reason after it comes from the YAML reader. It names no step, even when the fault is inside one.

Nothing is written: no task file, no result contract, no execution record, and the result file keeps its bytes (`--reassign-run` does not move its `run:` line either). There is no errored task to reset. Fix the file the way the message points, then run `gtms execute` again:

- **A message that names a field.** Put that field right: add the missing field (every step needs `step`, `name` and `status`), give it the right kind of value (`defect` is a list, even for one entry), or take out the second copy of a key that is written twice.
- **A message that says "could not be read".** Write the steps and the evidence fields as plain keys and plain values, with no anchors, aliases, merge keys or tags.

In a folder run the faulty test case is reported as "not run" with the same reason and the others still run; the run exits non-zero. This check and the dashboard's reader agree on the steps and the evidence fields, so the steps and evidence fields of a file `gtms execute` accepts are ones `gtms status` and `gtms compare` can read back.

### A scaffolded runner records an adapter error on ordinary output

If `gtms execute` files a task under `gtms/tasks/error/` with a diagnostic that reads `adapter result contract unusable: parsing result contract: ...`, and the test's own output looks normal, the runner may be out of date. Any malformed result contract produces the same diagnostic, so check the runner first. Open the runner that ran (`gtms/adapters/bats-runner.sh` or `gtms/adapters/playwright-runner.sh`) and look for lines that read exactly `log: |`. Runners scaffolded by `gtms init` before v0.3.3 write the contract's log block that way, and it breaks whenever the tool's first output line is indented more than a later line. dotnet, Pester and any test that prints an indented diagnostic first can trigger it. If the runner already writes `log: |2`, this section does not apply: something else in the contract the adapter wrote is malformed.

You have two ways to fix an out-of-date runner.

**Edit the two lines.** Change each `log: |` to `log: |2` and save. This fixes only the log-block problem. It does not bring the rest of the runner up to v0.3.3 behaviour: a Playwright runner scaffolded before v0.3.3 still decides the outcome from the exit code and records an all-skipped run as a pass, and an older BATS runner may lack later fixes. Use the edit when you have customised the runner and only need this fix. To pick up every runner fix since your release, take the refresh below, or merge the `.gtms-new` companion it writes into your edited runner.

**Refresh the runner with `--force`.** GTMS uses the project's recorded or detected preset, so you do not name one:

```sh
gtms init --force
```

The refresh keeps your `gtms.config` and merges it: your adapters, defaults and guidance settings stay as you wrote them. GTMS writes a backup (`gtms.config.bak`, or the next free `gtms.config.bak.N`) only when the merge changes the file, and names it in the output.

A runner that still matches an older version GTMS recognises is upgraded in place and the run reports it; for the bats preset, the recognised runner with the `log: |` lines is the one shipped by v0.3.0 through v0.3.2. GTMS upgrades the bats runner only when its TAP classifier is current after the same refresh; see Refreshing an existing project. A runner you have edited is left alone, and the current version is written beside it as `bats-runner.sh.gtms-new` (or `playwright-runner.sh.gtms-new`) for you to merge. The bats runner shipped by v0.2.0 is not a version GTMS recognises, so it also gets the companion; use the two-line edit for it, or adopt the companion. The same run refreshes the project's other scaffolded files; see Refreshing an existing project under `gtms init`.

Either way, re-run the affected test cases afterwards. A pass recorded for this output shape before v0.3.3 was never verified.

### Every automated BATS test fails with `setup_file failed` or `_common_setup: command not found`

In a bats project created with GTMS v0.3.0 through v0.4.0, every automated BATS test records `fail` -- even an unfilled skeleton that should record `skip`. `gtms execute` prints `0 passed, 1 failed`, and `gtms status <tc-id>` shows the BATS output under `Notes:`:

```text
  not ok 1 setup_file failed
  ...
  # bats_load_safe: Could not find '.../test/test_helper/common-setup.bash'[.bash]
```

If the project has a `test/test_helper/common-setup.bash` that does not export its functions, the failure reads `_common_setup: command not found` instead.

The BATS template those versions scaffolded loads `test/test_helper/common-setup.bash` and calls `_common_setup`, but `gtms init` never creates that file. Your project's own `gtms/automation/templates/bats.template.bats` takes priority over the built-in skeleton, so installing a new GTMS version is not enough. To fix it:

1. Run `gtms init --force`.
   - `Note: Upgraded gtms/automation/templates/bats.template.bats to the current shipped version.` means the template was replaced.
   - A warning naming `bats.template.bats.gtms-new` means you had edited the template. Merge the new version in by hand: delete the helper `load` and the `_common_setup` call, or, if your project does provide that helper, move the `load` into `setup()`.
2. Repair the test scripts already stamped from the old template. The refresh does not change them. In each one, delete the `load` line in `setup_file()` and the `_common_setup` call in `setup()`, or provide the helper and load it inside `setup()`. The empty `setup()` and `teardown()` blocks can go too.
3. Run `gtms execute` again. By default GTMS accepts the edited script and updates its wiring record. If your project sets `execute.on-script-change: refuse` in `gtms.config`, run `gtms link --refresh <tc-id> --framework bats` for each edited script first.

The skeleton GTMS stamps after the refresh needs no helper file; Templates and Guides shows it, with core BATS checks to fill it.

### `gtms create` fails with `missing schema discriminator` after upgrading

In a project created with an earlier GTMS version, the first `gtms create` after upgrading fails:

```text
✗ Task failed: task-df025641-create-login.md
    Created spec failed validation.
    Rejected output preserved at: gtms/tasks/error/task-df025641/artifacts/tc-f53be7eb.md
spec validation failed: 1 violation(s) in adapter output
    tc-f53be7eb.md: missing schema discriminator: key 'gtms_schema' is absent
    the invalid header was produced by gtms/test/templates/manual-testcase.template.md. Run gtms init --force to refresh this project's scaffold with its recorded or detected preset.
```

The template or create script that `gtms init` wrote into your project still produces the old header, and GTMS rejects it. The rejected test case spec is not left in your test cases folder: GTMS moved it, unchanged, to the `artifacts` folder named in the error, so `gtms status`, `gtms map`, and `gtms gaps` keep working. Inspect it there.

Refresh the scaffolded files as described in Converting test case specs from an earlier version: convert any old test case specs, run `gtms init --force`, and run `gtms create` again. The refresh keeps your `gtms.config`. If the error names `_demo/adapters/create-demo.sh`, run `gtms init --force --demo` instead.

If the error names your own create adapter rather than a shipped file, refreshing does not help. Update the adapter so every test case spec it writes opens with `gtms_schema: "test-case/v2"`, `type: Test Case Spec`, and `test_type: <category>` (see GTMS test case OKF profile).

### `gtms status` shows nothing for a test case you just executed

Check the same chain in reverse. Likely causes:

- The execute target was different from the test case identifier you are looking up (folder name versus `tc-XXXXXXXX`).
- The execute task is still in `gtms/tasks/in-progress/`, which means the adapter has not returned (or, for async adapters, `gtms execute status` has not been run since it finished). Read the corresponding `.gtms/results/<task-id>.handoff.yaml` file; GTMS stamps it `status: in-progress` when it hands off to the adapter, so if it still shows `in-progress` the adapter has not reported back yet.
- For automate-path runs: the wiring record is missing (no `gtms automate` has run for this test case in the targeted framework). Inspect the wiring directory under `gtms/automation/wiring/` to confirm whether the record exists, and run `gtms list frameworks` to confirm the framework is recognised, then re-run `gtms automate`.
- The test case's ID is duplicated, or its test case spec cannot be read. The folder view leaves it out and names it on stderr; see the next entry.

### A command prints rows but exits 1, or refuses a test case spec

When `gtms status`, `gtms map`, `gtms gaps`, or `gtms triage --list` prints its normal output but exits 1, the output is incomplete. Some test cases were left out, and stderr names each one:

```text
✗ test case ID 'tc-33333333' is ambiguous -- it has 2 project-wide owners:
    gtms/test/cases/checkout/tc-33333333-a.md
    gtms/test/cases/search/tc-33333333-b.md
    Resolve the duplicate IDs before targeting 'tc-33333333'.
✗ ownership of test case ID 'tc-77777777' cannot be proved from gtms/test/cases/legacy/tc-77777777-old.md: add gtms_schema: "test-case/v2" in gtms/test/cases/legacy/tc-77777777-old.md, or remove the file.
✗ 2 test cases could not be read; the output above leaves them out
    Repair the files named above and rerun.
```

Commands that act on one test case (`prime`, `automate`, `execute`, `link`, `reset`, `delete`, `gtms status <tc-id>` and `gtms show <tc-id>`) print the same line for their target and refuse before doing anything.

The fix is always in the test case spec files:

- **A duplicated ID.** Remove the extra copy, or give it a new ID by creating a new test case with `gtms create` and moving its content across.
- **A missing format header** (`add gtms_schema: "test-case/v2" in <file>`). The file was written by an earlier GTMS version. Convert it as described in GTMS test case OKF profile, under Converting test case specs from an earlier version.
- **Any other repair line** (`set type to Test Case Spec`, `add a test_case_id`, `repair the malformed YAML frontmatter`, and so on). Make the change the line names; the full list is in the same section.

Then rerun the command. Scripts and CI jobs that run these commands under `set -e`, or that fail on a non-zero exit, stop at this point until the files are repaired. That is deliberate: exit 0 means every test case in scope was read.

A refused handoff or results folder gives the same partial-output exit 1 from `gtms status`, `gtms map`, `gtms gaps` and `gtms triage`, with a `refused handoff` or `refused results directory` line on stderr instead. The fix is in `.gtms/results/`, not in the test case spec files; see the next entry.

### GTMS refuses a handoff or the results directory

GTMS reads and writes handoffs under `.gtms/results/` only when each handoff is an ordinary file with a single link, and the folder is an ordinary folder in the project or a link to a folder in the project. Anything else is refused, and each command names each refused path once:

```text
✗ refused handoff <path>: <reason>
    remove it by hand, or replace it with an ordinary single-link regular file under .gtms/results, and retry
✗ refused results directory .gtms/results: <reason>
    make it an ordinary directory inside the project, or point its link to a directory inside the project, and retry
```

`gtms execute` on a single test case prints the same two lines with `Error:` in place of the `✗`. The results-folder message always names `.gtms/results`, even when the link that leads outside the project is `.gtms` itself. The reason is one of:

- `is a link` -- the handoff is a symbolic link or junction.
- `has more than one hard link` -- the handoff shares its contents with another file.
- `is not a regular file` -- the handoff is a folder, FIFO, device or socket.
- `already exists` -- GTMS went to create a new handoff and found something already there.
- `resolves outside the project` -- `.gtms/results/`, or `.gtms/` above it, leads outside the project.
- `could not be inspected: <cause>` -- GTMS could not check the path safely, for example a broken link or a permission error on a parent folder.

What the refusal changes:

- **Before the adapter starts**, it stops the command, and the adapter does not run.
- **After the adapter ran** (the adapter replaced its own handoff), the task is recorded as an error and the command exits non-zero; `gtms execute` also says the test started, then failed.
- **Reports are incomplete.** `gtms status`, `gtms gaps`, `gtms map` and `gtms triage` show the results they can read safely, leave the refused file out, and exit 1. JSON on stdout stays valid. `gtms create status`, `gtms automate status` and `gtms execute status` name a refused handoff for one of their tasks, carry on with their other tasks, and exit non-zero.
- **The refused file is not evidence.** It is never shown as a result, and while it exists bulk `gtms execute` runs test cases instead of skipping them as already passing. `gtms triage --value` refuses to classify.
- **Cleanup is partial.** `gtms reset` and `gtms delete` leave the refused file untouched, finish the safe cleanup, and exit non-zero, with or without `--dry-run`.

To fix it, remove the refused file by hand, or replace it with an ordinary file, and make `.gtms/results/` an ordinary folder or a link to a folder inside the project. Then rerun the command.

A different error means several GTMS commands updated the same handoff at once. After the usual error prefix, it reads:

```text
handoff <path> kept changing during the update: other writers replaced it through <N> retries
```

GTMS merges concurrent updates to different fields of one handoff, and retries a few times when they collide. This message means the collisions continued. It is not a refusal: the file is safe, and it needs no repair. If the message came from `gtms execute`, the outcome was not saved; run the test again (in bulk, with `--force`) before trusting its row.

### `gtms execute` failed while saving its result

GTMS accepts an outcome only after it has saved it. When `gtms execute` fails while saving -- both attempts to write the handoff failed, other writers kept replacing it, or it was refused -- the command exits non-zero and the task moves to `gtms/tasks/error/`. These failures are rare, but they can leave evidence behind that GTMS does not clean up:

- **A pass can be left in the handoff.** If the adapter had already written `result: pass` into its handoff, that pass can stay readable. The dashboard can show it, and a later bulk `gtms execute` can skip the test case as already passing.
- **An older result can stay on the dashboard.** If GTMS saved an error record for the run under `gtms/execution/` but could not rewrite the handoff, a later bulk `gtms execute` runs the test case again, but `gtms status` and `gtms map` can still show the older result. If GTMS could not save that error record either, a later bulk run can skip the test case on the older pass.

For the four manual execute adapters, GTMS writes no execution record after such a failure. If the script had written a different framework into its handoff, that framework's row can still show the run.

Either way, run `gtms reset <tc-id>` and execute the test case again, or pass `--force` to the next bulk run, before you trust that framework's row or an already-passing skip.

A manual result has one more way to fail while saving. GTMS saves a manual result's execution record and its evidence copy together, under `gtms/execution/`. If either cannot be saved, the execute fails and names the file or folder it could not write:

```text
$ gtms execute tc-821dd0c5
  ● Running manual-execute...
Error: could not save the manual result and its evidence (gtms/execution/task-2816ee72--tc-821dd0c5.manual-result.yaml): mkdir: The system cannot find the path specified.
```

The text after the colon is the cause, and it varies. The usual causes are a full disk, missing write permission, or something that is not an ordinary folder or file where `gtms/execution` or one of the two files should be. GTMS also refuses to save through a link: when `gtms/execution`, or a folder above it inside the project, is a symbolic link or junction, the cause reads `is a link`.

What this failure leaves:

- **Nothing is recorded.** Neither the execution record nor the copy is left, the command exits non-zero, and the task moves to `gtms/tasks/error/`.
- **Earlier results are untouched.** Each has its own execution record and copy.
- **The live result file keeps what you filled in.** You do not need to prime again.
- **Results under automated frameworks are different.** Their execution record has no copy to pair with, and a failure to write it is still a warning, not a failed execute.

To fix it, free space, correct the permissions, or replace the link with an ordinary folder. Then run `gtms execute <tc-id>` again.

If GTMS is stopped in the middle of saving a manual result, it can leave a file named `task-...results.yaml.tmp-<16 hexadecimal characters>` in `gtms/execution/`. GTMS ignores it. Delete it; do not commit it.

### The evidence for this result could not be read

`gtms status <tc-id> --run <name>` shows the evidence copy GTMS kept for a manual result. So does `gtms compare` when its target is a single test case, and `gtms compare --json` on every pair it prints. A folder or whole-project `gtms compare` table reads no copy. When GTMS cannot read a copy it needs as evidence, it still shows the result, names the copy on stderr, and exits non-zero:

```text
$ gtms status tc-821dd0c5 --run night-1
tc-821dd0c5  locked-account-sign-in: locked-account-sign-in
───────────────────────────────────────────────────────────
Showing results recorded under run 'night-1'.
CREATE:     ✓ (Complete, 2026-12-04)
AUTOMATE:   manual (Manual testing (recorded))
EXECUTE:    ✓ (Pass, 2026-12-04 08:54 UTC [manual], run night-1)

✗ the evidence for this result could not be read: gtms/execution/task-70dfbb38--tc-821dd0c5.manual-result.yaml
    Fix or remove the copy and run gtms again, or the result is shown without its evidence.
```

`gtms compare` on a single test case prints `(its evidence could not be read; see the error on stderr)` under that side and names the copy in `the evidence for a compared result could not be read: <path>`. With `--json`, both commands keep the JSON valid: the evidence entry (`evidence` in `gtms status`, `evidence_a` or `evidence_b` in `gtms compare`) holds the copy's `path` and an `error` that gives the reason.

The copy is refused when it:

- is a link, has more than one hard link, or is not an ordinary file;
- is not valid YAML, or has a field of the wrong kind;
- is missing `test_case_id`, `test_case_hash`, `framework` or `result`, or its `framework` is not `manual`;
- has a step with no `step`, `name` or `status`, or a step `status` other than `pass`, `fail` or `skip`;
- disagrees with its execution record on the test case, the result, or a run name the copy carries.

The usual cause is an edit to the copy after it was recorded. Two ways to fix it:

- **Restore the copy from Git.** The copies are committed with the execution records, so `git checkout -- <path>` or `git restore <path>` brings back the recorded version.
- **Remove the copy.** The result then reads `No evidence is kept for this result.` and the command exits 0.

Only a view that shows the copy refuses it: `gtms status <tc-id> --run` for that result, and `gtms compare --json` for any pair that includes it, in a folder or the whole project too.

The plain views -- `gtms status` and `gtms map` with no `--run` or `--no-run`, for one test case, a folder, `-r` or the project -- do not show the copy, so they carry on and exit 0. They do use the kept copies to tell whether the result in the live result file was recorded. When the copy that would have matched cannot be read, GTMS cannot tell, and the plain view marks the result `recording not known` (`[recording not known]` on a table row); `--json` gives the state `unknown`, and in the project view's `--json` the folder counts it under `manual_unknown`. A readable copy that matches settles it, whatever else is broken.

A `--run` or `--no-run` view of a folder, `-r` or the project reads the committed execution records and no kept copy, so a broken copy does not change it. Nor does it change a `--run` view of another result.

### `gtms import` refuses a file as too large

`gtms import` holds a file to two size limits, and each has its own message. In both cases GTMS writes nothing.

```text
✗ cannot import <file>: the file is larger than the 10485760-byte import limit once <system-out> and <system-err> are ignored
```

The file holds more than 10 MiB outside its `<system-out>` and `<system-err>` elements. Removing console output does not help, because GTMS already leaves it out of this count. Split the file into smaller files and import each one under the same `--run`.

```text
✗ cannot import <file>: the file is larger than the 104857600-byte limit on the whole file
```

The whole file is over 100 MiB, console output included. Reduce the console output the runner writes into the file, or split the file in the same way.

**When you split a file, keep every test for a given test case in the same file.** GTMS records each file's results under the run. A test case already recorded from an earlier file gets a second result; the first is not replaced. The views then show one of the two results. They do not work out one result from all the tests together. So if one test case's tests are split across two files, a `fail` in one file can be hidden by a `pass` in the other. One file would have recorded a single `fail`.

Each part is its own import. It prints its own summary, and it fails if it would record nothing.

Console output that is not valid UTF-8 or not well-formed XML still stops the import. That refusal is not a size message: it reads `the file must be UTF-8` or `the file is not well-formed XML`.

### `gtms import` refuses a suite timestamp

A JUnit `<testsuite>` can carry a `timestamp` with no time zone. GTMS does not guess the zone. Each refusal below writes nothing.

**No zone is configured.**

```text
✗ the suite timestamp <timestamp> has no time zone; pass --executed-at, or set import.timezone in gtms.config
```

Set `import.timezone` in `gtms.config` to the zone the timestamps are in, or pass `--executed-at` with a zoned time. Some test loggers write their timestamps in UTC with no zone; a project that uses one sets `import.timezone: UTC`.

**The time falls in the hour the clocks skip, or in the hour they repeat.**

```text
✗ the suite timestamp <timestamp> does not exist in <zone> (the clocks go forward over that hour); pass --executed-at with an offset
✗ the suite timestamp <timestamp> happens twice in <zone> (the clocks go back over that hour); pass --executed-at with an offset
```

Pass `--executed-at` with an explicit offset, such as `2026-10-25T01:30:00+01:00`.

**The zone name is not known.**

```text
✗ gtms.config: import.timezone "<value>" is not a known time zone; name an exact IANA zone such as Europe/London, or UTC
```

Correct the value. A name in the wrong letter case, a fixed offset such as `+01:00`, and `Local` are not zone names here.

**The setting has the wrong shape.** The message starts `gtms.config: 'import.timezone'` and says what is wrong: the value is a list or a mapping, is empty, or is not text. For an empty value:

```text
✗ gtms.config: 'import.timezone' is empty; give an IANA time zone name such as Europe/London, or UTC, or remove the setting
```

Give one zone name as text, or remove the setting.

A bad `import.timezone` value fails every `gtms import`, including one whose file does not need the setting. `gtms import` in the Command Reference describes how to recover results that were already imported with the wrong date.

### `gtms import` stopped partway

`gtms import` checks the whole file before it writes anything, then records the results one test case at a time. If saving one of them fails, the import stops there and exits non-zero. The message names the file, the test case it was recording, the cause, and how many results it had already recorded:

```text
✗ importing <file> stopped while recording <tc-id>: <cause>. <N> results were recorded before it. Importing the same file again once the cause is fixed is safe
```

The count reads `no results were recorded before it` when the first test case failed, and `1 result was recorded before it` for one.

What the stop leaves:

- **The results recorded before it stay.** They are complete, and every view reads them.
- **The test case it stopped on has no completed result.** GTMS tries to remove the half-written records for it and to leave an errored task that names the cause under `gtms/tasks/error/`. When that clean-up works, nothing else is left. When it does not, some of those files can stay, or the errored task may not be written; the message says which, as described below.
- **The test cases after it were not reached.**

When the message ends with `Importing the same file again once the cause is fixed is safe`, fix the cause and run the same `gtms import` command again. The second import records every test case in the target again, including the ones the first import had finished. Those test cases then hold two results under the run, and GTMS shows the newer one.

When GTMS could not finish that clean-up, the message ends differently. It can say `The errored task recording the cause could not be written.` It can also list files after `These files could not be cleaned up and should be removed by hand before importing again:`. In that case, fix the cause, remove each file the message lists, and then import again. The message only says importing again is safe when nothing was left behind.

### `gtms status` still shows an older result after a custom adapter's run

This affects a project with a custom Tier 2 execute adapter that overwrites its result file with only its outcome (`status`, `result`, `summary`). GTMS v0.4.1 and earlier saved such a result without the fields that tie it to its run, so the run never reached the dashboard. `gtms status`, `gtms map`, and `gtms gaps` kept showing the result from before it, so a new fail could sit behind an older pass.

GTMS now writes those fields back after the adapter returns, so every new run is recorded and shown. The adapter needs no change.

Results saved the old way are not repaired. They stay hidden, and the dashboard keeps showing the older result until you replace it:

- Execute the test case again. GTMS records the new result and shows it.
- Or run `gtms reset <tc-id>` first to clear the older result from the dashboard, then execute the test case.

### A triage record with an empty result cannot be read

An earlier GTMS could write a triage note for a run that errored and reported no result. That note has an empty `snapshot.result`, and GTMS cannot read it. `gtms triage <tc-id> --show` and `gtms triage --list` fail and name the file:

```text
$ gtms triage tc-d4e5f6a7 --show
✗ malformed triage record /repo/gtms/triage/tc-d4e5f6a7--bats.triage.yaml: its snapshot.result is empty. This record was written against a run that reported no result and cannot be read; delete the file to clear it.
```

Delete the one file the message names. No command repairs it. A note that an earlier GTMS wrote this way is directly under `gtms/triage/`, never under `by-run/`, because it was written before notes recorded a run. To classify the test case again, execute it so the run reports a result, then use `gtms triage <tc-id> --value <key>`.

This advice covers this one message only. No other unreadable triage record is safe to delete this way.

### An agent's result is labelled `[manual]`

The label comes from the adapter that recorded the result, not from who did the work. Three causes, most likely first:

- The agent recorded with `manual-execute`, or with a bare `gtms execute` on a project whose default is `manual-execute`. Have it pass `--adapter agent-execute`.
- The result file was edited after the result was recorded. The row then also shows `[not recorded]`, which is the quicker thing to look for.
- An adapter of your own recorded the result under the `manual` framework. GTMS cannot tell what kind of run that was.

To see which adapter recorded a result, run `gtms status <tc-id> --run <name> --json` and read `last_run_adapter` on the `manual` entry. That view reads the committed record. The plain view is the wrong place to look: for a result whose kind it cannot work out, it shows no adapter.

### `gtms execute` refuses: the result file no longer has its `run:` line

The agent wrote the stamped result file again and dropped a line GTMS wrote:

```text
✗ tc-a1b2c3d4 was primed for run "sprint-12", but its result file no longer has its run: line.
    Pass --run sprint-12 to record it under that run.
```

Pass `--run <name>` with the run the message names. Next time, have the agent edit the file in place. In a folder run such a test case is reported as `not run`, the others still run, and the exit code is not zero. See "The run label (`--run`)".

### `Run by:` shows your name, not the agent's

The agent passed no `--executed-by` and `GTMS_EXECUTED_BY` was not set, so GTMS used the Git user name of the checkout. Run the same `gtms execute` again with `--executed-by "<agent-name>"`. GTMS records the result again under the same run, and the views show the later one.

### There is no `Run by:` line

The line is printed only when the result shown has a recorded name. It is absent for an imported result, for a result recorded with no name, and for a result whose kind is not known, such as one that shows `[not recorded]` or `[recording not known]`. See "How each test was run" under `gtms status`.

### An agent's `gtms execute` exits 1

`gtms execute` on one test case exits 1 when the result it recorded is `fail`, and 0 for `pass` and `skip`:

```text
✗ Test failed: tc-a1b2c3d4
    Agent execute recorded: tc-a1b2c3d4 -> fail
```

The result is recorded all the same. The agent must not run the execute again. Check it with `gtms status <tc-id> --run <name>`.

### `gtms prime` refuses: a result file already exists

`gtms prime` does not replace an existing result file. The message reads `Manual result file already exists: <path>`, then `Use --force to overwrite, or delete the file manually.` Running the same test case again under a new run name is the ordinary case for `--force`. The earlier run's result keeps its own execution record and its copy of the result file under `gtms/execution/`. A result typed into the file and never recorded is lost.

### `gtms show` prints `?`, or refuses

When `gtms show` refuses, it prints nothing on stdout and gives the reason on stderr.

- **`?` in the output.** stderr also says `Some characters in this spec are shown as '?' (control or direction characters, or bytes that are not valid UTF-8). Use --raw for the exact bytes.` The line means at least one character was replaced: a control or direction character, which GTMS does not print to a screen, or a byte that is not valid UTF-8. A `?` that the test case spec itself holds is printed as it is, so not every `?` is a replacement. `--raw` prints the exact bytes; send them to a file or another program. In Windows PowerShell 5.1, redirecting to a file re-encodes the output, so use Git Bash or `cmd` when the exact bytes matter.
- **`The spec of test case '<tc-id>' is not valid UTF-8, so --json cannot give it unchanged.`** A byte in the test case body is not valid UTF-8. `gtms show` with no flag shows where it is, as `?`. Fix the file, or use `--raw`.
- **`The path of this spec holds a control or direction character, so --path does not print it.`** A folder or file name on the way to the file holds such a character. `--path` checks the full path, so the name may be a folder above the project. `--json` gives the path from the project root, with such a character escaped. Renaming the folder or file is the cure. If a name inside the project holds a byte that is not valid UTF-8, `--path` and `--json` both refuse, and renaming is the only cure.
- **`'<folder>' is a folder: gtms show takes one test case ID.`** Give one test case ID. To list the test cases in a folder, use `gtms status <folder>`.
- **The test case spec changed while GTMS was reading it.** Between finding the file and reading it, GTMS could no longer confirm it was the same test case spec: the file was replaced, moved or edited at that moment. Run the command again.

### A result shows on your machine and not on a colleague's

A prime-path result is two things in the repository: the result file under `gtms/manual/records/`, and the execution record with its copy of the result file under `gtms/execution/`. Check that both are committed and pushed. On a fresh clone that has both, plain `gtms status` and `gtms status --run <name>` show the result with its label and its `Run by:` name.

- **The clone has the execution record and not the result file.** Plain `gtms status` shows dashes for the test case. `gtms status --run <name>` still shows the result.
- **The clone has the result file and not the execution record.** Plain `gtms status` shows the result with `[not recorded]`. `gtms status --run <name>` shows `not run` for it, or is refused when no execution record on the clone carries that run name.
- **The result is a script's.** Plain `gtms status` on a fresh clone shows the test case as not yet executed, because the local results under `.gtms/results/` are not committed. `gtms status --run <name>` shows the result.

So to read a result on any clone, use `gtms status --run <name>`: it uses only the committed execution records.

### `--framework manual` no longer shows an agent's results

This changed on purpose. In `gtms status` and `gtms map`, `--framework manual` shows the results a person recorded and those whose kind is not known. Use `--framework agent` for the results an agent recorded.

### A person's result has gone from `--framework manual`

An agent recorded a result for the same test case afterwards. The plain view holds the latest prime-path result, which is now the agent's, so the row shows dashes under `--framework manual`. Read the person's result with `gtms status <tc-id> --run <name> --framework manual`, naming the run the person recorded under.

### A script framework's filter shows dashes for a test case that has a manual result

This changed on purpose. A script framework's name, such as `--framework bats`, shows that framework's results only. A prime-path result is stored under `manual`, so it shows under `--framework manual` or `--framework agent`, or with no filter.

### The summary counts fewer results under a filter

The folder summary counts what the rows of the same command show. Under `--framework agent` it counts the agent's results only, under `--framework manual` the results a person recorded and those of unknown kind, and under a script framework's name that framework's results. Run it with no `--framework` to count everything.

### `gtms.config` is refused: a framework is called `agent`

```text
✗ gtms.config: 'agent' cannot be used as a framework name -- it is reserved to select the results an agent recorded (gtms status --framework agent). Rename this framework; see "Renaming a framework called agent" in the user guide.
```

`agent` is a reserved framework name. Rename the framework everywhere its name is stored; the list is under "Renaming a framework called `agent`" in Key terms.

### `gtms compare --framework-a agent` is refused

```text
✗ an agent's results are recorded under the framework 'manual', not 'agent'.
    Use --framework-a manual to work with an agent's results.
```

A side's framework is the stored name, and an agent's results are stored under `manual`. Pass `--framework-a manual` (or leave the flag off when the run has results in one framework only), and read the line under each pair to see who ran each side.

### `gtms compare` refuses the arguments when one side has no run name

A side given `--no-run-a` or `--no-run-b` takes no run name. With one of the two flags, give one run name, not two:

```text
$ gtms compare agent-pass-1 review-pass-1 checkout --no-run-a
Error: a no-run flag replaces one side's run name, so the command takes 1 run name and an optional folder or test case ID; received 3
```

With both flags, give no run name. The count in the message includes the folder or test case ID.

### `--run` and `--no-run` cannot be used together

```text
✗ --run and --no-run cannot be used together.
```

`--run <name>` selects the results of one run. `--no-run` selects the results recorded with no run name. They are different sets of results, so pick one.

### A script no longer finds the `Next:` line

The `Next:` hint of `gtms status`, `gtms gaps` and `gtms map` is guidance. It is printed on standard error, and only when guidance is on. A script that looked for it on standard output no longer finds it there. Do not depend on the hint: it is advice, and `gtms init --guidance-off` turns it off. If the script must see it, read standard error.

### An extra line appears in captured output since the upgrade

The script captures standard error as well as standard output, and the `Next:` hint is now on standard error. This also happens when the command is piped into a filter and both streams of the whole pipeline are captured: the pipe carries only standard output into the filter, so the hint goes round it. Send the command's standard error elsewhere (`2>/dev/null`), or turn guidance off with `gtms init --guidance-off`.

### The folder view shows a FOLDER table you did not ask for

The folder has subfolders that hold test cases. `gtms status <folder>` lists the folder's own test cases first, then one row for each direct subfolder in the FOLDER table. The rows above that table are the folder's own. For one flat list of every test case below the folder, use `-r`.

### A result shows `[not recorded]`

The result is typed into the manual result file and `gtms execute` has not recorded it. Either it was never executed, or the file was edited after it was recorded. Run `gtms execute <tc-id>` with the adapter that records it: `--adapter manual-execute` for a person's result, `--adapter agent-execute` for an agent's.

### A result shows `[recording not known]`

An execution record exists that could be this result's, and GTMS cannot confirm it. This is usually a result recorded by an older GTMS. Record the result again with `gtms execute <tc-id>` and the mark clears.

### A `[drift]` mark appeared after a test case was edited

The result was recorded against the earlier text of the test case spec. Run the test case again. If the result still stands, run `gtms prime <tc-id> --update-hash` instead: it clears the mark and keeps the result.

### The summary says results are passing, but `manual_recorded` is lower

`passing`, `failing` and `executed` in the folder summary count a result that is only typed into the file. `manual_recorded` counts only results `gtms execute` recorded. `manual_filled` says how many are typed in and not on record; run `gtms execute` on those.

### `gtms execute` says the test case was primed for another environment

The result file was primed with one `--env` and the execute was given another:

```text
✗ tc-a1b2c3d4 was primed for environment "staging", but --env "prod" was given.
```

Leave `--env` off to record the result under the environment in the file. To record it under the other one, prime the test case again with `--force --env <name>`; `--force` writes a fresh result file, so a result you typed in and have not recorded is lost.

### A folder run left test cases out: primed for a different environment

The cause is the same, for several result files. Each one is listed as `not run: primed for environment "<primed>", not "<given>"`, and the run exits non-zero. Run the test cases that were left out with no `--env`: each result is recorded under the environment it was primed for. Run the whole folder with no `--env` only when every result file in it was primed with an environment; a file primed with none would be recorded under none.

### `gtms triage --run` refuses: the run reported no result

The adapter ended without reporting a result for that run, so there is nothing to classify:

```text
$ gtms triage tc-1a2b3c4d --run crashed --value environment
✗ the latest execute for 'tc-1a2b3c4d' (framework: bats) errored and reported no result (task: task-507a2eb1); there is no outcome to classify. Have the adapter report a result -- for a command (Tier 1) adapter, declare fail-exit-codes so a failing exit is recorded as a result -- or execute 'tc-1a2b3c4d' again.
```

Execute the test case again under that run. If a command adapter exits non-zero on a failing test, declare `fail-exit-codes` on it so the failure is recorded as a result. The execution record of such a run has `result_reported: false`.

### What does `git_dirty: true` on an execution record mean?

The repository had an uncommitted change outside the folders GTMS writes into when GTMS recorded the result. So `git_commit` alone does not say exactly what was tested: a test case spec, an adapter script, `gtms.config` or any other file in the repository was changed, staged, deleted, in conflict, or newly added and not ignored.

GTMS leaves out its own working files -- `.gtms/`, and `tasks/`, `execution/`, `manual/records/` and `triage/` under your GTMS data folder -- so the task file and execution record GTMS writes for the run do not make `git_dirty` read `true`. A link record under `automation/wiring/` is not left out: it selects what runs, so an uncommitted one is a real difference, and the first run after `gtms link` or `gtms automate` reads `true` until the link record is committed.

Read `true` as "something outside GTMS's own files was uncommitted", not as proof that a test file was edited. For a script's result, `artefact_hash` says which version of the test file ran.

### Resetting to a clean dashboard

When a sequence of partial or wrong runs has left the dashboard misleading, the safest move is to clear the run history and rerun:

- `gtms reset <tc-id>` (or `gtms reset <folder>`, or `gtms reset -r` for everything) clears the local handoff history and finished execute task files for the matched test cases; wiring is untouched, so the next `gtms execute` populates a fresh view. Bare `gtms reset` only covers test cases at the root of `gtms/test/cases/`. Add `--dry-run` to preview. If any handoff under `.gtms/results/` is refused, reset leaves it in place, clears the rest, and exits non-zero; fix the refused path as described in "GTMS refuses a handoff or the results directory" above, then reset again.
- If a wiring record is wrong (wrong artefact path, wrong adapter), overwrite it with `gtms link <tc-id> --framework <name> --artefact <path> --force`, or re-run `gtms automate` with `--force`. If `gtms automate` refuses because it cannot prove the script belongs to this test case, `gtms link` is the repair -- re-running automate is not. Reach for `gtms delete <tc-id>` only when you want to remove the whole test case -- it deletes the spec, all wiring records, the manual result record, task files, and handoffs, and keeps the test script itself unless you add `--force-artefact-deletion` (preview with `--dry-run`).

### Investigate before re-running

Re-executing with the same wrong configuration produces the same wrong result. When the dashboard surprises you, read the task file, the wiring record, and the handoff result before re-running. The artefacts are on disk in plain YAML and markdown; the answer is almost always in them.

### When execute times out

A sync execute adapter that runs past its bound -- the adapter's `timeout:`, or the 30-minute default when none is set -- is cancelled. You will see:

- `status: error` on the run, with a summary attributing the timeout, in `.gtms/results/<task-id>.handoff.yaml`.
- The task file moved to `gtms/tasks/error/` (not left in `in-progress/`), so `gtms execute` can be re-run cleanly without manual cleanup.
- A non-zero exit code.

If a legitimate run needs longer than the default -- a large Playwright or BATS suite, say -- set an explicit `timeout:` on the execute adapter. If a run instead wedges well inside the window, the framework harness is usually the cause rather than GTMS: a common one is a test reporter that opens a results server and waits for a browser, which never returns (configure it to a non-blocking mode). GTMS terminates the whole descendant process tree on timeout, so such a hang is bounded rather than infinite. `reference/adapter-guide.md` covers the containment mechanics and the detached-process boundary.

### Where to go next

- For adapter contract depth (tiers, env vars, prompt templates, result-contract schemas, framework notes, deployment patterns): `reference/adapter-guide.md`.
- For the per-command help text: `gtms <command> --help`.
- For the user-facing command surface: see Visibility and Command Reference above.

## Appendix: Where To Go Next

This guide stops where the user-facing surface stops. For the rest, follow the pointers below.

### Adapter contract and depth

The full adapter contract lives in `reference/adapter-guide.md`. That document covers adapter tiers, prompt-template assembly, environment-variable contracts, result-contract YAML schemas, guide directories, framework notes, and deployment patterns. If you are building or wiring an adapter, read it next.

### Per-command help text

Each command has its own help text:

```sh
gtms <command> --help
```

Help text covers flags and arguments at the granularity Cobra prints. Where this guide and `--help` differ, this guide reflects current shipped behaviour against code.

### AI assistant integration

The companion document for AI coding agents is `reference/ai-coding-assistant-guide.md`. It is a compact cheat sheet for agents driving GTMS through the inline path (Mode 3). Deeper assistant integration is downstream work and is not documented in this guide.

### Out of scope for this guide

The following surfaces exist or are in flight but are not part of the first-release user guide:

- Demo content (`gtms init --demo`) walkthroughs. The flag exists; an end-to-end demo walkthrough is downstream work.
- Longer multi-test-case walkthroughs for Mode 1 and Mode 3. This guide shows the first path through each mode; deeper status, gaps, and triage examples are downstream work.
- Concurrent and multi-tester usage patterns, including worktree isolation. These need a separate downstream note.
- Deeper agent-integration plumbing for AI assistants. This is downstream work.
- Refresh of `reference/ai-coding-assistant-guide.md` so its terminology follows this guide's Mode 3 vocabulary.
- A separate glossary chapter or a "what changed since the old guide" chapter. Vocabulary lives in the Key terms section (see the Overview); the mode-led structure carries the rest of the change.

When in doubt, inspect the on-disk artefacts and use `gtms <command> --help` for flag-level detail.
