# CTF Anywhere

Host a **Capture the Flag event for one or two teams**. Play puzzles in a browser or connect your own computer to a private team VM. Organizers manage team codes, set a timer and export results.

[Quick start](#quick-start) · [Find the organizer key](#find-the-organizer-key) · [Run an event](#run-an-event) · [Stop and resume](#stop-and-resume) · [Troubleshooting](#troubleshooting)

| Choose one mode | What players get | Healthy services |
| --- | --- | --- |
| **Puzzles only** | Three starter puzzles, custom challenges and a Lights out board per team | 3 |
| **[WireGuard practice](docs/network.md)** | Puzzles and a separate VM per team. Up to three devices per team can reach HTTP on port 80 and ping the VM | 10 |
| **[Interactive demo](docs/labs.md)** | Puzzles, three hosted Kali shells per team and a private VM with graphical and serial consoles | 10 |

**Use a separate project for each event.** The portal remembers the event mode. When upgrading, keep the original project name and mode. Read the [migration notes](docs/network.md#upgrading-an-event) before changing your setup.

> **Local prototype.** Use trusted players and images. The portal listens on this computer only by default. Interactive workers share the host kernel. For a private LAN or VPS, see the [puzzle-only hosting guide](docs/hosting.md#private-lan-or-private-vps).

## Requirements

- **Windows** — Start [Docker Desktop](https://docs.docker.com/desktop/setup/install/windows-install/) in Linux container mode on an x86-64 PC.
- **Linux** — Use Docker Engine with the [Compose plugin](https://docs.docker.com/compose/install/) on x86-64.
- **Both VM modes** — The Docker engine needs `/dev/net/tun` and private TAP support. Start with **4 GiB of RAM for Docker's Linux environment** for the sample. Check the [VM sizing estimates](docs/labs.md#vm-resources) before importing a larger guest.
- **WireGuard practice** — Use at least two Linux CPUs, Compose 2.24.4 or newer and a compatible Linux engine. Check [network prerequisites and UDP ports](docs/network.md#1-prepare-the-host). Players need a WireGuard client.

The first build needs internet access. For a disconnected venue, prepare the [offline practice kit](docs/offline.md) or [transfer puzzles only](docs/hosting.md#offline-transfer). VMs use software emulation. Keep practice private and use trusted images and players.

**Testing a new computer?** After verifying and loading the offline kit, run `node scripts/network.mjs --kit` inside its folder. The [host rehearsal](docs/portability.md) runs a temporary two-team event and saves a report. It requires Node 24.

## Quick start

Already have a running event? [Find its key](#find-the-organizer-key) before starting another project.

### 1. Get the project

With Git installed, run these commands in PowerShell or a Linux terminal.

```sh
git clone https://github.com/Mostik00/CTF-Anywhere.git
cd CTF-Anywhere
```

Without Git, [download the ZIP](https://github.com/Mostik00/CTF-Anywhere/archive/refs/heads/main.zip), extract it and open a terminal in the folder containing `compose.yaml`.

Check that Docker is running and Compose is available.

```sh
docker info
docker compose version
```

The default project is `ctf-anywhere` on port `8080`. [Customize these settings](#custom-port-and-project-name) before startup if needed.

### 2. Start one mode

**Puzzles only** — Start here for a browser-only event.

```sh
docker compose build portal
docker compose up -d --wait --pull never
```

**WireGuard practice** — Use your own devices. These commands start a separate project on the same default portal port. [Check port settings first](docs/network.md#local-and-venue-settings).

```sh
docker compose -p ctfa-practice -f compose.practice.yaml build portal blue-vm blue-link
docker compose -p ctfa-practice -f compose.practice.yaml up -d --no-build --pull never --wait
```

**Interactive demo** — Use the hosted terminal and browser consoles.

```sh
docker compose -f compose.yaml -f compose.labs.yaml build
docker compose -f compose.yaml -f compose.labs.yaml up -d --wait --pull never
```

## Find the organizer key

For **WireGuard practice**, run this in the project folder after startup.

```sh
docker compose -p ctfa-practice -f compose.practice.yaml exec -T portal /ctf key
```

For **puzzles or the interactive demo** with the default project name, run

```sh
docker compose exec -T portal /ctf key
```

Open **[localhost:8080](http://localhost:8080)** and sign in with the key. **Keep it private.** Give players only their team code.

### If the key command fails

If you see `service "portal" is not running`, check the project name, status and published port.

```sh
docker compose ls -a
docker ps --filter "label=com.docker.compose.service=portal" --format "table {{.Names}}\t{{.Ports}}"
```

If the project is stopped, [start it](#stop-and-resume) first. If it's running under a different name, use `-p`. For example, this command gets the key for `ctf-anywhere-live` on [localhost:8181](http://localhost:8181).

```sh
docker compose -p ctf-anywhere-live exec -T portal /ctf key
```

Or use the container name from `docker ps` in any directory.

```sh
docker exec ctf-anywhere-live-portal-1 /ctf key
```

## Run an event

For **WireGuard practice**, follow the [organizer and player steps](docs/network.md#2-connect-a-device). Import a network-capable guest, issue each player a separate invitation and have them activate their profile. The serial demo ISO only works with the interactive consoles.

For **puzzles and the interactive demo**, follow these steps.

1. **Invite teams.** In the lobby, select **Add team**. Share each code from **Standings** privately with that team.
2. **Set up challenges.** Use **New challenge** for text puzzles. The starter answers are public in the source. For a VM demo in interactive mode, choose **Import VM / ISO → Use sample live ISO → Add VM lab**.
3. **Start play.** Set a duration and select **Start event**. To play on the same computer, sign in with a team code in a separate browser profile.
4. **Try the sample.** Select **Start VM → Graphical console**. Click the display, press Enter and submit the two letters in **First contact**. The sample has no network or website.
5. **Finish.** Use **Pause** for breaks and **Export results** to save standings. **End event** permanently closes submissions.

### Bring your own VM

Import one trusted, single-disk x86 BIOS guest in the lobby. The **4 GiB** upload limit covers all selected files together. [Check the requirements](docs/labs.md#organizer) for OVA, OVF with its disk, VMDK, VDI, QCOW2, RAW, IMG and live ISO.

Each guest defaults to **1 vCPU and 384 MiB**. Use **VM resources** with both guests off to change this. Imported CPU and RAM settings are advisory.

Start a guest with DHCP on its e1000 network adapter. Wait for boot, then select **Open Kali terminal**. Each team's private guest uses `10.0.2.15`.

```sh
lab tools
ping -c 3 "$LAB_IP"
lab web /
```

`lab web /` requires HTTP on guest port 80. See [guest networking](docs/labs.md#private-guest-network) and [Kali tools](docs/labs.md#offline-kali-tools).

## Custom port and project name

Save settings in `.env` beside `compose.yaml` so each terminal uses the same project. This example matches the named event above.

```dotenv
CTF_PORT=8181
COMPOSE_PROJECT_NAME=ctf-anywhere-live
```

For a port change alone, set only `CTF_PORT`. **Keep the [project name](https://docs.docker.com/compose/how-tos/project-name/) unchanged** to retain access to your event and key. If you use `-p` instead of `.env`, include it after `docker compose` every time.

## Stop and resume

For **WireGuard practice**, [stop the complete stack](docs/network.md#3-run-and-stop-practice). Recreating the gateways requires new device profiles. The following table covers the other modes.

Have teams save their work, then select **Pause** to freeze the timer. **Stopping clears Kali files, board positions and VM changes.** The database, organizer key, scores and uploaded template survive in Docker volumes. `down -v` deletes those volumes.

| Mode | Stop now | Start again later |
| --- | --- | --- |
| Interactive labs | `docker compose -f compose.yaml -f compose.labs.yaml stop` | `docker compose -f compose.yaml -f compose.labs.yaml start` |
| Puzzles only | `docker compose stop` | `docker compose start` |

Select **Resume** when ready. After updating the source or changing ports, repeat [build and up](#2-start-one-mode) with the same project name and mode. `start` reuses the old containers.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Portal or key unavailable | [Check the project name and port](#if-the-key-command-fails). Start the project if stopped. |
| Missing Kali or VM controls | Players need interactive mode and a running event. VM controls require an imported image. |
| Link setup fails | Check `docker compose -f compose.yaml -f compose.labs.yaml logs --tail 30 blue-link green-link`. Use puzzles only if TAP is unavailable. |
| Blank serial screen or ping timeout | Open **Graphical console**. A powered-on guest may still be booting. Some guests lack serial output or ignore ping. |

[Hosting and offline transfer](docs/hosting.md) · [Interactive lab guide](docs/labs.md) · [Development and tests](docs/development.md) · [Report a bug](https://github.com/Mostik00/CTF-Anywhere/issues)
