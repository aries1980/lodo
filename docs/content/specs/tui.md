---
title: "TUI"
weight: 110
---


> Status: **draft (v0.1).** Definitions live in [`glossary.md`](./glossary.md).

Bare `lodo` opens an interactive terminal UI over the same resolved Tasks the
CLI commands use. The TUI is an interface for intent, beside any task backend
(Logseq, Keep, or SQLite): a Task
list, a raw-block viewer, and a validated editor. A save writes the block into
the backend ([ADR 0017](../ADRs/0017-tui-edits-logseq-blocks-on-explicit-save.md)).
It does not plan, and it does not touch the calendar or the store.

## Entry

| Invocation | Behaviour |
| --- | --- |
| `lodo` with zero args on an interactive terminal (stdin and stdout are TTYs) | TUI |
| `lodo --help`, any subcommand, `lodo --json`, or zero args without a TTY | existing CLI path (help or the subcommand); the TUI never starts |

`--config` still selects the config file. `--json` never launches the TUI:
machine-readable output stays pipeable.

## Terminal text

Backend-supplied values — Task text, page and graph names, picker labels,
source errors, issues, and generated hint metadata — have control characters
escaped visibly (`\n`, `\r`, `\t`, `\x1b`, `\u009b`, …) before styling or width
measurement, so they cannot inject terminal sequences or extra rows. Only
authored multiline block bodies keep real line breaks. Pasted filter and page
names are constrained to one line, and `# lodo-tui:` hint metadata built from
a destination or Time Map name stays on its hint line and cannot add draft
properties. Escaping affects display only: authored Markdown, Unicode, stored
block values, and JSON payloads are unchanged. Backend errors shown in the
status line never include tokens, cookies, response bodies or endpoint URLs.

## List

The TUI lists resolved Tasks in a table: Task text, page, graph, duration,
Time Maps, priority, deadline. Page names are the canonical resolved page
names. Columns adapt to the terminal width: Task takes the slack and cells
truncate with an ellipsis. Graph appears only when multiple task sources are
loaded; narrow terminals drop Deadline, Pri, Time Maps, and Graph in that order,
always keeping Task, Page, and Duration. Empty lists show an empty state that
offers the next valid action: `n: new task` when a writable task source is
configured, `i: N issues` when loaded graph issues exist (excluded tasks), and
no unavailable actions; a filter with no matches offers `Esc: clear filter`.
The selected row stays visible in concrete themes via reverse video.

The rows are the `forecast`/`check` Task set in outline order by default; graph
issues are counted, not listed inline (see `lodo check`). Containers are marked
`[container]` in the Task cell and in the Task view header and properties. The
list header shows
the title, the filtered count when a filter is active, the active query (`/…`),
the sort label, and the issue shortcut (`i N issues`) when issues exist.
`i` opens the read-only Issues screen even when zero Tasks are listed (see
below). Segments are measured with `lipgloss.Width`; the issue shortcut and
active query are reserved before spacing or padding the header, narrow
terminals use compact labels (`2/18`, `by pri`), and secondary metadata is
dropped before the query is hidden. The title and active keys are emphasised
while sort labels and counts are dim; durations are right-aligned; horizontal
cell padding is reduced before the Task column shrinks below its readable
minimum (and at very narrow widths Task keeps the remaining cells rather than
being crowded out by metadata columns); and the table header's bottom border
is the only rule. Concrete themes remain plain text with reverse video for the
selected row.

All screens budget their height from the header, status, metadata and footer
rows they actually render, giving the remaining rows to scrollable content. The
compact Task summary is always one row; variable inherited properties live in
the expanded view. At 20x6 the list still shows a selectable row, the Task view
keeps its back action and the picker keeps its selected option; when a screen
cannot fit its required rows it shows a bounded resize prompt instead of
overflowing. Terminal cell widths are measured with `lipgloss.Width` and
truncation splits whole graphemes, so wide and combining characters never break
cells or leave partial clusters.

