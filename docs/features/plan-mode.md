# Plan mode

Plan mode is read-only research that ends with a reviewed plan file. The model
can inspect the code and ask questions, but it cannot change the working tree.
The plan is a session-local artifact, not inline tool output.

## Contract

While plan mode is on:

- The working tree and the system are read-only. Writing tools are denied and
  state-changing shell commands fail the read-only classifier. Read-only tools
  stay available, including `Skill`: loading a skill reads instruction text.
- The only writable location is the session's plans directory. The canonical
  plan is `<plans dir>/<slug>-plan.md`, also readable and writable as
  `plan://<slug>`; `plan.md` is the default alias. A plan file is never deleted
  or renamed.
- The model writes the plan with `Write` or `Edit`, then calls
  `SubmitPlan` with the slug. The slug must match the file name. There is no
  inline plan: a submission without a plan file fails.
- Approval is never requested in prose or through `AskUserQuestion`. Those are
  for settling preferences with two to four exclusive options.
- The plan is an execution spec: Context, Approach, Critical files,
  Verification, Final acceptance, and Assumptions. Another engineer must be
  able to execute it top to bottom without making a design decision.
- A plan-mode turn ends by calling `AskUserQuestion` or `SubmitPlan`. A turn
  that ends without either is nudged back, at most three times per user turn.

## File layout

Plan files live outside the working tree under the session directory:

```text
<session dir>/plans/
  ship-it-plan.md
  plan.md          # default alias
```

Slugs are lowercase letters, numbers, hyphens, and underscores; a trailing
`.md` is stripped. A forked session gets its own plans directory.

## Review

`SubmitPlan` reads the plan file and shows it above the review. The review
offers five answers:

1. **Approve and execute** — start fresh: clear the conversation and build from
   the plan alone.
2. **Approve and compact context** — summarize the planning conversation, then
   build.
3. **Approve and keep context** — carry out the plan here, reusing the research.
   Withheld when the context window is over 95% full.
4. **Other** — refine the plan with required free-text feedback; plan mode stays
   on.
5. **Save plan** — write the plan to its autosave path; the review stays open.

Every approval leaves plan mode and returns to the mode planning began from. The
approved plan is re-emitted as a reminder, so compaction and resume keep it
without a prompt rebuild. The reminder also names the durable copy, so the
model can re-read the file if the inline copy is lost. Context pruning never
drops a read of a plan file.

## Commands

| Command | Behavior |
|---------|----------|
| `san --plan "task"` | Start in plan, planning the task |
| `/plan <task>` | Enter plan mode and start planning the task |
| `/plan` | Toggle plan mode |
| `/plan off` | Leave plan mode |
| `/plan save [path]` | Write the recorded plan to `notes/active/<slug>.md` or an explicit path |
| `/plan-review` | Reopen the newest plan file for review |

Shift+Tab also cycles into plan mode. A `-p` run has no review channel, so
`SubmitPlan` reports the plan in its reply instead. ACP clients see a `plan`
mode while it is enabled; approval happens through `SubmitPlan`.

## Settings

| Key | Default | Behavior |
|-----|---------|----------|
| `planEnabled` | `true` | Offer the plan contract, review, and `SubmitPlan` |
| `planDefaultOnStartup` | `false` | Enter plan mode when a new session starts |
| `planAutosave` | `false` | Copy an approved plan to a durable file |
| `planAutosaveDir` | empty | Autosave directory; empty means `<cwd>/.san/plans` |

`/settings` exposes the three toggles under Optimization. `planAutosaveDir`
stays file-only. With `planEnabled: false`, `--plan` and
`planDefaultOnStartup` are ignored and the read-only permission mode remains a
plain mode with no plan contract or review.

Autosave writes `<TITLE>_PLAN.md` without overwriting an earlier plan: it tries
`<TITLE>-<n>_PLAN.md` and falls back to a timestamped name after 1000
candidates.
