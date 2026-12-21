---
name: gtms-compare
description: Build a self-contained HTML page that shows two sets of GTMS results side by side for the same test cases, with each pair labelled by how the two results compare. Use when the user asks to compare two runs (two agents or testers on the same test cases, last night against tonight) or two frameworks under one run, optionally measuring one set against the other taken as the reference. The page shows results only; it reads what GTMS recorded and records nothing.
---

# gtms-compare

> This is a GTMS starter skill. If you are reading it under `gtms/skills/`,
> it is the uninstalled template -- copy this folder into your agent's skills
> directory and adapt the copy before use.

A **set** of results is one framework under one run. This skill puts two sets
side by side, test case by test case, labels how each pair compares, and writes
one HTML page a person can read and pass on. It reads only what `gtms compare`
has lined up from the committed execution records. It never executes or
re-executes anything and it writes no GTMS record.

## What you ask the person for

- **The two runs.** The person gives the run for each side. The two sets may
  share a run (two frameworks, one run) or share nothing.
- **A framework for a side, only when that side's run has results in more than
  one framework.** You will know this only when `gtms compare` refuses and lists
  the frameworks (see "When compare refuses" below); then ask which to use.
- **The reference side, if there is one.** A reference side is the set the
  other side is measured against -- one set taken as the truth (a human's run
  against an agent's, the actual results against an earlier prediction). The
  reference side is always named by the person. Never work it out from a
  framework name or a run name. If the person wants one side measured against
  the other and has not said which side is the reference, ask.
- **An optional target**: one folder or one test case ID to limit the
  comparison to. The default is the whole project.

## Step 1: read GTMS, once

Run exactly one GTMS read, and read nothing else:

```sh
gtms compare <run-a> <run-b> [target] --all --json
```

- Pass `--framework-a <framework>` when the person named a framework for side A,
  and `--framework-b <framework>` when they named one for side B.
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
test cases with no result on either side). Use nothing else from GTMS. Run no
command that writes a result or a note: not `gtms execute`, `gtms prime`,
`gtms triage` or `gtms reset`.

## Step 2: label each pair

Each pair carries `test_case_id`, `title`, `result_a`, `result_b` and
`compare`. Results are shown in GTMS's own words: `pass`, `fail`, `skipped`,
`error`. A side with no result is `null`.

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

An `error` is never treated as a fail: GTMS records an error when the test could
not be run, so a pair with an `error` is labelled error (above), never "both
fail". An "unsure" outcome is recorded as `skipped` for the beta, so it is
counted under skipped.

## Step 3: total the labels

Total each label. The pairs labelled only in A, only in B, error or skipped are
counted apart. Report the totals only: give no rate, ratio or percentage, and no
score for any single test.

## Step 4: write one self-contained page

Write one HTML file that loads nothing from outside itself: no remote script,
style or image. Its heading names each side (framework and run), what was
compared (the folder or test case given as the target, or "the whole project"
when none was given), which side is the reference if there is one, and when the
page was made. Below the heading show the label totals. Then one table row per
pair, in the order GTMS gave them, showing the test case ID, its title, each
side's result and the label, with the rows that are not "same" or "both pass"
made to stand out.

The page shows results only. Do not put a summary, a result's evidence (its
steps and notes) or a triage note on it.

Every value you put into the page -- titles, run and framework names, the
target, results -- must be escaped so that text is never read as HTML. A test
case title containing `<` or `&` must show as that text, not change the page.

## Step 5: save the page

Find the GTMS folder the way you would for any GTMS repository task. Look in the
direct child folders of the project root for an ordinary `.gtms-root` file. There
must be exactly one; the GTMS folder is the folder holding it. Do not assume it
is called `gtms`, because a project can rename it. When the marker is missing, is
a link, or there is more than one, stop and write nothing. The folder holding the
marker must itself be a real folder inside the project: if that direct-child
folder is a symbolic link or a junction, or does not resolve to a folder inside
the project root, stop and write nothing -- otherwise a linked GTMS folder could
send the page outside the project.

Save the page in a `compare` folder inside that GTMS folder (by default
`gtms/compare/`). The page must end up inside the GTMS folder's own `compare`
folder, never somewhere a link points to: if the `compare` folder already exists
and is a symbolic link or a junction, stop and write nothing -- do not follow it.
Create the `compare` folder when it is missing. Name the file from the two
frameworks and the two runs only:

`gtms-compare-<framework-a>-<run-a>-vs-<framework-b>-<run-b>.html`

Use only characters that are safe in a file name. The target is never part of
the file name: a folder path can hold characters a file name cannot, and two
different folders can be written the same way once those are replaced, so the
heading, not the path, says what was compared. When the name built this way would
be longer than 120 characters, use `gtms-compare.html` instead.

If a file already exists at the save name and is a symbolic link, a hard link or
anything other than an ordinary file, stop and write nothing: do not offer to
replace it, because the write would follow the link out of the `compare` folder.
Otherwise, never replace an existing ordinary file without the person's say-so:
when the name is already taken, either ask before replacing it, or save under the
same name with `-2`, `-3` and so on before `.html`, whichever the person chooses.
Never put any part of the target into a path, and never create a folder under
`compare` for it. The person can name another place to save to. Whether the pages
are committed or ignored is the project's choice, as with `gtms/triage/`.

## When compare refuses

If `gtms compare` exits non-zero, or its output is not the JSON object you
expected, stop, show the person GTMS's message and write no page. When the
refusal is that a run has results in more than one framework, show the
frameworks it lists and ask which to use, then run the read again with
`--framework-a` or `--framework-b`.

## What this skill never does

- It gives no score for any single test.
- It never offers or instructs to execute the tests that differ.
- It writes no GTMS record and changes no test case.

## Report

Tell the person where the page was saved, the two sets it compares, what was
compared (the target or the whole project), and the label totals. If you stopped
-- a non-zero compare, unexpected output, a run with more than one framework, or
a missing, linked or ambiguous `.gtms-root` -- say so and what you need to
proceed.