Keys: `enter` opens the view, `e` edits the full block, `c` completes the
selected Task after confirmation, `d` deletes it after confirmation, `n` adds
a new Task, `r` reloads from the backends, `/` starts an incremental
case-insensitive filter over Task text, page, and graph (`enter` applies it and
keeps the applied query visible in the header; `esc` clears it; the header
shows `x of y`), `s` cycles sort modes (`outline`, `deadline`, `priority`,
`duration`, `page`) with a stable outline tie-break and keeps the cursor on the
same Task ID, `?` toggles a help overlay listing keys for the current state,
and `q` quits. While filtering, the footer switches to `enter: apply`,
`esc: clear`, and `ctrl+u: reset`; other list actions return after `enter`.
Filter and sort compose; hidden Tasks are
not actionable, so `enter`, `e`, `c`, `d`, and `n` act on the visible selection.

Footer hints and contextual help are derived from the same available actions
for each state. Common reversible actions come first (`enter` view, `n` new,
`/` filter, `e` edit, `s` sort, `r` reload), followed by secondary and
destructive actions; all available actions remain in `?`. Hints are
width-aware: rendered segments are measured with `lipgloss.Width` and shortened
or omitted rather than overflowing the terminal. Transient success feedback
(such as `saved.`, `reloaded.`, or the new-task destination confirmation)
clears on the next navigation or action; error and conflict statuses remain
visible until resolved or dismissed.

## Issues (`i`)

`i` opens a scrollable list of every issue already loaded from the graph, even
with zero Tasks or zero issues. Opening, filtering, scrolling and opening a
detail view perform no backend reads or writes, no reload, no calendar or store
I/O, and never change a block. The list header shows the issue count (`N
issues`, or `x of y` while filtered), the active query, the counts of excluded
blocks and warnings, and the selected issue's source and page when space
allows. The selected row is marked `>` so it stays visible in concrete themes.

Each issue shows its title, category, stable kind, source, page and a short
explanation. Excluded blocks (`todo-missing-duration`, `missing-block-id`,
`dependency-cycle`, `unknown-dependency`, and a `bad-property-value` that
leaves a block unscheduled) are labelled `[excluded]`; warnings (including
`unknown-property`, `unknown-time-map`, Time Maps page problems and advisory
property issues) are labelled `[warning]`.

Keys: `up/down/j/k`, `pgup/pgdn`, `home/end/g/G` move the selection and keep
it visible; `enter` opens a scrollable detail view with title, source, page,
kind, category, context, full explanation and guidance; `esc` returns from
detail to the Issues list with its selection, filter and scroll position
intact, and `esc`/`q` returns from the Issues list to the Task list with the
Task selection, filter, sort and scroll position unchanged. `/` starts an
incremental case-insensitive filter over issue title, source, page, kind,
category and explanation, independently of the Task filter (`enter` applies it
and keeps `/query` in the header; `esc` clears it; `ctrl+u` resets it; while
filtering the footer shows `enter: apply`, `esc: clear`, `ctrl+u: reset`). No
issues shows `No graph issues.`; a filter with no matches shows `No issues
match the current filter.` and offers clearing the filter. The Issues list and
detail view handle long backend text with the same escaping, width
measurement, wrapping and height budget as other screens.

Every issue carries an internal source/page/block target from resolution
(including canonical Time Map revalidation); this target is never serialized
to CLI JSON and is never inferred from block IDs or references mentioned in
issue prose. The Issues list and detail view offer `e` only when that target
unambiguously identifies a block in a writable task source and the block is
either a resolved Task or a `TODO`/`DOING` block (for example a durationless
TODO). `e` opens that referring block through the same guarded `$EDITOR`
validation and stale-write path as Task edits; a dependency issue opens the
block that owns the referencing `depends::`, never the referenced ID. Pressing
`e` on an issue without an eligible target does nothing and the key is absent
from hints and help. Page-level issues, missing-block-ID issues and Time Maps
issues carry guidance only.

An explicit save from the Issues screen reloads, refreshes the issue and Task
counts, and stays on the Issues list with the nearest issue selected (the same
issue when it remains, otherwise the nearest index in the current filter).
Cancelling, a validation failure, or returning from a conflict restores the
previous Issues list or detail view; browsing, opening, filtering and guidance
still perform zero backend reads or writes, and no Issues action plans or
touches the calendar or store.

