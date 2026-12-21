---
title: "The TUI edits Logseq blocks on explicit save"
weight: 170
---

> Status: **accepted.**

Bare `lodo` on an interactive terminal opens a TUI that edits the user's Tasks.
Intent can be authored there, as well as in Logseq. Saving from `$EDITOR` writes
the full Logseq block back through `logseq.Editor.update_block`, after a per-Task
validation gate. The graph holds that block afterwards, and a later `schedule`
reads it from there. The store holds the Schedule, not a second copy of the Task.
This is Lodo's second graph write, beside the Time Maps bootstrap
([ADR 0015](./0015-bootstrap-missing-time-maps-on-confirmation.md)), and it is the
write that may edit a Task.

The gate is the decision: the edited block is overlaid onto an in-memory copy of
its graph and rerun through `resolve` before any write. Any issue naming that
Task or block — `bad-property-value`, `todo-missing-duration`,
`unknown-time-map`, `unknown-dependency`, `dependency-cycle` — blocks the save.
`unknown-property` stays advisory. A whole-graph clean is not required, so
unrelated graph problems never trap an edit.

Saving the temp file with no validation was rejected. It would break the duration
gate ([ADR 0004](./0004-duration-is-the-gate.md)) and show up later as `check`
failures. Validating only the edited text in isolation was rejected. It misses
`time-map::`, `priority`, and `plan` inherited from parents and the page,
cross-block `depends::`, and container rules. An in-TUI form as the primary
editor was rejected. It is more code, a worse editor than `$EDITOR`, and it still
needs the same gate. A TUI that plans, or that reads the calendar and the store,
was rejected. Authoring a Task belongs here. Computing the Schedule stays with
`forecast` and `schedule`.

The TUI re-resolves after every save and keeps the cursor on the edited Task.
Demoting a Task out of schedulability is not a valid TUI edit in v0.1. The TUI
does not plan and does not touch the calendar or the store. Creating a missing
Time Maps page stays on `check`, `forecast`, and `schedule`. New Tasks use the
same validation gate and backend seam: `n` selects a source and task list,
overlays the new top-level block for validation, and writes it with
`AppendBlock` (creating a missing page first where the backend supports it) only
after the explicit editor save. Logseq remains a second writer, so a block
edited in Logseq while the TUI is open is overwritten by the TUI save. Last
write wins, as it does between two Logseq windows.

## Addendum: stale-write confirmation

Last-write-wins now requires explicit confirmation for TUI edits and time-map
fix saves. Before writing an edited block, the TUI fetches the live block from
its backend (after refreshing the source) and compares its raw content, marker,
native properties and target identity with the version loaded when the TUI
last loaded data. If any of them changed, or the block disappeared, the save
is blocked; the user must explicitly choose to overwrite with the drafted
content, reload and discard the draft, or re-edit. The overwrite action is
unavailable when the target is missing and rechecks the version shown in the
conflict before writing; if the target moved, vanished or changed again, the
draft is kept and the conflict refreshes. Unchanged remote content saves
directly with no extra confirmation, and new-task creation is unaffected
because it has no existing block to compare. SQLite applies updates and
deletes conditionally in a transaction; adapters without an atomic
precondition retain a residual last-write-wins race between the recheck and
the write.

## Addendum: completing and deleting Tasks

The TUI can also complete and delete a Task directly. `c` marks the block
`DONE` through `UpdateBlock` (or the backend's equivalent, such as checking a
Keep item) so it leaves the schedulable set; `d` asks for explicit confirmation
and removes the block with its descendants through `DeleteBlock`. Both actions
run the same stale-write guard as an edit before writing, reload after success,
and keep the Task visible with an error when the write fails. They are explicit
user actions, like the editor save, and still never touch the calendar or the
store. Completion supersedes the v0.1 edit rule that `$EDITOR` saves cannot
demote a Task: `$EDITOR` still refuses to demote, while `c` is the deliberate
completion path. Completing a container warns about pending `TODO`/`DOING`
descendants that become hidden once the block is `DONE`. On a conflict, the
completion draft and overwrite recompute `DONE` over the latest reviewed remote
content, preserving external edits and unrelated text; a second concurrent
change refreshes the conflict without writing.

Deleting a block shows the source, page, title and the affected descendant
tree, counting Tasks and notes, before confirmation. Adapters whose read tree
omits descendants that their delete still removes (Keep Personal nested
checklist items) report that scope to the TUI, or the confirmation explicitly
warns that the impact is unknown and never implies zero. Newly broken
`depends::` references are shown only when a before/after resolver comparison
proves them. Confirmation rechecks the target version and the entire affected
subtree; any change in the prompt-to-confirm window blocks deletion with the
conflict view, and an override rechecks the reviewed subtree before writing.
