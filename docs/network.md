# WireGuard practice prototype

Two teams can each use up to three devices to reach their own copy of a trusted VM. Players can use HTTP on port 80 and ICMP echo. The portal displays the assigned IP during play. Team one is Blue and team two is Green.

**Use this in a new, trusted practice event only.** The prototype uses QEMU software emulation. It has no public tournament security guarantee. The existing interactive mode stays available separately. In network mode there is no hosted Kali workspace or browser console. Organizers issue one-time invitations in the portal. Each player downloads a separate WireGuard profile.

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

## 2. Connect a device

### Organizer

1. Sign in using the organizer key, add Blue and Green and import a trusted [compatible VM](labs.md#organizer). It must use DHCP on the emulated e1000 interface and serve HTTP on port 80. The built-in serial ISO has no networking. Use the practice ISO below for a demonstration.
2. Under **Network management**, select **Create invitation** for the correct team. Share it privately with one player. Send the team's login code separately. Each invitation reserves one of three device slots for ten minutes and can be redeemed once. The organizer cannot retrieve the original invitation after closing the dialog. Use **Cancel invitations** to invalidate that team's unused codes and free the reserved slots.
3. A gateway must be online to register a device. For a remote event, set `CTF_NET_BIND` to the private LAN address and `CTF_ORIGIN` to the trusted HTTPS portal before startup. Profiles use this IPv4 address and the chosen team UDP port. A loopback profile works only on the host.

### Player

1. Sign in with the team code. Open **Connect to lab** even while the event is in the lobby. Enter a device name and your one-time invitation.
2. Select **Register device**, then download the `.conf` file before closing the dialog. Your browser generates the key locally using Web Crypto X25519. Only the public key goes to the portal. Treat the file as a password. Never email it or commit it. If lost, remove the registration and request a new invitation.
3. Import the file in WireGuard and activate it on the device running your applications. For a local VM, use WireGuard inside that VM. If your browser cannot generate a key, create a tunnel in WireGuard first, choose **Use a key from WireGuard instead** and enter its **public** key. Add the returned settings below your existing private key in that tunnel.
4. Leave the default route and DNS unchanged. Only your assigned lab IP belongs in `AllowedIPs`. Turn the tunnel off in WireGuard to disconnect temporarily. Signing out of the portal keeps the profile registered. **Remove device** permanently revokes a registration created in the current browser session. An organizer can revoke it from any organizer session.

## 3. Run and stop practice

Start the event, activate the VPN and select **Start VM** on the team page. Allow the guest OS time to boot. Open the displayed IP in the player's browser using HTTP. The powered-on status indicates a running VM. A working application also needs a DHCP lease and its web service running.

Watch the separate indicators. A recent VPN handshake means the gateway heard from the device within three minutes. VM power shows the guest process state. A web reply means the gateway saw the guest accept a TCP connection on port 80 during the last 30 seconds. This is a passive observation. Open the site to trigger it. The indicator cannot verify page content.

**Revoke** removes one device. **Isolate team** suspends one team's lab access. **Emergency stop** blocks both teams without stopping the clock or submissions. Lifting the emergency stop preserves individual team restrictions. **Pause** also pauses the event clock. Network changes normally apply on the next one-second heartbeat. If a renewal fails, the kernel closes access after three seconds. A peer change resets the team's tracked connections, so other teammates may need to reconnect.

Changing a team code clears its registrations, pending invitations and browser sessions. Ending the event removes access for both teams. Resetting a VM discards guest changes and clears old flows. The host command `/network status` inside a link container remains available for diagnostics. The portal replaces the Phase 1 host registration and revocation commands.

Stop the entire practice stack together. Keep the volumes if you need the scores and imported template.

```sh
docker compose -p ctfa-practice -f compose.yaml -f compose.labs.yaml -f compose.network.yaml down
```

The event database stores device public keys, registration and revocation times, invitation hashes and isolation settings. Gateway private keys live only in memory. Recreating a gateway changes its identity and invalidates previous profiles. After a gateway failure, recreate the complete practice stack and issue new invitations. Do not restart a single network component in isolation.

## 4. Verify the prototype

With the three prototype images built and Node 24 available, run the following commands.

```sh
docker build -t ctfa-network-fixture:test scripts/network-fixture
node scripts/network.mjs
```

The test starts a randomly named project, two Linux guests and two isolated WireGuard clients. The transport networks have no internet route or published UDP ports. It verifies separate guest boot IDs, authorized HTTP and ICMP, denial of other addresses and ports, an active stream during pause, frozen-worker expiry, independent reset, revocation and code rotation. It removes its own containers and volumes. No live event is needed.

On Docker Desktop, also run `node scripts/network.mjs --desktop` to exercise temporary loopback-only UDP bindings through the host. This variant needs Docker Desktop's host forwarding and uses ordinary Docker bridges. Both tests exercise portal enrollment, team isolation and the emergency stop.

To save the same trusted fixture for a manual demonstration, use Node from the project root. This command refuses to overwrite an existing file.

```sh
node -e "require('node:fs').writeFileSync('practice.iso',require('node:child_process').execFileSync('docker',['run','--network','none','--rm','ctfa-network-fixture:test'],{maxBuffer:48*1024*1024}),{flag:'wx'})"
```

Use the [two-device offline worksheet](venue-test.md) for the physical milestone. Neither Docker test verifies a venue router or two player computers.

## How isolation works

Each team's ingress creates a kernel WireGuard interface and moves it into its link's network namespace. The encrypted UDP socket stays in ingress. The link has loopback, WireGuard and a private TAP for QEMU, with no default route. Each peer is pinned to one source address. The gateway translates only its assigned target to the guest at `10.0.2.15` and rewrites the source to the local TAP address. This allows replies without a guest default route. There is no shared Ethernet segment between players.

The portal uses one local Unix socket per team to renew access every second during play. The portal sends the desired public keys with the lease. Each gateway checks the target and server identity, validates at most three keys and derives the allowed addresses locally. The link's local status socket is read-only. A three-second kernel timeout gates both directions, including established flows. Losing renewals blocks traffic even if the gateway process is frozen. The portal and host administrators remain trusted. Independent authorization, hostile-workload validation and capacity benchmarks are still pending.