## Reload (`r`)

`r` reloads from the list and view states (and retries from a post-save reload
failure), reusing the backend reload path. Reloading shows progress; each
configured source is refreshed once before its pages are read, so cached
adapters such as Keep Personal pick up external edits without syncing once per
page. A successful manual reload keeps the cursor on the same Task ID when
present. A manual reload
failure keeps the current data and selection visible and reports the error in
the status line. A failed post-save reload keeps the reload-failed screen so edits
cannot proceed against stale data. After a partial or uncertain save, `r`
retries the reload only and never repeats the write; the recovery screen
remains available with its repair or inspection guidance.

## New (`n`)

`n` (available from the list and view states) creates one top-level Task in a
chosen backend that supports appending task blocks (`logseq`, `logseq-db`,
`sqlite`, `keep-personal`). Sources with other backends (`keep-workspace` or
unknown ids) are not writable and are excluded; if none are writable the current
screen stays open with a status message.

The flow remembers the last source/page used in the session and preselects it,
but prefers the source and page of the selected Task when that source is
writable; in the list this comes from the visible cursor row, and in the open
Task view from the open Task. Pickers still appear with the cursor on the
preselected row. A breadcrumb (`New task -> <source> / <page>`) is shown on
new-task picker, validation, time-map fix, and save-failure screens whenever
the destination is known.

1. If more than one writable task source is configured, a picker lists them in
   source order; a single writable source is selected automatically.
2. A searchable picker lists that source's task lists/pages, excluding the
   `Time Maps` page. Typing filters existing pages case-insensitively (paste
   works), preferring an exact match over substring matches; the breadcrumb,
   the exact-match message and `enter` all use the same highlighted filtered
   entry. `/` enters an explicit literal-input mode for reserved characters:
   while active, printable keys including `q`, `j`, `k`, `g`, `G`, `?`, space
   and `/` are typed into the filter, arrow/home/end/pgup/pgdn still navigate,
   and `esc` exits literal mode and clears the filter. Outside literal mode
   the picker keeps its navigation keys (`?` opens help; with an empty query
   `q` quits and `j/k/g/G` move). Pasting while help is open is ignored in
   every state and never changes the picker. When the query matches no
   existing page and the backend supports page creation (`logseq`,
   `logseq-db`, `sqlite`), it offers
   `+ create page "<query>"` as the first row; choosing an existing match
   selects that page, and an existing name typed in another case/whitespace is
   shown as `exists — Enter to use it` rather than an error. An empty query
   cannot create a page, and the Time Maps page is rejected with live feedback.
   `keep-personal` only offers existing list notes because `CreatePage` there
   creates a text note; backends without page creation never show the create
   row.
3. The full block opens in the same `$VISUAL`/`$EDITOR` flow with a `TODO` +
   `duration::` template (or `tui.new_task_template` from the config when set)
   and `# lodo-tui:` hint lines: the destination
   (`# lodo-tui: new task in <source> / <page>`), a short property guide
   naming the supported fields and their concrete syntax
   (`duration:: 30m`, `time-map:: <slug>`, `priority:: A|B|C`,
   `deadline:: YYYY-MM-DD`, `order:: sequential|parallel`,
   `depends:: ((<block-uuid>))`, `plan-start:: YYYY-MM-DD`,
   `plan-end:: YYYY-MM-DD`, `scheduled:: <2026-10-20 Tue 09:00>`), and the
   graph's resolved Time Map slugs. The guide omits fields the destination
   backend does not support, such as `depends::` and `order::` for Keep.
   Indented `# lodo-tui:` hint lines are stripped on return and never saved;
   the editor session still passes through the same validation gate before
   any write. Destination and Time Map metadata in the hint is escaped to one
   line, so a name containing line breaks or control characters cannot add
   draft properties.
