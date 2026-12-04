# Offene Arbeiten: Liquidität

Stand 2026-12-04, Branch `feature/liquidations-lookback`. Diese Datei löschen, sobald alles hier erledigt ist.

Gebaut sind alle vier Punkte der Auswahl: Kleinkram (`c194b90`), Heatmap für Paare ohne eigenes Perpetual
(`32fe637`), längerer Rückblick (`017678b`, `07a31e2`) und echte Liquidationen (`1044cf0`, `9b396f8`). Offen
ist nur noch, was auf dem zweiten Gerät nicht ging: Dort blockiert Smart App Control frisch gebaute
Programme, und Docker gibt es nicht. Die Go-Tests liefen deshalb als WebAssembly, und von dort ist keine
Datenbank erreichbar.

## 1. Backend-Tests mit Datenbank

Auf einem Rechner mit Docker die ganze Backend-Suite laufen lassen (`scripts/test-backend.ps1`, oder gegen
einen Wegwerf-Container `postgres:18` auf einem anderen Port, siehe `MEM.md`). Geschrieben, aber nie gelaufen:

- `store/liquidations_test.go`: Summen je Periode und Seite, doppelte Liquidation nur einmal, Löschen nach
  der Frist, Grenzen der Tabelle.
- `handlers/market_liquidity_test.go`: die vier Liquidations-Tests (`TestRecordedLiquidationsAreSummedPerBarAndSide`
  und folgende). Sie prüfen auch, dass der Recorder die Stream-Adresse
  `/market/stream?streams=btcusdt@forceOrder` aufruft.
- Alle übrigen Tests, die PostgreSQL brauchen (`store`, `handlers`, `app`, `accounts`, `alerts`, `database`).
  Ohne Datenbank sind alle anderen Pakete grün, `go vet` für linux/amd64 auch. Die SQL-Abfragen der
  Liquidationen wurden mit psql gegen die Migration geprüft.

## 2. Live-Prüfung im Stack

Im Stack aus `docker-compose.yaml` und `docker-compose.test.yaml` ansehen:

- `open_interest_readings` füllt sich nach dem Start mit etwa 720 Zeilen je Kontrakt, danach eine je Stunde.
- Heatmap mit 8 bis 29 Tagen auf BTCUSDT sieht aus wie vorher. Diese Anfragen kommen jetzt aus der Datenbank.
- `liquidations` füllt sich (bei ruhigem Markt nur einzelne Zeilen je Minute). Der Indikator „Echte
  Liquidationen“ zeigt sie auf BTCUSDT. Kein `market.liquidations_failed` im Backend-Log, ausgenommen kurz
  bei einem Netzausfall, und dann gefolgt von `market.liquidations_recovered`.
- Keine Fehler in der Browser-Konsole, keine `ERROR`-Zeilen im Backend-Log.

Schon erledigt, mit `next dev` gegen ein Mock-Backend mit synthetischen Daten: Marker, Legende und
Einstellungen der echten Liquidationen (BTCUSDT, BTCEUR am Tief oder Hoch, ETHBTC nicht aufgezeichnet,
Wochenkerzen), der Hinweis „Geschätzt aus dem Perpetual BTCUSDT.“ auf BTCEUR, ein Rückblick von 60 Tagen mit
`4h` und dem Hinweis auf die kürzere Aufzeichnung, Umbruch langer Hinweise, Handybreite. Gegen Binance
selbst geprüft: Adresse und Format des Streams, und dass er Pings des Clients beantwortet.
