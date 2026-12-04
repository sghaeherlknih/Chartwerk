# Offene Arbeiten: Liquidität

Stand 2026-12-04, Branch `feature/chartwerk-grundaufbau`. Übergabe einer unterbrochenen Arbeit, damit sie
auf einem anderen Gerät weitergehen kann. Diese Datei löschen, sobald alles hier erledigt ist.

Ausgewählt waren vier Verbesserungen. Zwei sind fertig, eine ist halb gebaut, eine ist offen.

| Punkt | Stand |
|---|---|
| Kleinkram aufräumen | fertig (`c194b90`) |
| Liquidations-Heatmap für Paare ohne eigenes Perpetual (BTCEUR nimmt BTCUSDT) | fertig (`32fe637`) |
| Längerer Rückblick der Liquidations-Heatmap | Backend steht, Frontend und Doku fehlen |
| Echte Liquidationen einzeichnen | nicht begonnen |

Die beiden fertigen Commits sind getestet (Frontend- und Backend-Suite), aber noch nicht im laufenden Stack
angesehen. Das steht unter „Live-Prüfung“.

## 1. Längerer Rückblick

Ziel: Binance bewahrt den Open Interest nur einen Monat auf. Das Backend zeichnet ihn deshalb selbst auf,
und die Liquidations-Heatmap kann so weit zurückblicken, wie die Aufzeichnung reicht (geplant: bis 365 Tage).

### Schon gebaut (Backend)

- Einstellung `FUTURES_SYMBOLS`: Perpetual-Kontrakte, deren Open Interest aufgezeichnet wird. Standard
  `BTCUSDT,ETHUSDT`, höchstens 20, `off` schaltet ab. Steht in `.env.example` und `docker-compose.yaml`.
  `ORDERBOOK_SYMBOLS` und `FUTURES_SYMBOLS` teilen sich `envReader.symbolList` in `config.go`.
- Migration `20261204090000_create_open_interest_readings`: Tabelle `open_interest_readings`
  (`symbol`, `taken_at`, `open_interest`, `value`), eine Zeile je Kontrakt und Stunde.
- `store/openinterest.go`: `SaveOpenInterest` (Upsert), `NewestOpenInterest`, `OpenInterestReadings`
  (jede n-te Stunde, ab der Unix-Epoche gezählt), `DeleteOpenInterestBefore`. Mit Tests.
- `market/openinterest.go`: `OpenInterestRecorder`. Er läuft alle 5 Minuten, fragt aber nur, solange der
  Messwert der laufenden Stunde fehlt (also etwa eine Anfrage je Stunde und Kontrakt). Beim ersten Start
  holt er den Monat des Anbieters nach (744 Stundenwerte), nach einer Pause nur die fehlenden Stunden.
  Aufbewahrung 400 Tage, Aufräumen stündlich. Ausfälle loggt er einmal beim Beginn und einmal bei der
  Erholung.
- `market/futures.go`: `Futures.OpenInterest` beantwortet Perioden ab `1h` für aufgezeichnete Kontrakte
  aus der Datenbank. Ist dort noch nichts, fragt es wie bisher den Anbieter. Kürzere Perioden kommen immer
  vom Anbieter. Ein Datenbankfehler wird durchgereicht, nicht verschluckt.
- `GET /api/v1/market/open-interest` liefert zusätzlich `recorded` (ob der Kontrakt aufgezeichnet wird).
- Ein Handler-Test deckt den Weg Anbieter → Recorder → Datenbank → Antwort ab
  (`TestRecordedContractsAnswerFromTheirRecording`).

### Noch offen

- Unit-Tests für den Recorder (`market/openinterest_test.go`), mit einem Speicher im Arbeitsspeicher und dem
  vorhandenen `newFakeFutures`:
  - erster Lauf fragt 744 Werte in zwei Seiten (500 und 244),
  - zweiter Lauf in derselben Stunde fragt nichts,
  - nach zwei Stunden Pause fragt er `limit=3`,
  - Ausfall wird einmal gemeldet und einmal die Erholung,
  - ein Kontrakt, den der Anbieter nicht kennt, wird als Fehler gemeldet (`errNoPerpetual`),
  - `cleanup` löscht vor `jetzt − 400 Tage`,
  - `Futures.OpenInterest`: `1h` und `4h` aus dem Speicher, `15m` vom Anbieter, Rückfall bei leerem Speicher.
- Frontend:
  - `liquidationWindow(days)` in `features/liquidity/liquidation-model.ts` erweitern: bis 29 Tage wie bisher
    (`5m`, `15m`, `1h`), bis 150 Tage `4h`, bis 365 Tage `12h`. Anfragen sind auf 1000 Messwerte und
    1000 Kerzen begrenzt, deshalb diese Stufen.
  - Eingabe `days` in `features/indicators/definitions/liquidity.ts`: Maximum von 29 auf 365.
  - `OpenInterestResponse` um `recorded: boolean` ergänzen (`features/liquidity/types.ts`).
  - Hinweis in der Legende (`RenderedIndicator.note`), wenn die Daten kürzer zurückreichen als gewünscht.
    Zwei Texte in `locales/de.json` und `en.json`: Aufzeichnung ist noch jung („Die Daten reichen 34 Tage
    zurück.“), oder der Kontrakt wird gar nicht aufgezeichnet („… SOLUSDT wird nicht aufgezeichnet.“).
    Den vorhandenen Hinweis „Geschätzt aus dem Perpetual …“ damit kombinieren.
  - `estimateLiquidations` gegen Lücken härten: Zwischen zwei Messwerten alle Kerzen berücksichtigen, nicht
    nur die eine mit `barAt.get(previous.time)`. Erreichte Levels für alle diese Kerzen löschen und neue
    Positionen über deren gemeinsame Spanne verteilen. Lücken entstehen, wenn das Backend länger als einen
    Monat aus war oder der Anbieter einzelne Werte auslässt.
  - Tests: Modell (Fenster, Lücke), Hook (Anfrage mit `4h`, beide Hinweise), Maximum der Eingabe.
