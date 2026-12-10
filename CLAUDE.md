# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
go run ./cmd/server                 # run the dev server (does NOT auto-run migrations, see below)
go build ./...                      # build everything
go vet ./...                        # vet
gofmt -l .                          # list unformatted files (CI fails if non-empty)
go test ./...                       # run all tests
go test ./internal/event/... -run TestName -v   # run a single test
```

### Coverage gate (CI-enforced)

CI requires **≥ 92% statement coverage over `./internal/...`**. Reproduce locally:

```bash
go test ./internal/... -covermode=atomic -coverprofile=coverage.out
go tool cover -func=coverage.out | tail -1     # total must be ≥ 92.0%
go tool cover -html=coverage.out               # find the gaps
```

`cmd/server` and the one-off `cmd/migrate_*.go` scripts are excluded on purpose — composition roots, not logic. New code under `internal/` needs tests to avoid dropping the total below threshold.

### Deployment

Render deploys from the `production` branch, never `master`. CI fast-forwards `production` to a `master` commit only after the coverage gate passes — this is a plain `git push` using `GITHUB_TOKEN`, no Render deploy hook/API key involved. **Never push to `production` by hand.** If it diverges, reconcile with `git push origin master:production --force-with-lease`.

## Architecture

DDD / Clean Architecture, organized in the standard four layers under `internal/`:

```
internal/domain/          # entities, value objects, repository interfaces (no framework deps)
internal/application/     # use cases, one file per use case, orchestration only
internal/infrastructure/  # DB (bun ORM), PDF, QR, push notifications — implements domain interfaces
internal/interfaces/http/ # net/http handlers on the in-repo `web` toolkit (thin: parse request → call use case → render view) + templates
```

Domain repository interfaces (e.g. `event.Repository`, `event.MatchRepository`) live in `internal/domain/*`; their bun-backed implementations live in `internal/infrastructure/persistence/bun/`.

### Tournament (parent) vs Event (child)

- `internal/domain/tournament/` (package `tournament`, table `tournaments`) is the **parent umbrella competition** (e.g. "Ranking Nacional II") — holds `Events []*event.Event`.
- `internal/domain/event/` (package `event`, table `events`) is the **child per-category sub-competition** (e.g. "Men's Singles", "Doubles Mixed") — carries `Format`, `GroupPassCount`, `StageRules`, `SkipElo`, etc., and links back to its parent via `Event.TournamentID *string`.

This used to be inverted (a migration years ago swapped the two concepts, leaving `TournamentID`/`EventID` scrambled across ~35 files) — it was corrected in full: struct/field names, repository method names (`GetOccupiedTablesByEvent`/`GetOccupiedTablesByTournament`, `GetByTournamentID`, `GetTournamentNumTables`, `DeleteByEvent`), constructors (`tournament.NewTournament`, `event.NewEvent`), error vars, the `events.tournament_category` → `event_category` DB column (migration `045`), and user-facing i18n labels. If you see `TournamentID` on an `event.Event`/`EventModel`, that's correct (it's the parent link); everywhere else in the `event` package family (`Match`, `Group`, `Team`, `StageRule`, `DivisionRule`) `EventID` is the child event's own ID.

Import-alias convention (enforced by `TestDomainImportAliases` in `internal/architecture_test.go`): the child event packages are imported as `eventdomain` (`internal/domain/event`) and `appevent` (`internal/application/event`); the parent umbrella packages as `tournamentdomain` (`internal/domain/tournament`) and `apptournament` (`internal/application/tournament`). Use-case names follow the entity they act on: `appevent.CreateEventUseCase`/`FinishEventUseCase` work on child events, `apptournament.CreateTournamentUseCase` on the parent.

One parent → many children: `CreateTournamentUseCase.Execute` (`internal/application/tournament/tournament_crud.go`) creates one parent `Tournament` row, then for each of up to 7 `CategoryConfig` inputs (singles men/women, doubles men/women/mixed, teams men/women) creates a child `Event`, further split per-division if `DivisionConfigs` differ — all atomically in one request.

### Other notable pieces

- `internal/domain/bracket/` — bracket generation domain service; ITTF-compliant knockout seeding that separates same-group players.
- `internal/domain/division/` — division seeding and Elo-band logic; division-specific format/rule overrides live as `DivisionConfig` on the child event. Division-specific *stage rules* (best-of/points/margin per division) are edited only on the event-edit-form page (`admin/partials/event-edit-form.html`) — the separate `/admin/divisions` page manages the `Division` entity itself (name/Elo-range/color), not stage-rule overrides.
- `internal/domain/tournaments/` (plural — distinct from singular `tournament`) — a small pub/sub domain-event dispatcher (`InMemoryDispatcher`, `PlayerEnrolledEvent`), unrelated to the tournament/event entities above.
- Elo ratings are tracked independently for `Singles` and `Doubles` per player; team matches use team averages.
- Match rules (winner, bracket advancement, team-tie aggregation, which rubber is doubles) live in `internal/domain/event/result.go`. `MatchRepository` opens the transaction and implements `event.ResultStore`; it decides nothing. Elo is calculated in the domain. None of this belongs in HTTP handlers.
- Layer direction is enforced by `internal/architecture_test.go`. Independent reads in a repository go through `together(ctx, ...)`, which runs them in parallel except inside a transaction.
- Command objects (`CreateEventCommand`, `UpdateEventCommand`, `FinishMatchCommand`) replace long positional-parameter method signatures at use-case boundaries.
- Migrations are plain numbered SQL files in `cmd/migrations/`, each needing a matching `cmd/migrate_0NN.go` one-off script (`//go:build ignore`, excluded from the coverage gate). Locally these are **not applied automatically** — run via `go run cmd/migrate_0NN.go`. In CI they *are* applied automatically: after `master` passes the coverage gate, the `migrate` job in `.github/workflows/ci.yml` diffs the pushed commit against the commit `production` currently runs for newly **added** `cmd/migrate_*.go` files (not modified ones) and runs each against the `DATABASE_URL` secret, and only then is `master` promoted to `production` — so a failed migration blocks the deploy, and new migrations must keep the *old* code working (expand/contract). **Idempotency:** scripts numbered 086+ must use `cmd/internal/migrate`'s `migrate.Apply(ctx, bun.DB.DB, "NNN_name", fn)`, which creates `schema_migrations(name, applied_at)` and runs the migration SQL plus the name insert in one transaction, skipping if already recorded (see `cmd/migrate_086.go`); this makes CI's re-run after a failed deploy safe. Scripts before 086 are NOT idempotent and are only safe because CI diffs newly *added* files, so each runs once. The CI `migrate` job uses the `production` GitHub Environment (configure required reviewers and move `DATABASE_URL` there in repo settings). No pre-migration `pg_dump` is taken (PII must not go to artifacts); rely on the DB provider's restore. **Timeouts/connection:** `migrate.Apply` sets `SET LOCAL lock_timeout='5s'` and `statement_timeout='15min'`; migration scripts must connect with `bun.ConnectMigration()` (no 30s read/write timeout, unlike `bun.Connect()`) so DDL/`VALIDATE` isn't killed. **Indexes on big tables:** use `migrate.ApplyConcurrently` (non-transactional; sends each `CREATE INDEX CONCURRENTLY IF NOT EXISTS` separately, drops any INVALID leftover first, verifies `pg_index.indisvalid`, records in `schema_migrations` after). Migration 084 used plain `CREATE INDEX` (blocks writes while building; already applied, left as is). CI fails the `migrate` job if `origin/production` can't be resolved. `TestMigrationScriptsPair` requires each `NNN_*.sql` to have a `migrate_NNN.go` (and vice versa). `cmd/migrations/postgresql_init.sql` is a manually-maintained full-schema baseline for fresh installs — keep it in sync with the latest migration when adding one.
