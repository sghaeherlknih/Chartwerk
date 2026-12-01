# Project Memory

Dated one-line decisions and findings with their reason. No secrets, no PII, no approvals.

- 2026-12-01 — Service slug is `chartwerk` (see `.app-name`); the project lives in this folder — no automation-created repo or `project.md` existed.
- 2026-12-01 — Product focus: charts as live as possible plus analysis tools that are paywalled elsewhere; paper trading, screener and script editor are secondary.
- 2026-12-01 — Market data comes from the Binance public market-data API (crypto only, no API key) — official and key-free; stocks/forex follow later as a second provider.
- 2026-12-01 — Accounts: username + password, no e-mail address — keeps PII to one field; registration needs a code from an env var and is off when the code is empty.
- 2026-12-01 — No password reset and no push notifications — both need outbound messaging, which guardrails.md excludes unless explicitly requested.
- 2026-12-01 — Migration tool: `golang-migrate`, up-only timestamped SQL files in `backend/migrations/` — rule default (database-migrations.md).
- 2026-12-01 — i18n library: `next-intl`, locales `de` (default) and `en` (fallback) — rule default (i18n.md).
- 2026-12-01 — Data-layer tests target a disposable PostgreSQL from `docker-compose.test.yaml` (host port 127.0.0.1:55432) — rule default (testing.md).
- 2026-12-01 — Chart rendering uses `lightweight-charts` (Apache-2.0) — avoids an own chart engine incl. touch gestures; its licence requires a visible attribution link to tradingview.com in the app.
- 2026-12-01 — Go module path is the neutral `backend` — keeps company/product identity out of import paths (modularity.md).
- 2026-12-01 — Git: work happens on `feature/chartwerk-grundaufbau` with one local commit per milestone; `main` is never committed to or pushed by the agent (guardrails.md).
