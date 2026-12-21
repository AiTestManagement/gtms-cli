---
name: gtms-compare
description: Build a self-contained HTML page that shows two sets of GTMS results side by side for the same test cases, each pair labelled by how the two results compare, with the manual evidence behind each result and who ran each side. Use when the user asks to compare two runs (two agents or testers on the same test cases, last night against tonight) or two frameworks under one run, optionally measuring one set against the other taken as the reference. It reads what GTMS recorded and records nothing.
---

# gtms-compare

> This is a GTMS starter skill. If you are reading it under `gtms/skills/`,
> it is the uninstalled template -- copy this folder into your agent's skills
> directory to use it. The skill needs no changes to work; a project may edit
> its copy to fit its own conventions.

A **set** of results is one framework under one run. This skill puts two sets
side by side, test case by test case, labels how each pair compares, shows the
evidence behind the results that stand out and who ran each side, and writes one
HTML page a person can read and pass on. It reads only what `gtms compare` has
lined up from the committed execution records. It never executes or re-executes
anything and it writes no GTMS record.

## What you ask the person for

- **The two runs.** The person gives the run for each side. The first run the
  person names is side A and the second is side B. The two sets may share a run
  (two frameworks, one run) or share nothing. Two sides that are the same run
  under the same framework are refused -- there is nothing to compare -- and so
  are two sides that both have no run name, unless their frameworks differ.
- **A framework for a side, only when that side's run has results in more than
  one framework.** You will know this only when `gtms compare` refuses and lists
  the frameworks (see "When compare refuses" below); then ask which to use. When
  both sides are the same run, both `--framework-a` and `--framework-b` are
  needed, so that the two sets can be told apart. An agent's results are recorded
  under the framework `manual`, so a page comparing an agent's run with a
  person's shows `manual` on both sides, and only `run_kind` tells them apart.
- **The reference side, if there is one.** A reference side is the set the
  other side is measured against -- one set taken as the truth (a human's run
  against an agent's, the actual results against an earlier prediction). The
  reference side is always named by the person. Never work it out from a
  framework name or a run name. If the person wants one side measured against
  the other and has not said which side is the reference, ask. A plain request
  to compare two sides, with no reference named, is a comparison with no
  reference side -- including a person's run against an agent's. A reference side
  exists only when the person asks for one.
- **An optional target**: one folder or one test case ID to limit the
  comparison to. The default is the whole project.

## Step 1: read GTMS, once

Make one successful GTMS read:

```sh
gtms compare <run-a> <run-b> [target] --all --json
```

- Pass `--framework-a <framework>` when the person named a framework for side A,
  and `--framework-b <framework>` when they named one for side B. When both sides
  are the same run, pass both.
- Pass `--no-run-a` when side A is the results recorded with no run name, and
  `--no-run-b` when side B is. A side given its no-run flag takes no run name, so
  leave that run name out of the arguments (with one no-run flag give one run
  name, with both give none). The results with no run name are not a run. In the
  `--json` that side's `run` is `null`.
- `--all` is required: by default `gtms compare` leaves out the pairs that are
  the same, so a fail on both sides (a `same` pair) would be missing. `--json`
  is required so you read the object, not the table.
- Pass the optional folder or test case ID as the target.

Take every pair from the output and **leave out the `in_neither` pairs** (the
test cases with no result on either side). They are not shown on the page and
are not counted on it. Use nothing else from GTMS. Run no
command that writes a result or a note: not `gtms execute`, `gtms prime`,
`gtms triage` or `gtms reset`.

This is the only GTMS read the skill makes. If GTMS refuses the read because a
run has results in more than one framework, ask which framework to use and read
again with the framework flag for that side -- that is one successful read, after
a refusal. The evidence needs no second read: a single `--all --json` read
carries it. The file and folder checks of the save step (Step 7) are not GTMS
reads.

A successful read is one JSON object: `a` and `b` (each side's run and
framework), `counts`, and `pairs`. After a successful read, take the framework
and run of each side from `a` and `b`, and take the rows from `pairs`. `counts`
holds GTMS's own tallies (`compared`, `same`, `differ`, `only_in_a`,
`only_in_b`, `in_neither`); the page's label totals (Step 3) are your own count
of the labels, not these.

## Step 2: label each pair

Each pair carries `test_case_id`, `title`, `result_a`, `result_b` and
`compare`. Results are shown in GTMS's own words: `pass`, `fail`, `skipped`,
`error`. A side with no result is `null`.

Each pair also carries, for each side that has a result: `run_kind_a` /
`run_kind_b` (`person`, `agent`, `script` or `import`), `executed_by_a` /
`executed_by_b` (the name GTMS recorded) and `last_run_adapter_a` /
`last_run_adapter_b` (the adapter that recorded the result; not shown on the
page), used in Step 5; and `evidence_a` / `evidence_b`, the manual evidence used
in Step 6. A key that has no value is left out, except `evidence_a` and
`evidence_b`, which are always present and may be `null`.

