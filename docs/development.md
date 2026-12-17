# Development

Go 1.26 or newer runs the portal. The embedded frontend uses HTML, CSS, JavaScript and a local copy of @xterm/xterm 6.0.0 in `web/vendor` with its MIT license. The graphical console loads the unmodified ES modules from `@novnc/novnc@1.7.0` on demand. Its `core`, `vendor`, authors and license files are included in [web/vendor/novnc](../web/vendor/novnc/LICENSE.txt). No npm install or CDN is required to play.

## Static-only mode

Run `go run .` from the project directory. In a second terminal run `go run . key`. Open [localhost:8080](http://localhost:8080). This mode includes three built-in puzzles and custom text challenges without the two-team lab limit. The local event lives in `data/`. Keep it separate from Compose events.

## Checks

```sh
go mod verify
go vet ./...
go test ./...
node --check web/app.js
node scripts/check-modes.mjs
node --test scripts/portability.test.mjs
docker compose build portal
node scripts/smoke.mjs
```

Use Node 24 for the last checks. The mode check renders all Compose profiles, verifies both practice launch paths match and checks for unexpected shell workers, mounts and port bindings. The portability tests exercise kit verification, engine requirements and image fingerprints without Docker. The smoke test creates a uniquely named temporary Docker project on a free loopback port, runs a two-team puzzle event, restarts the portal and removes its test containers and volume. See [practice tests](network.md#4-verify-the-prototype) and the [offline rehearsal](portability.md) for the actual WireGuard and VM checks.

## How it works

- **Portal** — Go serves embedded assets, enforces the event clock and authorizes every action. A random organizer key is generated on the first start. Team codes create 12-hour sessions.
- **Scores** — SQLite in WAL mode stores one solve per team and challenge. Higher totals rank first. Earlier last solves break score ties, followed by team creation order.
- **Puzzles** — Each trusted Lights out process maintains one board. The portal resolves the destination from the authenticated team and returns that team's flag only on completion. The browser never supplies an upstream URL.
- **Runtime** — Compose starts two fixed puzzle containers with read-only root filesystems, process and memory limits, and separate internal networks. The portal joins both networks. These services run a controlled Go program. They are unsuitable for arbitrary images or shells.

## Roadmap

1. Verify offline DNS and HTTPS on a real classroom LAN. Measure Windows and Linux host overhead.
2. Add individual accounts, revocation, consistent backups, a restricted worker and preflight checks for storage and network enforcement.
3. Complete the two-device offline rehearsal, four-hour workload and remaining network acceptance checks before retiring the [interactive prototype](labs.md).
4. Add multi-service packages, dedicated Linux KVM and installer ISO preparation.

## Browser integration tests

Install Chrome and Node 24. After building both Compose files, run the following from the repository root. Playwright is a development-only dependency.

```sh
npm install --prefix .tools --ignore-scripts playwright@1.66.0
node scripts/labs.mjs
node scripts/labs.mjs --iso
node scripts/labs.mjs --qcow2
node scripts/labs.mjs --ova
node scripts/labs.mjs --ovf
node scripts/labs.mjs --vmdk
node scripts/labs.mjs --vdi
```

To check real network traffic, run `node scripts/labs.mjs --guest path/to/guest.qcow2` with a trusted x86 BIOS image that boots in 768 MiB, accepts DHCP on e1000 and answers ICMP. This test imports the image into a disposable event, checks both teams' browser terminals, then powers off one VM and verifies that only the other still responds. The generated fixtures have no network stack.

Each run creates and removes a temporary Compose project. Use at least two CPUs and 4 GiB of Linux memory for the test settings. It signs in as organizer and two teams in headless Chrome, checks shell separation, reconnects, imports a tiny boot fixture and tests graphical keyboard input, framebuffer output, serial I/O, resource changes, reset, power off and pause. The OVA run also checks simultaneous independent displays. No third-party guest OS is included.

The appliance tests use the local VM image to generate disks from the sample boot sector. The OVA fixture includes a stream-optimized VMDK. The OVF fixture tests selecting the companion disk first. The tests also verify the converter's mounts, network mode, scratch cleanup and the displayed source format and hardware metadata.

Please include the OS, Docker version, reproduction steps and expected behavior in issues. Remove all keys, codes, cookies and event data first.
