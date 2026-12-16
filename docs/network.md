# WireGuard practice prototype

Two teams can each use up to three devices to reach their own copy of a trusted VM. Players can use HTTP on port 80 and ICMP echo. The portal displays the assigned IP during play. Team one is Blue and team two is Green.

**Use this in a new, trusted practice event only.** The prototype uses QEMU software emulation. It has no public tournament security guarantee. The existing interactive mode stays available separately. In network mode there is no hosted Kali workspace or browser console. Organizers register public keys from the host. Self-service enrollment is planned for Phase 2.

## 1. Prepare the host

Use x86-64 Linux containers with Docker Compose 2.24.4 or newer, kernel WireGuard, nftables with IPv4 NAT and timeouts, connection tracking and `/dev/net/tun`. The Linux engine must support moving a WireGuard interface between container network namespaces. Keep the [VM memory and storage budget](labs.md#vm-resources). Install the [WireGuard client](https://www.wireguard.com/install/) on each player device before going offline.

Use a new project name for each event. Run commands from the repository root. The examples below use `ctfa-practice` and assume free ports 8080 TCP, 51821 UDP and 51822 UDP. Use the same project name and all three Compose files throughout.

```sh
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml build portal blue-vm blue-link
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml up -d --no-build --pull never --wait
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml exec -T portal /ctf key
```

Build once with internet access. The three images include both teams' services. For repeat offline starts use only the second and third commands. Do not post the organizer key in chat or share it with players.

### Local and venue settings

The portal and both UDP listeners bind to loopback by default. For a same-computer test, open [localhost:8080](http://localhost:8080) and use a WireGuard client on the host. A VM's loopback belongs to that VM.

For a private LAN, configure these settings **before startup** using a dedicated environment file or shell environment. Pass `--env-file` to every Compose command if you use a separate file.

| Variable | Default | What to change |
| --- | --- | --- |
| `CTF_PORT` | `8080` | Choose a free local TCP port for the portal |
| `CTF_NET_BIND` | `127.0.0.1` | Bind the two UDP listeners to the server's specific event LAN IPv4 address |
| `CTF_BLUE_PORT` | `51821` | Host UDP port for Blue |
| `CTF_GREEN_PORT` | `51822` | Host UDP port for Green |
| `CTF_NET_POOL` | `10.203.0.0/16` | Select an aligned private IPv4 /16 disjoint from player, venue, host and Docker networks. The guest's `10.0.0.0/16` is rejected |
| `CTF_ORIGIN` | empty | Set the exact HTTPS portal origin for remote browser access |

Keep the portal on loopback behind a [trusted HTTPS proxy](hosting.md#private-lan-or-private-vps). Configure venue DNS, certificates and client isolation before disconnecting internet access. Permit only HTTPS and the two selected UDP ports to the event server from the player network. Confirm the venue allows UDP. Do not expose administration, Docker, QEMU or guest services directly. A split tunnel cannot isolate laptops on the underlying Wi-Fi.

## 2. Create teams and register a device

1. Sign in as organizer, create two teams and import a trusted [compatible VM](labs.md#organizer). It must use DHCP on the emulated e1000 interface and support the intended service. The built-in serial sample ISO has no network. A small test ISO is available below.
2. On the player's computer, create a new WireGuard tunnel. If the player uses a local Kali VM, create the tunnel inside it. Keep the generated private key on that device.
3. Deliver **only the public key** to the organizer. Confirm the team and device identity in person. Wait a moment for the portal to send the team assignment.
4. The organizer registers device 1, 2 or 3 on the appropriate link. Replace the example public key below. Use `green-link` for the second team.

```sh
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml exec -T blue-link /network register 1 PLAYER_PUBLIC_KEY
```

The command returns a device address and a peer section. Keep the client's existing `[Interface]` section and private key. Add the address under that section, paste the peer section and append the endpoint. For example, Blue's first device on the host itself would have these settings.

```ini
[Interface]
PrivateKey = KEEP_THE_LOCAL_DEVICE_KEY
Address = 10.203.1.2/32
MTU = 1380

[Peer]
PublicKey = SERVER_PUBLIC_KEY_FROM_REGISTRATION
AllowedIPs = 10.203.1.15/32
Endpoint = 127.0.0.1:51821
```

For another computer, replace loopback with the organizer's event LAN address. Use the printed values for each device. Green normally uses port 51822 and target `10.203.2.15/32`. Leave DNS and the default route unchanged. Only the assigned lab IP belongs in `AllowedIPs`.

## 3. Run and stop practice

Start the event, activate the VPN and select **Start VM** on the team page. Allow the guest OS time to boot. Open the displayed IP in the player's browser using HTTP. The powered-on status indicates a running VM. A working application also needs a DHCP lease and its web service running.

Inspect device slots or revoke one device on the organizer host.

```sh
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml exec -T blue-link /network status
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml exec -T blue-link /network revoke 1
```

Status shows enrolled slots, independent of whether a device is currently online. Revocation also clears the team's tracked flows. Other enrolled teammates can reconnect on the next heartbeat. Changing a team code clears its registrations. Ending the event clears both teams. A pause blocks lab traffic while retaining registrations. VM reset discards guest changes and clears the team's old flows.

Stop the entire practice stack together. Keep the volumes if you need the scores and imported template.

```sh
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml down
```

Gateway keys and device registrations live only in memory. After a restart or gateway failure, recreate the complete practice stack, register devices again and update their server public keys. Do not restart a single network component in isolation.

## 4. Verify the prototype

With the three prototype images built and Node 24 available, run the following commands.

```sh
docker build -t ctfa-network-fixture:test scripts/network-fixture
node scripts/network.mjs
```

The test starts a randomly named project, two Linux guests and two isolated WireGuard clients. The transport networks have no internet route or published UDP ports. It verifies separate guest boot IDs, authorized HTTP and ICMP, denial of other addresses and ports, an active stream during pause, frozen-worker expiry, independent reset, revocation and code rotation. It removes its own containers and volumes. No live event is needed.

To save the same trusted fixture for a manual demonstration, use Node from the project root. This command refuses to overwrite an existing file.

```sh
node -e "require('node:fs').writeFileSync('practice.iso',require('node:child_process').execFileSync('docker',['run','--network','none','--rm','ctfa-network-fixture:test'],{maxBuffer:48*1024*1024}),{flag:'wx'})"
```

For a venue acceptance test, use two physical player devices with the internet disconnected. Register one per team, open each guest website and compare the boot IDs. Reset Blue and verify only its ID changes. Pause while both refresh, resume and revoke Blue. Confirm Green stays online after the revocation. Record OS, router, UDP port reachability, certificate trust and elapsed time to cutoff. The container test cannot validate a venue router, host port forwarding or physical device onboarding.

## How isolation works

Each team's ingress creates a kernel WireGuard interface and moves it into its link's network namespace. The encrypted UDP socket stays in ingress. The link has loopback, WireGuard and a private TAP for QEMU, with no default route. Each peer is pinned to one source address. The gateway translates only its assigned target to the guest at `10.0.2.15` and rewrites the source to the local TAP address. This allows replies without a guest default route. There is no shared Ethernet segment between players.

The portal uses one local Unix socket per team to renew access every second during play. Device registration uses a different local socket accessible only inside the gateway. A three-second kernel timeout gates both directions, including established flows. Losing renewals blocks traffic even if the gateway process is frozen. The portal and host administrators remain trusted. Independent authorization, hostile-workload validation and capacity benchmarks are still pending.
