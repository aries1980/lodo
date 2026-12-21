---
title: "Configuration"
weight: 90
---


> Status: **draft (v0.1).**

Lodo's configuration lives **outside** the Logseq graph. The graph holds what the user
authors (Tasks, Time Maps); the config file holds how Lodo runs, and everything secret.
See [ADR 0005](../ADRs/0005-config-and-secrets-outside-the-graph.md).

The deciding rule for any future setting:

> **Secret or machine-bound → file. User intent about work → graph.**

## Files

| File | Contents | Permissions |
| --- | --- | --- |
| `~/.config/lodo/config.yaml` | non-secret settings | normal |
| `~/.local/state/lodo/credentials.json` | Logseq API token, Google OAuth token, Keep tokens | `0600` |
| `~/.local/state/lodo/lodo.db` | the [Schedule state](./overview.md) (SQLite) | normal |
| `~/.local/share/lodo/tasks.db` | SQLite task lists (`sqlite.sources[].path` default) | normal |

Paths follow the XDG base-directory convention. Both state files default under
`~/.local/state/lodo/` so a `rm -rf ~/.local/state/lodo` resets Lodo without touching
notes or config. The SQLite task database lives under `~/.local/share/lodo/` and
is separate from the disposable Schedule state: deleting the state directory
never deletes tasks. SQLite-only configurations need no `credentials.json` at
all; a credentials file that is present must still be `0600` and valid JSON.

## `config.yaml`

```yaml
logseq:
  api_url: http://127.0.0.1:12315/api
  time_maps_page: Time Maps   # configurable so `lodo/time-maps` is a one-line change
  # ca_file: ~/.config/lodo/logseq-ca.pem  # optional extra CA bundle for HTTPS
  flavour: auto               # auto (default) | file (OG) | db (DB 2.x)

keep:                         # Google Keep backends (keep-integration.md); omit when unused
  # sync_url: ""              # test/local proxy override; origin must be trusted in credentials
  # auth_url: ""              # token-exchange override; origin must be trusted in credentials
  sources:                    # note sets to merge, in priority order after logseq.graphs
    - name: personal
      backend: keep-personal  # keep-personal (personal @gmail.com) | keep-workspace (not usable yet)
      email: me@gmail.com     # account paired with the per-source master token
      label: lodo             # only checklist notes with this label; text notes stay visible
      # default_time_map: deep-work

sqlite:                       # local task lists (sqlite-backend.md); omit when unused
  sources:                    # databases to merge, in priority order after logseq and keep
    - name: local
      path: ~/.local/share/lodo/tasks.db   # optional; this is the default
      # default_time_map: deep-work

scheduling:
  granularity: 15m      # the calendar's quantum, and the floor for small Tasks
  window_days: 14       # rolling Scheduling window
  timezone: Europe/London

calendar:
  provider: google
  id: primary           # the single write Calendar; v0.1 writes to exactly one
  read_calendars:       # shared calendars read for busy time only; add as many as needed
    - partner@example.com                              # person share: owner email
    - team@group.calendar.google.com                   # group share: group ID
    - resource_123@resource.calendar.google.com        # resource: resource ID
  ignore_read_all_day: false          # true: all-day events on read calendars are free
  ignore_read_all_day_matching: []    # or phrases, e.g. birthday; all-day events only

ui:
  theme: concrete      # concrete (default, plain) | shipped name | path to a theme file

tui:
  # new_task_template: |
  #   TODO 
  #   duration::
```

