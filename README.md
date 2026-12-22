# Water Watch — مراقب الماء

A small self-hosted web app (Go + SQLite) that turns your water-meter readings into daily usage and tells you,
in Arabic, when usage looks unusual or like a possible leak.

![Water Watch on a phone, demo data](docs/phone.png)

*Screenshot taken from the running app with the built-in demo data (generated, not real measurements).*

![Daily-use chart with the dashed "usual use" line, demo data](docs/phone-chart.png)

*The daily-use chart (demo data): a dashed line marks your usual use (the median), and flagged periods are red.*

## What it does
- Add a meter reading (date + cumulative m³) every few days. The meter only counts up, so readings that go backwards are rejected.
- Computes average use per day between readings, a monthly estimate, and an optional cost estimate from a price per m³ you type in.
- **Finds two kinds of problems** and explains them:
  - **Spike**: one period far above your usual use (robust z-score from the median and MAD, and at least 1.5× normal).
  - **Sustained rise**: the latest periods are all at least 1.3× the normal use before them, which is the pattern of a leak (a dripping tap, a running cistern). The app tries every possible start of the run, so a leak that has lasted longer than your normal period is still found. The finding also carries `extraMonthly`: how many m³ a month the rise adds if it continues ((usage per day − normal) × 30), shown in the Arabic text. A one-off spike is not projected forward.
- The chart shows daily use per period with a dashed line at your usual use, so you can see why a bar is flagged.
- Needs at least 7 readings (6 intervals) before it judges anything, and says so.
- Export: one link downloads all readings as a CSV file (`date,value_m3`) for a backup or a spreadsheet.
- Import: choose a CSV file (`date,value_m3`, the same file the export writes, or a spreadsheet saved as CSV) and the app adds every valid row. Each row goes through the same checks as a single reading; bad rows (duplicate date, backwards meter, future date, not a number) are skipped and listed by line number. Limits: 256 KB, 5000 rows.
- Night test: read the meter, keep every tap closed for 1 to 24 hours, read it again. The app turns the movement into litres per hour and says none / slight / possible leak / likely leak, plus what the same flow would waste in a month and a short list of where to look first (toilet, tank float, taps, outdoor pipes; `checks` in the API answer). Nothing is saved. The thresholds (1 and 5 litres per hour) are rough rules of thumb chosen by the author, not a plumbing standard.
- Demo mode: one button loads a generated household (about 90 days, one spike, a slow leak at the end); one button removes only the demo rows.
- Arabic / right-to-left UI, installable as a PWA (manifest, 192/512 icons, service worker for the app shell).

It is **not** a plumbing diagnosis; the app says so. The analysis compares your usage with your own history; it uses no outside statistics.

## Run it
Needs Go (the version in `go.mod`).
```
go run ./cmd/water-watch            # http://127.0.0.1:8080, data in ./waterwatch.db
go run ./cmd/water-watch -addr 0.0.0.0:8080   # reach it from a phone on the same Wi-Fi
```
Install on a phone: open the address in the phone browser, then Add to Home Screen. A PWA needs HTTPS or localhost to install
(service workers), so installing from a plain `http://192.168...` address may not be offered by your browser; this is untested here.
The app shell opens offline, but the data lives in the server's database, so numbers need the server.

## Tests
```
go vet ./... && go test ./...
```
Covers the statistics (table-style cases for spikes, sustained rises, irregular gaps, too little data), the store (validation,
monotone check, duplicates, SQL-injection string, idempotent migration, demo seed/clear) and the HTTP API (status codes,
body limits, security headers, manifest and icons, demo flow end to end). CI runs gofmt, vet, test and build, then a browser smoke test.

Browser smoke test (Playwright, real Chromium at 360 px width, real server with a throw-away database): loads the demo data and
expects a finding, checks the page does not scroll sideways, clears the demo rows, saves a reading and finds it after a reload,
checks a backwards reading is refused, and runs the night test and expects the "where to look first" list. Needs Go and Node 20+:
```
npm ci && npx playwright install chromium && npm run e2e
```
Node is used only for this test; the app itself is Go.

## Architecture
```
cmd/water-watch        main: flags, http.Server with timeouts
internal/analysis      pure functions: Intervals(), Analyze(), NightTest()  (no I/O, easy to test)
internal/store         SQLite via modernc.org/sqlite (pure Go), parameterised queries, demo data
internal/server        net/http routes + embedded web app (go:embed), security headers (CSP)
internal/server/web    vanilla JS UI, no build step; user text is inserted with textContent only
```
API: `GET/POST /api/readings`, `DELETE /api/readings/{id}`, `GET /api/analysis?price=`, `POST /api/night-test` (`{start,end,hours}`, stateless), `GET /api/readings.csv` (download your readings as `date,value_m3`), `POST /api/readings/import` (CSV body; answers `{imported, skipped, skippedRows}`), `POST/DELETE /api/demo`.

## Limits (honest)
- Single household, no accounts or login: run it for yourself on a trusted network.
- Thresholds (3.5 robust z, 1.5×, 1.3×) are sensible defaults, not tuned on real meter data.
- Readings every few days work best; one reading a month gives too few intervals.
