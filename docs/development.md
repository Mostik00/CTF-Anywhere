# Development

Go 1.25 or newer runs the portal. The embedded frontend uses plain HTML, CSS and JavaScript. No npm install or CDN is required.

## Static-only mode

Run `go run .` from the project directory. In a second terminal run `go run . key`. Open [localhost:8080](http://localhost:8080). This mode includes three built-in puzzles and custom text challenges without the two-team lab limit. The local event lives in `data/`. Keep it separate from Compose events.

## Checks

```sh
go mod verify
go vet ./...
go test ./...
node --check web/app.js
docker compose build portal
node scripts/smoke.mjs
```

Use Node 24 for the last checks. The smoke test creates a uniquely named temporary Docker project on a free loopback port, runs a two-team event, restarts the portal and removes its test containers and volume. It checks network membership and board separation. It does not certify isolation against hostile workloads.

## How it works

- **Portal** — Go serves embedded assets, enforces the event clock and authorizes every action. A random organizer key is generated on the first start. Team codes create 12-hour sessions.
- **Scores** — SQLite in WAL mode stores one solve per team and challenge. Higher totals rank first. Earlier last solves break score ties, followed by team creation order.
- **Puzzles** — Each trusted Lights out process maintains one board. The portal resolves the destination from the authenticated team and returns that team's flag only on completion. The browser never supplies an upstream URL.
- **Runtime** — Compose starts two fixed puzzle containers with read-only root filesystems, process and memory limits, and separate internal networks. The portal joins both networks. These services run a controlled Go program. They are unsuitable for arbitrary images or shells.

## Roadmap

1. Verify offline DNS and HTTPS on a real classroom LAN. Measure Windows and Linux host overhead.
2. Add individual accounts, revocation, consistent backups, a restricted worker and preflight checks for storage and network enforcement.
3. Prototype a minimal team Kali workspace with short-lived terminal permissions. Require isolation tests and a four-hour capacity test before advertising team counts.
4. Add multi-service challenges, followed by VM disks and ISO support on dedicated Linux KVM hosts.

Please include the OS, Docker version, reproduction steps and expected behavior in issues. Remove all keys, codes, cookies and event data first.