- Doku:
  - `README.md`: Funktionstabelle („bis 29 Tage zurück“), eigener Abschnitt zur Aufzeichnung wie bei
    „Orderbuch-Heatmap“, Punkt unter „Grenzen“ (Historie wächst ab der Installation, plus der Monat, den
    Binance nachliefert).
  - `project.md` (nur anhängen): stündliche Aufzeichnung von `/futures/data/openInterestHist` für die
    Kontrakte in `FUTURES_SYMBOLS`. Kein neuer Host.
  - `MEM.md`: Eintrag, sobald das Frontend steht.

## 2. Echte Liquidationen einzeichnen

Ziel: Das Backend zeichnet echte Zwangsliquidationen von Binance Futures auf, der Chart zeigt sie als
Markierungen. Noch nichts gebaut.

Neuer ausgehender Host `fstream.binance.com` (WebSocket). Er wurde mit der Auswahl dieses Punkts
gewünscht. Er muss in `project.md` und im README bei den Marktdaten-Adressen ergänzt werden.

Aus der Binance-Doku (gelesen am 2026-12-04, vor dem Bauen noch einmal prüfen):

- Kombinierter Stream: `wss://fstream.binance.com/market/stream?streams=btcusdt@forceOrder/ethusdt@forceOrder`.
  Symbole klein geschrieben. Nachrichten kommen als `{"stream":"…","data":{…}}`. Die alten Adressen ohne
  `/market` sind seit 2026-04-23 abgeschaltet.
- Nutzdaten: `{"e":"forceOrder","E":<ms>,"o":{"s":"BTCUSDT","S":"SELL","q":"0.014","p":"9910","ap":"9910",
  "X":"FILLED","l":"0.014","z":"0.014","T":<ms>}}`. `ap` ist der Durchschnittspreis, `z` die ausgeführte
  Menge, `T` die Handelszeit.
- Je Symbol kommt höchstens eine Liquidation je Sekunde, und zwar die größte. Die Daten sind also eine
  Stichprobe, keine vollständige Liste. Das gehört unter „Grenzen“ ins README.
- Welche Seite was bedeutet, steht nicht in der Doku. Üblich ist: `SELL` heißt, ein Long wurde liquidiert.
- Verbindung: höchstens 24 Stunden, der Server pingt alle 3 Minuten und trennt ohne Pong nach 10 Minuten,
  höchstens 1024 Streams je Verbindung.
- Eine Historie per REST gibt es nicht. Aufgezeichnet wird also erst ab der Installation.

Geplanter Aufbau:

- Recorder über WebSocket für die Kontrakte aus `FUTURES_SYMBOLS`, mit Wiederverbinden. Vorlage ist
  `market/hub.go` (`github.com/coder/websocket` ist schon eingebunden). Eigene Einstellung für die
  Stream-Adresse in `config.go`, damit Tests den Fake-Anbieter nutzen.
- Tabelle `liquidations` (Kontrakt, Zeit, Seite, Preis, Menge) mit Aufbewahrungsfrist und Migration mit
  Datenklasse „Public“.
- Endpunkt, etwa `GET /api/v1/market/liquidations`, je Chartkerze und Seite zusammengefasst. Eingaben
  prüfen wie bei `OrderBook` in `handlers/market_liquidity.go`, Route in `contracts/routes.json` eintragen.
- Paar → Kontrakt über die vorhandene Zuordnung (`perpetualsFor` und der Cache in `market/futures.go`).
  Bei Paaren in anderer Währung (BTCEUR) passt der USDT-Preis nicht in den Chart: Markierung dann am Tief
  der Kerze (Long liquidiert) oder am Hoch (Short liquidiert) statt am echten Preis.
- Frontend: neuer Indikator in der Kategorie „Liquidität“, Markierungen nach Größe, Texte in beiden Sprachen.
- Tests: Stream über `fakemarket.Provider.Push`, Store gegen die Wegwerf-Datenbank, Handler, Frontend.

## 3. Live-Prüfung

Im Stack aus `docker-compose.yaml` und `docker-compose.test.yaml` ansehen:

- BTCEUR zeigt die Liquidations-Heatmap mit dem Hinweis „Geschätzt aus dem Perpetual BTCUSDT.“ (`32fe637`).
- Lange Hinweise in der Indikator-Legende brechen um, statt abgeschnitten zu werden (`c194b90`).
- `open_interest_readings` füllt sich nach dem Start mit etwa 720 Zeilen je Kontrakt, danach eine je Stunde.
- Heatmap mit 8 bis 29 Tagen auf BTCUSDT sieht aus wie vorher. Diese Anfragen kommen jetzt aus der
  Datenbank.
- Nach dem Frontend-Teil: Rückblick über 29 Tage, Hinweis in der Legende, Handybreite.
- Keine Fehler in der Browser-Konsole, keine `ERROR`-Zeilen im Backend-Log.