**With no reference side**, use the value in each pair's `compare` field. In the
`--json` output that field holds `same`, `differ`, `only_in_a` or `only_in_b`
(the `in_neither` pairs were already dropped in Step 1). Show them on the page as
`same`, `differ`, `only in A` and `only in B`: the underscored forms are the raw
JSON values, the spaced forms are the page labels.

**With a reference side**, the other side is the measured side. Try these three
rows first, in this order, so a pair gets exactly one label:

1. **no result on one side** -> only in A, or only in B;
2. **`error` on either side** -> error;
3. **`skipped` on either side** -> skipped.

Only if none of those applies, label the pair by the reference side and the
measured side, in plain words:

| Reference side | Measured side | Label |
|---|---|---|
| fail | fail | both fail |
| fail | pass | reference fail, measured pass |
| pass | fail | reference pass, measured fail |
| pass | pass | both pass |

Either side may be the reference: read this table by which side the person named
as the reference and which is the measured side, not by A and B.

An `error` is never treated as a fail: GTMS records an error when the test could
not be run, so a pair with an `error` is labelled error (above), never "both
fail". An "unsure" outcome is recorded as `skipped` for the beta, so it is
counted under skipped.

## Step 3: total the labels

Total each label. The pairs labelled only in A, only in B, error or skipped are
counted apart. Report the totals only: give no rate, ratio or percentage, and no
score for any single test.

List every total, including a total of zero, in this order. With no reference
side: same, differ, only in A, only in B. With a reference side: both pass;
both fail; reference fail, measured pass; reference pass, measured fail; error;
skipped; only in A; only in B.

## Step 4: write one self-contained page

Write one HTML file that loads nothing from outside itself: no remote script,
style or image. Its heading names each side (framework and run), what was
compared (the folder or test case given as the target, or "the whole project"
when none was given), which side is the reference if there is one, and when the
page was made. Below the heading show the label totals. Then one table row per
pair, in the order GTMS gave them, showing the test case ID, its title, each
side's result with who ran it beneath (Step 5), and the label, with the rows
that are not "same" or "both pass" made to stand out.

- The time the page was made is shown in UTC, to the second, as
  `2026-12-12T14:03:27Z`. That time is the moment you build the page, not the
  GTMS read; the save-step checks (Step 7) may run before you build it.
- When there is no reference side, the heading says so: `Reference side: none`.
- A side with no result shows `no result` in its result cell.
- A side whose run has no name is shown as `(no run)` in the heading, the way
  `gtms compare` shows it.
- The target is shown in the heading exactly as the person gave it (for example
  `auth\sso`), escaped.
- When every pair is `in_neither` -- no test case has a result on either side --
  still write the page: the heading, every total at zero, and one line saying no
  test case has a result on either side. There is no result table then -- the one
  line takes its place, so no table header is shown.

The page carries no summary and no triage note. It shows each pair's result and
who ran each side (Step 5), and -- on the rows that stand out -- the manual
evidence behind each result (Step 6).

Every value you put into the page -- titles, run and framework names, the
target, results, each recorded name, and every evidence field (`path`,
`skip_reason`, each `defect`, and each step's `step`, `name`, `status` and
`notes`) -- must be escaped so that text is never read as HTML. A test case
title or a note containing `<` or `&` must show as that text, not change the
page. A note that spans several lines keeps its line breaks on the page.

## Step 5: show who ran each side

On each row, show who ran each side beneath that side's result, in the same
cell. For each side that has a result, show the kind of run and the name GTMS
recorded:

- the kind of run from `run_kind_a` / `run_kind_b` (`person`, `agent`, `script`
  or `import`);
- the recorded name from `executed_by_a` / `executed_by_b`, when present.

A side whose `run_kind_a` / `run_kind_b` or `executed_by_a` / `executed_by_b`
key is absent shows nothing for it -- do not invent a value. Show the name from
`executed_by_a` / `executed_by_b`, never the `executed_by` inside an evidence
object: the two can differ, and showing both for one result would mislead.

## Step 6: show the evidence on the rows that stand out

Show evidence for every row the skill makes stand out, and for no other row.
Decide which rows stand out by the page label, not by the raw `compare` value.

- With no reference side, the rows that stand out are those labelled differ,
  only in A and only in B. The rows labelled same show no evidence.
- With a reference side, they are every row except both pass: both fail;
  reference fail, measured pass; reference pass, measured fail; error; skipped;
  only in A; only in B. The rows labelled both pass show no evidence.

