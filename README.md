# CTF Anywhere

Host a private two-team **Capture the Flag** tournament. Give each team a browser-based Kali shell, a puzzle board and a disposable copy of a small virtual machine. Players need only a browser.

**Local prototype for trusted participants and trusted images.** One event per Docker project. Keep the interactive demo on your own computer.

## Quick start

Install [Docker with Compose](https://docs.docker.com/compose/install/) and use x86-64 Linux containers. Interactive labs require a Linux Docker engine with `/dev/net/tun` and private TAP support. The first build downloads dependencies and can take several minutes. After that, play works offline.

```sh
git clone https://github.com/Mostik00/CTF-Anywhere.git
cd CTF-Anywhere
docker compose -f compose.yaml -f compose.labs.yaml build
docker compose -f compose.yaml -f compose.labs.yaml up -d --wait --pull never
docker compose exec portal /ctf key
```

1. Open [localhost:8080](http://localhost:8080) and sign in with the key from the last command. **Keep this key private.**
2. Add one or two teams. Give each team only its own code. Choose **Import VM / ISO → Use sample live ISO → Add VM lab** to try a tiny included guest, or [bring your own image](docs/labs.md).
3. Open a private browser window for a player. Sign in using a team code. Use a separate browser profile for the second team.
4. In the organizer window, choose a duration and **Start event**. Players can now **Open Kali terminal**, type `lab tools` for the offline toolkit or `lab` for the team's Lights out board.
5. As a player, click **Start VM** and open **Graphical console**. Click the guest display and press Enter at the prompt. Submit the two letters in *First contact*. **Serial console** also works with this sample.
6. Pause, resume or export results from the organizer view. Ending the event closes submissions permanently.

**Lighter puzzle-only option** — Replace both long Compose commands with `docker compose build portal` and `docker compose up -d --wait --pull never`. This skips Kali and VM workers. See [Hosting options](docs/hosting.md) for a private LAN, a new event, offline transfer or a different port.

## What's included

| Players | Organizers |
| --- | --- |
| Three starter puzzles and a shared Lights out board per team | Invite codes and custom text puzzles |
| Team-specific Lights out flags and one score per solve | Server timer, pause, resume and end |
| Three Kali sessions per team with shared temporary files | Rotate codes and revoke team sessions |
| Graphical and serial VM consoles, plus a private Kali-to-VM link | One [VM challenge](docs/labs.md) from OVA, OVF, VMDK, VDI, ISO, QCOW2 or raw disk |
| Standings refreshed every four seconds | SQLite storage for teams, submissions that scored and standings |

The starter answers are in the source. Use them for practice. Each team shares one login, so everyone with its code can play as that team.

**Connecting from Kali** — Start a guest that supports DHCP on an e1000 adapter. Once it boots, run `ping -c 3 $LAB_IP` in the browser terminal. Each team has its own copy at `10.0.2.15`. For a guest website, try `lab web /`. The sample ISO only exercises the consoles. See [guest networking](docs/labs.md#private-guest-network).

**Bringing a VM?** Select a single-disk `.ova` on its own, or select the `.ovf` and its matching `.vmdk` or `.vdi` together. The offline converter prepares a QCOW2 template. Choose **VM resources** after import to adjust CPU and RAM for both teams. The default is 1 vCPU and 384 MiB per guest. [Check the image requirements](docs/labs.md#organizer) before uploading.

## Stop and resume

```sh
docker compose -f compose.yaml -f compose.labs.yaml stop
docker compose -f compose.yaml -f compose.labs.yaml start
```

Pause before stopping to freeze the countdown. Scores and the uploaded template survive restarts. Puzzle boards, Kali files and VM changes are temporary. Retrieve the organizer key with `docker compose exec portal /ctf key`. Omit both `-f` arguments for puzzle-only events.

**Updating an existing installation?** After updating the code, repeat the quick start's `build` and `up` commands with the same Compose project name and port. This creates the converter and replaces outdated containers while reusing the event volumes. The `start` command alone reuses the old containers.

## What this prototype isolates

The portal routes each team to a separate built-in puzzle process on a private Docker network. Only the portal publishes a port. The application has no Docker socket. These are trusted puzzles built into the project.

Each team’s Kali and QEMU workers share a private network namespace with no external interface. A setup service creates the team’s virtual link. The portal uses separate Unix sockets for control and consoles. These are shared-kernel containers. Full sandbox enforcement, durable workspaces, production KVM and public hosting remain unverified. [Lab limits and safety](docs/labs.md)

[Hosting guide](docs/hosting.md) · [Development and roadmap](docs/development.md) · [Report a bug](https://github.com/Mostik00/CTF-Anywhere/issues)