4. The new block is validated before any write with the same in-graph overlay
   and `resolve` rerun as an edit: it must remain a `TODO`/`DOING` Task with
   a non-empty Task title (new-task path only; existing graph tasks keep
   resolver semantics) and a positive `duration::`, and issues naming it
   (`bad-property-value`, `todo-missing-duration`, `unknown-time-map`,
   `unknown-dependency`, `dependency-cycle`, …) block the save.
   `unknown-property` stays advisory. The new-page name must be non-empty, not
   the Time Maps page, and unique case-insensitively within the source; the
   picker is the first line of defense and `ValidateNew` stays the second.
   When the target page already has a Task with the same text (trimmed,
   case-insensitive), a non-blocking warning requires explicit confirmation
   (`y: save anyway`) before saving. From a failed new-task validation or
   duplicate-confirmation screen, `d` proposes another destination source/page
   while preserving the drafted content. Selecting a source alone does not
   write; only an explicit page choice (`Enter: use and save`) commits the new
   destination and re-validates against it. Backtracking with `esc`, an empty
   page list, or a destination lookup error restores the draft, original
   warning/issue screen and confirmed source/page, and never submits a save.
5. Saving calls `CreatePage` when the list is new, then `AppendBlock` on the
   selected source, reloads, and selects the new Task when the active list
   filter shows it, showing feedback naming the Task and destination (e.g.
   `Added "Write report" to Work / Inbox`). If the active filter hides the new
   Task, the cursor stays on a visible row, but the feedback still names the
   added Task, keeps its identity separate from the cursor, and offers
   `Esc: clear filter`; clearing the filter reveals and selects the added Task.
   New-page creation is retried idempotently if the page already exists. If
   `CreatePage` succeeded but `AppendBlock` failed, the failure names the
   created page and `s`/`ctrl+s` retries the save against the existing page.
   Save failures distinguish a definite pre-write failure from a partial or
   uncertain write. A known partial write (such as Logseq DB appending the
   block and then failing to sync its Status property) shows
   `Task created; status not synced`, reloads, and never retries the append.
   When the backend assigned a block ID and supports the outstanding step,
   `s`/`ctrl+s` offers only a guarded repair of that step by ID; a missing ID,
   unsupported repair, or failed reload offers no append retry. An uncertain
   outcome (such as a lost response) preserves the draft and offers `r` to
   reload and inspect current Tasks before any new append; `esc` discards the
   draft. Errors name the actual source. Nothing is written until the editor
   save passes validation; `esc` discards.

## View (`enter`)

`enter` shows the selected block's full raw `Content` in a scrollable
viewport with syntax highlighting layered on, never transformed: `**bold**`,
`` `code` ``, `[[links]]`, `((uuid))` block refs and `key:: value` property
lines stay verbatim, only colorized. A header shows the Task title (marked
`[container]` for containers), canonical page, and graph; the viewport rewraps
and re-renders on terminal resize and keeps its scroll position where possible.
A one-line sticky summary shows duration, Time Maps, priority and deadline
without letting variable inherited fields consume the viewport. `Tab` toggles a
scrollable expanded properties view with the full resolved properties:
duration, Time Maps, priority, reference deadline, plan bounds (`plan-start`,
`plan-end`), pin (`scheduled`), dependencies (`depends`), order, container and
parent, plus inherited values with their source and source id. Containers show
`container: yes`. Reload/save status is shown here too. Keys: `tab` toggles
block content and expanded properties, `e` edits, `c` completes the Task, `d`
deletes it after confirmation, `n` starts a new Task, `r` reloads, `?` shows
help, `q`/`esc` returns to the list. Viewing is read-only: no calendar, store,
or backend I/O.

## Edit (`e`)

`e` edits the full block in `$VISUAL` / `$EDITOR` (fallback `vi`):

1. The full block `Content` is written to a temp file with `# lodo-tui:`
   hint lines, which are stripped on return and never saved.
