# vite-frontend

React dashboard for the FLVX forwarding panel.

Stack: React 18, TypeScript, rolldown-vite (Rust-based Vite), Tailwind CSS v4,
shadcn/radix primitives behind the `src/shadcn-bridge/heroui/*` facade,
react-router 6, axios, framer-motion, vite-plugin-pwa.

## Commands

```bash
pnpm install              # Node 22.23.4+ (see package.json "engines")
pnpm run dev              # dev server on http://0.0.0.0:3000, API from .env.development
pnpm run build            # tsc && vite build -> dist/
pnpm run lint             # eslint --fix
pnpm test                 # vitest run (unit tests live next to the code: *.test.ts)
pnpm run preview          # serve dist/ locally
```

`FLVX_DEBUG_BUILD=1 pnpm run build` produces an unminified build with
sourcemaps for debugging production issues.

## Environment variables

Read by Vite at build time (`import.meta.env.*`):

| Variable | Purpose | Default |
|----------|---------|---------|
| `VITE_APP_VERSION` | Version shown in the sidebar / profile footer and compared against GitHub releases. Must contain numbers (e.g. `1.2.3`) for the update badge to work; labels such as `beta` or `dev` disable the check. | `beta` (`.env.production`) |
| `VITE_GITHUB_REPO` | Repository whose releases are polled for the update badge (admins only, cached 6 h). | `https://github.com/catlemoncat/FLVX-Plus` |
| `VITE_API_BASE` | Absolute API origin for the dev server. Leave unset in production: nginx proxies `/api/v1/`, `/flow/` and `/system-info` on the same origin. | unset |

Put local overrides in `.env.production.local` / `.env.development.local`
(git-ignored).

## Docker

- `Dockerfile` builds the bundle inside the image (node stage) and serves it
  with nginx. Pass release metadata with
  `--build-arg VITE_APP_VERSION=<tag> --build-arg VITE_GITHUB_REPO=<url>`;
  unset args keep the committed `.env.production` values.
- `Dockerfile.prebuilt` only copies an existing `dist/` into nginx, for
  low-memory servers that cannot run the node build. Build locally first
  (`pnpm install && pnpm run build`) and set
  `FLVX_FRONTEND_DOCKERFILE=Dockerfile.prebuilt` for `deploy.sh`.

`nginx.conf` is shared by both images: SPA fallback, API/WebSocket proxying to
`backend:6365`, cache headers and the security headers (CSP, nosniff, frame
options, referrer policy).

## Conventions

- Raw JWT in the `Authorization` header (no `Bearer` prefix).
- API envelope `{code, msg, data, ts}`; `code === 0` means success.
- UI components come from `src/shadcn-bridge/heroui/*`; do not add
  `@heroui/*` or `@nextui-org/*` packages.
- `src/styles/globals.css` must keep importing `tailwind-theme.pcss`.
