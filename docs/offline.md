# Move WireGuard practice to an offline host

Use this kit for a **fresh trusted practice event** on another x86-64 Linux container engine. The host needs Docker, Compose, WireGuard kernel support and the other [network prerequisites](network.md#1-prepare-the-host). Install player clients before travel. Bring a compatible host, trusted media and a private copy of the checksums.

## Prepare on the connected computer

From the source repository, use Node 24 and Docker to build and export the three runtime images and the test guest.

```sh
docker compose -p ctfa-practice -f compose.practice.yaml build portal blue-vm blue-link
docker build -t ctfa-network-fixture:test scripts/network-fixture
node scripts/export-practice.mjs
```

Copy the entire newly printed folder to a clean directory on the destination. An incomplete export lacks `SHA256SUMS`. The kit includes four Compose files, guides, `practice.iso` and `images.tar`. It excludes Kali images, event volumes, local settings, profiles, organizer keys and uploaded media. Keep the included Compose files together. Use only the practice entry point.

## Verify on the destination

Compare the checksum list against the trusted copy. The checksums detect transfer errors. This kit is unsigned. Run one of the following checks in the copied folder.

**Linux**

```sh
sha256sum -c SHA256SUMS
```

**PowerShell**

```powershell
Get-Content -LiteralPath SHA256SUMS | ForEach-Object {
  $hash, $file = $_ -split '  ', 2
  if ((Get-FileHash -Algorithm SHA256 -LiteralPath $file -ErrorAction Stop).Hash -ne $hash) {
    throw "Checksum mismatch for $file"
  }
}
```

## Start without downloading

Stop if verification fails. Loading the archive sets the local practice image tags. Use a host with no conflicting event. Adjust [ports and LAN settings](network.md#local-and-venue-settings) first. The default bindings are local only.

```sh
docker image load -i images.tar
docker compose -p ctfa-practice -f compose.practice.yaml up -d --no-build --pull never --wait
docker compose -p ctfa-practice -f compose.practice.yaml exec -T portal /ctf key
```

Open [localhost:8080](http://localhost:8080) on the host. Import `practice.iso` and enter your own test answer for scoring. The fixture serves a random boot ID. It contains no built-in flag. Follow the [connection guide](network.md#2-connect-a-device) and [offline worksheet](venue-test.md). Use a new project name for each event and keep the same name throughout that event.
