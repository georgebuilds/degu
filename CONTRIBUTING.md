# Contributing to degu

Thanks for your interest in contributing. degu is a local-first media browser that runs in two modes: a Go HTTP server with a SQLite primary store (Wails desktop app + headless CLI), and a File System Access fallback that opens the same Preact + Vite + TypeScript SPA directly from `dist/index.html`.

## Dev setup

```bash
npm install
npm run dev          # Vite dev server
npm run build        # tsc -b && vite build → dist/index.html
npm run preview      # serve the production bundle
npm test             # Vitest (run mode)
npm run test:watch   # Vitest watch
```

`npm run build` must pass before a change is ready to merge.

### Git worktrees

For git worktrees, use the idempotent `Makefile` targets (or `npm` script aliases) backed by `scripts/tree-bootstrap.sh` and `scripts/tree-teardown.sh`:

```bash
make tree-bootstrap   # or: npm run tree:bootstrap
make tree-teardown    # or: npm run tree:teardown
```

- `tree-bootstrap` ensures shared `GOMODCACHE`/`GOCACHE` directories exist, warms `go mod download` when `go` is installed (logging a warning and continuing if `go` is absent), and hydrates `node_modules` from the shared npm cache.
- `tree-teardown` removes worktree-local dependencies, build outputs, binaries, and coverage artifacts (`node_modules/`, `dist/`, `coverage/`, `coverage.out`, `bin/`, `build/bin/`, `internal/server/static/index.html`) while preserving shared Go and npm caches for sibling worktrees.

## Code style

- **Preact 10 + hooks** (`preact/hooks`, `preact/compat` for `memo`). No new UI frameworks.
- **Tailwind CSS v4** utility classes in JSX (`class=`). No CSS-in-JS or CSS modules.
- **TypeScript** throughout; preserve existing async cancellation patterns (`cancelled` flags in `useEffect`, `AbortSignal` for long scans / trim).
- **Pure helpers** live in `src/lib/` with a sibling `*.test.ts`. Component tests use `@testing-library/preact` with a per-file `/** @vitest-environment happy-dom */` directive.
- Keep diffs focused; avoid drive-by refactors and unrelated files.

See [`AGENTS.md`](AGENTS.md) and the OKF v0.3 knowledge bundle at [`docs/knowledge/index.md`](docs/knowledge/index.md) for the full architecture map, domain concepts (connected root, SQLite `degu.db` and `index.json` storage, URL-hash routing), and conventions.

## Workflow

1. **Open an issue first** for non-trivial changes (new features, API/data-format changes, anything touching `index.json` schema or the trim pipeline). Drive-by typo fixes can skip straight to a PR.
2. **Branch + PR** against `main`. Fill in the PR template (what / why / testing / checklist).
3. **Sign off your commits** with `git commit -s` — every commit must carry a `Signed-off-by:` trailer (Developer Certificate of Origin, [developercertificate.org](https://developercertificate.org)). PRs without sign-off will be asked to amend.
4. **Update `AGENTS.md` and `docs/knowledge/`** if you change architecture, add a new module under `src/lib/`, or introduce new conventions.

## Licensing of contributions

degu is licensed under **AGPL-3.0-or-later**. By submitting a contribution you agree that it is licensed under the same terms. There is **no CLA** — the DCO sign-off (`-s`) is the only attestation required.

## Reporting security issues

Don't open a public issue for vulnerabilities. See [`SECURITY.md`](SECURITY.md).
