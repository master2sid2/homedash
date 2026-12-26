# HomeDash modules: widgets and plugins

A module is a YAML file. Drop it into the data directory and it appears in the
library within two seconds, without a restart:

```
<data>/widgets/my-nas.yaml              one file per widget
<data>/widgets/my-nas/widget.yaml       or a directory per widget
<data>/plugins/my-effect/plugin.yaml    a plugin directory (may also contain widget files)
```

A file that cannot be loaded is listed with its error in the library; the rest keeps working.

## A complete widget

```yaml
id: my-nas                    # lowercase letters, digits, '-'
name: My NAS
description: Free space and disk health
icon: synology                # dashboard-icons name, mdi:nas, ui:server, emoji or an image URL
category: storage
size: {w: 4, h: 2}            # suggested cells on a 12-column grid
container: false              # true = other widgets can be put inside, like the heading
refresh: 30s                  # 0s = never; default 1m when there is data

options:                      # the settings form
  - {key: url, label: Address, type: url, required: true}
  - {key: token, label: API token, type: secret}

data:                         # named requests, run on the server
  info:
    url: "{{ options.url }}/api/info"
    headers: {Authorization: "Bearer {{ options.token }}"}

view:                         # what to draw
  - type: stats
    items:
      - {label: Free, value: "{{ bytes(info.volume.free) }}"}
      - {label: Disks, value: "{{ len(info.disks) }}"}
  - type: list
    each: info.disks
    row:
      label: "{{ item.name }}"
      value: "{{ item.temp }}°"
      status: "{{ item.ok ? 'good' : 'bad' }}"

translations:                 # optional
  ru: {Free: Свободно, Disks: Диски}
```

## Expressions

Text fields may contain `{{ expression }}`. The fields `when`, `each`, `values`,
`labels`, `events` and `percent` are expressions themselves and need no braces.
A YAML value that contains `#`, `: ` or starts with `{` must be quoted.

Names: `options` (settings), every request by its name, `item` and `index`
inside `row`, `now`, `lang`.

Syntax (expr-lang): `a.b[0].c`, `a?.b`, `x ?? 'default'`, `cond ? a : b`, `+ - * / %`,
`== != < >`, `&& || !`, `in`, `contains`, `len(x)`, `filter(list, .up)`,
`map(list, .name)`, `count(list, .state == 'on')`, `sum(list, .size)`,
`find(list, .id == 5)`, `sortBy(list, .name)`, `join(list, ', ')`, `split`,
`upper`, `lower`, `trim`, `round`, `int`, `float`, `string`.
`let e = item.id; find(states, .id == e)` keeps the outer item inside a filter.

Formatting helpers:

| Helper | Result |
|---|---|
| `number(x)`, `number(x, 1)` | 12,345.6 in the reader's language |
| `percent(x)`, `share(part, total)` | `42%`; 0..100 |
| `bytes(x)`, `bits(x)`, `compact(x)` | `1.5 GB`, `1.5 Gbit`, `1.5 M` |
| `elapsed(seconds)`, `ago(time)` | `3d 4h` |
| `datetime(time, 'DD.MM HH:mm')`, `unix(time)` | tokens YYYY MM DD MMM ddd HH mm ss |
| `basic(user, password)` | value of a Basic Authorization header |
| `urlencode(x)`, `host(url)` | |
| `parseLinks(text)` | links written one per line -> `title url icon note group` |

## Options

Types: `text textarea number range bool select url secret color icon list`.
Fields: `key label type default required placeholder help choices min max step`.
`choices: [{value: a, label: A}]` for `select`; `fields: [...]` for `list` (rows of a small form).
`secret` values stay on the server and are never sent to the browser; `multiline: true` gives them a
text area (keys, certificates).

## Data sources

| `source` | Fields | Result |
|---|---|---|
| `http` (default) | `url method headers query json form body format insecure timeout full` | parsed JSON, feed or text |
| `check` | `args.url` or `args.urls` (http, https, tcp) | `up status latency error cert_days` |
| `system` | `args.disks` | `cpu mem_percent mem_used disks net_rx uptime temperature history` |
| `docker` | `args.host` (socket, `tcp://`, `https://`), `ca cert key` (PEM), `insecure` | `containers running stopped total` |
| `snmp` | `args`, see below | the names you ask for, `rows` |
| `jsonrpc` | `args.url insecure login calls` | one answer per name in `calls`, `errors` |
| `camera` | `args.url user password transport fps width` | `stream`: address for an `image` block |
| `plugin` | `plugin: <id>`, `args` | output of a source plugin |

- `insecure: true` accepts a self-signed certificate. A widget whose requests use an address from its
  settings gets this as a switch by itself, no option needed.
