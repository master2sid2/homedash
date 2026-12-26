# Changelog

## [Unreleased]

## [v0.2.0] - 2026-12-26

Arrange the inside of every widget, and turn on much more than it shows at first.

### Features
- **Move the blocks** - the settings of every widget with several blocks (numbers, bars, a list, a chart) list them: drag them into order or hide one. The values of a block are inside its row.
- **More to choose from** - the built-in widgets offer more than they show at first: storage and guests of Proxmox, wind, pressure and sunset in the weather, coming episodes and disks of Sonarr and Radarr, top blocked domains, charts and more. Everything looks as before until you turn something on, and only what is shown is requested.
- **Portainer** - images, volumes and environments are available for a single environment too, and there are lists of images and volumes.
- **Widget format** - blocks have a `name:`, and `hidden: true` offers a block or a value without showing it.

### Fixes
- **Updates** - an open page reloads after the server is updated instead of running the old version of the interface.
- **Blocks with their own switch** - a block that depends on a setting ("Show ports", "Show the list") is shown as off in the list of blocks, and its eye turns that setting on.
- **MikroTik** - the widget says why there is no traffic, and voltage is a dash when the device has no sensor for it.

## [v0.1.2] - 2026-12-26

Passwords are encrypted, widgets show the values you choose, and there is a guide for writing your own.

### Features
- **Choose the values** - every widget with numbers has a list of them in its settings: hide what you do not need and drag the rest into order.
- **Version** - the version of the board is shown under its name.
- **Encrypted passwords** - passwords and keys of the widgets are encrypted in the database, the page history and the automatic backups included. What is already stored is encrypted at the first start; the key is `secret.key` in the data directory or the variable `HOMEDASH_SECRET_KEY`, so back it up as well. An older version cannot open the database afterwards.

### Changes
- **Contributing** - a step-by-step guide to a first widget, forms for bugs and widget wishes, and short films of the editor and the widget studio in the README.

### Fixes
- **Widget studio** - "All values with labels" takes every value of the answer, not only the first eight.

## [v0.1.1] - 2026-12-24

Small fixes and an easier page list.

### Features
- **Order of pages** - pages can be dragged in the settings, and the arrows show where a page goes.
- **Several pages in a row** - adding a page keeps the settings open.
- **New start page** - a fresh installation opens with search, calendar, clock, weather and news.

### Bug Fixes
- **Content alignment** - top, middle and bottom now work in the clock, search and service widgets too.
- **Search box** - no scroll bar in low rows.
- **Headings with widgets** - no scroll bar when everything inside fits, and the editor frames sit exactly on the widgets.
- **Empty page** - its message is in the middle of the screen instead of below it.
- **Editor** - the settings panel no longer makes the whole page scroll.

## [v0.1.0] - 2026-12-23

First version: a dashboard that is built in the browser instead of in config files.

### Features
- **Visual editor** - slice the page into columns and rows, drag widgets in from the library, resize them, undo; "Fit to content" and "Halve all rows".
- **Widgets as files** - every widget is a YAML module; new ones dropped into the data directory appear without a restart, and the widget studio builds them in the browser for any API.
- **Widgets for the homelab** - Docker, Portainer, Arcane, Proxmox, Traefik, TrueNAS, MikroTik, SNMP switches, RTSP cameras, Pi-hole, AdGuard, Home Assistant, qBittorrent, Jellyfin, Emby, Speedtest Tracker, Prometheus and more.
- **Headings as containers** - widgets can be dragged into a heading, a click folds them away, a lock prevents it; font size and position can be set.
- **Backgrounds** - pictures, gradients and animated effects with blur, dimming and grain.
- **Backup and provisioning** - export and import of the whole board as one YAML file, and pages that come from configuration files.
- **AI access** - an MCP server and an HTTP API with Bearer tokens.
- **Docker images** - `ghcr.io/master2sid2/homedash` for linux/amd64 and linux/arm64.
- **Weather by coordinates** - a city or a latitude and longitude.
- **Self-signed certificates** - a switch in every widget that talks to an address of yours.
- **Shrink to fit (experimental)** - the content of a widget gets smaller instead of scrolling.