- **`scheduling.granularity`** — the quantum of the Schedule. A whole number of minutes
  that divides 60 (e.g. `15m`, `20m`, `30m`). See
  [`tasks.md`](./tasks.md#splitting-into-blocks).
- **`scheduling.window_days`** — the rolling horizon. Nothing beyond it is scheduled or
  synced.
- **`scheduling.timezone`** — the timezone Time Map hours are interpreted in. Time Map
  hours are absolute local times, so this is what "09:00" means.
- **`calendar.id`**: the one Google calendar Lodo writes to. Time Maps are not calendars.
- **`calendar.read_calendars`**: list of shared Google calendars read for busy time only
  (owner email for person shares, resource or group ID otherwise). Add one entry
  per calendar. Empty means the write calendar alone. Lodo never writes to these,
  even if the share grants write access. Entries are trimmed; empties, duplicates,
  and entries equal to `calendar.id` are ignored.
- **`calendar.ignore_read_all_day`**: when true, all-day events on read calendars
  contribute no busy time. Default false. The write calendar is unchanged.
- **`calendar.ignore_read_all_day_matching`**: phrases. An all-day event on a read
  calendar whose summary contains one (case-insensitive) is free. Timed events are
  never matched. Unused when `ignore_read_all_day` is true. Entries are trimmed,
  lowercased, and de-duplicated.
- **`logseq.api_url`** — the Logseq HTTP API endpoint. Plain `http://` is accepted
  only on loopback (`localhost`, `127.0.0.0/8`, `::1`); remote endpoints must use
  `https://` with verified TLS.
- **`logseq.ca_file`** — optional path to a PEM file with one or more extra CA
  certificates trusted in addition to the system trust store for Logseq HTTPS.
  Relative paths resolve against the config file directory and `~` expands to
  home. This is how a self-hosted Logseq with a private CA or self-signed
  certificate is trusted: hostname and chain verification stay on.
- **`logseq.insecure`** — removed; `true` is now rejected because it disabled TLS
  verification for every Logseq graph. See
  [Migrating from `logseq.insecure`](#migrating-from-logseqinsecure).
- **`logseq.flavour`** — which Logseq graph API to speak: `auto` (default, detects an unambiguous file or DB response and refuses writes if it cannot), `file` (Logseq OG), or `db` (Logseq DB 2.x). Scheduling meaning is identical; see [logseq-integration](./logseq-integration.md#flavours). A DB failure names the flavour, so the flavour in use is visible in probe errors.
- **`keep.sources`** — Keep note sets to merge, in priority order after
  the Logseq graphs ([`backends.md`](./backends.md),
  [`keep-integration.md`](./keep-integration.md)). Each entry needs
  `name` (source slug, unique across graphs and sources,
  case-insensitively), `backend` (`keep-personal` for free personal
  accounts), `email` for a personal source (the Google account paired
  with its master token), optional `label` (only checklist notes with
  that Keep label; empty means every visible checklist note) and optional
  `default_time_map` (source-level fallback, like the graph one). One
  entry per account is the clean way to merge multiple Keep accounts.
- **`keep.sync_url`** — an optional override for the mobile Keep API root
  (`keep-personal` only), used by tests and local proxies. Empty means
  Google's production endpoint. Machine-bound, so file (or
  `LODO_KEEP_SYNC_URL`) rather than a flag. The effective value from the
  file or environment must be an absolute URL using HTTPS, or plain HTTP on
  loopback for local tests, and its origin must be Google's production
  endpoint or an origin explicitly trusted outside this config file via
  `keep.trusted_origins` in `credentials.json` or
  `LODO_KEEP_TRUSTED_ORIGINS`. The Workspace backend ignores it.
- **`keep.auth_url`** — an optional override for the Play auth endpoint
  that exchanges a master token for an OAuth token (`keep-personal` only),
  used with `sync_url` by tests and local proxies. Empty means Google's
  production endpoint. Machine-bound, so file (or `LODO_KEEP_AUTH_URL`)
  rather than a flag. It follows the same HTTPS/loopback URL validation and
  explicit trusted-origin requirement as `sync_url`; a config file alone
  cannot authorize a custom origin to receive credentials.
- **Keep redirects** — auth and sync clients accept same-origin redirects
  only. Cross-origin redirects and HTTPS-to-HTTP downgrades are refused
  before the next request is sent, so credentials never reach the new
  target.
- **`sqlite.sources`** — local task databases to merge, in priority order
  after the Logseq graphs and Keep sources ([`sqlite-backend.md`](./sqlite-backend.md)).
  Each entry needs `name` (source slug, unique across graphs, Keep sources and
  SQLite sources, case-insensitively) and optional `path` (default
  `${XDG_DATA_HOME:-~/.local/share}/lodo/tasks.db`; `~` expands to home and
  relative paths resolve against the config file directory; duplicate resolved
  paths are refused) and optional `default_time_map`. SQLite-only configs need
  no `credentials.json`.
- **`ui.theme`** — named color scheme for human output (default `concrete`, plain
  no-color). Shipped schemes: `monokai`, `tokyonight`, `solarized-dark`,
  `solarized-light`, `synthwave`, `gruvbox`, `dracula`, `nord`,
  `catppuccin-mocha`; any other value is a theme file path (absolute,
  `~`-relative, or relative to the config file).
  Unknown or unreadable themes warn on stderr and fall back to `concrete`, so a
  bad theme never fails a run. `--disable-colors`, `NO_COLOR`, `TERM=dumb`, and
  non-TTY output still force plain regardless of theme. See [themes](./themes.md).
- **`tui.new_task_template`** — optional initial content for the new-task
  editor (`n`). When absent, the TUI uses `TODO ` + `duration::` as before.
  The template is only a starting point: the returned block still passes the
  same validation gate, and `# lodo-tui:` hint lines (including the property
  guide and resolved Time Map slugs shown in the editor file) are stripped and
  never saved.

### Migrating from `logseq.insecure`

Existing remote or self-hosted HTTPS setups that used `logseq.insecure: true`:

1. Remove `insecure: true` from the `logseq` block. Trusting TLS is no longer
   skipped for any graph.
2. Save the private CA certificate (or the self-signed Logseq certificate) in PEM
   form, for example `~/.config/lodo/logseq-ca.pem`. A bundle containing the
   issuing CA chain works too; alternatively install the CA in the operating
   system trust store.
3. Set `logseq.ca_file` to that file for single-graph mode, or set
   `logseq.graphs[].ca_file` when graphs use different CAs. A per-graph entry
   overrides `logseq.ca_file`; other graphs fall back to it.
4. Run `lodo check`. Verification remains enabled, so a wrong certificate,
   hostname or chain still fails.

Local Logseq on `http://127.0.0.1:12315/api` needs no TLS setting at all: remove
`insecure` and keep the loopback HTTP URL. Plain `http://` to a non-loopback host
is rejected, and an untrusted self-signed HTTPS endpoint fails until its CA is
configured in `ca_file` or the system trust store.

## Multiple graphs

One endpoint always serves its current graph only, so each graph needs its
own Logseq window on its own HTTP port
([ADR 0021](../ADRs/0021-each-graph-is-its-own-logseq-client.md)). List them under `logseq.graphs`
(in priority order — ties break by list order, then outline order):

```yaml
logseq:
  time_maps_page: Time Maps   # canonical page, read from graphs[0]
  graphs:
    - name: work
      api_url: http://127.0.0.1:12315/api
      flavour: db
      default_time_map: deep-work
    - name: family
      api_url: http://127.0.0.1:12316/api
      # ca_file: ~/.config/lodo/family-ca.pem  # private CA for this graph
      default_time_map: weekends
```

- **`name`** — graph slug (`work`, `family`). Shown in output as `[work]`,
  stored on Managed Events as `graph`, and used for token lookup. Unique,
  case-insensitively.
- **`api_url`** — this graph HTTP API endpoint. Required per graph; the
  top-level `logseq.api_url` is then optional (single-graph mode uses it). Plain
  `http://` is loopback-only; remote endpoints require verified HTTPS.
- **`ca_file`** — optional per-graph CA bundle (PEM) for this graph's HTTPS
  endpoint, overriding the global `logseq.ca_file`. Empty falls back to
  `logseq.ca_file`, then the system trust store.
- **`flavour`** — per-graph override: `auto`, `file`, or `db`. Empty means the
  global `logseq.flavour`. Mixed file and DB graphs work in one run.
- **`default_time_map`** — graph-level fallback Time Map slug. Explicit
  `time-map::` on a block, parent block, or page wins over it; it wins over
  the global `default:: true` map. Must name a map from the canonical page.
- **`time_maps_page` per graph** is reserved (defaults to the global page).
  The canonical Time Maps are always read from the first graph; other graphs
  `Time Maps` pages are skipped for tasks and contribute no maps.
- **`depends::` and `order::` stay graph-local.** A ref to another graph
  reports `unknown-dependency` and blocks — cross-graph chains are unsupported.
- **Keep and SQLite sources merge after the graphs.** `keep.sources` entries
  read next in config order, then `sqlite.sources` entries; canonical Time
  Maps still come from the first source overall. Cross-source
  `depends::`/`order::` report `unknown-dependency`, like cross-graph
  chains. Source slugs share one namespace across graphs, Keep sources and
  SQLite sources. The Time Maps page/list name is always
  `logseq.time_maps_page` (default `Time Maps`), including on Keep and SQLite
  sources; the legacy `logseq.` config path names the page for every backend.

## `credentials.json`

```json
{
  "logseq": { "token": "…" },
  "google": { "refresh_token": "…", "client_id": "…", "client_secret": "…" }
}
```

Per-graph tokens (file shape mirrors the graph names):

```json
{
  "logseq": {
    "token": "…",
    "graphs": {
      "work": { "token": "…" },
      "family": { "token": "…" }
    }
  }
}
```

Resolution per graph: `LODO_LOGSEQ_TOKEN_<GRAPH>` wins (e.g.
`LODO_LOGSEQ_TOKEN_WORK`), then the per-graph file entry
(case-insensitive), then the global token (file, env, or
`--logseq-token`). A missing token for a configured graph fails the run
naming the graph and its env var.

Per-source Keep master tokens (`keep-personal`; one account per entry):

```json
{
  "keep": {
    "trusted_origins": ["https://keep-proxy.example"],
    "sources": {
      "personal": {
        "token": "aas_et/…",
        "email": "me@gmail.com"
      },
      "family": {
        "token": "aas_et/…",
        "email": "family@gmail.com"
      }
    }
  }
}
```

`trusted_origins` lists origins (`scheme://host[:port]`, no path, query,
fragment or userinfo) explicitly allowed to receive personal Keep
credentials when `keep.sync_url` or `keep.auth_url` overrides Google's
production endpoints. Keeping this grant in `credentials.json` (or the
environment), not `config.yaml`, means a custom or shared config cannot
redirect the user's default credentials to another origin. Loopback plain
HTTP is accepted for local test transports when explicitly trusted; custom
remote endpoints must use HTTPS.

Resolution per source: `LODO_KEEP_TOKEN_<SOURCE>` wins (e.g.
`LODO_KEEP_TOKEN_PERSONAL`), then the per-source file entry
(case-insensitive), then the global token (file, env, or `--keep-token`).
The account email resolves from `keep.sources[].email`, then
`LODO_KEEP_EMAIL_<SOURCE>`, then the per-source file entry, then
`LODO_KEEP_EMAIL`. `lodo auth keep --source <name> --email <account>`
stores both the token and the email. The master token grants full
account access; revoke it from the Google account's permissions page if
it leaks, then run the auth command again.

Never committed, never synced, never written into the graph. The OAuth flow is
device/loopback-based and writes the refresh token here on first run.

Every secret is also passable as an environment variable, which wins per field
over the file. A missing file plus a complete environment runs without a file,
which is what containers and CI use. A SQLite-only configuration with no
environment credentials also runs with no credentials file; an existing file
with loose permissions or malformed JSON still fails rather than being
ignored.

| Environment variable | File field it replaces |
| --- | --- |
| `LODO_LOGSEQ_TOKEN` | `logseq.token` |
| `LODO_KEEP_TOKEN` | `keep.token` |
| `LODO_KEEP_TOKEN_<SOURCE>` | `keep.sources.<name>.token` |
| `LODO_KEEP_EMAIL` | fallback account email |
| `LODO_KEEP_EMAIL_<SOURCE>` | `keep.sources.<name>.email` |
| `LODO_KEEP_SYNC_URL` | `keep.sync_url` |
| `LODO_KEEP_AUTH_URL` | `keep.auth_url` |
| `LODO_KEEP_TRUSTED_ORIGINS` | `keep.trusted_origins` (comma-separated origins) |
| `LODO_GOOGLE_CLIENT_ID` | `google.client_id` |
| `LODO_GOOGLE_CLIENT_SECRET` | `google.client_secret` |
| `LODO_GOOGLE_REFRESH_TOKEN` | `google.refresh_token` |

`lodo auth google` accepts the client pair from the environment and still
stores the granted refresh token in the file; an environment-only Logseq token
is never copied into the file.

## Precedence

Lowest to highest, per field, for one run. Nothing but the files persists:

1. Files: `config.yaml` and `credentials.json` are the base.
2. Environment: `LODO_*` variables win per field over `credentials.json`.
3. CLI flags win over everything before them (file and environment):

   | CLI flag | Replaces |
   | --- | --- |
   | `--logseq-token` | `LODO_LOGSEQ_TOKEN` / `logseq.token` |
   | `--logseq-graph-token NAME=TOKEN` | per-graph Logseq token |
   | `--keep-token` | `LODO_KEEP_TOKEN` / `keep.token` |
   | `--keep-source-token NAME=TOKEN` | per-source Keep token |
   | `--google-client-id` | `LODO_GOOGLE_CLIENT_ID` / `google.client_id` |
   | `--google-client-secret` | `LODO_GOOGLE_CLIENT_SECRET` / `google.client_secret` |
   | `--google-refresh-token` | `LODO_GOOGLE_REFRESH_TOKEN` / `google.refresh_token` |
   | `--window-days`, `--timezone`, `--read-calendar` | `scheduling.*`, `calendar.read_calendars` |

In other words: files first, environment overrides the files, command-line
flags always overwrite whatever was set before. Prefer the interactive auth
prompts (for example `lodo auth keep`, whose TTY input is hidden and which
still accepts piped input) and the browser flow; `lodo auth google
--google-refresh-token` with the client pair stores the grant directly for
automation without running the browser flow.

{{< hint type="warning" title="Secrets on the command line" >}}
Prefer interactive prompts, `credentials.json` or environment variables for
secrets. Flags suit one-off automation only; they can surface in shell history
or `ps`.
{{< /hint >}}

## Overrides

Settings and secrets with a CLI twin may be overridden for a single run (e.g.
`--window-days 30`, `--timezone Europe/Paris`). Overrides are not persisted.
Prefer env vars or `credentials.json` for secrets; secret flags are for
automation only and can surface in shell history or `ps`.
The repeatable `--read-calendar` flag replaces the `read_calendars` list for one
run when given at least once. See Precedence above for how files, environment,
and flags combine.

## What is *not* here

- **Time Maps** — authored on the `Time Maps` page: a graph page in Logseq, a
  text note in Keep, or a task list in SQLite ([ADR 0003](../ADRs/0003-time-maps-in-graph-format.md)).
  If the page is missing, `check`/`forecast`/`schedule` offer to create it with
  recommended defaults on confirmation ([CLI](./cli.md#missing-time-maps-page));
  the configured `logseq.time_maps_page` names the page/list across all backends.
- **The default Time Map** — marked on the map's own block in the graph (`default:: true`),
  because it is a property of a Time Map, not of Lodo.