Put the evidence in one full-width table row placed straight after the row it
belongs to. That row holds one `<details>` element for each side, closed when
the page opens, each with a short summary line naming the side. With every one
closed the table still reads normally. Add no script: the page stays one
self-contained file.

For each side of a row that shows evidence, read `evidence_a` or `evidence_b`:

- the side has no result (its result is `null`): show `No result`;
- the side has a result but its evidence is `null`: show `No evidence kept`;
- the evidence is an object with steps: show its `path`, its `skip_reason` when
  present, its `defect` entries when present, and every step with its `step`,
  `name`, `status`, and its `notes` and `defect` when present. When the `steps`
  list is empty, show the other fields and `No steps recorded`.

A `defect` -- a step's or the evidence object's top-level one -- is a list; show
each entry. The top-level `defect` may be absent.

Never render an evidence object that carries an `error`. A kept copy that cannot
be read makes `gtms compare` exit non-zero, and the rule in "When compare
refuses" stops the skill before any page is written, so you never reach this
step with an `error` evidence object.

## Step 7: save the page

Find the GTMS folder the way you would for any GTMS repository task. Look in the
direct child folders of the project root for an ordinary `.gtms-root` file. There
must be exactly one; the GTMS folder is the folder holding it. Do not assume it
is called `gtms`, because a project can rename it. When the marker is missing, is
a link, or there is more than one, stop and write nothing. The folder holding the
marker must itself be a real folder inside the project: if that direct-child
folder is a symbolic link or a junction, or does not resolve to a folder inside
the project root, stop and write nothing -- otherwise a linked GTMS folder could
send the page outside the project.

Check each of these items without following a link -- the `.gtms-root` marker,
the GTMS folder, the `compare` folder, and the file to be written:

- On Windows, stop and write nothing if the item is a reparse point of any kind
  (a symbolic link or a junction), and stop if an existing file at the save name
  has more than one hard link.
- On Linux and macOS, stop and write nothing if the item is a symbolic link, and
  stop if an existing file at the save name has a link count above one.

On Windows a short (8.3) path and its long form name the same folder; resolve to
the long form before you check that the destination is inside the project.

Save the page in a `compare` folder inside that GTMS folder (by default
`gtms/compare/`). The page must end up inside the GTMS folder's own `compare`
folder, never somewhere a link points to: if the `compare` folder already exists
and is a symbolic link or a junction, stop and write nothing -- do not follow it.
Create the `compare` folder when it is missing. Name the file from the two
frameworks and the two runs only:

`gtms-compare-<framework-a>-<run-a>-vs-<framework-b>-<run-b>.html`

Use only characters that are safe in a file name: replace each character that is
not a letter, digit, hyphen, dot or underscore with a hyphen. A side with no run
name uses `no-run` in its place in the name. A run actually named `no-run` would give the
same file name; the rule for a taken name below covers that. The target is never
part of the file name: a folder path can hold characters a file name cannot, and
two different folders can be written the same way once those are replaced, so the
heading, not the path, says what was compared. When the name built this way would
be longer than 120 characters, use `gtms-compare.html` instead.

If a file already exists at the save name and is a symbolic link, a hard link or
anything other than an ordinary file, stop and write nothing: do not offer to
replace it, because the write would follow the link out of the `compare` folder.
Otherwise, never replace an existing ordinary file without the person's say-so:
when the name is already taken, either ask before replacing it, or save under the
same name with `-2`, `-3` and so on before `.html` -- the lowest free number from
2 upward -- whichever the person chooses. Never put any part of the target into a
path, and never create a folder under `compare` for it. The person can name
another place to save to. Whether the pages are committed or ignored is the
project's choice, as with `gtms/triage/`.

## When compare refuses

If `gtms compare` exits non-zero, or its output is not the JSON object you
expected, stop, show the person GTMS's message and write no page. This covers a
kept evidence copy that cannot be read: `gtms compare` names the file on stderr
and exits non-zero, so you stop and write no page, and never render that
evidence. It may still print the whole JSON object to stdout; ignore it. Once
the person has repaired or removed the named copy, read again. When the refusal
is that a run has results in more than one framework,
show the frameworks it lists and ask which to use, then read again, adding
`--framework-a` for side A or `--framework-b` for side B.

## What this skill never does

- It gives no score for any single test.
- It never offers or instructs to execute the tests that differ.
- It writes no GTMS record and changes no test case.

## Report

Tell the person where the page was saved, the two sets it compares, what was
compared (the target or the whole project), and the label totals. If you stopped
-- a non-zero compare, unexpected output, a run with more than one framework, a
missing, linked or ambiguous `.gtms-root`, or a linked `compare` folder or
save-name file -- say so and what you need to proceed.
