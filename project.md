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
  only component that calls it; the hosts are fixed in the backend configuration. Spot data comes
  from `data-api.binance.vision` and `data-stream.binance.vision`; the open interest history of
  perpetual futures for the liquidation heatmap from `fapi.binance.com`
  (`/futures/data/openInterestHist`, public). For the order book heatmap the backend reads the
  order books of the pairs in `ORDERBOOK_SYMBOLS` (default `BTCUSDT,ETHUSDT`, at most 5, `off`
  disables) once a minute (`/api/v3/depth`, request weight 250 each). For a lookback beyond the
  provider's month, the backend also records the hourly open interest of the perpetuals in
  `FUTURES_SYMBOLS` (default `BTCUSDT,ETHUSDT`, at most 20, `off` disables) from
  `/futures/data/openInterestHist` on `fapi.binance.com`: about one request an hour per contract,
  the provider's month on the first start. No new host. For the liquidation markers the backend
  keeps one WebSocket connection to `fstream.binance.com` (`/market/stream`, public, no key) with the
  `<contract>@forceOrder` streams of the contracts in `FUTURES_SYMBOLS` and stores the forced
  liquidations it reports (at most the largest per contract and second). For the derivatives
  indicators it reads, on demand and cached for a minute, the funding history
  (`/fapi/v1/fundingRate`), the current funding estimate (`/fapi/v1/premiumIndex`) and the premium index
  bars (`/fapi/v1/premiumIndexKlines`) of the perpetual behind a pair from `fapi.binance.com`. No new host.
- Alpaca Market Data API (`data.alpaca.markets` REST, `stream.data.alpaca.markets/v2/iex`
  WebSocket), optional: US stock bars, snapshots and live trades of the free IEX feed, plus the
  read-only asset list of the Alpaca trading API (`paper-api.alpaca.markets`, or
  `api.alpaca.markets` for live trading keys) once a day for the stock catalog. Stock alerts read
  snapshots every 20 seconds during regular US trading hours (shared with the ticker cache). Off unless
  `ALPACA_KEY_ID` and `ALPACA_SECRET_KEY` or `ALPACA_EXTRA_KEYS` are set; requests and live
  symbols are spread over all keys. The hosts are fixed in the backend configuration and the keys
  are Confidential (logs name a key by its position only).
- BTCTracker on the same server, optional: the backend reads the owner's held bitcoin purchases
  (time, satoshis, cost in EUR and USD, estimated flag, tax-free date) from BTCTracker's bridge
  (`GET /bridge/v1/lots`, bearer token `BTCTRACKER_TOKEN`) over the external Docker network
  `chartwerk-bridge` (`docker-compose.btctracker.yaml`, backend only), at most once a minute. The lots
  are Confidential: kept in memory, never logged, served only to the account `BTCTRACKER_USER`. Off
  unless `BTCTRACKER_URL`, `BTCTRACKER_TOKEN` and `BTCTRACKER_USER` are set.
- Web Push services of the browser vendors (Google FCM, Apple, Mozilla, Microsoft WNS), optional:
  the backend posts end-to-end encrypted notifications to the subscription endpoints browsers
  registered, restricted to an allowlist of these hosts. Off unless `PUSH_VAPID_PRIVATE_KEY` and
  `PUSH_SUBJECT` are set.
- Public market-data REST APIs of further derivatives venues (no API key, read-only), for the
  derivatives indicators that sum all venues: Bybit (`api.bybit.com`: `/v5/market/tickers`,
  `/v5/market/open-interest`), OKX (`www.okx.com`: `/api/v5/public/open-interest`,
  `/api/v5/public/funding-rate`, `/api/v5/rubik/stat/contracts/open-interest-history`), Hyperliquid
  (`api.hyperliquid.xyz`: `POST /info` with the fixed body `metaAndAssetCtxs`) and Deribit
  (`www.deribit.com`: `/api/v2/public/get_book_summary_by_instrument`), plus Binance's
  `/fapi/v1/openInterest` and `/fapi/v1/fundingInfo` on `fapi.binance.com`. The backend reads the
  perpetuals of the base assets in `DERIVATIVES_ASSETS` (default `BTC,ETH`, at most 5, `off` disables
  and then calls none of these four hosts) every five minutes, about a dozen requests per asset, and
  the venues' open interest history of about a month on the first start. The hosts are fixed in the
  backend configuration.
- Coinbase Exchange public market-data REST API (`api.exchange.coinbase.com`, no API key, read-only):
  candles of `<base asset>-USD` (`/products/<product>/candles`) for the Coinbase premium indicator,
  on demand while a chart shows it (up to eleven requests per chart and minute, cached for a minute).
  The quarterly basis indicator reads `/futures/data/basis` on `fapi.binance.com` on demand. Nothing of
  either is stored.
- Coinbase candles are cached in pages of 300 aligned to the page span (2026-12-10): pages whose candles
  have all closed are kept six hours, the newest page a minute, so after the first chart load a reload or
  another chart of the same asset reads only the newest page (one request a minute).

## Stack

Next.js + TypeScript + Tailwind CSS + Shadcn · Go (chi) · REST · PostgreSQL · Docker Compose.

## Data

User accounts (username, password hash), passkeys (public keys only), recovery-code hashes,
sessions (with a coarse browser/system label, never the raw User-Agent), watchlists, chart layouts, drawings, alerts,
paper-trading records, saved scripts and Web Push subscriptions live in PostgreSQL. Market data is fetched on demand and
cached in memory, except the recorded order books of the configured pairs (summed per price bucket, Public,
deleted after 7 days). The recorded hourly open interest of the configured perpetuals is Public market data
too and is deleted after 400 days. So are the recorded liquidations of these perpetuals (contract, time,
side, price, quantity; table `liquidations`). The recorded open interest and funding of the configured
base assets on all venues (table `derivatives_readings`) are Public market data as well: five-minute rows
for 30 days, hourly rows for 400 days.

## Hosting

Home VM (Proxmox, Linux) with the user's own Traefik (Docker provider, HTTPS entrypoint, external
proxy network). Started with
`docker compose -f docker-compose.yaml -f docker-compose.server.yaml up -d --build`; only
`chartwerk-frontend` joins the Traefik network. Public hostname, network and entrypoint come from
`.env` (`CHARTWERK_HOST`, `TRAEFIK_NETWORK`, `TRAEFIK_ENTRYPOINT`, `TRAEFIK_CERTRESOLVER`).
