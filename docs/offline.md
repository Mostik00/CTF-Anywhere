# Move WireGuard practice to an offline host

Use this kit for a **fresh trusted practice event** on another x86-64 Linux container engine. The host needs Docker, Compose, WireGuard kernel support and the other [network prerequisites](network.md#1-prepare-the-host). Install player clients before travel. Bring a compatible host, trusted media and a private copy of the checksums.

## Prepare on the connected computer

From the source repository, use Node 24 and Docker to build and export the three runtime images and the test guest.

```sh
docker compose -p ctfa-practice -f compose.practice.yaml build portal blue-vm blue-link
docker build -t ctfa-network-fixture:test scripts/network-fixture
node scripts/export-practice.mjs
```

Keep the printed SHA-256 of `SHA256SUMS` separately through a trusted channel. Copy the entire new folder into a clean directory on the destination. It contains Compose files, guides, rehearsal scripts, runtime fingerprints, `practice.iso` and `images.tar`. It excludes Kali images, event volumes, settings, profiles, organizer keys and uploaded media. Install Node 24 on the destination before disconnecting if you want the automated rehearsal.

## Verify on the destination

This kit is unsigned. Before running copied scripts or loading images, use the trusted instructions below and replace `TRUSTED_HASH` with the 64-character value from the exporter. Stop on any error. Run in the copied folder.

**Linux**

```sh
echo 'TRUSTED_HASH  SHA256SUMS' | sha256sum -c - && sha256sum -c SHA256SUMS
```

**PowerShell**

```powershell
$ErrorActionPreference = 'Stop'
if ((Get-FileHash -Algorithm SHA256 -LiteralPath SHA256SUMS).Hash -ne 'TRUSTED_HASH') {
  throw 'Untrusted checksum list'
}
Get-Content -LiteralPath SHA256SUMS | ForEach-Object {
  $hash, $file = $_ -split '  ', 2
  if ((Get-FileHash -Algorithm SHA256 -LiteralPath $file -ErrorAction Stop).Hash -ne $hash) {
    throw "Checksum mismatch for $file"
  }
}
```

## Load and rehearse

Loading the archive sets the local practice image tags. Use a host with no conflicting event.

```sh
docker image load -i images.tar
```

Run the [host rehearsal](portability.md) before the event. This creates a disposable two-team event using the bundled ISO. It writes a JSON report in `dist/` and removes the test containers and volumes.

```sh
node scripts/network.mjs --kit
```

## Start without downloading

Adjust [ports and LAN settings](network.md#local-and-venue-settings) first. The default bindings are local only.

```sh
docker compose -p ctfa-practice -f compose.practice.yaml up -d --no-build --pull never --wait
docker compose -p ctfa-practice -f compose.practice.yaml exec -T portal /ctf key
```

Open [localhost:8080](http://localhost:8080) on the host. Import `practice.iso` and enter your own test answer for scoring. The fixture serves a random boot ID. It contains no built-in flag. Follow the [connection guide](network.md#2-connect-a-device) and [offline worksheet](venue-test.md). Use a new project name for each event and keep the same name throughout that event.
