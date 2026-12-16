# Hosting a private event

This guide covers the **puzzle-only** deployment. For private team networks, see [WireGuard practice](network.md) and its [offline kit](offline.md). Use [interactive labs](labs.md) locally with trusted players. Keep the same mode and project name throughout an event. Choose a new project name when changing modes.

Start with the [local quick start](../README.md). Use one Compose project per event. The portal and both puzzle containers share one small Go image. Only the portal gets the event data volume.

## Private LAN or private VPS

Use a trusted HTTPS reverse proxy on the same host. Keep the default loopback binding. Players need a hostname that resolves to this machine and a certificate their devices trust. A venue without internet needs to prepare DNS and certificates before the event.

1. Choose a name your devices can resolve, for example `play.example.org`. Replace the sample name in both places below.
2. In the project directory, set this in a file named `.env`. Use the exact public-facing HTTPS origin without a trailing slash.

   ```dotenv
   CTF_ORIGIN=https://play.example.org
   ```

3. Configure your existing HTTPS proxy. For example, a host-installed Caddy with a working certificate can use this site block.

   ```caddyfile
   play.example.org {
       reverse_proxy 127.0.0.1:8080
   }
   ```

4. Recreate the portal with `docker compose up -d --pull never --wait`. Sign in through the HTTPS name. Once configured, local HTTP browser requests to the API are rejected.
5. Verify login from another device on the private network. Keep access restricted to invited devices. For a VPS, require a private network or VPN. A private deployment still gives every invited device access to the login screen.

The proxy and DNS are external prerequisites. This repository does not provision them. The local demo does not require them. To go back to the local demo remove the origin setting and recreate the portal.

## Fresh tournament

Stop the previous project first to free its port. Use a unique project name to get a new database and organizer key.

```sh
docker compose stop
docker compose -p round2 up -d --wait --pull never
docker compose -p round2 exec portal /ctf key
```

Keep using `-p round2` for that event. To switch back, stop round2 and run `docker compose start`. Do not remove event volumes if you need the old results. Keep them private. They contain team codes, puzzle data, session records and the organizer key.

## Offline transfer

After building on an online host, export the image with `docker save -o ctf-anywhere.tar ctf-anywhere:local`. Transfer the archive and `compose.yaml` using trusted media to a compatible machine with the same CPU architecture and Docker already installed.

```sh
docker load -i ctf-anywhere.tar
docker compose up -d --no-build --pull never --wait
docker compose exec portal /ctf key
```

This starts a fresh event. The image archive contains no existing event volume. Signed release bundles are still planned.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Port 8080 is occupied | Put `CTF_PORT=8181` in `.env`, recreate with `docker compose up -d --pull never --wait` and open `http://localhost:8181`. Update the upstream port if using a proxy. |
| Cannot connect to Docker | Start the Docker engine, select Linux containers and run `docker info`. |
| No sign-in or a disconnected lab | Run `docker compose ps` and `docker compose logs --tail 30`. Check the exact origin, port and container health. |
| Player sees organizer controls | Use a separate browser profile. Never send players the organizer key. |
| All lab slots assigned | The demo has two puzzle containers. Use the static-only mode for a larger practice group. |
| Portal rejects many logins | After 40 attempts in one minute from a single source, wait for the limit to clear. Devices behind a proxy can share this limit. |
