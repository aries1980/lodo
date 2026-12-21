---
title: "Keep personal accounts use the mobile sync transport"
weight: 261
---

> Status: **accepted.**

`keep-personal` speaks Google Keep's private mobile sync protocol, the same
one gkeepapi uses, rather than the official Workspace REST API. The official
API rejects personal `@gmail.com` accounts and exposes no list-item ids,
labels or note updates, so it cannot carry Lodo's checklist-item-per-task
mapping. The mobile protocol can, including writes.

## Authentication

- The user signs in to `accounts.google.com/EmbeddedSetup` in a browser and
  copies the short-lived `oauth_token` cookie.
- `lodo auth keep` exchanges that cookie for a long-lived **master token**
  through `android.clients.google.com/auth`, then stores the master token
  and account email per source in `credentials.json` (0600).
- Every run exchanges the master token for a short-lived Keep OAuth token
  (service `oauth2:https://www.googleapis.com/auth/memento
  https://www.googleapis.com/auth/reminders`, app
  `com.google.android.keep`). A 401 refreshes it once and retries.
- A master token is account-wide and must be treated like a password.
  Revocation is on the Google account permissions page; the fix is to run
  `lodo auth keep` again.
- Auth and sync are bound to Google's production origins unless a custom
  endpoint origin is explicitly trusted outside the supplied config, in
  `credentials.json` (`keep.trusted_origins`) or the equivalent
  `LODO_KEEP_TRUSTED_ORIGINS` environment variable. Effective overrides from
  the config file and environment are validated alike; remote custom
  endpoints require HTTPS and plain HTTP stays on loopback for local tests.
- Redirects are same-origin only: cross-origin redirects and HTTPS-to-HTTP
  downgrades fail before any credential is sent to the redirected target.

## Sync and identifiers

- One `POST /notes/v1/changes` call with no target version performs a full
  sync; `toVersion` and `truncated` drive incremental pages. The client
  keeps the node graph for the lifetime of one CLI run.
- A note node keeps its Keep-issued id. A list item uses its Keep node id.
  The block UUID is `{noteID}#{itemID}`, so it survives runs as long as the
  note and item do.
- Labels arrive in `userInfo.labels`; checklist notes are filtered by the
  configured label. Text notes stay visible even with a label filter so the
  Time Maps page cannot be hidden or recreated by accident.
- Trashed, deleted and archived notes and items are never read. Nested list
  items are flattened in sort order to preserve the documented flat Keep
  mapping.
- The Time Maps note remains outline text, parsed back into a tree by the
  shared engine.

## Writes

The adapter implements all seven `graph.Client` methods through the same
changes endpoint:

- Create a text note for the Time Maps bootstrap.
- Append/insert list items, updating text and checked state.
- Rewrite one outline block or property in the Time Maps note.
- Preserve every unknown node field (labels, collaborators, attachments,
  colors, reminders) by mutating only the fields Lodo owns and sending the
  original JSON back with the current `baseVersion`.
- A `forceFullResync`, `mergeConflict` or `upgradeRecommended` response is
  an explicit retryable error, never a silent overwrite.

## Multiple accounts

Each account is one `keep.sources[]` entry with its own email, master token
and client. Sources merge in config order after Logseq graphs. Time Maps
still come from the first source; cross-source dependencies remain
unsupported. The account does not need to match the Calendar account.

## Consequences

- The transport is unofficial and can break on Google-side changes; it is
  isolated in `internal/keep/personal` with fixture tests and fail-closed
  errors.
- A full sync runs once per CLI invocation; no on-disk sync cache is kept.
- `keep-workspace` remains scaffolded and is documented as not usable until
  the official API exposes enough of the note model.
- `lodo auth keep` is the only new interactive credential flow; `lodo auth
  google` continues to own the Calendar grant.