- `format`: `auto` (default), `json`, `rss`, `text`.
- `full: true` returns `{status, headers, cookies, body}` and does not fail on HTTP errors.
- `cache: 10m` keeps the answer longer than the refresh interval (logins, big lists).
- `when: options.token != ""` skips the request; its value is then nil.
- A request may use another one's result: `X-Session: "{{ login.sid }}"`. It waits for it.

### snmp

```yaml
data:
  sw:
    source: snmp
    timeout: 30s
    args:
      host: "{{ options.host }}"          # port 161 unless given
      community: "{{ options.community }}" # or version: "3" with user, auth_protocol, auth_password, priv_protocol, priv_password
      get: {name: 1.3.6.1.2.1.1.5.0}      # sw.name
      walk: {temps: 1.3.6.1.4.1.9.9.13.1.3.1.3}   # sw.temps, a list
      table:                              # sw.rows, one row per index
        name: 1.3.6.1.2.1.31.1.1.1.1
        in: 1.3.6.1.2.1.31.1.1.1.6
      rate: [in]                          # row.in_rate, change per second (nil at first)
```

Missing values are nil, time ticks are seconds.

### jsonrpc (JSON-RPC 2.0 over a websocket)

`login: {method, params}` runs first and only over an encrypted connection;
`calls: {info: {method: system.info, params: []}}` gives `<name>.info`. A refused call is nil and
explained in `<name>.errors`.

### camera

Needs `ffmpeg` on the server. The stream runs while somebody looks at it and reaches the browser as
pictures: `{type: image, src: "{{ cam.stream }}"}`.

## Blocks

| Type | Fields |
|---|---|
| `stats` | entries; `layout: compact` for one tight row |
| `list` | entries |
| `links` | entries, also `group`; `layout: compact, list, tiles, icons, single`; `fold: open, closed` lets groups be folded. Without an `icon` the site's own is used |
| `cells` | entries as small coloured fields: switch ports, disks |
| `progress`, `gauge` | entries with `percent` (0..100) |
| `hero` | `value label note icon` |
| `chart` | `values`, `labels`, `kind: line, area, bar`, `unit`, `label` |
| `table` | `columns: [{label, value, align}]`, `each` |
| `text` | `text`, `format: markdown` |
| `heading` | `text note size align valign` (size in px; `start`, `center`, `end`) |
| `image`, `iframe` | `src href fit` |
| `clock` | `timezone seconds hour12 date label` |
| `search` | `src` (address the query is added to), `text` |
| `calendar` | `events` (list of `{date, title, color}`) |

Entries are given one by one in `items:` or generated with `each:` + `row:`
(and `limit:`, `empty:`). Entry fields:
`label value note icon image href status color percent group when hidden`.
`status` is `good`, `warn`, `bad` or `muted`; `color` is one of these, `accent` or `#rrggbb`.
Every block takes `when:`, `name:` and `hidden:`.

In the settings of a placed widget everyone can move and hide its blocks, so give a block a `name:` that says what it
shows (`name: Disks`); without one it is listed by its type. Blocks with the same name are variants of one, for
example two with opposite `when:` conditions, and move together. A block whose
`when:` starts with an option (`options.list`, `options.names != ""`, `options.top > 0`) is listed
as off while that option is, and its eye turns the option on.

Offer more than you show: with `hidden: true` a block or an entry of `items:` is off until somebody turns it on in
the settings of the widget. A request that nothing on the screen uses is not sent, so an extra value may have a
request of its own.

There is no limit on the number of entries. In the same settings everyone can hide the entries of
`items:` and change their order (`stats`, `list`, `cells`, `progress`, `gauge`), so show what is useful and leave
the choice to the reader. An entry is remembered by its English `label`; one with an expression in the label always stays.

## Plugins

A plugin lives in `<data>/plugins/<id>/plugin.yaml`; the directory name equals the id.

### kind: source — your own program

```yaml
id: speedtest
kind: source
name: Speed test
command: ["./run.sh"]         # relative to the plugin directory, no shell
timeout: 60s
options:
  - {key: server, label: Server}
```

Arguments arrive as a JSON object on stdin; the program prints JSON to stdout.
A widget uses it with `source: plugin`, `plugin: speedtest`, `args: {server: "..."}`.
Programs can only be installed on disk, never through the web page.

### kind: effect — an animated background

```yaml
id: bubbles
kind: effect
name: Bubbles
script: effect.js
options:
  - {key: count, label: Density, type: range, default: 40, min: 5, max: 100}
```

```js
export default function create({ ctx, params, color, rgba, pointer }) {
  return {
    resize(width, height) {},      // CSS pixels
    frame(time, delta) {},         // seconds; draw on the 2D context
  };
}
```

`color(alpha)` is the chosen `color` option (or the accent), `rgba('#hex', alpha)` converts any
colour, `pointer` is `{x, y}`. The host pauses hidden tabs and respects "reduce motion".
