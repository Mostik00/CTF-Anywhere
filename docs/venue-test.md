# Offline rehearsal with two physical devices

**Status — pending.** Use this worksheet for a fresh trusted practice event. A passing container test covers neither the venue router nor player devices.

## Before leaving internet access

1. Follow [network setup](network.md) to build the three images and save the network practice ISO. Copy the ISO, this worksheet and the guide locally. Keep the serial demo ISO for console events.
2. Prepare one organizer host and two separate player computers. Install WireGuard on both. Use different browser profiles and set their clocks from the same source. Keep all private profiles on their respective devices.
3. Use a dedicated event network with client isolation. Reserve the host's LAN IPv4 address. Check that the event pool does not overlap the venue, host or either device's networks. Prepare trusted HTTPS and local DNS. Verify that both devices can open the portal without a certificate warning.
4. Use a separate practice project and a disposable event. Bind the VPN ports to the reserved LAN address. Permit the portal and two UDP ports from the event network only. Leave the guest ports unpublished.

## Run without internet

Disconnect the venue uplink and disable mobile fallback. Keep local networking and the two tunnels available. Leave the uplink offline through the last step. Log times in UTC. Use the fixture only. Never record access codes or profiles.

| Step | Expected result | Observed result and time |
| --- | --- | --- |
| Sign in locally, create Blue then Green and upload the practice ISO | Both players can join and register independently in the lobby | |
| Activate one profile per computer | Both profiles route only the assigned /32. The website is unavailable before play | |
| Start the event and both VMs | Open each assigned HTTP address in a fresh tab. Record two distinct guest boot IDs | |
| Submit a known practice answer for Blue | Only Blue receives the points. Refresh both standings | |
| Reset Blue | Blue gets a new boot ID. Green retains its original ID and connection | |
| Pause during active requests | Both stop receiving lab data within five seconds. Portal access remains available | |
| Resume | Both original post-reset IDs return | |
| Revoke Blue during active requests | Blue loses access within five seconds. Green remains available | |
| Change Green's team code | Green loses access and the old login stops working | |
| End the event | Both profiles remain blocked and the final scores survive refresh | |

For timing, open the assigned fixture address with `/stream` appended in a streaming HTTP client on each player device. For example, use `curl -N --noproxy "*" http://10.203.1.15/stream` on Blue with the default pool. Use `curl.exe` in Windows PowerShell. A new line arrives every 200 ms. Compare the last received line with the organizer action time. Start a fresh stream after resume. Check a fresh request too. A cached page or an idle VPN icon cannot confirm a cutoff.

## Record the outcome

- Date, operator, commit, host OS, Docker engine, router and player OS versions
- LAN-only DNS and certificate trust on both clients, UDP ports and guest IDs
- Pause and revocation cutoff times, score change and any failures
- Result — pending / passed / failed

Mark passed only after both physical devices meet every expectation offline. Use the automated isolation test separately for server-side denial checks. Stop the practice project, remove test profiles from both devices and restore the venue uplink.
