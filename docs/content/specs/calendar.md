---
title: "Calendar Integration"
weight: 70
---


> Status: **draft (v0.1).**

Google Workspace Calendar only in v0.1. Outlook and iCloud are out of scope. There is
exactly **one** write Calendar (the one named by `calendar.id`), plus any number of
read-only shared calendars (named by `calendar.read_calendars`) that contribute busy
time; Time Maps are not calendars.

## Auth

- **Loopback OAuth** as the user, one-time, via `lodo auth google`. The refresh token is
  written to `credentials.json` (`0600`), never into the graph.
- Scope: `https://www.googleapis.com/auth/calendar.events` (read and write events)
  plus `https://www.googleapis.com/auth/calendar.calendars.readonly` (resolve
  calendar aliases). `lodo auth google --keep-scope` opts in to also request the
  official Keep scope for the experimental `keep-workspace` backend; it is not
  requested by default.
- The write calendar is `calendar.id` from `config.yaml` (default `primary`).
- Shared calendars listed in `calendar.read_calendars` are busy-time input only.
  Lodo never writes to them, even if the Google share grants write access. Each
  share must be accepted and grant at least reader access; free/busy-only shares
  are not yet supported.
- A machine with no browser finishes the same grant elsewhere:
  `lodo auth google --no-launch-browser` prints the authorization URL to complete on any
  device, and the redirect address Google then shows — or the code inside it — is pasted
  back on one line to exchange. The loopback `redirect_uri`, PKCE verifier and exchange
  are the same, so a tunnelled redirect completes the flow unchanged. Google's login is
  one system for personal and Workspace accounts; the account approved with is the one
  Lodo reads.

### Creating the OAuth client (one-time setup)

`lodo auth google` needs an OAuth client you own — Google has no shared Lodo
client. Create a **Desktop app** client in your own Cloud project:

1. Create a project — [Create a Google Cloud project](https://developers.google.com/workspace/guides/create-project).
2. Enable the Calendar API in it — [Enable Google Workspace APIs](https://developers.google.com/workspace/guides/enable-apis).
3. Configure the consent screen — [Configure the OAuth consent screen](https://developers.google.com/workspace/guides/configure-oauth-consent):
   user type **External**, add your personal Gmail as a test user, and add the
   `calendar.events` scope. The unverified-app warning at grant time is normal
   for a personal client.
4. Create the client — [Create access credentials](https://developers.google.com/workspace/guides/create-credentials)
   (section *Desktop app*). Its redirect URI is `http://127.0.0.1/`.
5. Paste the pair into the credentials file beside the Logseq token if present:

   ```json
   {"google": {"client_id": "…", "client_secret": "…"}}
   ```

6. Run `lodo auth google` and approve with the account whose calendar Lodo
   should use; `calendar.id` then names the one calendar inside it.

## Identifying a Managed Event

Ownership is recorded on the event itself, so it survives Lodo losing its local state:

- Every Managed Event carries **`extendedProperties.private`**:
  `lodo=true`, `task=<Logseq block UUID>`, `block=<index>`,
  `lodo-span=<start>:<end>` (the span Lodo last wrote, as Unix nanoseconds,
  recorded so a crash between the calendar write and the store commit is
  recognised as Lodo's own write rather than a user move; absent on events
  written before the marker existed), and `graph=<slug>` in multi-graph mode
  (absent for single-graph events written before graphs).
- Every Managed Event is inserted with a **client-supplied deterministic `id`**
  (base32hex, derived from the Task's block UUID and block index), so re-inserting is
  idempotent and cannot duplicate.
- The **title is the Task's own text**, unmarked — the block looks natural in Google.
- **No title markers, no separate calendar.**

The ownership test is therefore: *an event is Managed iff it carries `lodo=true`.*
Everything else on the write calendar, and everything on a read calendar, is an
**External Event**: busy time, never moved.

### Task identity

A Task is identified across runs by its **Logseq block UUID**, not its title
([ADR 0020](../ADRs/0020-task-identity-is-the-block-uuid.md)). Renaming a
Task does not orphan its Blocks or its calendar events. Block UUIDs must be unique
across every configured graph: Lodo refuses to run when two graphs (for example a
cloned graph) report the same Task UUID, because event ids and local keys use that UUID
alone.

## Event shape

```json
{
  "id": "lodo<base32hex>",
  "summary": "Write deep report",
  "start": { "dateTime": "2026-10-20T09:00:00+01:00", "timeZone": "Europe/London" },
  "end":   { "dateTime": "2026-10-20T11:00:00+01:00", "timeZone": "Europe/London" },
  "extendedProperties": {
    "private": {
      "lodo": "true", "task": "<logseq-block-uuid>", "block": "0",
      "lodo-span": "<start-unixnano>:<end-unixnano>"
    }
  },
  "reminders": { "useDefault": true }
}
```

Times use `scheduling.timezone`. Reminders use the calendar's defaults.

## Busy time

Lodo reads the write calendar and every read calendar within the Scheduling window
and unions their busy time to compute availability. The same rules apply on every
calendar; only Managed-event detection is write-calendar-only:

```mermaid
flowchart TD
    W["Events in window:<br/>write calendar + each read calendar"] --> WM{"On write calendar<br/>with lodo=true?"}
    WM -->|Yes| IGN["Not busy: Managed Event<br/>reconcile separately"]
    WM -->|No| F{"Cancelled, declined by user,<br/>or transparent?"}
    F -->|Yes| FREE["Free: ignore"]
    F -->|No| R{"Recurring?"}
    R -->|Yes| EXP["Expand instances<br/>each instance evaluated alone"]
    R -->|No| AD{"All-day event on a read calendar?"}
    AD -->|Ignored by flag| SKIP["Free by config<br/>silent, still counted in audit total"]
    AD -->|Ignored by phrase| SKIP
    AD -->|No| BUSY["Busy: blocks every overlapped slot"]
    EXP --> AD
```

How shared calendars affect the Schedule: they only ever *remove* hours at the
`Subtract busy time` step in [`scheduling.md`](./scheduling.md). A shared event can
force fragmentation, push a Task into a later tier (yellow/red), or turn a fit into a
shortfall — it can never create hours, move a Pin, or reorder Tasks.

- **Busy** = any event that is not Managed (write calendar only), not `cancelled`,
  not declined by the user, and whose `transparency` is not `transparent`.
- **All-day** events count as busy on every calendar, unless read-calendar config
  says otherwise. `calendar.ignore_read_all_day: true` drops every all-day event on
  a read calendar. `calendar.ignore_read_all_day_matching` drops only all-day
  read-calendar events whose summary contains one of the phrases
  (case-insensitive); timed events are never matched, and the list is unused when
  the flag is true. The write calendar is unchanged: mark a birthday free there, or
  leave it busy. A configured skip is silent and the event still counts in the
  audit total.
- Recurring events contribute their expanded instances.
- A `lodo=true` event found on a read calendar is ordinary busy time: never adopted
  into SQLite, never moved. `lodo check` warns about it, since it signals a manual
  copy or a calendar loop.

### Unreadable shares

```mermaid
flowchart TD
    R["Read calendars concurrently<br/>(bounded; audit stays in config order)"] --> OK{"Readable?"}
    OK -->|Yes| LQ{"Carries lodo=true?"}
    LQ -->|Yes| WARN["Ordinary busy time<br/>check warns: manual copy or loop<br/>never adopted, never moved"]
    LQ -->|No| USE["Union into busy mask"]
    OK -->|403| S403["Warn naming calendar - revoked, never accepted, or free-busy-only<br/>note free-busy-only unsupported<br/>skip, continue with rest"]
    OK -->|404| S404["Warn naming calendar - removed<br/>skip, continue with rest"]
    OK -->|Auth or network failure| FAIL["Fail the run"]
    S403 --> PART["Placement continues on partial mask<br/>may double-book unreadable calendar"]
    S404 --> PART
    PART --> SRC["Print busy sources: line<br/>so partial mask stays visible"]
    USE --> SRC
```

A read calendar that answers 403 (revoked, never accepted, or free/busy-only share)
or 404 (removed calendar) is skipped with a warning, and the run continues with the
calendars that did read. The warning names the calendar; for 403 it also notes that
free/busy-only shares are not yet supported. Auth and network failures still fail the
run. Every `forecast`, `schedule`, and `refresh` prints which calendars were read
(`busy sources:`) so a placement made with a partial mask stays visible.

Read calendars are fetched concurrently, with at most four calls in flight (see
[ADR 0024](../ADRs/0024-bounded-concurrent-reads.md)). The `busy sources:` rows,
warnings, and the busy union are assembled in config order after the reads, so a slow
or failed calendar never reorders the report.

Auth expiry fails fast and names the calendar: HTTP 401 on any calendar, and
`invalid_grant` from Google's token endpoint (revoked, expired, or otherwise dead
refresh token), fail the run with `write calendar "<id>"` or `read calendar "<id>"`
and the fix — run `lodo auth google` again to re-authorize. Unlike 403/404, a 401 on
a read calendar never warns-and-continues.

## Write-calendar identity binding

Each SQLite state file binds to the **canonical resolved calendar ID** of the
configured write calendar (fetched via `GET /calendars/{id}`, so an alias like
`primary` resolves to the underlying calendar ID).

- An empty store binds automatically on the first calendar-backed run.
- If the resolved calendar does not match the bound identity, or if a non-empty
  legacy store has no bound identity yet, `check`, `refresh`, `explain`, and
  `schedule` stop **before** reconciliation or any calendar write.
- Use `lodo state show`, `lodo state verify`, and `lodo state bind` to inspect,
  verify, and bind state files, or pass `--state <path>` for a separate
  calendar.

## Reconciliation on `refresh`

```mermaid
flowchart TD
    E["Calendar event with lodo=true<br/>on the write calendar"] --> M{"SQLite row exists?"}
    M -->|No| ADOPT["Adopt into SQLite<br/>crash between calendar write and store is safe"]
    M -->|Yes| CH{"Time or span changed?"}
    CH -->|Unchanged| KEEP["Projection intact: nothing"]
    CH -->|Moved| PIN["Becomes Pinned Block<br/>works around user time + span"]
    CH -->|Missing after id check| STAND["Block stood down<br/>not recreated until Task inputs change"]

    E2["Event without lodo=true<br/>any calendar"] --> BUSY2["External Event: busy time<br/>never moved"]
```

Every `schedule` reconciles first. A move, a delete, and an ended event are user
intent ([ADR 0019](../ADRs/0019-calendar-edits-are-user-intent.md)). The rules:

| Observed | Meaning | Lodo's response |
| --- | --- | --- |
| Managed event, time unchanged | projection intact | nothing |
| Managed event, time changed | user moved it | becomes a **Pinned Block**; Lodo works around it |
| Managed event missing | user deleted it | that **Block** becomes **stood down**; not recreated until its Task's inputs change. Surviving Blocks stay projected |
| `lodo=true` event with no SQLite row | Lodo's state was lost | adopted into SQLite |
| Event without `lodo=true` | an External Event | busy time; never moved |

List is bounded to the Scheduling window, so absence alone is not proof of a
deletion. For a binding outside that list, Lodo fetches the event by id: a future
event that still exists is kept where the user put it and becomes a Pinned Block
(even beyond the window), while a genuinely missing event stands its Block down.
An event that has already ended is expired — its past Block stands down rather
than being recreated.

Stood-down is **per-Block**: deleting a Managed Event stands down only that Block,
not the whole Task. The Task's remaining Blocks stay projected and future runs may place
the missing hours elsewhere once the Task's inputs change. A moved
event becomes a Pinned Block and stays pinned at the user-chosen time and span — through unrelated changes to the Task's
own inputs, adopting the Task's current title — until its event is deleted. Both are treated as intent: Lodo does not
silently recreate work the user removed. `lodo check` lists stood-down Blocks so they stay
visible. Whether a Task's inputs have changed is judged against Lodo's snapshot of its
resolved inputs — direct and inherited properties, plus its text — taken on the run that
recorded the disposition.

### Shared-calendar conflicts on `refresh`

```mermaid
sequenceDiagram
    participant U as User in Google Calendar
    participant F as lodo refresh
    participant S as lodo schedule
    participant W as Write calendar
    participant R as Read calendars
    U->>W: move / delete a Managed Event
    U->>R: add shared busy time overlapping a Block
    F->>W: list Managed + External events
    F->>R: list shared busy time
    F->>F: fold moves and deletes into SQLite (Pinned, stood-down), warn on overlap
    Note over F: refresh changes nothing else - no moves, no stand-downs for overlaps
    S->>W: reconcile first (same as above)
    S->>R: re-read shared busy time
    S->>S: recompute around new mask - overlapped Block moves, shortfall reported
```

`refresh` reads the write calendar and all read calendars. A Managed Block that now
overlaps shared busy time is reported as a warning naming the Block. `refresh`
changes nothing in response: no moves, no stand-downs. Re-placement happens only in
`schedule`.

Adoption is also what makes `schedule` writing the calendar **before** the store safe:
a crash after an insert leaves a `lodo=true` event with no local row, which the next run
adopts. A crash after a patch leaves the old binding, but the event carries Lodo's
`lodo-span` marker for the span it just wrote, so reconciliation updates the binding
instead of inventing a user move. See
[ADR 0007](../ADRs/0007-write-the-calendar-before-the-store.md).

`schedule` applies its batch in delete, patch, insert phases. Each phase runs up to four
writes concurrently; later phases wait for earlier ones, so a delete always completes
before an insert of the same deterministic id. Patches and deletes are conditional
(`If-Match` with the observed event's ETag): HTTP `412 Precondition Failed`,
`404`/`410` on patch (never silently recreating a concurrently deleted event), or
a `409` insert collision with a live future Managed event triggers a fresh calendar
read and re-reconciliation before retrying (up to 3 attempts). A `409` on a
non-managed event is always refused. A failure stops the remaining phases and
the store is not committed; a later run reconciles whatever landed (see
[ADR 0025](../ADRs/0025-calendar-writes-fan-out-by-phase.md)).

Shortfall suggestions are in v0.1. They are advice, and Lodo does not apply them
([scheduling](./scheduling.md#infeasibility),
[report, do not repair](../ADRs/#report-do-not-repair)).

## Deferred

Auto-Defer; writing completion back; free/busy-only calendar shares;
per-event reminders; Outlook and iCloud.
