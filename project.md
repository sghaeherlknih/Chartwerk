# chartwerk

Self-hosted charting platform: live market charts with indicators, drawing tools, watchlists,
alerts, bar replay, paper trading and a strategy tester. Web UI for desktop and phone.

## Services

| Service | Role | Port | Reachable |
|---|---|---|---|
| `chartwerk-frontend` | Next.js (standalone) — UI and `/api/*`, `/auth/*` rewrites | 3000 | public (via the hosting platform) |
| `chartwerk-backend` | Go (chi) REST API — auth boundary, market data, user data | 3100 | internal only |
| `chartwerk-db` | PostgreSQL 18 | 5432 | internal only |

## External services

- Binance public market-data REST API (no API key, read-only market data). The backend is the
  only component that calls it; the hosts are fixed in the backend configuration.

## Stack

Next.js + TypeScript + Tailwind CSS + Shadcn · Go (chi) · REST · PostgreSQL · Docker Compose.

## Data

User accounts (username, password hash), sessions, watchlists, chart layouts, drawings, alerts,
paper-trading records and saved scripts live in PostgreSQL. Market data is fetched on demand and
cached in memory only.
