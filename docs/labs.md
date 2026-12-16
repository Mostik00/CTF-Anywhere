# Interactive labs

Use the [quick start](../README.md) on a local machine with x86-64 Linux containers. The two-team demo uses software emulation. It needs neither a Docker socket inside a service nor nested virtualization. Use only trusted images and trusted players. The workers share the Docker host's kernel.

## Organizer

During the lobby, choose **Import VM / ISO**. Choose **Use sample live ISO** to fill the form with a small serial exercise. It boots a tiny program that answers each key with two letters. It has no website or operating system.

For your own image, choose a file, add player instructions, enter the exact answer already present in your guest, and choose the points. The answer is the same for both copies of an imported lab. The separate Lights out board has unique team flags. The upload replaces the previous VM challenge only in the lobby. Verify the displayed SHA-256 against your source before starting.

| Input | Requirements |
| --- | --- |
| OVA | Select one uncompressed `.ova` tar archive. It must contain a single OVF descriptor and its VMDK or VDI at the top level. |
| OVF | Select the `.ovf` and the original `.vmdk` or `.vdi` together in the same file picker. Keep the disk filename exactly as referenced. |
| VMDK | One self-contained sparse `.vmdk` in `monolithicSparse` or `streamOptimized` format. Split disks and separate extent files are unsupported. |
| VDI | One standalone, fixed or dynamically allocated `.vdi`. No differencing disks or snapshots. |
| Live ISO | Bootable x86 BIOS CD image with an ISO 9660 signature. No installer disk. |
| Raw disk | Bootable sector-aligned `.raw` or `.img` with an MBR signature. |
| QCOW2 | Standalone v2 or v3 disk up to 32 GiB virtual size. No backing chain, external data, encryption or incompatible feature bits. |
| All | Up to 4 GiB total per upload. Upload and conversion must finish within 30 minutes. Use media you have permission to run. |

### Appliance conversion

The offline converter turns VMDK and VDI disks, including those in appliances, into standalone QCOW2 templates. Allow up to **32 GiB virtual disk size** and **4 GiB converted file size**. Keep enough free Docker storage for the current template, the staged upload and two scratch files of up to 4 GiB each. A rejected conversion leaves the current lab in place.

Use a single VM with one unencrypted disk. OVF descriptors are limited to 2 MiB. The organizer sees the declared CPU and RAM when available. They do not change the demo's guest allocation. The importer ignores appliance network settings and optional OVA manifest, certificate and NVRAM files. It does not authenticate signatures. Verify the source independently. The source SHA-256 covers the OVA archive, the companion disk for OVF, or the standalone disk. The second hash covers the converted template.

The portal streams the file to an event volume under its digest. Each worker checks that digest before every boot. Header checks cannot prove an image is safe, bootable or compatible. Use a legacy BIOS x86 guest with IDE storage and standard VGA. For the optional guest web client, use DHCP on an e1000 NIC and HTTP on port 80. UEFI-only guests and installer workflows remain unsupported.

### VM resources

After importing an image, choose **VM resources**, select the vCPU count and RAM per guest, then choose **Save resources**. The setting applies equally to both teams and persists across restarts and image replacements. Existing events default to 1 vCPU and 384 MiB. Compare the assigned values with the displayed appliance request. The importer never increases the allocation automatically.

Use the lobby or a paused event with both VMs off. Pausing leaves guests running. If necessary, have both teams save their work and power off before pausing. Powering off discards guest changes. The organizer cannot resize a running VM.

The supported range is 1–2 virtual CPUs and 256–2,048 MiB per guest in 128 MiB steps, subject to host limits. On Windows, check the memory available to Docker's Linux environment with `docker info`. The PC's total installed RAM can be higher.

| RAM per guest | WireGuard practice | Interactive demo |
| --- | --- | --- |
| 384 MiB (default) | 3.25 GiB | 3.75 GiB |
| 768 MiB | 4 GiB | 4.5 GiB |
| 1 GiB | 4.5 GiB | 5 GiB |
| 2 GiB | 6.5 GiB | 7 GiB |

These are **admission thresholds** for total Linux memory. The [sizing check](../internal/guest/resources.go) adds both guests and 512 MiB per worker to a platform allowance of 1.5 GiB for practice or 2 GiB for the interactive demo. Practice reserves two equal slots. Assigning one vCPU per guest requires two visible Linux CPUs and assigning two requires four. Workers also check their cgroup v2 limits before launch. Other applications, Docker and the host OS need headroom. Measure the actual workload before relying on these estimates.

## Player

