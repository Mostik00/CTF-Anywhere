# CTF Anywhere

Host a small team **Capture the Flag** tournament on your computer. Create two teams, give each one a private access code and start a timed round. Players solve puzzles in a browser while the scoreboard updates automatically.

**Early prototype** · One event per project · Two teams with Docker · No online accounts

## Quick start

Install [Docker with Compose](https://docs.docker.com/compose/install/) and use Linux containers. The first build needs internet access. After that, play works offline on the host.

```sh
git clone https://github.com/Mostik00/CTF-Anywhere.git
cd CTF-Anywhere
docker compose build portal
docker compose up -d --wait --pull never
docker compose exec portal /ctf key
```

1. Open [localhost:8080](http://localhost:8080) and sign in with the key from the last command. **Keep this key private.**
2. Add one or two teams. Give each team only the code under its name. Add your own text challenges before starting.
3. For a solo demo, open a private window for a player. Use another browser profile for a second team. Tabs in the same profile share a login.
4. Choose a duration and **Start event**. Try *Backwards compatible* first. In *Lights out*, teammates share a board. Turn off all nine lights, then submit the flag.
5. Pause or resume from the organizer view. Ending the event closes submissions permanently for that event.

The default address works **on the host computer only**. See [Hosting options](docs/hosting.md) for a private LAN, a new event, offline transfer or a different port.

## What's included

| Players | Organizers |
| --- | --- |
| Three starter puzzles and a shared Lights out board per team | Invite codes and custom text puzzles |
| Team-specific lab flags and one score per solve | Server timer, pause, resume and end |
| Standings refreshed every four seconds | SQLite storage for teams, submissions that scored and standings |

The starter answers are in the source. Use them for practice. Each team shares one login, so everyone with its code can play as that team.

## Stop and resume

```sh
docker compose stop
docker compose start
```

Pause the event before stopping if you want the countdown to freeze. Scores survive restarts. Puzzle boards are in memory and reset when their containers restart. Retrieve the same organizer key anytime with `docker compose exec portal /ctf key`.

## What this prototype isolates

The portal routes each team to a separate built-in puzzle process on a private Docker network. Only the portal publishes a port. The application has no Docker socket. These are trusted puzzles built into the project.

**Use for private demos.** General-purpose Kali terminals, third-party lab images, VM and ISO imports, public competitions and automated sandbox enforcement are still planned. Do not expose the demo directly to the public internet or load untrusted code.

[Hosting guide](docs/hosting.md) · [Development and roadmap](docs/development.md) · [Report a bug](https://github.com/Mostik00/CTF-Anywhere/issues)