2. The TUI suspends, the editor runs, and the edited file is read back.
3. The edit is validated (see below) before any backend write.
4. Before writing, the TUI refreshes the affected source once, then fetches
   the live block from its backend and compares it with the block loaded when
   the TUI last loaded data. The comparison covers the raw content, the
   relevant marker, native properties and the target identity (source, page,
   parent path and block UUID), so a checkbox-only Keep change, a Logseq DB
   Status/property change or a moved block is a conflict even when the text is
   identical. If any of them changed remotely, or the block vanished, the save
   is blocked and a scrollable conflict
   view describes the situation. When the target still exists, `o` overwrites
   with the drafted content, but it first rechecks the version shown in the
   conflict; if the block moved, vanished or changed again, the draft is kept
   and the conflict is refreshed instead of writing. When the target is
   missing, overwrite is unavailable in keys, footer and help. `r` reloads and
   discards the draft, `e` re-edits, `esc` discards. If the remote block is
   unchanged, the edit saves through the backend (Logseq `update_block`, Keep
   note update, SQLite task block `UpdateBlock` transaction) and the list
   re-resolves with the cursor kept on the same Task. SQLite conditional
   updates are atomic (`UPDATE ... WHERE id = ? AND content = ?` in a
   transaction); adapters without a backend-side atomic precondition retain a
   residual race where a second writer can change the block between the
   recheck and the write (last write wins). Keep writes stage their node
   changes until the sync API acknowledges them and resync after an uncertain
   failure.
5. A blocked edit stays in the TUI with the issues listed and the first
   actionable validation error repeated above the draft, so a long draft
   cannot hide it. `e` re-edits, `t` fixes `time-map::` from a dropdown of
   resolved slugs when a `unknown-time-map` issue is present (`(default)`
   clears the line), `esc` discards. The stale-write guard also runs before
   time-map fix saves and edit retries; new-task creation has no existing
   block to compare.

## Complete (`c`)

`c` asks for confirmation (`y` completes, `esc`/`n` cancels), then marks the
selected Task `DONE` on the backend and reloads; the completed Task drops out
of the Task list because `DONE` blocks are not scheduled. The block's full
content is preserved except for the leading marker (or a `DONE ` prefix is
added when the backend carries the marker out of band, as Keep checkboxes do).
Completing a container whose block tree has pending `TODO`/`DOING` descendants
warns in the confirmation and conflict views before applying and names the
descendants that `DONE` suppression will hide; subtrees already under `DONE`
or `CANCELLED` are not counted.
The stale-write guard compares the loaded and live block versions (content,
marker, native properties and target identity) first; if any changed or the
block disappeared, completion is blocked by the conflict view (`o` completes
anyway using the latest reviewed remote content, `r` reloads and cancels the
action, `esc` aborts). The conflict draft and overwrite always apply `DONE` to
that reviewed remote content, preserving external edits and unrelated text; if
the remote changes again before `o`, the pending completion is kept and the
conflict refreshes with the new content instead of writing or rolling it back.
The overwrite option is hidden in keys, footer and help when the block is gone
or already `DONE`/`CANCELLED`. SQLite applies the write conditionally inside a
transaction; other adapters recheck then write and keep the residual
last-write-wins race described under Edit. Success shows
`Completed "<title>".`; a backend failure keeps the Task visible and reports it
in the status line. It never touches the calendar or the store.

## Delete (`d`)

`d` shows a confirmation naming the source, page and title, and the affected
block tree before `y` deletes it. Descendants are counted and listed as Tasks
or notes. Adapters whose read tree flattens or omits descendants that
`DeleteBlock` still removes (Keep Personal nested checklist items) report the
complete descendant scope through `DeleteDescendantReporter`; when that
information is unavailable the confirmation explicitly warns that the impact
is unknown instead of implying zero. Newly broken `depends::` references are
predicted by resolving the source graph before and after removing the target
subtree and are shown only when that comparison proves a new
`unknown-dependency`.

Before deleting, the TUI rechecks the target version and the entire affected
subtree, including adapter-reported descendants. If the target or any
descendant was added, removed, edited, moved or changed natively between the
prompt and confirmation, deletion is blocked by the conflict view, which
shows the changed subtree (`o` deletes anyway only after rechecking the
reviewed subtree and refreshing the conflict if it changed again, `r` reloads
and cancels the action, `esc` aborts; the overwrite option is hidden in keys,
footer and help when the block is gone). SQLite applies the target delete
conditionally inside a transaction; adapters without an atomic precondition
keep the residual last-write-wins race described under Edit, including
subtree changes made between the recheck and the delete. Success shows
`Deleted "<title>".`; failure keeps the Task visible with the error in the
status line. Deleting a block can leave other blocks' `depends::` references
dangling or orphan its calendar binding, exactly as deleting it in the
backend application would; the next `check` reports those.

