---
name: gtms-tests-prime
description: Stamp and fill a one-time test result record through the GTMS prime pipeline, then have gtms execute record it formally. Use when you or the user exercise the feature directly and the outcome needs to be on the dashboard without writing an automation script. Works one test case or a whole folder, under a named run.
---

# gtms-tests-prime

> This is a GTMS starter skill. If you are reading it under `gtms/skills/`,
> it is the uninstalled template -- copy this folder into your agent's skills
> directory and adapt the copy before use.

The prime pipeline separates three roles. `gtms prime` stamps a result
record with an empty `result:` field -- it does NOT record anything. You (or
the user) exercise the feature and fill the record. `gtms execute` then
validates the filled record and formally records the result in the
pipeline. No script, no wiring record. Prime and automate are siblings, not
stages -- a test case can be primed now and automated later.

## Before you start

- Run `gtms agent` and read the operating reference, especially the prime
  path under Workflow Sequences.

## The run name is required

Every result you record must carry a run name, and the same name goes on
`gtms prime` and on `gtms execute`. A result recorded under a run can be read
from another machine with `gtms status --run <name>`; a result with no run is
seen only on the machine that recorded it.

- Whoever starts you gives you the one run name to use. Use that exact name on
  every command, unchanged.
- If you were given no run name, stop and ask for one before you prime
  anything. Do not invent a name: several agents may be working under one
  shared run, and a made-up name would split them.

## Record the run under your own name

`gtms execute` decides who ran the test from, in order: the `--executed-by`
flag, then the `GTMS_EXECUTED_BY` environment variable, then the checkout's
git `user.name`. Never let it fall through to the git `user.name` -- that puts
a person's name on a result an agent observed.

- If `GTMS_EXECUTED_BY` is already set in your environment, pass no name.
  Whoever started you has already said what to record:

  ```sh
  gtms execute <tc-id> --adapter agent-execute --run <name>
  ```

- Otherwise pass `--executed-by` with the name you know yourself by -- your
  model or agent name. The name is free text and may hold spaces, so quote it:

  ```sh
  gtms execute <tc-id> --adapter agent-execute --run <name> --executed-by "<name>"
  ```

Never make up a version or a model you are not sure of. If you do not know your
model, give the name you do know.

## Recording an environment (`--env`)

If the result belongs to a particular environment (`staging`, `prod`, and so
on), pass `--env <name>` on `gtms prime`. GTMS writes it into the result file's
contract block, carries it to the committed execution record when you execute,
and `gtms status <tc-id>` then shows it. If you also pass `--env` on
`gtms execute`, it must match the environment the test case was primed with; a
different value is refused. The environment is committed to a file, so it must
not hold a secret. It is optional -- leave it off when it does not apply.

## Arguments

- **tc-id**: the `tc-XXXXXXXX` ID of a test case spec that already exists
  (run the `gtms-tests-create` skill first if not).
- A folder of test cases is handled the same way, one test case at a time --
  see "Working through a folder" below.

## Steps (one test case)

1. Stamp the result template:

   ```sh
   gtms prime <tc-id> --adapter agent-prime --run <name>
   ```

   This writes `gtms/manual/records/<tc-id>--manual.result.yaml` with an
   empty `result:` field and records the run on it. Nothing is recorded in
   the pipeline yet. If a result file already exists for the test case, this
   is refused: see "Carrying on with a folder that was started" below for what
   to do in each case.
2. Exercise the feature by following the spec's steps with your own tools.
   Actually perform the steps -- never record a result you did not observe.
3. Edit the stamped result file in place. Change the `result:` line to
   `pass`, `fail`, or `skip`, and add the steps you took and your notes in the
   fields the template offers. Leave every other line in the file as it is --
   do not rewrite the file from scratch, or you will drop lines GTMS wrote for
   itself (hashes, identifiers, the run). Do not touch the GTMS-managed fields.
