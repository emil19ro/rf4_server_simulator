# rf4_server_simulator

[中文](README.md) · [Русский](README.ru.md) · [日本語](README.ja.md) · [Français](README.fr.md)

**A local server simulator for Russian Fishing 4 (RF4), maintained by [OpenFisherCommunity](https://github.com/OpenFisherCommunity).**

Rig your rods, find a fishing spot, land a trophy and fill café orders. Progress stays on your own computer. Play solo or host a session for friends on a trusted LAN.

[Download stable release](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) · [Try a preview release](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases) · [Quick start](#quick-start) · [Community](#community) · [Documentation site](https://openfishercommunity.github.io/rf4_server_simulator/en/) · [Documentation](docs/README.md)

> Bring your own **RF4 4.0.25034** client. This free, open-source project does not distribute the game. The maintainers do not sell servers, bundles or installation services, or accept payments, donations or sponsorships.

## Quick start

| Goal | Where to start |
| --- | --- |
| Host on Windows | Get the [stable Windows bundle](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest). It includes the [OFCL](https://github.com/OpenFisherCommunity/OFCL/blob/main/README.en.md) control center and player launcher. No Go installation or compilation is needed. |
| Join a friend | Run `加入服务器.cmd` from the bundle in LAN mode. Use the host’s address, port and player account. Only the host needs to start a server. |
| Keep vanilla and modded saves separate | [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest) prepares the server and manages components, mods and saves in separate environments. |

### Windows bundle

1. Under Assets, download the file ending in `-windows-amd64.zip` and extract it completely. Skip the source archives. Follow `QuickStart.txt` for instructions specific to your version.
2. On the host PC, run `Start-Server.cmd`. Wait for initialization and the [control center](http://127.0.0.1:9500/). To play on that PC too, follow step 4.
3. The Windows bundle starts with `admin` / `admin123` for local setup. Create a player account for each person in the [admin panel](http://127.0.0.1:9500/admin/). Admin and player accounts are separate. **Before allowing LAN access, change the default admin password and change or disable the compatibility login in `config.yaml`.** [Account guide](docs/registration-and-accounts.md)
4. Run `加入服务器.cmd`. On the host PC, use `127.0.0.1:443`. Select `rf4_x64.exe` if prompted and sign in with a player account. OFCL verifies the certificate and prepares the hosts file and game session. Windows may request permission. The `.cmd` shortcut works whether the launcher is called `join.exe` or `RF4 开源版启动器.exe`.

**Stop the server and back up your files before upgrading.** Extract the new bundle into a fresh directory. Copy the entire old `data/` folder before the first launch and keep the new `server_data/`. Never merge two live save directories or manually remove `-wal` or `-shm` files. [Data and backups](docs/deploy.md#数据) · [Recovery guide](https://github.com/OpenFisherCommunity/OFCL/blob/main/docs/upgrade.md)

## What you can play today

The following is the main gameplay and functionality implemented on the current `main` branch. Check the release notes for the exact scope of each stable or preview release.

| Area | Implemented gameplay and functionality |
| --- | --- |
| **Fishing and exploration** | Float, bottom, lure, and sea-fishing related flows; map travel, boat rental, multiple rods and multi-hook rigs; casting, bites, hook sets, fights, keeping, and releasing fish. |
| **Finding and attracting fish** | Bait preferences, weather and day/night bite conditions, depth and spot environments, fish distribution, groundbait and PVA, trophy hunting, and sonar fish groups on sea charts. Some rules must be enabled or adjusted in the admin panel. |
| **Tackle and crafting** | Assemble and disassemble rigs, change lure hooks, craft leaders and groundbait, save recipe templates, and handle equipment load, durability, fight wear, workshop diagnostics, and repairs. |
| **Progression and challenges** | Level experience, skills and equipment bonuses, level-up gifts, achievements, qualification quests, selected event quests, and happy hours. |
| **Collections and records** | Catch records, rare-fish collections, water trophies, species milestone awards, card drops, album collection, card sales, and sealing rewards. |
| **Daily life and trading** | Shop purchases and returns, fish market sales, café orders, food and drinks with status recovery, campfires, processing, mail attachments, house storage, and loot boxes. |
| **In-game helpers** | The Fish Finder suggests fish, bait, and areas; the Tackle Assistant can select full-red protection or announce stamina status. |
| **Local administration** | The launcher starts and stops services, shows logs, and starts the game; the Web admin panel manages characters, inventory, skills, shops, bite and bait rules, and mail. |

For detailed mechanics, switches, and supported scope, see [Fishing mechanics](docs/gameplay.md), [Admin console](docs/admin-console.md), and the [Documentation index](docs/README.md).

## Recent changes on main

Check the [preview release notes](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases) for changes that have yet to reach a stable build.

- **Finding fish.** The [in-game helper](docs/fish-query-water.md) uses water markers and verified catch locations to narrow down suggested areas. Hosts can edit schools, depth bands, preferred depths and fixed hotspots in the [ecology editor](docs/ecology-editor.md).
- **Fights and gear.** Species have more distinct fight patterns, including pike head shakes and char holding deep. Rod blank wear factors into breakage. Hosts can enable instant workshop repairs.
- **Accounts and administration.** Admins can link logins to existing saves, set timed bans and search for species and bait in multiple languages. Compatible OFCL versions restore each player’s chosen game region.

Some probabilities, ecology and economic rules are local approximations. Event quests are only partially supported. Other client versions remain unverified.

## Community waters and mods

[OFCM](https://github.com/OpenFisherCommunity/OFCM) provides the offline mod framework, authoring SDK and server overlay. The Windows bundle includes OFCL for launching the game. Independent waters additionally require **OFCM 0.9.0** support on both client and server. For a manual build, use the [pinned server revision](https://github.com/OpenFisherCommunity/OFCM/blob/main/server/overlay/upstream.lock.json).

[RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB) checks dependencies and conflicts before installing [community mods](https://github.com/OpenFisherCommunity/OFCM/tree/main/community-mods). Hosts can [assign extra fish to specific zones and equipment to shops](https://github.com/OpenFisherCommunity/OFCM/blob/main/docs/PLACEMENTS.md). Use trusted mods only in offline simulator environments.

## Docker or source development

From the repository root, start the server with Compose:

```sh
docker compose -f docker/compose.yaml up -d --build --wait
```

The Docker admin panel is available at `http://127.0.0.1:8080/`. Configure and start the client separately. See the [Docker Compose guide](docker/README.md) for platform requirements, saves, and client access. A [single-container option](DOCKER.md) is also available.

The repository-level `start-server.cmd` and `package-server.cmd` scripts are developer tools. They require Go **1.27.3+**, do not embed the OFCL launcher/join tools, and cannot replace the Windows bundle produced by Release/Preview. For a source build, configuration, and manual startup, read the [deployment guide](docs/deploy.md).

## Community

| Channel | Entry |
| --- | --- |
| **Discord** | [Discord invite on the community profile](https://github.com/OpenFisherCommunity/.github/blob/main/profile/README.md#community) |
| Gameplay discussions | [GitHub Discussions](https://github.com/OpenFisherCommunity/rf4_server_simulator/discussions) |
| **QQ group 4** | `1134665746` |
| **QQ group 5** | `1135201674` |
| QQ group 1 | `379233540` (marked full in the release notes) |
| QQ group 2 | `225460820` (marked full in the release notes) |
| QQ group 3 | `1128152596` (marked full in the release notes) |
| Bugs and suggestions | [GitHub Issues](https://github.com/OpenFisherCommunity/rf4_server_simulator/issues) |

The QQ group information comes from the project release announcements. When reporting a problem, include the release version, client version, reproduction steps, and logs or screenshots with account IDs, tokens, and personal paths removed.

Pull requests are welcome for code, documentation, and regression coverage. Please read the [contribution guide](CONTRIBUTING.md); repository conventions are documented in [CLAUDE.md](CLAUDE.md).

## Documentation

- **Play and deploy**: [Deployment guide](docs/deploy.md) · [Docker Compose](docker/README.md) · [Single-container Docker](DOCKER.md)
- **Gameplay and administration**: [Fishing mechanics](docs/gameplay.md) · [Admin console](docs/admin-console.md) · [Café orders](docs/cafe_orders.md)
- **Development and debugging**: [Architecture](docs/architecture.md) · [Mechanism map](docs/mechanism-map.md) · [Debugging workflow](docs/debugging-workflow.md)
- **Complete index**: [Documentation center](docs/README.md)

## Star History

If this project helps you, please consider giving it a Star or sharing it with people who enjoy fishing and open source.

<a href="https://www.star-history.com/#OpenFisherCommunity/rf4_server_simulator&amp;Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=light" />
    <img alt="Hand-drawn-style Star History chart for rf4_server_simulator" src="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=light" width="800" />
  </picture>
</a>

## License and project scope

Licensed under the [MIT License](LICENSE). This project is intended for local play, learning, research, and trusted-LAN collaboration. It is not intended to operate a private server or commercial service, and it does not provide the game client or unauthorized client assets. Follow applicable laws, game service terms, and the requirements of the relevant rights holders.
