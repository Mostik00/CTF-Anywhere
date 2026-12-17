# Rehearse a practice host

Use the [offline kit](offline.md) on a **disposable, trusted host**. Install Node 24 for the checks. The event itself only needs Docker and Compose. Verify the kit with the trusted checksum first, then load `images.tar`. Run from the copied kit folder on the Docker host. Leave the kit unchanged and use a clean folder without `.env` or local overrides.

## Choose a test

| Command | What it measures |
| --- | --- |
| `node scripts/network.mjs --kit` | Two guests, registration, separate access, denial checks, pause, expiry, reset, revocation and final scores |
| `node scripts/network.mjs --kit --desktop` | The same checks through temporary loopback UDP ports on Docker Desktop |
| `node scripts/network.mjs --kit --sample` | Internal transport with at least one minute of HTTP traffic and worker metrics |
| `node scripts/network.mjs --kit --soak` | Internal transport with a four-hour workload. Keep the computer awake |

The test checks kit contents, local Docker access, Linux x86-64, Compose, cgroup v2, CPU and memory, then compares image layers and launch settings with the export. It runs two 384 MiB, one-vCPU guests on software emulation. Allow 4 GiB for Docker's Linux environment. The test needs at least 3328 MiB visible there and two logical CPUs. These numbers describe the test setup only.

Each invocation creates a fresh randomly named project, a temporary loopback portal and two WireGuard clients. The default transport publishes no VPN ports. No build, pull, fixture image, source checkout, package download or player credentials are required. Normal exit removes only the disposable project and clients. If interrupted, check Docker for the exact project name printed in the report filename before cleaning up.

## Record evidence

Require a successful process exit and `"result": "passed"` in `dist/ctfa-network-*.json`. The report identifies the kit checksum, host and engine versions, visible resources, test options, last stage and elapsed time. A failed or incomplete run cannot qualify the host. Check the local terminal for diagnostics. A sample or soak adds a matching [workload log](network.md#5-check-isolation-and-recovery) with the same filename stem and a `.jsonl` extension. Keep both files. Review system details before sharing.

## Deployment checklist

| Environment | Additional checks |
| --- | --- |
| Windows Docker Desktop | Run the Desktop test. Record Windows and Linux memory separately. Verify the actual venue UDP ports are available. |
| Linux appliance on Windows | Run the internal test **inside** the Linux VM. Record hypervisor, guest CPU and memory. Repeat the [two-device rehearsal](venue-test.md) on wired and Wi-Fi networks. Check sleep and resume separately, including clock, scores and re-enrollment. |
| Private Linux VPS | Run on the server with its local Docker engine. Keep ingress closed during the internal test. Record storage, provider limits and CPU allocation. Separately verify private HTTPS, firewall rules and UDP reachability from authorized clients before any private rehearsal. Keep public VM hosting disabled. |
| Disconnected venue | Transfer to an independent clean host, disconnect the uplink, load the archive and run the internal test. Complete the [offline worksheet](venue-test.md) with real devices. |

Record the test date, available disk space, host workload, network conditions, result and unresolved failures alongside the reports. An internal pass cannot establish venue routing, KVM availability, guest security or supported capacity. Keep the two-team limit. A five-team benchmark needs five concurrent isolated slots with the same scoring and admission controls before publishing larger hardware profiles.
