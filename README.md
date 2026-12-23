# HomeDash

A self-hosted dashboard you build in the browser: slice a grid, place widgets, pick a background.

```bash
CGO_ENABLED=0 go build -o bin/homedash ./cmd/homedash
./bin/homedash -listen :8080 -data-dir data     # every flag: ./bin/homedash -h
```

- The board, settings, history, tokens and uploads live in `<data-dir>/homedash.db` (SQLite).
- Widgets and plugins are YAML modules in `<data-dir>/widgets` and `<data-dir>/plugins`; see [docs/modules.md](docs/modules.md).
- AI assistants connect over MCP at `/mcp` with a Bearer token (Settings, "AI and API", or `homedash token create -name ai`).

## Backup and provisioning

Settings, "Backup" downloads the board as one YAML file and reads it back, after showing what will change.
Passwords and keys are left out there; for a full copy use the server:

```bash
homedash export -data-dir data -secrets -file backup.yaml
homedash import -data-dir data -file backup.yaml [-replace]
```

Every import first saves the present state to `<data-dir>/backups` (the last 10 are kept, with secrets).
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
and create tokens. Secrets are hidden from the page but stored unencrypted in the database.
Keep it in a trusted network or behind a proxy with authentication, or run with `-read-only`.
Opening the board by a host name requires `-allowed-hosts` (`HOMEDASH_ALLOWED_HOSTS`);
localhost and IP addresses always work.
