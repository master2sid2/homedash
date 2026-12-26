# HomeDash

[![Docker image](https://github.com/master2sid2/homedash/actions/workflows/docker.yml/badge.svg)](https://github.com/master2sid2/homedash/actions/workflows/docker.yml)
[![Release](https://img.shields.io/github/v/release/master2sid2/homedash)](https://github.com/master2sid2/homedash/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/master2sid2/homedash)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**My vision of what a homelab dashboard should be.**

![HomeDash: services, Proxmox, Portainer, Jellyfin, weather and a calendar on one page](docs/screenshots/board.png)

This is the page above, built from an empty one with nothing but the browser:

![Marking places on an empty page, picking widgets, filling in addresses, choosing a background, saving](docs/screenshots/editor.gif)

There are plenty of good dashboards, and I used them. What I kept missing was simple: I want to *see* the
page while I build it. Not edit a config, reload, count columns and edit again, but open the
board, press **Edit** and put things where they belong. So this is the dashboard the way I would like it:

- **The page is the editor.** Cut the grid into columns and rows with scissors, drag widgets in, pull their corners,
  undo. No config file is needed for any of it.
- **My services are not all in somebody's list.** Every widget is a small YAML file, the built-in ones too. Drop in your
  own, or click one together in the widget studio from any JSON API.
- **It should look like mine.** Pictures, gradients, animated backgrounds, blur, light and dark.
- **Config files are still welcome**, where they make sense: for backup and for provisioning, not as the only way in.
- **It stays small.** One static Go binary with SQLite inside, no login and no users: an open page for a trusted network.

If that sounds like your idea of a dashboard as well, welcome.

<table>
  <tr>
    <td width="50%"><a href="docs/screenshots/editor.png"><img src="docs/screenshots/editor.png" alt="Dragging a service inside a heading in the editor"></a></td>
    <td width="50%"><a href="docs/screenshots/studio.png"><img src="docs/screenshots/studio.png" alt="The widget studio showing the answer of an API"></a></td>
  </tr>
  <tr>
    <td>The editor: drag, resize, cut the grid</td>
    <td>The widget studio: run a request, click the values you want</td>
  </tr>
  <tr>
    <td><a href="docs/screenshots/light.png"><img src="docs/screenshots/light.png" alt="The same board in the light theme"></a></td>
    <td align="center"><a href="docs/screenshots/phone.png"><img src="docs/screenshots/phone.png" alt="The board on a phone" height="300"></a></td>
  </tr>
  <tr>
    <td>The light theme</td>
    <td>On a phone the columns become one</td>
  </tr>
</table>

*All pictures show made-up data.*

## Quick start

```bash
docker run -d --name homedash -p 8080:8080 -v homedash-data:/data ghcr.io/master2sid2/homedash:latest
```

Open `http://<server>:8080` and press **Edit**. There is also a [docker-compose.yml](docker-compose.yml). Images are built for
linux/amd64 and linux/arm64, one tag per release plus `latest`. The container runs as uid 65532, so a bind-mounted data
directory must be writable by it.

If you open the board by a name instead of an IP address, list the name in `HOMEDASH_ALLOWED_HOSTS`.

From source (Go 1.26+):

```bash
make build
./bin/homedash -listen :8080 -data-dir data     # every flag: ./bin/homedash -h
```

Every flag is also an environment variable: `-allowed-hosts` is `HOMEDASH_ALLOWED_HOSTS`.

## Widgets

| | |
|---|---|
| Basics | clock, calendar, search, heading (a container that folds), service, links, note, image, embedded page |
| Information | weather, news feed |
| Servers and containers | system, Docker, Portainer, Arcane, Proxmox VE, TrueNAS, Prometheus, availability checks |
| Network | Traefik, Pi-hole, AdGuard Home, MikroTik, SNMP switches, Speedtest Tracker |
| Media and home | Jellyfin, Emby, qBittorrent, Sonarr/Radarr, RTSP cameras, Home Assistant |

A widget shows as many values as you like, there is no limit of four or five. In its settings you hide the ones you do
not need and drag the rest into order.
The blocks of a widget (numbers, bars, a list, a chart) can be moved and hidden the same way, and the built-in widgets
offer more than they show at first: turn on the storage in Proxmox or the sunset in the weather.

Is there no widget for your service? Make one in the browser: paste the address of an API and click the values you want
to see. This one shows the air quality from [Open-Meteo](https://open-meteo.com), which needs no key:

![Making an air quality widget: the address of the API, a large value, ten numbers and a chart, then hiding and ordering the values on the board](docs/screenshots/studio.gif)

Every widget is one file in `<data-dir>/widgets`, which you can also write by hand. It appears in the library within two seconds, without a restart:

```yaml
id: coffee
name: Coffee machine
icon: "☕"
refresh: 30s
options:
  - {key: url, label: Address, type: url, required: true}
data:
  status:
    url: "{{ options.url }}/api/status"
view:
  - type: stats
    items:
      - {label: Cups today, value: "{{ status.cups }}"}
      - {label: Beans, value: "{{ percent(status.beans) }}"}
```

[CONTRIBUTING.md](CONTRIBUTING.md) walks through a first widget step by step. The whole format, with data sources, helpers and blocks, is in [docs/modules.md](docs/modules.md) and on every board at
`/api/docs/modules`. Plugins add data sources (your own program) and animated backgrounds.

Some widgets were written from the documentation of the service rather than against a running copy. If one shows an error, please
open an issue with its text.

## Assistants

An MCP server at `/mcp` lets an AI assistant arrange the board and write widgets for you. Create a token in Settings,
"AI and API", or with `homedash token create -name ai`.

## Backup and provisioning

Settings, "Backup" downloads the board as one YAML file and reads it back, after showing what will change.
Passwords and keys are left out there; for a full copy use the server:

```bash
homedash export -data-dir data -secrets -file backup.yaml
homedash import -data-dir data -file backup.yaml [-replace]
```

Every import first saves the present state to `<data-dir>/backups` (the last 10 are kept; their secrets are encrypted with the key of this board).
Programs and effects in `<data-dir>/plugins` are not part of the export; copy that directory as well.

Files of the same format in `<data-dir>/provisioning` (or `-provision-dir`) are applied at start and
whenever they change. Their pages are locked in the browser unless the file says `editable: true`;
without the file a page stays as an ordinary one.

```yaml
homedash: 1
editable: false
pages:
  - title: Network
    items:
      - {id: infra, widget: heading, x: 0, y: 0, w: 12, h: 3, options: {text: Infrastructure}}
      - {widget: service, parent: infra, x: 0, y: 0, w: 3, h: 1, options: {name: Router, url: "https://192.168.1.1", insecure: true}}
      - {widget: pihole, x: 0, y: 3, w: 4, h: 2, options: {url: "http://pi.hole", password: "${PIHOLE_PASSWORD}"}}
```

`${NAME}` is an environment variable, `${file:/run/secrets/name}` a file, `$$` a plain `$`.

## Notes on some widgets

- **Docker**: a socket path, `tcp://host:2375` (better through a docker-socket-proxy with only `CONTAINERS=1`),
  or `tcp://host:2376` with the TLS certificates pasted into the settings. The engine API without TLS gives
  full control of that host to everyone who can reach the port.
- **Camera**: needs `ffmpeg` on the server (it is in the Docker image). Use the sub stream of the camera.
  While it runs, the address with its password is visible in the process list of the server.
- **SNMP switch**: turn SNMP on in the switch and allow the address of the HomeDash server. v2c is unencrypted.
- **TrueNAS**: the API key is only sent to an `https://` address.

## Security

There is no login: anyone who can open the page can change it, make the server send requests
and create tokens. Keep it in a trusted network or behind a proxy with authentication, or run with `-read-only`.

Passwords and keys are never sent to the page. In the database they are encrypted (AES-256-GCM) with the key in
`<data-dir>/secret.key`, which is created at the first start. So a copy of the database alone gives nothing away, but
whoever has the whole data directory has both. To keep the key elsewhere:

- `HOMEDASH_SECRET_KEY` holds the key itself, at least 32 characters (`openssl rand -base64 32`). No file is written then.
- `HOMEDASH_SECRET_KEY_FILE` (`-secret-key-file`) is the path of a file with it, for example a Docker secret.

To move from the file to the variable, put the content of `secret.key` into it, restart and delete the file.
**Back up the key as well as the database**: without it the board does not start until `homedash secrets reset`
has made it forget the passwords.

Opening the board by a host name requires `-allowed-hosts` (`HOMEDASH_ALLOWED_HOSTS`);
localhost and IP addresses always work.

## Development

```bash
make dev     # serve the UI from disk: UI edits need no rebuild
make test    # Go tests with the race detector and the layout tests (node)
make lint
```

Go with the standard library's router, SQLite without CGO, and a UI of plain ES modules without a build step. The interface is
in English and Russian; a new language is a new directory in `internal/i18n/locales` and a file in `modules/locales`.

## License

[MIT](LICENSE). The binary contains line icons from [Lucide](https://lucide.dev) (ISC) and the fonts Onest, Unbounded and
Martian Mono (SIL Open Font License 1.1). Service icons are fetched on demand from
[dashboard-icons](https://github.com/homarr-labs/dashboard-icons).
