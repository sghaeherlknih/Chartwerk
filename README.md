# Chartwerk

Selbst gehostete Chart-Plattform für Krypto, US-Aktien sowie Gold, Silber und Kupfer: Live-Kurse von Binance (ohne API-Key) und
optional von Alpaca (kostenlose Schlüssel), Indikatoren, Zeichenwerkzeuge, Alarme, Paper-Trading,
Strategietester, eigene Skripte und Screener. Anmeldung mit Passwort und Passkey,
Nutzerverwaltung, Weboberfläche für PC und Handy, am Handy als App installierbar und mit Push-Mitteilungen.

## Funktionen

| Bereich | Was es gibt |
|---|---|
| **Charts** | Live-Kerzen per Server-Sent Events. Zeitrahmen von 1 Sekunde bis 1 Monat, dazu eigene wie 5s, 45m, 10h oder 2W (aus kleineren Kerzen gebaut). Acht Darstellungen (Kerzen, Hohlkerzen, Balken, Linie, Stufenlinie, Fläche, Baseline, Heikin Ashi). Skala automatisch, logarithmisch oder in Prozent. Den Chart in alle Richtungen ziehen: nach oben oder unten verschiebt die Preise und schaltet die automatische Skala aus (**A** schaltet sie wieder ein). Mausrad über der Preisachse streckt die Preise. Ältere Kerzen laden beim Zurückscrollen nach. |
| **Rohstoffe** | Gold (XAUUSDT), Silber (XAGUSDT) und Kupfer (COPPERUSDT) als Perpetual-Kontrakte von Binance Futures, in USDT und rund um die Uhr, live wie Krypto-Paare. Die Suche findet sie über das Kürzel oder den Namen, deutsch oder englisch („Gold“, „Silber“, „Kupfer“), mit der Marke „Rohstoff“; die Legende nennt den Namen. Zeitrahmen ab 1 Minute (auch eigene wie 45m oder 2W), dazu Funding-Rate, Premium und Open Interest des Kontrakts, Volumen-Delta und CVD, Watchlists und Preis-Alarme. Was es nur für Kryptowährungen gibt (Basis, Coinbase Premium, die Indikatoren aller Börsen, Liquiditäts-Heatmaps, echte Liquidationen), Paper-Trading und Screener fehlen bei Rohstoffen. |
| **Layouts** | 1, 2 nebeneinander, 2 übereinander oder 4 Charts, jeder mit eigenem Symbol, Zeitrahmen und Indikatoren. Am Handy Umschalten per Reiter. |
| **Indikatoren** | 32 Stück: SMA, EMA, WMA, HMA, VWMA, VWAP, Bollinger, Keltner, Donchian, Envelope, Ichimoku, Parabolic SAR, Supertrend, ADX, Aroon, RSI, MACD, Stochastik, Stoch-RSI, CCI, Williams %R, Momentum, ROC, Awesome Oscillator, ATR, realisierte Volatilität, MFI, OBV, CMF, Volumen-Delta, CVD und Volumenprofil des sichtbaren Bereichs. Jeweils mit Einstellungen und Farben. Die realisierte Volatilität ist die Standardabweichung der logarithmischen Renditen über die eingestellte Zahl Kerzen, aufs Jahr gerechnet mit so vielen Kerzen, wie der Markt im Jahr hat (aus den geladenen Kerzen ermittelt: rund um die Uhr bei Krypto, nur Handelszeiten bei Aktien), in %. Volumen-Delta und CVD (kumuliertes Volumen-Delta) zeigen, wie viel Taker gekauft minus verkauft haben, nur für Krypto-Paare. Indikatoren unter dem Chart können sich ein Fenster teilen: in ihren Einstellungen unter „Fenster“ das Fenster darüber wählen, mit dessen Skala oder mit einer eigenen (ohne Achse, die Werte stehen in der Legende). Ein Doppelklick oder Doppeltipp auf ein Fenster vergrößert es, ein zweiter oder einer auf den Preis stellt alle wieder her. |
| **Derivate** | Daten des Binance-Perpetuals zum Krypto-Paar, je in einem eigenen Fenster (oder zusammengelegt, siehe Indikatoren), im Indikator-Menü unter „Derivate“. **Funding-Rate:** in % je 8 Stunden (Kontrakte mit 1- oder 4-Stunden-Abrechnung umgerechnet), grün positiv (Longs zahlen), rot negativ; nach der letzten Abrechnung die laufende Schätzung. Wahlweise aufs Jahr gerechnet (drei Abrechnungen am Tag, 365 Tage). Historie ab 2019. **Premium:** wie weit das Perpetual über (positiv) oder unter dem Indexpreis handelt, in %, zum Schluss jeder Kerze; Historie ab 2019, nicht für Sekunden-Kerzen. **Open Interest:** offene Kontrakte in Einheiten der Basiswährung (BTC) oder wahlweise als ihr Wert zum Schlusskurs jeder Kerze in der Kurswährung (USDT), wie bei der Heatmap 30 Tage von Binance, für die aufgezeichneten Kontrakte länger. Paare ohne eigenes Perpetual nehmen das USDT-Perpetual der Basiswährung; die Legende nennt es dann. **Basis:** wie weit der Quartalskontrakt von Binance über dem Indexpreis handelt, aufs Jahr gerechnet, in %; anders als ein Perpetual hat er kein Funding, sein Aufschlag ist der Preis für Hebel bis zum Verfall. Kurz vor dem Verfall springt der aufs Jahr gerechnete Wert stark; die Einstellung „Glättung“ zeigt den Durchschnitt der letzten Kerzen (1 = ungeglättet). **Coinbase Premium:** der Schlusskurs der Basiswährung bei Coinbase (in Dollar) gegen den bei Binance (in USDT), in %, grün wenn Coinbase teurer ist; gilt als Zeichen für Nachfrage aus den USA. Nicht für Sekunden-Kerzen. **Open Interest (alle Börsen):** die Summe der Perpetuals der Basiswährung auf Binance (USDT und USDC), Bybit, OKX, Hyperliquid und Deribit als dicke Linie, dazu jede Börse einzeln, in Einheiten der Basiswährung oder als Wert und überall eine Seite gezählt. **Open-Interest-Veränderung (alle Börsen):** um wie viel der Open Interest je Kerze gestiegen (grün) oder gefallen (rot) ist, nur über die Börsen, die in beiden Kerzen gemeldet haben, damit eine hinzukommende oder ausfallende Börse nicht wie neue oder geschlossene Positionen aussieht; als Wert gerechnet mit dem Schlusskurs der Kerze. **Funding-Rate (alle Börsen):** die Funding-Raten dieser Kontrakte je 8 Stunden oder aufs Jahr gerechnet, nach Open Interest gewichtet. **OIWAP (alle Börsen):** eine Linie auf dem Kurs: der Durchschnitt des typischen Preises (Hoch + Tief + Schluss) / 3 der letzten Kerzen, jede gewichtet mit dem Open Interest, der in ihr eröffnet oder geschlossen wurde (Betrag der Veränderung oben). Sie zeigt, wo sich Positionen zuletzt aufgebaut haben, wie der VWAP für das Volumen. Die Daten dieser vier zeichnet das Backend alle 5 Minuten auf, standardmäßig für BTC und ETH. Meldet eine Börse nicht mehr, nennt die Legende sie („Bybit fehlt gerade.“), denn die Summe sinkt dann. |
| **Liquidität** | Zwei Heatmaps hinter den Kerzen und echte Liquidationen als Markierungen, für Krypto-Paare, im Indikator-Menü unter „Liquidität“. **Liquidations-Heatmap (geschätzt):** wo gehebelte Futures-Positionen vermutlich liquidiert würden, berechnet aus dem Open Interest des Binance-Perpetuals (bis 29 Tage zurück, für die vom Backend aufgezeichneten Perpetuals bis 365 Tage). **Orderbuch-Heatmap:** wo Kauf- und Verkaufsorders im Orderbuch liegen, vom Backend jede Minute aufgezeichnet. Beide mit Kontrast-Regler. Eine Stelle behält ihre Farbe beim Zoomen und Verschieben: Die Farbe hängt nur von ihrem Wert ab, das stärkste Hundertstel aller Zellen ist voll gefärbt. Auf Charts mit kürzeren Kerzen endet eine Liquidationsstufe genau an der Kerze, die sie erreicht hat. **Echte Liquidationen:** Zwangsliquidationen der Binance-Perpetuals, vom Backend aufgezeichnet, als Kreise je Kerze und Seite (rot: Longs liquidiert, grün: Shorts), groß nach Wert und am Durchschnittspreis; die Legende zeigt die Summen der Kerze unter dem Mauszeiger. Mit Mindestwert und eigenen Farben. |
| **Zeichnen** | 40 Werkzeuge in 8 Gruppen. **Linien:** Trendlinie, Strahl, verlängerte Linie, Info-Linie, Trendwinkel, Pfeil, Horizontale, horizontaler Strahl, Vertikale, Fadenkreuz-Linie. **Kanäle:** Parallel-, Regressionskanal, Pitchfork. **Fibonacci und Gann:** Retracement, trendbasierte Extension, Zeitzonen, Fächer, Gann-Fächer, Gann-Box. **Muster:** XABCD, ABCD, Kopf und Schultern, Elliott-Impuls- und -Korrekturwelle. **Formen:** Rechteck, Ellipse, Kreis, Dreieck, Pinsel, Textmarker. **Text:** Textmarke, Sprechblase, Preismarke. **Messen:** Messen, Preis- und Zeitspanne, Long- und Short-Position. **Volumen:** verankerter VWAP, Volumenprofil für einen festen Bereich. Jede Gruppe merkt sich das zuletzt benutzte Werkzeug; Pfeil, Rechtsklick oder langes Tippen öffnet die ganze Liste. Die Stufen der Fibonacci-Werkzeuge lassen sich anpassen: Wert, Sichtbarkeit und Farbe jeder Stufe, eigene Stufen dazu (höchstens 24). Magnet, Sperren, Rückgängig, gespeichert pro Symbol. |
| **Meine Käufe** | Optional, mit BTCTracker auf demselben Server: Im BTCEUR- und BTCUSD-Chart markiert ein Pfeil jeden noch gehaltenen Bitcoin-Kauf, eine gestrichelte Linie zeigt den Durchschnittskaufkurs. Die Liste „Meine Käufe" unter dem Chart zeigt je Kauf Datum, Menge, Kaufkurs, Kosten, aktuellen Wert, Gewinn oder Verlust in Euro bzw. Dollar und Prozent und ab wann er steuerfrei ist, dazu die Summen. Pfeile und Linie lassen sich ausblenden. Nur für ein Konto. |
| **Watchlists** | Mehrere Listen mit Live-Kursen und 24h-Änderung, sortierbar. |
| **Screener** | Alle gehandelten Paare mit Kurs, 24h-Änderung, Volumen, Tagesspanne und Trades. Filter nach Gegenwährung, Name, Mindestvolumen und Änderung, Sortierung nach jeder Spalte. Aktualisiert sich alle 30 Sekunden. |
| **Alarme** | Preis kreuzt, kreuzt nach oben/unten, über, unter, für Krypto-Paare, Aktien und Rohstoffe. Geprüft im Backend, also auch bei geschlossenem Browser. Meldung in der App mit Ton, auf Wunsch als Systembenachrichtigung, dazu ein Protokoll. Statt auf den Preis auch auf Derivate-Werte aller Börsen, in %: die Funding-Rate (je 8 Stunden, nach Open Interest gewichtet) oder die Veränderung des Open Interest in 1, 4 oder 24 Stunden, z. B. „Funding über 0,05 %“ oder „OI-Veränderung 1 Std. unter -5 %“. Nur für Krypto-Paare, deren Basiswährung aufgezeichnet wird (`DERIVATIVES_ASSETS`, standardmäßig BTC und ETH); das Backend prüft sie bei jeder neuen Aufzeichnung, also alle 5 Minuten. Worauf ein Alarm schaut, lässt sich nachträglich nicht ändern. |
| **Push aufs Handy** | Ausgelöste Alarme und im Hintergrund ausgeführte oder abgelehnte Paper-Orders kommen als Mitteilung aufs Handy oder an den PC, auch wenn Chartwerk geschlossen ist (Web Push). Pro Gerät wählbar, mit Testnachricht und Geräteliste. Ein Tipp auf die Mitteilung öffnet den Chart des Symbols. |
| **Paper-Trading** | Spielgeld-Depot (10.000 USDT, jederzeit zurücksetzbar): Markt-, Limit- und Stop-Orders, Long und Short, Take-Profit und Stop-Loss, Linien im Chart, Historie. Ausgeführt im Backend. |
| **Strategietester** | Sechs eingebaute Strategien oder ein eigenes Skript, getestet auf den geladenen Kerzen. Kennzahlen, Equity-Kurve, Trade-Liste, Gebühren, Stop-Loss/Take-Profit. |
| **Skripte** | Eigene Indikatoren und Signale in der kleinen Sprache ChartScript (Editor mit Prüfung beim Tippen und Kurzreferenz). Ergebnis als Linien im Chart oder als Strategie im Tester. |
| **Bar-Replay** | Chart ab einem gewählten Zeitpunkt Kerze für Kerze abspielen. |
| **Export** | Geladene Kerzen samt Indikatorwerten als CSV (Excel-Format oder Standard). |
| **Anmeldung** | Benutzername und Passwort, danach immer ein Passkey (Fingerabdruck, Gesichtserkennung oder Geräte-PIN). Beim ersten Login richtet jeder Nutzer seinen Passkey ein und bekommt zehn Einmal-Wiederherstellungscodes. Unter **Sicherheit** weitere Passkeys hinzufügen, umbenennen und entfernen, neue Codes erzeugen und aktive Sitzungen auf anderen Geräten beenden. Admins setzen die Passkeys anderer Nutzer zurück. |
| **Geräte** | Chart-Einstellungen, Watchlists, Zeichnungen, Alarme, Skripte und Depot liegen auf dem Server und sind auf PC und Handy gleich. |

