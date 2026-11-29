# Handoff — hedra-panel

Everything a fresh session needs to build, test and push this project.
Written after the group-based client management work (2026-11-29).

## The project

A fork of [3x-ui](https://github.com/mhsanaei/3x-ui) with two features on top:

- **Traffic multiplier** — a per-inbound `trafficRatio` that scales how much a
  client's traffic counts against their quota (1 = raw, 2 = 1 GB counts as 2 GB).
- **Group-based client management** — inbound groups organize inbounds. Picking
  a group in the client form attaches every inbound of that group, a reseller
  owns a set of groups and may only reach the clients on those groups'
  inbounds.

| | |
|---|---|
| Repo | `github.com/hbehrad/hedra-panel` (fork of `mhsanaei/3x-ui`) |
| Go module | `github.com/mhsanaei/3x-ui/v3` (kept from upstream) |
| Branch | `main` |
| Version | 3.11.2 (`./x-ui -v`), last tag `v3.11.3` |
| Stack | Go 1.27.4 + Gin + GORM (SQLite/PostgreSQL) · React 19 + Vite 8 + Ant Design 6 |

## Layout

```
main.go                  entry point
internal/
  database/              models + migrations (model.go holds the schema)
  web/
    controller/          HTTP handlers + reseller scope guards
    service/             business logic (inbound.go holds the group logic)
    middleware/          session, reseller scope
    translation/         15 locale JSON catalogs (en-US is the source)
    dist/                built frontend (embedded into the binary)
frontend/
  src/pages/             one directory per screen
  src/generated/         zod.ts, types.ts, examples.ts, schemas.ts (generated)
  src/schemas/           hand-written zod schemas
  scripts/               build-openapi.mjs (generates the OpenAPI spec)
tools/openapigen/        Go generator for frontend/src/generated
docs/public/openapi.json copy of frontend/public/openapi.json (CI compares them)
```

## Build

```bash
# One-time
cd frontend && npm ci && npx playwright install --with-deps chromium

# Frontend bundle -> internal/web/dist
cd frontend && npm run build

# Go binary
CGO_ENABLED=1 CGO_CFLAGS="-D_LARGEFILE64_SOURCE" go build -ldflags "-w -s" -o x-ui main.go
```

`make build` does both. The binary embeds `internal/web/dist`, so the frontend
has to be built first or the panel serves a stale UI.

## The full local gate

`make verify` mirrors CI:

```
gen-check         regenerate the generated files, fail if they changed
lint              golangci-lint (Go) + oxlint (frontend)
format-check      oxfmt --check
typecheck         tsc --noEmit
test              go test + vitest
build             frontend bundle + go build
build-storybook   compile-checks every story
docs-openapi-check  frontend/public/openapi.json == docs/public/openapi.json
```

Run the pieces directly when one of them fails:

```bash
cd frontend
npm run gen        # regenerate zod/types/examples/schemas + openapi.json
npm run typecheck
npm run lint
npm run format:check
npm run test
```

`npm run gen` needs `go` on PATH (`/usr/local/go/bin`). After it, copy
`frontend/public/openapi.json` to `docs/public/openapi.json`.

## Generated files are a contract

`frontend/src/generated/*` and `frontend/public/openapi.json` are produced from
the Go sources by `tools/openapigen` and `scripts/build-openapi.mjs`. CI fails
when they are stale. After changing a Go struct that reaches the API:

```bash
cd frontend && npm run gen
cp frontend/public/openapi.json docs/public/openapi.json
```

Adding a type to the API means adding it to the allow-list in
`tools/openapigen/main.go` (`StructAllow`) — otherwise it never reaches the
frontend.

## This machine's quirks

The box is small (3.7 GB RAM, 2 cores, no swap by default) and two things
break on it out of the box:

**1. `oxlint` aborts with `oxc_allocator ... called Result::unwrap()` on an
`Err` value.** The cause is the kernel's commit heuristic, not the linter:
`vm.overcommit_memory=0` with `vm.overcommit_ratio=50` caps the commit at
~half of RAM+swap, and oxc's arena request lands above it. Fix:

```bash
sysctl -w vm.overcommit_memory=1
sysctl -w vm.overcommit_ratio=100
# optional, gives the compiler headroom
fallocate -l 2G /tmp/opencode/swapfile && chmod 600 /tmp/opencode/swapfile
mkswap /tmp/opencode/swapfile && swapon /tmp/opencode/swapfile
```

**2. Node/Go builds need a memory cap.** Use
`export NODE_OPTIONS="--max-old-space-size=1800"` for node and keep
`GOMAXPROCS=2`.

**3. `golangci-lint` needs a Go-1.27-compatible build.** v2.6.2 fails with
"export data version 5 is greater than maximum supported version 2" on this
toolchain. Install the latest:

```bash
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest   # 2.15.0
export PATH=/root/go/bin:$PATH
```

Its import grouping follows `local-prefixes: github.com/mhsanaei/3x-ui`, so
`goimports -local github.com/mhsanaei/3x-ui -w <file>` is the formatter it
wants — plain `goimports` leaves the local group in the wrong place.

Toolchain paths (not on the default PATH):

```bash
export PATH=/root/.local/share/fnm/node-versions/v26.13.1/installation/bin:$PATH:/usr/local/go/bin:/root/go/bin:$PATH
```

## Pushing

The remote carries a classic PAT with the `repo` scope only:

```
origin  https://<token>@github.com/hbehrad/hedra-panel.git
```

**GitHub refuses a push that creates or updates `.github/workflows/` without
the `workflow` scope.** The workflows were dropped from this fork by an
upstream tree import (`7f7be56`) and have been restored on disk but left
untracked, because the token cannot push them. To finish that:

```bash
git add -f .github/workflows && git commit -m "ci: restore workflows" && git push
```

`.git/info/exclude` keeps the workflows out of `git add -A` meanwhile. The
tests that read the CI configuration skip when it is absent, so the suite stays
green either way.

Pushing the `x-ui` binary produces a "large file detected" warning (79 MB).
It is tracked in git, so it must be committed with the code.

## Where the group feature lives

| Concern | File |
|---|---|
| Group CRUD + membership | `internal/web/service/inbound.go` (the "Inbound Group Methods" section) |
| Group HTTP routes | `internal/web/controller/inbound.go` (`grp := g.Group("/groups")`) |
| Reseller scope guards | `internal/web/controller/reseller_scope.go` |
| Group UI | `frontend/src/pages/groups/InboundGroupFormModal.tsx` |
| Group button on the Groups page | `frontend/src/pages/groups/GroupsPage.tsx` |
| Client form group picker | `frontend/src/pages/clients/ClientFormModal.tsx` |
| Strict-sync regression tests | `internal/web/service/inbound_group_strict_sync_test.go` |

**Inbound groups have no page of their own.** They are managed from a modal on
the Groups page, because a group is an organizing mechanism, not a destination.

**The client_inbounds table is derived.** It is reconciled from the inbound's
`settings` JSON, which is what Xray is actually handed. Any code that changes
a client's attachment has to go through `ClientService.Attach` /
`ClientService.Detach` — writing the link rows alone leaves the client
attached in the database and invisible to every proxy. The group service
functions do exactly that, which is what
`inbound_group_strict_sync_test.go` guards.

**A group is the unit of permission.** A reseller owns the groups the admin
assigned to it; it sees only the clients on those groups' inbounds and only
the Dashboard, Clients and Group Report screens.

**A reseller owns clients two ways.** Next to the inbound attachment, the
admin can assign it client-name groups (the `clients.group_name` tag). A
client is in scope when it is attached to one of the reseller's inbounds OR
tagged with one of its client groups. Both halves have to be honoured on
every route that reports clients — `GET /clients/list` and
`GET /clients/list/paged` used to disagree on this.

**The client groups live in a JSON array in a text column**
(`resellers.client_groups`). Read it through
`database.JSONArrayContainsText` — a raw `json_each` is SQLite-only and
fails outright on PostgreSQL, which locks every reseller out of its own
clients.

## Where the traffic multiplier lives

| Concern | File |
|---|---|
| Scaling helper | `internal/web/service/inbound_traffic.go` (`scaleTrafficBytes`) |
| Ratio resolution | `internal/web/service/inbound_traffic.go` (`loadInboundTrafficRatiosByEmail`) |
| Local poll path | `internal/web/service/inbound_traffic.go` (`addClientTraffic`) |
| Node-reported path | `internal/web/service/inbound_node.go` |
| Normalization | `internal/database/model/model.go` (`NormalizeTrafficRatio`) |
| Regression tests | `internal/web/service/inbound_traffic_ratio_test.go` |

**Xray reports traffic per email, not per inbound.** When one email is on
several inbounds with different multipliers, the lowest inbound id wins —
deterministic and documented in the UI. An email with no resolvable inbound
bills raw.

Both billing paths used to load the multiplier and then discard it, so the
feature charged raw bytes on a panel and on its nodes. The tests in
`inbound_traffic_ratio_test.go` now pin that the multiplier is applied, that
the default bills raw, and that an orphan row bills raw.

## Testing notes

- The Go suite is fast enough to run whole: `go test ./...` takes ~2 min.
- **PostgreSQL is running locally.** A cluster is up on 5432 with an `xui`
  database that already carries the panel schema. The DSN is in
  `/etc/default/x-ui`:

  ```bash
  export XUI_DB_TYPE=postgres
  export XUI_DB_DSN="postgres://vuKT3nAP:gYVdmwtzT1JjnzZBMe912Cul@127.0.0.1:5432/xui?sslmode=disable"
  go test ./internal/web/service/ ./internal/web/controller/ -run "Reseller|Postgres"
  ```

  Run it whenever you touch SQL, a dialect helper or the reseller scope —
  those queries are SQL and SQLite alone will not catch them. The scale
  tests take minutes; narrow with `-run`.
- The frontend suite is 261 files / 2279 tests and takes ~8 min; the
  storybook project needs the playwright chromium headless shell
  (`npx playwright install --with-deps chromium`).
- `frontend/src/test/i18n-dead-keys.test.ts` is strict: every en-US key must
  be referenced from the sources, every literal `t('...')` must exist in
  en-US, and all 15 locales must carry exactly the same key set.
- go-i18n reserves the key name `description` (among a few others) inside a
  map of plain strings — a group of translations that uses it fails to load.
  Use `groupDescription` instead.
