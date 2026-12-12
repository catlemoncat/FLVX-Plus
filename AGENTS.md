# AGENTS

FLVX — traffic forwarding panel: Go admin API + Vite/React UI + Go agent.

## Structure

| Dir | Role | Entry |
|-----|------|-------|
| `go-backend/` | Admin API (GORM + SQLite/PG, net/http) | `cmd/paneld/main.go` |
| `go-gost/` | Forwarding agent (forked GOST) | `main.go` |
| `go-gost/x/` | Protocol handlers/dialers/listeners (own module) | — |
| `vite-frontend/` | React dashboard (shadcn bridge + Tailwind v4) | `src/App.tsx` |

`go-gost/go.mod` uses `replace github.com/go-gost/x => ./x`.

## Commands

```bash
# Backend
(cd go-backend && go run ./cmd/paneld)        # SERVER_ADDR defaults to :6365
(cd go-backend && make build)
(cd go-backend && go test ./...)

# Frontend
(cd vite-frontend && pnpm install)
(cd vite-frontend && pnpm run dev)             # host 0.0.0.0:3000
(cd vite-frontend && pnpm run build)           # tsc && vite build
(cd vite-frontend && pnpm run lint)            # eslint --fix (no typecheck command)
(cd vite-frontend && pnpm test)                # vitest

# Agent
(cd go-gost && go run .)
```

## Conventions

- **Auth**: raw JWT in `Authorization` header — **no `Bearer` prefix** (both frontend and backend).
- **API envelope**: all responses `{code, msg, data, ts}` (code 0 = success).
- **Frontend UI**: import from `src/shadcn-bridge/heroui/*`, never `@heroui/*` or `@nextui-org/*`.
- **Tailwind theme**: `globals.css` must import `tailwind-theme.pcss` or semantic classes break.
- **Backend DB**: handlers use Repository methods, never `repo.DB()` directly.
- **GORM models**: always define `TableName()` (GORM pluralizes by default).
- **GORM tags**: no `type:jsonb` or `type:serial` (SQLite incompatible).
- **Go versions**: all three modules require Go 1.26.10 or newer (CVE-2026-111943); CI reads the module's `go.mod`. Do not use Go 1.27.0–1.27.2, which also lack this fix.
- **Node.js versions**: `.node-version` pins 22.23.4 for CI; local builds also support patched 24.22.1+ and 26.12.1+ (CVE-2026-111497).

## Anti-patterns

- `panel_install.sh` is the primary one-click panel installer (clones this repo and runs `deploy.sh`); `install.sh` is the node installer served to nodes by the panel (`deploy.sh agent` / `release/manage.sh agent` copy it) and published to GitHub Releases by `.github/workflows/release.yml`. Edits to either are real changes; `test-install-scripts-proxy.sh` must keep passing.
- Don't edit `go-gost/x/internal/util/grpc/proto/*.pb.go` (generated).
- Don't reintroduce `@heroui/*` or `@nextui-org/*` packages.
- Don't add third-party GitHub mirror defaults anywhere (install scripts, backend, compose); the proxy is opt-in and user-supplied.

## Testing

- Backend: `(cd go-backend && go test ./...)` — includes contract tests in `tests/contract/`.
- Frontend: `(cd vite-frontend && pnpm run lint && pnpm test)` — Vitest.
- Install scripts: `bash test-install-scripts-proxy.sh` (pure bash) and `test-install-scripts-alpine.sh` (needs a disposable Alpine container; CI runs it).
- CI runs one PostgreSQL contract test: env var `FLVX_POSTGRES_TEST_DSN`.

## Build quirks

- `vite-frontend` uses `rolldown-vite` (Rust bundler), not standard Vite.
- `vite.config.ts`: production builds minify + tree-shake; set `FLVX_DEBUG_BUILD=1` for an unminified build with sourcemaps.
- Release builds `go-gost` with `CGO_ENABLED=0 -trimpath -ldflags="-s -w"` for linux/amd64 and linux/arm64 and publishes `gost-<arch>.sha256` next to each binary (no UPX).
- `go-gost/` is a fork of go-gost/gost and go-gost/x (MIT, see `go-gost/LICENSE`); fork modifications are GPL-3.0 like the rest of the repo.

## Docs layout

- `doc/` is the MkDocs site (`mkdocs.yml`, `docs_dir: doc`); `docs/` holds design specs/plans (`superpowers/`), security notes and `docs/archive/` (historical work logs and numbered plans, not maintained).
