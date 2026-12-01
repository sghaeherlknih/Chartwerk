# Chartwerk

Selbst gehostete Chart-Plattform: Live-Kurse von Binance (ohne API-Key), Kerzen von 1 Sekunde bis 1 Monat,
acht Darstellungen, Symbolsuche, Anmeldung mit Nutzerverwaltung. Weboberfläche für PC und Handy.

## Aufbau

| Container | Aufgabe | Port | Erreichbar |
|---|---|---|---|
| `chartwerk-frontend` | Next.js-Oberfläche, leitet `/api` und `/auth` ans Backend weiter | 3000 | über Traefik |
| `chartwerk-backend` | Go-API: Anmeldung, Nutzer, Marktdaten, Live-Stream | 3100 | nur intern |
| `chartwerk-db` | PostgreSQL 18 | 5432 | nur intern |

Das Backend ist der einzige Dienst, der nach außen telefoniert: zu den öffentlichen Marktdaten-Adressen von
Binance (`data-api.binance.vision`, `data-stream.binance.vision`).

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
   | `CHARTWERK_HOST` | öffentlicher Hostname ohne `https://` | `charts.example.org` |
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
   Benutzername und Passwort eingeben. Dieses Konto ist Administrator.
5. `SETUP_CODE` in der `.env` leeren und den Befehl aus Schritt 3 noch einmal ausführen. Die Ersteinrichtung
   ist ohnehin gesperrt, sobald ein Konto existiert. Ohne Code ist sie zusätzlich abgeschaltet.
6. Konten für weitere Personen legst du unter **Nutzer → Nutzer anlegen** an. Das Startpasswort gibst du
   weiter, beim ersten Login muss es geändert werden.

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

### Wichtig für Traefik

- **HTTPS ist Pflicht.** Das Sitzungscookie ist `Secure` und hat das Präfix `__Host-`. Über `http://` mit
  einer IP-Adresse funktioniert die Anmeldung nicht, am Handy also immer über die Domain.
- **`X-Real-Ip`:** Das Backend bremst Login-Versuche pro Besucher-Adresse und liest sie aus `X-Real-Ip`.
  Traefik setzt diesen Header selbst und überschreibt Werte, die ein Besucher mitschickt. Das ist so getestet.
  Wenn du in Traefik `forwardedHeaders.trustedIPs` für den Entrypoint setzt, dürfen dort nur Adressen
  stehen, denen du wirklich vertraust.
- **Live-Stream:** Kurse kommen per Server-Sent Events (`/api/v1/market/stream`). Traefik leitet sie
  ungepuffert weiter. Eine Kompressions-Middleware lässt `text/event-stream` aus.
- Weitere Middlewares (z. B. Authelia oder IP-Filter) hängst du bei Bedarf in `docker-compose.server.yaml` mit
  `traefik.http.routers.chartwerk.middlewares` an.

### Ressourcen

Frontend 512 MB und 1 CPU, Backend 256 MB und 1 CPU, Datenbank 512 MB und 1 CPU. Ausgelegt für bis zu
20 gleichzeitige Nutzer.

## Lokaler Test-Stack

```sh
docker compose -p chartwerk-test -f docker-compose.yaml -f docker-compose.test.yaml up -d --build
```

Oberfläche unter `http://127.0.0.1:3010`, Backend unter `http://127.0.0.1:3110/healthz`, PostgreSQL auf
`127.0.0.1:55442`. Die Ports sind so gewählt, dass sie nicht mit anderen lokalen Projekten kollidieren.
Wegwerfen samt Datenbank: denselben Befehl mit `down -v` statt `up -d --build`.

## Tests

```sh
scripts/test-backend.sh            # Windows: scripts/test-backend.ps1
cd frontend && npm test
```

Das Backend-Skript startet eine frische Wegwerf-Datenbank und räumt sie danach wieder ab. Weil es dieselben
Containernamen verwendet, beendet es auch einen laufenden lokalen Test-Stack.

## Sicherheit und Restrisiko

- Passwörter mit argon2id, Sitzungen nur als Hash in der Datenbank, CSRF-Schutz, Login-Bremse pro Konto und
  pro Adresse, strenge Content-Security-Policy. Das Backend prüft jede Anfrage selbst.
- Es gibt keinen zweiten Faktor. Wer das Tool öffentlich ins Internet stellt, sollte ein langes Passwort
  nutzen oder den Zugang über VPN oder eine Traefik-Middleware zusätzlich absichern.
- Der Code ist nicht von Dritten geprüft. Vor dem öffentlichen Betrieb gehören Review und Test durch einen
  Menschen dazu.

## Lizenzhinweis

Die Chart-Darstellung nutzt [Lightweight Charts](https://github.com/tradingview/lightweight-charts) von
TradingView (Apache-2.0). Die Lizenz verlangt den Hinweis aus `frontend/NOTICE` und einen sichtbaren Link auf
tradingview.com. Diesen Link zeigt der Chart links unten.