4. Record it formally in the pipeline, under the same run name:

   ```sh
   gtms execute <tc-id> --adapter agent-execute --run <name>
   ```

   This is the recording step: execute validates the filled record and the
   result lands on the dashboard. Add `--executed-by "<name>"` here when
   `GTMS_EXECUTED_BY` is not set, as described above.

   A result is recorded only by `gtms execute`. Until you run it, the result you
   typed into the file is in the `filled` state: `gtms status` shows it as
   `Manual testing (filled in, not recorded)` and marks the row `[not recorded]`,
   and `gtms status --json` carries `manual_result_state: "filled"` on the `manual`
   entry. After execute it reads `recorded`. Do not report a test as done while its
   result is still `filled` -- that means GTMS has not recorded it.

   When the result you recorded is `fail`, `gtms execute` exits with code 1.
   The result is still recorded, so do not run it again: check it with
   `gtms status <tc-id> --run <name>`. A `pass` or a `skip` exits with 0.

5. Verify that the result was recorded under the run:

   ```sh
   gtms status <tc-id> --run <name>
   ```

## Working through a folder

Do each test case of the folder in turn -- prime, exercise, fill, execute --
all under the one shared run name. List the folder's test cases first (for
example with `gtms status <folder>`), then work through them one by one with
the steps above.

### Carrying on with a folder that was started

A folder is many primes and executes, and you may stop part way, so before you
start and whenever you carry on, find out where each test case stands. Take two
looks, because neither is enough alone.

First, the results already recorded under the run:

```sh
gtms status <folder> --run <name>
```

It lists every test case of the folder. A test case whose row shows a result
under the run is done -- leave it alone. A row that shows `not run`, or no
result, is not done yet. When nothing has been
recorded under the run yet, this command does not print a table: it is refused
with `no result is recorded under run "<name>".` For a run that is only
starting, that refusal is the expected answer, not a reason to stop. It means
no test case is done yet; carry on.

Then, for each of the other test cases, read its result file under
`gtms/manual/records/`: its `run:` line and its `result:` line. There are four
cases:

| The result file | What it means | What you do |
|---|---|---|
| Carries this run, `result:` empty | Primed for this run, not finished | Fill it in and execute. Do not prime again |
| Carries this run, `result:` filled in | Filled in, execute did not happen or did not save | Check the file is complete, then execute. Do not prime again |
| There is no file | Nothing yet | Prime for this run (no `--force`) |
| Carries another run, or none | Earlier work | Prime for this run with `--force` |

The `run:` line is GTMS's. It is the last line of the `GTMS contract (do not edit)`
block, directly after `framework:`. Fill the file in place and leave that block alone,
the `run:` line and all. If you rewrite the file and drop the line, `gtms execute` with no
`--run` refuses rather than record under no run (it names the run); passing the same
`--run` on execute records it under the run even then.

The two prime forms:

```sh
gtms prime <tc-id> --adapter agent-prime --run <name>
gtms prime <tc-id> --adapter agent-prime --run <name> --force
```

Use the first when there is no result file, and the second over a file from
another run or none.

Without `--force`, `gtms prime` refuses to replace a result file that already
exists. `--force` replaces the file: a result that was already recorded keeps
its copy beside its execution record, so nothing recorded is lost, but a result
that was typed into the file and never recorded is lost. Say in your report
which test cases you primed over with `--force`.

Each test case has one agent. Two agents given the same test case can both see
it as not started and both start it; nothing stops that. Whoever starts several
agents gives each its own test cases -- a folder each, say. You share the run
name, not the test cases. If a person and an agent both record a result for the
same test case under the same run name, only the later one is shown in every
view.

## Notes

- Re-priming the same test case needs `--force` and stamps a fresh, empty
  form -- the previous content is discarded.
- If only the spec changed and the recorded result is still valid, run
  `gtms prime <tc-id> --update-hash` instead: it refreshes the hash, keeps
  the result, and needs no re-execute. The read views mark a recorded result
  whose test case spec has changed since it was recorded, and `--update-hash`
  clears that mark.

## Keeping an installed copy current

This skill improves over time. GTMS refreshes the template under
`gtms/skills/` when you run `gtms init --force`, but it cannot reach a copy you
installed into your agent's own skills folder. After a refresh, copy the
updated template into that folder again so your installed copy stays current.

## Report

Summarise: the run name, the test cases you handled, the observed behaviour,
the recorded result and the recorded name for each, which test cases (if any)
you primed over with `--force`, and anything ambiguous in a spec that the user
should confirm before trusting the outcome.

## Stop here

This skill ends at the recorded result. A `fail` result goes to the user
with the observations as evidence -- do not start fixing the application
from this skill.