Tastatur im Chart: `Esc` bricht ab, `Entf` löscht die gewählte Zeichnung, `Strg+Z` / `Strg+Y` für Rückgängig
und Wiederholen, `Alt+A` öffnet einen neuen Alarm am aktuellen Kurs. Rückgängig nimmt die letzte Änderung
zurück, an einer Zeichnung oder an den Indikatoren (hinzufügen, entfernen, ausblenden, Einstellungen,
angewandte Skripte), pro Chart.

## Aufbau

| Container | Aufgabe | Port | Erreichbar |
|---|---|---|---|
| `chartwerk-frontend` | Next.js-Oberfläche, leitet `/api` und `/auth` ans Backend weiter | 3000 | über Traefik |
| `chartwerk-backend` | Go-API: Anmeldung, Nutzer, Marktdaten, Live-Streams, Alarm- und Order-Prüfung | 3100 | nur intern |
| `chartwerk-db` | PostgreSQL 18 | 5432 | nur intern |

Das Backend ist der einzige Dienst, der nach außen telefoniert: zu den öffentlichen Marktdaten-Adressen von
Binance (`data-api.binance.vision`, `data-stream.binance.vision`, für die Liquidations-Heatmap und die
Derivate-Indikatoren und die Rohstoffe `fapi.binance.com`, für die echten Liquidationen und die Live-Kurse der Rohstoffe `fstream.binance.com`), für die Derivate aller Börsen zu Bybit (`api.bybit.com`), OKX
(`www.okx.com`), Hyperliquid (`api.hyperliquid.xyz`) und Deribit (`www.deribit.com`), für die Coinbase Premium zu Coinbase
(`api.exchange.coinbase.com`, nur solange jemand den Indikator im Chart hat) und, wenn Aktien eingeschaltet sind, zu
Alpaca (`data.alpaca.markets`, `stream.data.alpaca.markets`, dazu einmal am Tag `paper-api.alpaca.markets`
oder `api.alpaca.markets` für die Liste der Aktien, nur lesend). Es hält je eine WebSocket-Verbindung und
verteilt die Kurse an alle offenen Charts. Indikatoren, Skripte, Strategietester, Replay und die geschätzte
Liquidations-Heatmap rechnen im Browser.

