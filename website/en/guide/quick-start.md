---
title: Quick start
description: Run the RF4 standalone simulator from the Windows bundle
---

# Quick start

The Windows bundle does not require Go or a local build. It includes the server, the OFCL join tool and control center, and local trust configuration. The extracted `快速开始.txt` is the authoritative first-run sequence for that package.

## 1. Download and extract

Open [Releases](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) and download the ZIP ending in `windows-amd64.zip`. Extract the whole archive before running it.

::: warning Do not download the source archive
Choose the built Windows ZIP, not `Source code`.
:::

## 2. Prepare the client

Prepare client version **4.0.25034**. Do not mix the complete bundle with the repository source archive; regular players only need the extracted Windows ZIP.

## 3. Start the local services

Run `启动服务器.cmd` or:

```powershell
bin\launcher.exe
```

Open `http://127.0.0.1:9500/` and wait for `seed`, `gameserver`, `gateway`, and `admin` to become ready. The first run initializes the local database automatically.

This entry only manages the server, logs, hosts, and admin panel. It does not sign you into the game.

## 4. Sign in and launch the game

Run `加入服务器.cmd` or:

```powershell
bin\RF4 开源版启动器.exe
```

For local play use `127.0.0.1:443`. Prefer an account created in the admin panel; when the account table has no match, the compatibility account `gateway.login_account` / `login_password` (template default `player` / `player123`) still works — change it before exposing the server to a LAN. For LAN play, enter the address supplied by the host. The join tool validates the server configuration, prepares the certificate, hosts file, and game session, then launches the client. Allow the Windows UAC prompt if it appears, and select `rf4_x64.exe` if the client is not found automatically.

## 5. Admin panel

Open `http://127.0.0.1:9500/admin/` from the control center. The Windows bundle uses `admin` / `admin123` as the default administrator. Restart the server after changing the default administrator, player password, or ports.

## Troubleshooting

### The client cannot log in

Run diagnostics from `加入服务器.cmd` and check the target address, ports 443 and 9341, and the hosts, certificate, and log state it reports.

### Services do not become ready

Review the control-center logs and the `logs/` directory. Check `/api/status` for the running build and source directory.

### Data breaks after a preview update

Stop all services and restore `data/`, `config.yaml`, and `certs/` from backup. Do not replace an existing save with an empty database.

## Next steps

- [Deployment](./deployment.md)
- [Admin console](../gameplay/admin.md)
- [Full deployment guide](https://github.com/OpenFisherCommunity/rf4_server_simulator/blob/main/docs/deploy.md)