- **Open Kali terminal** starts an individual Bash shell. Up to three sessions share a team's processes and temporary files. Run `lab tools` to see the offline tools. They are installed when the image builds. Team shells have a private link to their VM, with no sudo, package downloads or internet access.
- Run `lab` to view the same board as the Lights out challenge. Try `lab 5` to toggle the center and its neighbors. Open the puzzle in the browser when solved.
- **Start VM** verifies the template and powers on the team's guest. The powered-on indicator means both console sockets exist. The guest OS may still be starting.
- **Graphical console** shows the guest screen even if COM1 is silent. Click the display to focus the keyboard and mouse. Use **Full screen** if available. **Close display** leaves the guest running. Each team can have one graphical viewer and one serial viewer. The bundled noVNC client connects over the portal's authenticated WebSocket. QEMU listens on a private Unix socket with no published VNC port.
- **Serial console** attaches one viewer at a time. Press Enter if the guest already printed its prompt. Closing the console leaves the guest running.
- **Reset VM** starts a fresh copy. **Power off** discards guest changes. Neither affects the shared Kali folder. A browser reconnect opens a new shell. The 64 MiB home directory lasts until the workspace container stops. Save important work before stopping the stack.

### Private guest network

Start the VM, wait for the guest OS to initialize its e1000 adapter, then open Kali. Each team uses an independent copy of the same address space. Kali is `10.0.2.10` on `lab0`. The team's link service reserves `10.0.2.15` for the guest through DHCP. Browser shells expose that address as `$LAB_IP`.

```sh
echo "$LAB_IP"
ping -c 3 "$LAB_IP"
lab web /
```

The last command requires a web server on guest port 80. It prints the status and up to 1 MiB of body text. Use `curl --max-time 10 "http://$LAB_IP/"` for a standard HTTP client. No VM service is published to the host. Services listening on Kali's private address can also receive traffic from that team's VM.

If ping times out, check the graphical console. The sample ISO has no network stack. A guest OS can be booting, use a different static IP or ignore ICMP. The power indicator and `$LAB_IP` do not confirm guest readiness.

The Docker engine must expose `/dev/net/tun` and permit TAP setup. If setup fails, check the `blue-link` and `green-link` logs. Use puzzle-only mode on unsupported hosts. Stop and start the entire project together so workers rejoin their team's network.

### Offline Kali tools

| Task | Commands |
| --- | --- |
| Scripting, images and data | `python3` with Pillow, `jq`, `sqlite3`, `bc` |
| File formats and encoding | `file`, `strings`, `xxd`, `readelf`, `objdump`, `sha256sum`, `base64` |
| Searching and editing | `rg`, `grep`, `gawk`, `sed`, `less`, `nano`, `vi`, `tree` |
| Archives | `7z`, `zip`, `unzip`, `tar`, `gzip`, `bzip2`, `xz`, `zstd` |

For a quick check, run `printf 'SGVsbG8K' | base64 -d`. It prints `Hello`. Keep files in the shared team home directory and save anything important before the workspace stops.

## Limits and recovery

Each team has its own Kali worker (512 MiB, 0.5 CPU), QEMU supervisor (2,560 MiB and two CPUs maximum) and puzzle process. Guest memory is allocated on demand. A temporary disk overlay has a 256 MiB write budget. A full overlay can cause guest I/O errors. Benchmark the host before relying on these limits.

The portal authenticates one-use 15-second console tickets against the session and exact Origin. It routes sessions through fixed, per-team sockets. Only the portal publishes a host port. Kali and QEMU run unprivileged with read-only root filesystems and no Linux capabilities. A separate link service per team has `NET_ADMIN` in its own namespace with no external interface or default route. It creates a TAP device for QEMU. Kali has no access to the device node or raw sockets. The team group can use ICMP echo sockets. Access control and ticket issuance still share one portal process. There is no independent grant service, hardware isolation guarantee or hostile-workload certification.

Pause closes consoles and blocks new player actions. Existing background jobs and guest clocks can keep running. Changing a code signs out that entire team. The VM powers off after the event ends or after approximately 15 seconds without a portal lease. Stopping containers clears temporary files. Do not reuse a project for another event.

If a worker fails, check its health and logs. The first team uses blue, the second green.

```sh
docker compose -f compose.yaml -f compose.labs.yaml ps
docker compose -f compose.yaml -f compose.labs.yaml logs --tail 30 blue-link blue-vm blue-kali converter
```

For an offline transfer, save all three images with `docker save -o interactive.tar ctf-anywhere:local ctf-anywhere-kali:local ctf-anywhere-vm:local`. Transfer the archive and both Compose files. Run `docker load -i interactive.tar` and use the two-file quick start with `up -d --no-build --wait --pull never`. Event data and private templates are excluded. No signed bundle or backup is implied.
