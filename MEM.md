# Project Memory

Dated one-line decisions and findings with their reason. No secrets, no PII, no approvals.

- 2026-12-01 — Service slug is `chartwerk` (see `.app-name`); the project lives in this folder — no automation-created repo or `project.md` existed.
- 2026-12-01 — Product focus: charts as live as possible plus analysis tools that are paywalled elsewhere; paper trading, screener and script editor are secondary.
- 2026-12-01 — Market data comes from the Binance public market-data API (crypto only, no API key) — official and key-free; stocks/forex follow later as a second provider.
- 2026-12-01 — Accounts: username + password, no e-mail address — keeps PII to one field; registration needs a code from an env var and is off when the code is empty.
- 2026-12-01 — No password reset and no push notifications — both need outbound messaging, which guardrails.md excludes unless explicitly requested.
- 2026-12-01 — Migration tool: `golang-migrate`, up-only timestamped SQL files in `backend/migrations/` — rule default (database-migrations.md).
- 2026-12-01 — i18n library: `next-intl`, locales `de` (default) and `en` (fallback) — rule default (i18n.md).
- 2026-12-01 — Data-layer tests target a disposable PostgreSQL from `docker-compose.test.yaml` (host port 127.0.0.1:55442; frontend 3010, backend 3110 — other local projects already use 55432, 3000 and 3100) — rule default (testing.md).
- 2026-12-01 — Chart rendering uses `lightweight-charts` (Apache-2.0) — avoids an own chart engine incl. touch gestures; its licence requires a visible attribution link to tradingview.com in the app.
- 2026-12-01 — Go module path is the neutral `backend` — keeps company/product identity out of import paths (modularity.md).
- 2026-12-01 — Git: work happens on `feature/chartwerk-grundaufbau` with one local commit per milestone; `main` is never committed to or pushed by the agent (guardrails.md).
- 2026-12-01 — Visual direction (user reference screenshot): near-black blue-tinted ground with a dot grid, amber as the only accent, square corners, 1px slate borders, corner brackets on focus cards, geometric grotesk for headings/body, letter-spaced uppercase monospace for labels; dark theme only for now.
- 2026-12-01 — Live data: the backend reads the Binance WebSocket market-data stream (`github.com/coder/websocket`) and relays it to browsers via Server-Sent Events — "as live as possible" is the product's core; REST stays for history and as fallback.
- 2026-12-01 — Fonts: Space Grotesk and JetBrains Mono from `@fontsource-variable/*` (OFL), bundled and served by the frontend — matches the reference design without any request to a font CDN.
- 2026-12-01 — `vite` and `@testing-library/dom` are dev dependencies only because `vitest` and `@testing-library/react` require them as peers.
- 2026-12-01 — Roadmap order after the first live chart: unlimited indicators, drawing tools, second-based and custom timeframes, volume profile, multi-chart layouts, bar replay, alerts, multiple watchlists, CSV export; paper trading, strategy tester, script editor and screener come last — follows the product focus.
- 2026-12-01 — Hosting target for this project: the user's own Proxmox Linux VM with a self-managed Traefik (not the Coolify platform from stack.md) — compose still carries no Traefik labels, ports or networks (deployment.md); routing is configured in Traefik itself on the VM and documented in the README.
- 2026-12-01 — The tool will be shared with a colleague, so it needs simple user management: admin role, list/create/disable/delete users, password reset by the admin — planned for M2; also replaces the missing e-mail password reset.
- 2026-12-01 — Local Node is 24.14.0 while jsdom 31.0.1 asks for >=24.15.0 (npm EBADENGINE warning) — watch for test-runner problems; containers use node:26-alpine.
- 2026-12-01 — TypeScript pinned to 6.0.3 instead of 7.0.2: typescript-eslint 8.74.0 (via eslint-config-next) supports only <6.1; move to 7 in its own change once it does (user approved).
- 2026-12-01 — Accounts: the admin creates all accounts with a start password that must be changed at first login; `SETUP_CODE` only allows creating the very first admin while no user exists — supersedes "registration with code for everyone".
- 2026-12-01 — No second factor for now (password + brute-force limits); passkey or TOTP can follow as its own change — user decision, the tool holds play money only.
- 2026-12-01 — Network path on the VM: Internet -> Traefik -> frontend, no Cloudflare. Client IP comes from `X-Real-Ip`, which Traefik overwrites for untrusted sources, so `CLIENT_IP_HEADER=X-Real-Ip` (not CF-Connecting-IP).
- 2026-12-01 — The shadcn CLI (4.23.1) rewrites `import { cn } from "@/lib/utils"` to a package named `cn` and adds it to package.json — after every `shadcn add`, uninstall `cn` and restore the import.
- 2026-12-01 — `get-nonce` 1.0.1 is a direct dependency: Radix's scroll lock injects a <style> element at runtime and takes its CSP nonce from get-nonce; the root layout passes the per-request nonce (user approved instead of relaxing style-src).
- 2026-12-01 — On this Windows host, Python's pathlib.write_text writes CRLF; scripted edits must pass newline="\n" (repo is LF via .gitattributes).
- 2026-12-01 — Binance stream payloads use keys that differ only in case (l/L, v/V, t/T); encoding/json matches case-insensitively, so stream payloads are parsed through exact-key maps (internal/market/hub.go). Test fixtures must contain the full payload.
- 2026-12-01 — SSE passes the Next.js rewrite unbuffered when the backend sends Cache-Control: no-cache, no-transform (verified end to end with real Binance data).
- 2026-12-01 — Go's race detector needs cgo, which is off on this Windows host; concurrency is covered by deterministic tests instead.
- 2026-12-01 — User directive: the user's own instructions override the ClaudeRails deployment rules for this project; secrets and auth weakening stay non-negotiable (guardrails.md).
- 2026-12-01 — Hosting like the user's btctracker: base `docker-compose.yaml` without labels/ports; committed `docker-compose.server.yaml` attaches only the frontend to the external Traefik network (`default` must stay listed) with labels from .env (CHARTWERK_HOST, TRAEFIK_NETWORK=proxy, TRAEFIK_ENTRYPOINT=websecure, optional TRAEFIK_CERTRESOLVER). Compose project name is fixed to `chartwerk`.
- 2026-12-01 — Verified behind Traefik v3.7.20 locally: routing, __Host- cookie over HTTPS, SSE unbuffered, spoofed X-Real-Ip overwritten (31st login from "different" IPs -> 429). Docker Engine 29 needs Traefik >= v3.6; v3.3 cannot read the Docker API there.
- 2026-12-01 — lightweight-charts' attribution logo injects a <style> without the CSP nonce; it is disabled (attributionLogo: false) and the workspace shows its own link to tradingview.com, with the licence notice in frontend/NOTICE.