## Validation gate

Validation overlays the edited `Content` onto an in-memory copy of its graph
and reruns `resolve` — the same logic `check` uses. The save is blocked on
any issue referencing that Task or block, except `unknown-property` (left
alone by design). Demoting a Task (removing `duration::`, unmarking
`TODO`/`DOING`) does not validate in `$EDITOR`: v0.1 edits keep the block a
Task; completing it is the explicit `c` action. An explicit positive
`duration::` remains required, and malformed or non-positive values still
block the save.

Validation and backend reads share the same parsing rules: property lines use
the backend parser (first occurrence wins, keys normalized), and raw-text
task markers must appear on the first content line — a marker placed after a
property line or blank line is read as ordinary text and does not validate.
Duplicate known scheduling property lines (`duration::`, `time-map::`,
`priority::`, `deadline::`, `plan-start::`, `plan-end::`, `scheduled::`,
`depends::`, `order::`, compared case- and camelCase-insensitively) are
ambiguous and block validation before any write; duplicate unknown custom
properties stay advisory and are left in place.

Existing blocks keep native metadata where the backend owns it. On Keep an
unchecked checklist item's native marker is `TODO` even when its text has no
`TODO` prefix, so a markerless unchecked item validates and reloads as a
`TODO` Task; text edits that would change the native checkbox marker (writing
`DONE`, `CANCELLED`, or unsupported `DOING`) are blocked with an explanation
before writing. On Logseq DB graphs, native `Status` and block properties
are preserved: editing the title keeps the native `TODO`/`DOING` marker and
native `duration::` etc. when the text omits them, content property lines may
add properties that are not already native, and a content line that tries to
change an existing native property to a different value is refused with an
explanation instead of silently keeping the old value. Unknown custom
properties remain advisory whether they come from content or native
properties.

`time-map::` slugs must resolve against the graph's Time Maps; `duration::`,
`priority::`, `order::`, `depends::`, `deadline::`, `plan-start::`,
`plan-end::`, and `scheduled::` parse with the same rules as
[`tasks.md`](./tasks.md). Unknown `time-map::` offers the dropdown fix
without forcing a re-edit.

## Help (`?`)

`?` toggles a scrollable help overlay listing every action available in the
current state (list, issues list and detail, view, pickers, confirmation screens, and
validation/editor/save/conflict failure screens, including partial-save repair
and uncertain-save reload/inspection screens), derived from the same action set
as the footer hints. Footer and help do not advertise actions that are
unavailable in the current state (for example selection actions on an empty or
unmatched list, or `q`/`?` inside picker literal-input mode). On short
terminals `up/down/j/k`, `pgup/pgdn`, and
`home/end/g/G` scroll the overlay; `?`, `esc`, or any other key dismisses it
(or `ctrl+c` to quit). Conflict and help views are clipped to the terminal
height and wrap to its width.

Confirmations name the action verb, source and consequences, and wrap long Task
titles and destination metadata across lines (using terminal cell widths and
whole graphemes) instead of hiding them behind an ellipsis. If a confirmation
cannot show its target and consequences within the terminal height (for
example at 20x6), it shows a bounded resize prompt, keeps `esc`/`n` cancellation
available and refuses `y` until the terminal is resized enough to review the
full confirmation. Failure and destructive confirmation views reserve the
error colour; ordinary list rows, titles, counts, and sort labels stay quiet.

## What the TUI never does

- No planning, no Schedule, no suggestions.
- No calendar reads or writes; no store reads or writes.
- No Time Maps bootstrap prompt: a missing Time Maps page is reported like
  `check` reports it. Creating the page stays in `check`/`forecast`/`schedule`.
- No multi-line `time-map::` editing in the dropdown: the fix replaces the
  line with one slug (or clears it).
