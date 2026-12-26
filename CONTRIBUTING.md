# Contributing

HomeDash is one person's idea of a dashboard. If it is close to yours, you are welcome to make it better:
with a widget for a service you run, a translation, a bug report or a fix.

## Your own widget in ten minutes

A widget is one YAML file. There is nothing to build and nothing to restart.

**1. Run a board** and find its data directory:

```bash
mkdir -p data && docker run -d --name homedash -p 8080:8080 --user "$(id -u):$(id -g)" \
  -v "$PWD/data:/data" ghcr.io/master2sid2/homedash:latest
```

**2. Look at the answer of the API** you want to show:

```bash
curl -s https://api.github.com/repos/expr-lang/expr
```

**3. Save this as `data/widgets/github-repo.yaml`:**

```yaml
id: github-repo
name: GitHub repository
description: Stars, forks and open issues
icon: github
category: information
size: {w: 3, h: 2}
refresh: 15m
options:
  - {key: repo, label: Repository, required: true, placeholder: owner/name}
data:
  repo:
    url: "https://api.github.com/repos/{{ options.repo }}"
view:
  - type: stats
    items:
      - {label: Stars, value: "{{ number(repo.stargazers_count) }}"}
      - {label: Forks, value: "{{ number(repo.forks_count) }}"}
      - {label: Issues, value: "{{ number(repo.open_issues_count) }}"}
```

`options` is the settings form, `data` the requests (the server makes them, not the browser), `view` what is drawn.

**4. Press Edit on the board.** The widget is in the library within two seconds. Change the file and save it: the library
follows. A mistake in the file is shown at the end of the library with its reason.

You would rather click? **Own widget** in the library opens the studio: run a request, click the values you want.

Everything else, such as logins, charts, lists and formatting, is in [docs/modules.md](docs/modules.md). The built-in widgets in
[modules/widgets](modules/widgets) use the same format, and one of them is probably close to what you need.

## Sharing a widget

Open a pull request that adds the file to `modules/widgets/`. What helps:

- Test it against the real service and say which version.
- Mark passwords, keys and tokens as `type: secret`. They are encrypted and never reach the browser.
- Ask for the smallest access that works, and say in `help` where to create the key.
- Write the texts in English. If you know Russian, add them to `modules/locales/ru.yaml`; if not, I will.
- Remove your own addresses and names from examples and screenshots.

Not sure about a pull request? Paste the YAML into an issue, that is fine too.

## Code

You need Go 1.26 or newer and Node.js for the layout tests. The UI has no build step.

```bash
make dev     # serves the UI from disk, so a reload shows your change
make test
make lint    # golangci-lint
```

- One change per pull request, with a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md).
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org): `fix(ui): keep the frame on the widget`.
- Code and comments are in English. Texts of the interface live only in `internal/i18n/locales`; a test checks that.
- There is no login on purpose. Nothing that goes to the browser may contain a stored password.
- For something big, open an issue first, so that no work is wasted.

## Bugs

Say what you did, what you expected and what happened, with the version (it is under the name of the board). Remove
passwords, tokens and private addresses from logs. If the problem lets somebody read stored passwords or get into a server,
please leave the details out of the issue: just say that you found one, and we will agree on a private way.