## Voraussetzungen

- Docker mit Compose (Compose v2)
- Auf dem Server: Traefik v3 mit Docker-Provider, einem HTTPS-Entrypoint und einem externen Docker-Netz
- Mit Docker Engine 29 oder neuer braucht Traefik mindestens v3.6. Ältere Traefik-Versionen erreichen die
  Docker-API dort nicht mehr und übernehmen keine Labels.

## Betrieb auf der VM mit Traefik

Die Datei `docker-compose.yaml` enthält den Stack ohne Ports und Proxy-Labels. `docker-compose.server.yaml`
hängt nur das Frontend an das Traefik-Netz und setzt die Labels. Domain, Netz und Entrypoint kommen aus der
`.env`.

### Erstinstallation

1. Den Code auf die VM bringen, zum Beispiel `git clone` aus deinem eigenen Git-Repository.
2. `.env` aus `.env.example` anlegen und ausfüllen. Werte erzeugen, zum Beispiel:

   ```sh
   openssl rand -hex 24   # DB_PASSWORD
   openssl rand -hex 16   # SETUP_CODE
   ```

   | Variable | Bedeutung | Beispiel |
   |---|---|---|
   | `DB_NAME`, `DB_USER`, `DB_PASSWORD` | Zugang zur mitgelieferten Datenbank | `chartwerk`, `chartwerk`, zufällig |
   | `SETUP_CODE` | einmaliger Code für das erste Admin-Konto, mindestens 16 Zeichen | zufällig |
   | `CHARTWERK_HOST` | öffentlicher Hostname ohne `https://`. Die Passkeys hängen daran (siehe „Passkeys“) | `charts.example.org` |
   | `TRAEFIK_NETWORK` | externes Docker-Netz, das Traefik beobachtet (Standard `proxy`) | `proxy` |
   | `TRAEFIK_ENTRYPOINT` | HTTPS-Entrypoint in deiner Traefik-Konfiguration (Standard `websecure`) | `websecure` |
   | `TRAEFIK_CERTRESOLVER` | optional: Zertifikats-Resolver, falls nicht am Entrypoint gesetzt | `letsencrypt` |

   Netz- und Entrypoint-Namen müssen zu deinem Traefik passen. Das Netz zeigt `docker network ls`. Am besten
   dieselben Werte wie beim btctracker nehmen.
3. Starten:

   ```sh
   docker compose -f docker-compose.yaml -f docker-compose.server.yaml up -d --build
   ```

   Das Backend legt die Datenbanktabellen beim Start selbst an und startet erst, wenn die Datenbank bereit ist.
   `docker compose ps` zeigt nach etwa 30 Sekunden alle drei Container als `healthy`.
4. `https://<CHARTWERK_HOST>` öffnen. Solange kein Konto existiert, erscheint die Ersteinrichtung: Setup-Code,
   Benutzername und Passwort eingeben. Dieses Konto ist Administrator. Danach richtest du deinen Passkey ein
   und bekommst die Wiederherstellungscodes angezeigt, einmalig. Lege sie sicher ab, etwa im Passwort-Manager.
5. `SETUP_CODE` in der `.env` leeren und den Befehl aus Schritt 3 noch einmal ausführen. Die Ersteinrichtung
   ist ohnehin gesperrt, sobald ein Konto existiert. Ohne Code ist sie zusätzlich abgeschaltet.
6. Konten für weitere Personen legst du unter **Nutzer → Nutzer anlegen** an. Das Startpasswort gibst du
   weiter. Beim ersten Login richtet die Person ihren Passkey ein und ändert danach das Startpasswort.

### Am Handy als App

Chartwerk bringt ein Web-App-Manifest mit und lässt sich wie eine App auf den Startbildschirm legen, mit
eigenem Symbol und ohne Browserleiste:

- **Android (Chrome):** Seite öffnen, Menü ⋮ → **App installieren** (oder „Zum Startbildschirm hinzufügen").
- **iPhone (Safari):** Seite öffnen, Teilen-Symbol → **Zum Home-Bildschirm**.

Voraussetzung ist der Aufruf über `https://` mit der Domain. Offline funktioniert die App nicht, sie braucht
die Live-Daten.

### Passkeys

Nach dem Passwort verlangt Chartwerk bei jeder Anmeldung einen Passkey. Das Passwort allein öffnet nur diesen
zweiten Schritt, und der läuft nach 10 Minuten ab. Der private Schlüssel bleibt auf dem Gerät, der Server
speichert nur den öffentlichen.

- **Adresse:** Ein Passkey gilt nur für den Hostnamen, auf dem er eingerichtet wurde. Compose bindet ihn an
  `CHARTWERK_HOST`. Ändert sich die Domain, funktioniert kein Passkey mehr. Jeder meldet sich dann mit einem
  Wiederherstellungscode an und richtet unter **Sicherheit** einen neuen Passkey ein, oder ein Admin setzt
  die Passkeys zurück.
- **Handy und PC:** Am besten richtet jeder einen zweiten Passkey auf einem anderen Gerät ein
  (**Sicherheit → Passkey hinzufügen**). Passkeys aus Google- oder Apple-Konto, Windows Hello und
  Sicherheitsschlüssel wie YubiKey funktionieren.
- **Gerät verloren:** mit einem Wiederherstellungscode anmelden. Jeder Code gilt einmal. Unter **Sicherheit**
  den alten Passkey entfernen und neue Codes erzeugen.
- **Passkey und Codes verloren:** Ein Admin wählt unter **Nutzer** bei der Person **Passkeys zurücksetzen**.
  Sie wird überall abgemeldet und richtet beim nächsten Login einen neuen Passkey ein.
- **Notfall, einziger Admin ausgesperrt:** Auf der VM die Passkeys des Kontos in der Datenbank löschen.
  Beim nächsten Login mit dem Passwort richtet das Konto einen neuen Passkey ein. Datenbank öffnen:

  ```sh
  docker exec -it chartwerk-db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
  ```

  Dann, mit dem echten Benutzernamen statt `NAME`:

  ```sql
  DELETE FROM passkeys WHERE user_id = (SELECT id FROM users WHERE username = 'NAME');
  ```

### US-Aktien einschalten

Alle an US-Börsen gelisteten Aktien und ETFs (rund 13.000, ohne außerbörsliche OTC-Werte) kommen aus den
kostenlosen Marktdaten von Alpaca. Einmalig ein kostenloses Konto auf alpaca.markets anlegen, unter
**Paper Trading → API Keys** ein Schlüsselpaar erzeugen und beide Werte in die `.env` eintragen:

```
ALPACA_KEY_ID=…
ALPACA_SECRET_KEY=…
```

Danach den Stack neu starten (`up -d`). Die Symbolsuche findet Aktien dann über das Kürzel oder den
Firmennamen („Circle" findet CRCL, „BRKB" findet BRK.B, „NASDAQ" findet QQQ) und zeigt sie mit dem Zusatz
„Aktie". Die Liste lädt das Backend beim ersten Zugriff und danach einmal am Tag von Alpaca; ohne sie
stehen nur zehn bekannte Werte (QQQ, SPY, AAPL, MSFT, NVDA, AMZN, GOOGL, META, TSLA, AMD) bereit. Erst beim
Öffnen einer Aktie fragt das Backend ihre Kurse ab. So verhält sich ein Aktien-Chart:

- Die Kerzen kommen aus dem Gesamtmarkt aller US-Börsen und reichen bis Anfang 2016 zurück; beim Scrollen
  nach links lädt der Chart ältere Kerzen nach. Bei Kerzen innerhalb eines Tages liefert Alpaca je Abfrage
  nur wenige Wochen, der Chart lädt dann seitenweise.
- Der kostenlose Zugang gibt den Gesamtmarkt erst 15 Minuten verzögert heraus. Die letzten 20 Minuten und
  die Live-Kurse kommen deshalb von der Börse IEX: Während der Handelszeit fällt das Volumen der laufenden
  Kerze kleiner aus, nach einem Neuladen steht für abgeschlossene Kerzen wieder das volle Volumen da.
- Kerzen innerhalb eines Tages umfassen nur die reguläre Handelszeit (09:30–16:00 New York, also
  15:30–22:00 deutscher Zeit). Eine Stundenkerze beginnt mit der Eröffnung um 09:30.
- Live-Daten fließen nur während der Handelszeit. Am Wochenende, an US-Feiertagen und außerhalb der
  Handelszeit steht im Chart „Markt geschlossen" mit der nächsten Öffnung.
- Das Backend abonniert nur die geöffneten Aktien und die sichtbare Watchlist und meldet sie beim Wechsel
  sofort wieder ab. Es speichert keine einzelnen Trades, nur die laufende Kerze im Speicher.
- Der kostenlose Zugang streamt höchstens 30 Aktien gleichzeitig je Schlüssel, über alle Nutzer zusammen.
  Watchlists belegen davon höchstens 20, der Rest bleibt für Charts frei. Jede weitere Aktie fragt das
  Backend alle 20 Sekunden ab; der Chart zeigt dann „Live-Limit" statt „Live".

Die Schlüssel sind geheim. Der kostenlose Zugang erlaubt eine Live-Verbindung pro Konto: Läuft dasselbe
Schlüsselpaar zusätzlich woanders, lehnt Alpaca die zweite Verbindung ab (im Log
`market.stock_stream_disconnected` mit Code 406).

#### Mehrere Schlüssel (Last verteilen)

Ein Schlüssel erlaubt 200 Abfragen pro Minute und 30 Live-Aktien, geteilt durch alle Nutzer. Weitere
Schlüssel anderer Alpaca-Konten (etwa von Kollegen) kommen als `KEY_ID:SECRET`-Paare, durch Kommas
getrennt, in die `.env`, höchstens 20 Schlüssel insgesamt:

```
ALPACA_EXTRA_KEYS=PK…:…,PK…:…
```

Danach den Stack neu starten. So verteilt das Backend die Last:

- Jede Abfrage geht an den Schlüssel, der in seiner laufenden Minute am meisten übrig hat. Alpaca meldet den
  Rest mit jeder Antwort; ein Schlüssel, den sein Besitzer auch selbst nutzt, wird dadurch geschont. Wer
  viel nutzt, verbraucht so die Reserven aller Schlüssel, nicht nur eines.
- Ist ein Schlüssel ausgeschöpft (Antwort 429), übernehmen die anderen bis zu seiner nächsten Minute. Sind
  alle ausgeschöpft, wartet eine Abfrage bis zu 5 Sekunden.
- Live-Aktien füllen zuerst die Verbindung des ersten Schlüssels, dann die des nächsten: Jeder Schlüssel
  bringt 30 Live-Plätze, und es öffnen nur so viele Verbindungen wie nötig.
- Lehnt Alpaca einen Schlüssel ab (falsch, gelöscht, oder sein Besitzer streamt gerade selbst), überspringt
  das Backend ihn: Abfragen für 10 Minuten, neue Live-Aktien für 5 Minuten. Laufende Charts auf seiner
  Verbindung verbinden sich nach wenigen Sekunden über einen anderen Schlüssel neu. Im Log stehen
  `market.stock_key_rejected` oder `market.stock_stream_disconnected` mit `key_slot`, der Position des
  Schlüssels (1 = `ALPACA_KEY_ID`, 2 = erster Eintrag in `ALPACA_EXTRA_KEYS` usw.), nie der Schlüssel selbst.

Bitte nur **Paper-Trading-Schlüssel** sammeln: Sie reichen für die Kursdaten und können kein echtes Geld
bewegen. Schlüssel nicht per Chat oder Mail schicken lassen, sondern zum Beispiel über einen
Passwortmanager teilen. Wichtig für alle, die einen Schlüssel beisteuern: Ihr Schlüssel lädt auch die
Charts der anderen Nutzer. Alpaca erlaubt laut seinem Support nicht, seine Daten an andere weiterzugeben;
fällt das auf, trifft eine Sperre das Konto, dem der Schlüssel gehört.

### Push-Mitteilungen einrichten

Push ist aus, bis der Server einen eigenen Schlüssel hat. Einmalig erzeugen:

```sh
docker compose -f docker-compose.yaml -f docker-compose.server.yaml run --rm --no-deps chartwerk-backend generate-push-key
```

Die ausgegebene Zeile `PUSH_VAPID_PRIVATE_KEY=…` in die `.env` übernehmen (sie ist geheim, nicht weitergeben),
dazu einen Kontakt für die Push-Dienste, etwa `PUSH_SUBJECT=mailto:du@example.org` oder die `https://`-Adresse
der Instanz. Danach den Stack neu starten (`up -d`). Wer den Schlüssel später wechselt, muss Push auf jedem Gerät
neu einschalten, deshalb gehört er mit der `.env` in die Sicherung.

Auf dem Gerät: Kontomenü → **Benachrichtigungen** → **Push auf diesem Gerät einschalten**, dann eine Testnachricht
schicken. Pro Gerät lässt sich wählen, ob Alarme, Paper-Orders oder beides ankommen.

- **Android:** in Chrome (oder der installierten App) direkt einschalten.
- **iPhone und iPad (ab iOS 16.4):** nur in der installierten App. Erst wie oben zum Home-Bildschirm hinzufügen,
  Chartwerk über das neue Symbol öffnen und dort einschalten.
- **PC:** Chrome, Edge, Firefox und Safari.

Die Nachrichten laufen über den Push-Dienst des jeweiligen Browsers (Google, Apple, Mozilla, Microsoft) und sind
Ende-zu-Ende verschlüsselt (RFC 8291). Der Dienst sieht Zeitpunkt und Größe, nicht den Inhalt. Das Backend braucht
dafür ausgehendes HTTPS zu `fcm.googleapis.com`, `web.push.apple.com`, `*.push.apple.com`,
`updates.push.services.mozilla.com` und `*.notify.windows.com`; andere Ziele lehnt es ab. Beim Abmelden endet
Push auf dem Gerät.

### Orderbuch-Heatmap

Binance bewahrt keine Orderbücher auf. Deshalb liest das Backend die Orderbücher einiger Paare jede Minute
(5000 Stufen je Seite), fasst sie in Preisstufen von etwa 0,05 % des Kurses zusammen und speichert sie 7 Tage
lang in der Datenbank. Die Heatmap zeigt also erst ab der Installation etwas. Standard sind `BTCUSDT` und
`ETHUSDT`; andere Paare in der `.env`:

```sh
ORDERBOOK_SYMBOLS=BTCUSDT,ETHUSDT,SOLUSDT
```

Höchstens 5 Paare: Jedes kostet 250 der 6000 Gewichtspunkte, die Binance pro Minute und IP-Adresse erlaubt.
`ORDERBOOK_SYMBOLS=off` schaltet die Aufzeichnung ab. Danach den Stack neu starten (`up -d`).

### Open Interest für die Liquidations-Heatmap

Binance bewahrt den Open Interest der Perpetuals nur etwa einen Monat auf. Damit die Liquidations-Heatmap weiter
zurückblicken kann (bis 365 Tage), speichert das Backend die stündlichen Werte einiger Kontrakte selbst und hebt sie
400 Tage auf. Beim ersten Start holt es den Monat nach, den Binance noch hat; danach fragt es etwa einmal pro
Stunde und Kontrakt, nach einer Pause nur die fehlenden Stunden. Standard sind `BTCUSDT` und `ETHUSDT`; andere
Kontrakte in der `.env`:

```sh
FUTURES_SYMBOLS=BTCUSDT,ETHUSDT,SOLUSDT
```

Gemeint sind die Namen der Perpetuals bei Binance Futures: Für BTCEUR zählt `BTCUSDT`, für PEPEUSDT
`1000PEPEUSDT`. Höchstens 20 Kontrakte; `FUTURES_SYMBOLS=off` schaltet die Aufzeichnung ab. Danach den Stack neu
starten (`up -d`). Rückblicke bis 29 Tage kommen wie bisher in feinen Schritten (5, 15 oder 60 Minuten), längere
in Schritten von 4 Stunden (bis 150 Tage) oder 12 Stunden. Reichen die Daten nicht so weit zurück wie eingestellt,
sagt die Legende der Heatmap, wie weit sie reichen, und ob der Kontrakt überhaupt aufgezeichnet wird.

### Echte Liquidationen

Für dieselben Kontrakte (`FUTURES_SYMBOLS`) hört das Backend den Liquidations-Stream von Binance Futures mit
(`wss://fstream.binance.com/market/stream`, eine WebSocket-Verbindung für alle Kontrakte) und speichert jede
gemeldete Zwangsliquidation 400 Tage lang. Eine Historie gibt es bei Binance dafür nicht, die Markierungen
beginnen also mit der Installation. Der Indikator „Echte Liquidationen“ zeigt sie je Kerze und Seite: ein
erzwungener Verkauf heißt, ein Long wurde liquidiert (rot), ein erzwungener Kauf, ein Short (grün). Paare ohne
eigenes Perpetual nehmen den Kontrakt wie bei der Heatmap (BTCEUR zeigt BTCUSDT); weil dessen Preise in USDT
nicht zum Chart passen, sitzen die Markierungen dann am Tief (Longs) oder Hoch (Shorts) der Kerze. Liquidationen
unter dem Mindestwert (Standard 10.000, in der Währung des Kontrakts, bei USDT etwa Dollar) bekommen keine
Markierung. `FUTURES_SYMBOLS=off` schaltet auch diese Aufzeichnung ab.

### Derivate aller Börsen

Für „Open Interest (alle Börsen)“ und „Funding-Rate (alle Börsen)“ liest das Backend alle 5 Minuten die öffentlichen
Marktdaten von fünf Börsen (ohne Schlüssel): Binance (`fapi.binance.com`, USDT- und USDC-Perpetual), Bybit
(`api.bybit.com`, USDT- und inverser Kontrakt), OKX (`www.okx.com`, USDT- und inverser Swap), Hyperliquid
(`api.hyperliquid.xyz`) und Deribit (`www.deribit.com`). Standard sind die Basiswährungen `BTC` und `ETH`; andere in
der `.env`:

```sh
DERIVATIVES_ASSETS=BTC,ETH,SOL
```

Höchstens 5; `DERIVATIVES_ASSETS=off` schaltet die Aufzeichnung ab, dann geht auch keine Anfrage an die vier
zusätzlichen Börsen. Je Basiswährung sind es etwa ein Dutzend Anfragen alle 5 Minuten. Beim ersten Start (und nach
einer Pause) holt das Backend nach, was die Börsen an Historie haben: Binance und Bybit rund 30 Tage in
5-Minuten-Schritten, OKX in Stunden-Schritten; Hyperliquid und Deribit haben keine. Damit die Zahlen vergleichbar
sind, rechnet das Backend alles in Einheiten der Basiswährung um (Kontrakte in Dollar zum Mark-Preis) und zählt
überall eine Seite: Bybit und Hyperliquid melden Longs plus Shorts und werden halbiert. Funding wird auf 8 Stunden
umgerechnet (Hyperliquid rechnet stündlich ab). 5-Minuten-Werte bleiben 30 Tage, danach nur die zur vollen Stunde,
insgesamt 400 Tage. Fällt eine Börse aus, laufen die anderen weiter; das Log meldet Ausfall und Erholung je einmal
(`market.derivatives_failed`, `market.derivatives_recovered`).

### Brücke zu BTCTracker

Läuft BTCTracker auf demselben Server, zeigt Chartwerk die dort noch gehaltenen Bitcoin-Käufe eines Kontos im
BTCEUR- und BTCUSD-Chart: Pfeile an den Kauf-Kerzen, eine Linie „Ø Kauf" und über den Knopf **Meine Käufe**
(Brieftaschen-Symbol) eine Liste mit Gewinn oder Verlust zum aktuellen Kurs. Dollar-Beträge rechnet BTCTracker
mit dem Dollarkurs des Kauftags; Käufe ohne diesen Kurs stehen ohne Dollar-Kosten in der Liste und fehlen in den
Dollar-Summen. In BTCTracker geschätzte Käufe sind als „geschätzt" markiert. Das Augen-Symbol daneben
(**Käufe im Chart**) blendet Pfeile und Linie aus, etwa beim Teilen des Bildschirms; die Liste bleibt erreichbar,
und die Einstellung gilt für alle Charts und Geräte des Kontos.

So funktioniert es: Das Chartwerk-Backend fragt die Brücke von BTCTracker (eigener Port 3200) höchstens einmal
pro Minute mit einem gemeinsamen Token ab. Beide Backends hängen dafür in einem eigenen Docker-Netz
`chartwerk-bridge`; Frontends und Datenbanken nicht. Nur das Konto in `BTCTRACKER_USER` sieht die Käufe, alle
anderen bekommen dieselbe Antwort wie für eine unbekannte Adresse. Die Käufe liegen nur im Arbeitsspeicher und
stehen nie im Log; jeder Abruf wird mit Nutzer-ID und Anzahl protokolliert (`portfolio.lots_read`).

Einrichten:

1. Token erzeugen: `openssl rand -hex 32`. Derselbe Wert kommt in BTCTracker als `BRIDGE_TOKEN` und hier als
   `BTCTRACKER_TOKEN` in die `.env`.
2. In BTCTracker `BRIDGE_USER` auf den dortigen Benutzernamen setzen und die Brücke dort einrichten (README von
   BTCTracker, „Brücke zu Chartwerk").
3. Netz einmal anlegen: `docker network create chartwerk-bridge`.
4. In der `.env` von Chartwerk:

   ```sh
   BTCTRACKER_URL=http://btctracker-backend:3200
   BTCTRACKER_TOKEN=<derselbe Wert wie BRIDGE_TOKEN>
   BTCTRACKER_USER=<dein Chartwerk-Benutzername>
   ```

5. Mit der zusätzlichen Override-Datei starten:

   ```sh
   docker compose -f docker-compose.yaml -f docker-compose.server.yaml -f docker-compose.btctracker.yaml up -d --build
   ```

Ist BTCTracker nicht erreichbar, zeigt die Liste die letzte Antwort der vergangenen 24 Stunden mit ihrem Stand.
Ein falscher Token steht als `portfolio.token_refused` im Log von Chartwerk und als `bridge_unauthorized` in dem
von BTCTracker. Klartext-HTTP ist nur zu Docker-Dienstnamen, `localhost` und privaten Adressen erlaubt.

### Aktualisieren

```sh
git pull
docker compose -f docker-compose.yaml -f docker-compose.server.yaml up -d --build
```

Neue Datenbank-Migrationen laufen beim Start. Vorher eine Sicherung ziehen.

### Sicherung und Wiederherstellung

```sh
# Sicherung (Werte aus der .env)
docker exec chartwerk-db pg_dump -U "$DB_USER" -d "$DB_NAME" --clean --if-exists > chartwerk-$(date +%F).sql

# Wiederherstellung in den laufenden Stack
docker exec -i chartwerk-db psql -U "$DB_USER" -d "$DB_NAME" < chartwerk-YYYY-MM-DD.sql
```

Die Datenbank liegt im Docker-Volume `chartwerk_dbdata`. `docker compose down -v` löscht es samt allen Konten.
Gesichert werden damit Konten, Einstellungen, Watchlists, Zeichnungen, Alarme, Skripte, Paper-Depots und die
aufgezeichneten Orderbücher.

### Wichtig für Traefik

- **HTTPS ist Pflicht.** Das Sitzungscookie ist `Secure` und hat das Präfix `__Host-`. Über `http://` mit
  einer IP-Adresse funktioniert die Anmeldung nicht, am Handy also immer über die Domain.
- **`X-Real-Ip`:** Das Backend bremst Login-Versuche pro Besucher-Adresse und liest sie aus `X-Real-Ip`.
  Traefik setzt diesen Header selbst und überschreibt Werte, die ein Besucher mitschickt. Das ist so getestet.
  Wenn du in Traefik `forwardedHeaders.trustedIPs` für den Entrypoint setzt, dürfen dort nur Adressen
  stehen, denen du wirklich vertraust.
- **Live-Streams:** Kurse, Alarme und Paper-Orders kommen per Server-Sent Events (`/api/v1/.../stream`).
  Traefik leitet sie ungepuffert weiter. Eine Kompressions-Middleware lässt `text/event-stream` aus.
- Weitere Middlewares (z. B. Authelia oder IP-Filter) hängst du bei Bedarf in `docker-compose.server.yaml` mit
  `traefik.http.routers.chartwerk.middlewares` an. Manifest und App-Symbole (`/manifest.webmanifest`,
  `/icon-*.png`, `/apple-touch-icon.png`) müssen dabei ohne Anmeldung erreichbar bleiben, sonst lässt sich
  die App nicht installieren.

### Ressourcen

Frontend 512 MB und 1 CPU, Backend 256 MB und 1 CPU, Datenbank 512 MB und 1 CPU. Ausgelegt für bis zu
20 gleichzeitige Nutzer. Pro Nutzer sind höchstens 12 Live-Verbindungen gleichzeitig offen (Charts und Kurslisten), insgesamt 300.

### Deployment-Checkliste

Vor dem ersten Start:

- [ ] `.env` vollständig, Passwörter und Setup-Code zufällig erzeugt, Datei nicht im Git
- [ ] DNS-Eintrag für `CHARTWERK_HOST` zeigt auf die VM, Traefik stellt ein Zertifikat aus
- [ ] Traefik mindestens v3.6 (bei Docker Engine 29), Netz und Entrypoint wie in der `.env`
- [ ] Nur Traefik ist von außen erreichbar. Backend und Datenbank veröffentlichen keine Ports
- [ ] `docker compose -f docker-compose.yaml -f docker-compose.server.yaml config --quiet` läuft ohne Fehler

Nach dem Start:

- [ ] `docker compose ps`: alle drei Container `healthy`
- [ ] Ersteinrichtung erledigt, danach `SETUP_CODE` geleert und Stack neu gestartet
- [ ] Anmeldung am PC und am Handy über `https://` funktioniert, Passkey eingerichtet, ein zweiter Passkey auf
      einem anderen Gerät hinzugefügt, Wiederherstellungscodes sicher abgelegt
- [ ] Chart zeigt Live-Kurse (die Kerze bewegt sich, Status „Live")
- [ ] Ein Test-Alarm knapp am Kurs löst aus
- [ ] Am Handy als App installiert (siehe oben)
- [ ] Optional Push: Schlüssel und `PUSH_SUBJECT` in der `.env`, Testnachricht kommt am Handy an
- [ ] Optional Aktien: Alpaca-Schlüssel in der `.env`, die Suche nach „Circle" findet CRCL, während der
      US-Handelszeit steht der Chart auf „Live"
- [ ] Optional Brücke zu BTCTracker: Netz `chartwerk-bridge` enthält nur die beiden Backends
      (`docker network inspect chartwerk-bridge`), im BTCEUR-Chart erscheinen die Käufe, ein zweites Konto
      sieht keinen Knopf „Meine Käufe"
- [ ] Erste Sicherung gezogen und Wiederherstellung einmal ausprobiert

Bei jedem Update: Sicherung ziehen, `git pull`, Stack neu bauen, `docker compose ps` prüfen. Ein Rollback
geht per `git revert`, die Datenbank wird dabei nie zurückgedreht: Migrationsdateien, die schon gelaufen
sind, müssen erhalten bleiben. Vor einem Rollback auf einen Stand ohne Derivate-Alarme diese pausieren oder
löschen: Der ältere Stand kennt sie nicht und würde ihren Wert (z. B. 0,05) als Preis prüfen.

## Grenzen

- Das Vierer-Layout braucht HTTPS (HTTP/2), wie auf dem Server hinter Traefik. Über unverschlüsseltes HTTP
  (etwa den lokalen Test-Stack) belegen die Live-Streams der vier Charts alle sechs Verbindungen, die ein
  Browser je Server öffnet, und weitere Anfragen bleiben hängen.
- Aktien nur mit Alpaca-Schlüsseln, nur an US-Börsen gelistete Werte (keine OTC-Aktien), Historie ab 2016
  oder ab dem Börsengang. Mehr als 30 Aktien je Schlüssel gleichzeitig aktualisieren sich alle 20 Sekunden
  statt live.
  Eine Handvoll Aktien, deren Kürzel einem Krypto-Paar gleicht (etwa ETHU oder SETH), bleibt verborgen:
  Das Kürzel meint das Krypto-Paar. Die letzten
  20 Minuten und die Live-Kurse stammen von der Börse IEX, einem Teil des US-Markts: Bis zum nächsten Laden
  sind Volumen und einzelne Ausreißer der jüngsten Kerze nicht die des Gesamtmarkts. Keine
  Sekunden-Zeitrahmen. Paper-Trading und Screener gibt es vorerst nur für Krypto. Aktien-Alarme prüft das Backend während der regulären US-Börsenzeiten etwa alle 20 Sekunden (ganz kurze Ausschläge dazwischen, die kein neues Tageshoch oder -tief bilden, können durchrutschen). Forex und
  Indizes fehlen.
- Rohstoffe sind die Perpetual-Kontrakte von Binance Futures, nicht die Kurse der Rohstoffbörsen: Über das
  Funding folgen sie dem Basiswert, können aber kurz davon abweichen. Ihre Historie beginnt erst mit der
  Listung (Gold Dezember 2025, Silber Januar 2026, Kupfer März 2026). Keine Sekunden-Zeitrahmen, denn Binance
  Futures hat keine Sekunden-Kerzen. Kupfer wird wenig gehandelt: Ohne Trades bleibt die Kerze stehen, und
  einzelne Kerzen haben kein Kaufvolumen. Weitere Rohstoffe, die Binance listet (etwa Platin, Öl oder Erdgas),
  bietet Chartwerk nicht an; sie kämen mit je einem Eintrag in `backend/internal/market/commodities.go` dazu. Sie nimmt an, dass neue Positionen
  zu festen Anteilen mit 5-, 10-, 20-, 25-, 50-, 75- und 100-fachem Hebel eröffnet werden, und zwar irgendwo in
  der Spanne der Kerze, in der der Open Interest gestiegen ist (die meisten nahe ihrem mittleren Kurs). Sie
  kennt nur Positionen aus dem gewählten Zeitraum: höchstens 29 Tage, so weit reicht der Open Interest bei Binance,
  für die aufgezeichneten Kontrakte (`FUTURES_SYMBOLS`) bis 365 Tage. Deren Historie wächst erst ab der
  Installation, dazu kommt der Monat, den Binance beim ersten Start nachliefert. Über 29 Tage rechnet die Schätzung
  mit 4- oder 12-Stunden-Schritten, also gröber. Für
  Paare ohne eigenes Perpetual bei Binance Futures (etwa BTCEUR) nimmt sie das USDT-Perpetual der
  Basiswährung (BTCUSDT) und rechnet mit den Kursen des Charts; die Legende nennt dann das Perpetual.
  Bewegt sich der Wechselkurs im Zeitraum, verschieben sich diese Levels leicht. Hat die Basiswährung gar
  kein Perpetual, gibt es keine Heatmap.
- Die echten Liquidationen sind eine Stichprobe: Binance meldet je Kontrakt höchstens eine Liquidation pro
  Sekunde, und zwar die größte. Die Summen liegen also unter den tatsächlichen. Sie gibt es nur für die
  aufgezeichneten Kontrakte (`FUTURES_SYMBOLS`) und erst ab der Installation; während das Backend aus ist oder
  die Verbindung neu aufbaut (Binance trennt sie alle 24 Stunden), fehlen sie. Welche Seite liquidiert wurde,
  schließt Chartwerk aus der Richtung der Zwangsorder (Verkauf: Long); Binance dokumentiert das nicht
  ausdrücklich. Markiert werden höchstens die letzten 1000 Kerzen; weiter zurückgescrollte Kerzen bekommen
  keine Markierung.
- „Open Interest (alle Börsen)“, die Veränderung und „Funding-Rate (alle Börsen)“ decken fünf Börsen ab, nicht den ganzen Markt (es
  fehlen unter anderem Bitget, Gate und die CME). Vollständig sind sie erst ab der Installation: Davor liefern nur
  Binance, Bybit (USDT) und OKX rund 30 Tage Open Interest nach, die Summe ist dort also kleiner, und das gewichtete
  Funding beginnt mit der Installation. Die Legende nennt, wie viele Börsen in der neuesten Kerze stecken und seit wann alle dabei sind (dort springt die Summe). Während das
  Backend aus ist, fehlen die Werte von Hyperliquid und Deribit ganz. Die Börsen werden alle 5 Minuten abgefragt, auf kürzeren Zeitrahmen ändert sich die Open-Interest-Veränderung also nur alle 5 Minuten (die Kerzen dazwischen zeigen 0). Fällt eine Börse aus, gilt ihr letzter Wert noch eine gute Stunde; erst danach fehlt sie in der Summe und die Legende nennt sie. Dass Hyperliquid beide Seiten meldet, steht nicht
  in seiner Dokumentation; es ist durch Positionssummen Dritter belegt. Aufgezeichnet werden nur die Basiswährungen aus
  `DERIVATIVES_ASSETS`.
- Die Basis gibt es nur für Paare mit Quartalskontrakt bei Binance (BTC, ETH und wenige andere), höchstens die
  letzten 1000 Werte. Am Quartalsende wechselt Binance auf den nächsten Kontrakt; dort springt die Linie, weil der neue
  Kontrakt drei Monate länger läuft. Binance rundet die Jahresrate auf 0,01 % und lässt an einzelnen Tagen einen Wert aus. Jede Kerze zeigt den letzten Wert, den Binance bis zu ihrem Ende gemeldet hat; bei Tageskerzen ist das der Stand von 00:00 UTC. Die Jahresrate schwankt von Wert zu Wert deutlich, vor allem in den Wochen vor dem Verfall: Dann wird ein kleiner Kursunterschied auf ein ganzes Jahr hochgerechnet.
- Die Coinbase Premium vergleicht Dollar mit USDT: Weicht USDT vom Dollar ab, steckt das mit drin. Coinbase liefert
  Kerzen nur in sechs Längen (1, 5, 15 Minuten, 1, 6 Stunden, 1 Tag) und höchstens 300 je Anfrage; andere Zeitrahmen
  nehmen den Schluss ihrer letzten kleineren Kerze, und je Chart werden höchstens 3000 solcher Kerzen gelesen (bei 4h
  die letzten 750 Kerzen, bei Wochenkerzen gut acht Jahre). Die laufende Kerze kann bis zu einer Minute alt sein; auf kurzen Zeitrahmen zeigt eine neue Kerze bei Premium und Coinbase Premium den Wert der Kerze davor, bis ihr eigener da ist.
- Funding-Rate, Premium und Open Interest ohne den Zusatz „alle Börsen“ zeigen nur Binance. Funding und Premium kommen
  bei jedem Neuladen und dann jede Minute frisch von Binance; frühere Schätzungen der laufenden Funding-Rate
  werden nicht aufbewahrt, vergangene Kerzen zeigen die tatsächlich abgerechnete Rate. Höchstens die letzten
  1000 Premium-Kerzen und 4000 Abrechnungen; weiter zurückgescrollte Kerzen bleiben leer. Bei eigenen
  Zeitrahmen (etwa 45m) reicht das Premium so weit, wie 5000 Basiskerzen reichen.
- Volumen-Delta und CVD beruhen auf dem Taker-Volumen der Börse je Kerze, nicht auf einzelnen Trades; der CVD
  beginnt bei der ersten geladenen Kerze bei null.
- Die Orderbuch-Heatmap gibt es nur für die aufgezeichneten Paare (`ORDERBOOK_SYMBOLS`), mit Historie ab der
  Installation und für 7 Tage. Sie reicht höchstens 10 % über und unter den Kurs; bei BTC decken die 5000
  Stufen je Seite nur etwa 3 bis 4 % ab.
- Push braucht `https://` und auf iPhone/iPad die installierte App. Ist ein Gerät länger als 12 Stunden
  offline, verwirft der Push-Dienst die Nachricht; das Protokoll in der App bleibt vollständig.
- Paper-Trading: nur USDT-Paare, feste Gebühr 0,1 %, Ausführung zum Order- bzw. letzten Kurs ohne Slippage,
  keine Mindestmengen, kein Hebel.
- Strategietester und Replay arbeiten mit den im Chart geladenen Kerzen, nicht mit der kompletten Historie.
- ChartScript ist eine eigene kleine Sprache, kein Pine Script.
- Kein Passwort-Reset per E-Mail: Admins setzen Passwörter und Passkeys unter **Nutzer** zurück.
- Passkeys brauchen `https://` mit der eingerichteten Domain (lokal geht `http://localhost`, aber nicht
  `127.0.0.1`) und einen Browser oder ein Gerät mit Passkey-Unterstützung.

## Lokaler Test-Stack

```sh
docker compose -p chartwerk-test -f docker-compose.yaml -f docker-compose.test.yaml up -d --build
```

Oberfläche unter `http://localhost:3010` (nicht `127.0.0.1`: Passkeys verweigern IP-Adressen, der Test-Stack
bindet sie an `localhost:3010`), Backend unter `http://127.0.0.1:3110/healthz`, PostgreSQL auf
`127.0.0.1:55442`. Die Ports sind so gewählt, dass sie nicht mit anderen lokalen Projekten kollidieren.
Wegwerfen samt Datenbank: denselben Befehl mit `down -v` statt `up -d --build`.

## Tests

```sh
scripts/test-backend.sh            # Windows: scripts/test-backend.ps1
cd frontend && npm test
```

Das Backend-Skript startet eine frische Wegwerf-Datenbank und räumt sie danach wieder ab. Weil es dieselben
Containernamen verwendet, beendet es auch einen laufenden lokalen Test-Stack.

Die Frontend-Tests enthalten automatische Barrierefreiheits-Prüfungen (axe-core, WCAG 2.2 AA) für Anmeldung,
Passkey-Schritt, Kopfzeile, Nutzerverwaltung, Sicherheit, Screener, Benachrichtigungen, Chart mit allen
Seitenleisten und die wichtigsten Dialoge. Die Backend-Tests prüfen Passkeys mit einem virtuellen Gerät, das
echte Schlüssel erzeugt und signiert (`backend/internal/testsupport/passkeytest`).

Last-Test gegen einen laufenden Stack (simuliert mehrere Nutzer mit Live-Charts):

```sh
cd backend && go run ./cmd/loadtest -h
```

Die App-Symbole entstehen aus `frontend/scripts/generate-icons.mjs` (`node scripts/generate-icons.mjs`).

## Barrierefreiheit

Alle Bedienelemente sind per Tastatur erreichbar und beschriftet, Dialoge halten den Fokus, ein Sprunglink
führt an der Kopfzeile vorbei zum Inhalt. Bewegungen entfallen bei „Bewegung reduzieren". Die Textfarben des
dunklen Designs erreichen mindestens das Kontrastverhältnis 4,5:1. Grenze: Der Chart selbst ist eine
Zeichenfläche. Kurse, Indikatorwerte und Trades stehen zusätzlich als Text in Legende, Watchlist, Screener und
Tabellen.

## Sicherheit und Restrisiko

- Passwörter mit argon2id, Sitzungen nur als Hash in der Datenbank, CSRF-Schutz, Login-Bremse pro Konto und
  pro Adresse, strenge Content-Security-Policy. Das Backend prüft jede Anfrage selbst, jeder Nutzer sieht nur
  seine eigenen Daten.
- Skripte laufen nur im Browser des Nutzers in einem eigenen Interpreter (kein `eval`) mit Längen- und
  Rechenlimit. Der Server speichert sie nur als Text.
- Push sendet das Backend nur an die bekannten Push-Dienste über HTTPS, ohne Weiterleitungen und nie an interne
  Adressen. Adresse und Schlüssel eines Geräts gibt die API nie zurück, Testnachrichten sind auf 5 in 10 Minuten
  begrenzt.
- Zweiter Faktor ist Pflicht: Nach dem Passwort braucht jede Anmeldung einen Passkey (WebAuthn) oder einen
  Einmal-Wiederherstellungscode. Erst dann gibt es eine neue Sitzung mit vollen Rechten. Das Passwort allein
  erreicht nur den Passkey-Schritt, für höchstens 10 Minuten. Wiederherstellungscodes liegen nur als Hash in
  der Datenbank, Versuche sind pro Konto und Adresse begrenzt. Ein kopierter Passkey (Signaturzähler steigt
  nicht) wird abgewiesen.
- Der Code ist nicht von Dritten geprüft. Vor dem öffentlichen Betrieb gehören Review und Test durch einen
  Menschen dazu.

## Lizenzhinweis

Die Chart-Darstellung nutzt [Lightweight Charts](https://github.com/tradingview/lightweight-charts) von
TradingView (Apache-2.0). Die Lizenz verlangt den Hinweis aus `frontend/NOTICE` und einen sichtbaren Link auf
tradingview.com. Diesen Link zeigt der Chart links unten.
