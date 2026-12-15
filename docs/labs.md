# Interactive labs

Use the [quick start](../README.md) on a local machine with x86-64 Linux containers. The two-team demo uses software emulation. It needs neither a Docker socket inside a service nor nested virtualization. Use only trusted images and trusted players. The workers share the Docker host's kernel.

## Organizer

During the lobby, choose **Import VM / ISO**. Choose **Use sample live ISO** to fill the form with a small serial exercise. It boots a tiny program that answers each key with two letters. It has no website or operating system.

For your own image, choose a file, add player instructions, enter the exact answer already present in your guest, and choose the points. The answer is the same for both copies of an imported lab. The separate Lights out board has unique team flags. The upload replaces the previous VM challenge only in the lobby. Verify the displayed SHA-256 against your source before starting.

| Input | Requirements |
| --- | --- |
| Live ISO | Bootable x86 BIOS CD image with an ISO 9660 signature. No installer disk. |
| Raw disk | Bootable sector-aligned `.raw` or `.img` with an MBR signature. |
| QCOW2 | Standalone v2 or v3 disk up to 32 GiB virtual size. No backing chain, external data, encryption or incompatible feature bits. |
| All | Up to 4 GiB per upload, 30-minute transfer window. Provision room for the old and new files when replacing an image. Use media you have permission to run. |

The portal streams the file to an event volume under its digest. Each worker checks that digest before every boot. Header checks cannot prove an image is safe, bootable or compatible. A guest needs legacy BIOS support, 384 MiB RAM or less, one emulated x86 CPU, IDE storage and a text console on COM1 or an HTTP service on TCP 80 with DHCP on an e1000 NIC. Graphical-only guests, UEFI-only guests, desktop installers and larger OS images are outside this demo.

## Player

- **Open Kali terminal** starts an individual Bash PTY in minimal Kali. Up to three sessions share a team's processes and files. The base image contains standard shell utilities and the project’s `lab` command. It has no package downloads or general network access.
- Run `lab` to view the same board as the Lights out challenge. Try `lab 5` to toggle the center and its neighbors. Open the puzzle in the browser when solved.
- **Start VM** verifies the template and powers on the team's guest. The powered-on indicator means the emulator opened its serial port. The guest OS may still be starting.
- **Serial console** attaches one viewer at a time. Press Enter if the guest already printed its prompt. Switch back to Kali and use `lab web /` or `lab web /path` to read an HTTP response from the assigned guest. It displays at most 1 MiB of the response body as terminal text. Guest HTML never runs in the portal. This is a fixed HTTP client, with no general TCP forwarding.
- **Reset VM** starts a fresh copy. **Power off** discards guest changes. Neither affects the shared Kali folder. A browser reconnect opens a new shell. The 64 MiB home directory lasts until the workspace container stops. Save important work before stopping the stack.

## Limits and recovery

Each team has its own Kali worker (512 MiB, 0.5 CPU), QEMU supervisor (896 MiB, one CPU) and puzzle process. The guest starts on request and uses a temporary overlay with a 256 MiB write budget for disks. A full overlay can cause guest I/O errors. These settings are caps, not measured minimum host specs.

The portal authenticates one-use 15-second console tickets against the session and exact Origin. It routes sessions through fixed, per-team sockets. Kali and QEMU have Docker networking disabled. Only the portal publishes a host port. Each worker has a read-only root filesystem, no Linux capabilities and a process cap. Access control and ticket issuance still share one portal process. There is no independent grant service, hardware isolation guarantee or hostile-workload certification.

Pause closes consoles and blocks new player actions. Existing background jobs and guest clocks can keep running. Changing a code signs out that entire team. The VM powers off after the event ends or after approximately 15 seconds without a portal lease. Stopping containers clears temporary files. Do not reuse a project for another event.

If a worker fails, check its health and logs. The first team uses blue, the second green.

```sh
docker compose -f compose.yaml -f compose.labs.yaml ps
docker compose -f compose.yaml -f compose.labs.yaml logs --tail 30 blue-vm blue-kali
```

For an offline transfer, save all three images with `docker save -o interactive.tar ctf-anywhere:local ctf-anywhere-kali:local ctf-anywhere-vm:local`. Transfer the archive and both Compose files. Run `docker load -i interactive.tar` and use the two-file quick start with `up -d --no-build --wait --pull never`. Event data and private templates are excluded. No signed bundle or backup is implied.
