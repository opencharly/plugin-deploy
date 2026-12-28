# plugin-deploy

The command `charly deploy`, which puts a box or a set of candies to work on this machine and
removes it again.

## What it provides

- `subcommand:deploy` — the command `charly deploy`:
  - `add <name> <box>` makes a deployment from a box, a pod or, with `--kind vm`, a virtual machine, and
    starts it;
  - `add <name> --connect <venue> --require <candy>` installs candies on a machine that is there already;
  - `add <name>` starts a deployment that is written already;
  - `del <name>` removes a deployment.

## Use it

This `charly.yml` is a project with one box:

```yaml
repo: example/demo                  # the GitHub owner and name of your repository

web:                                # a box: `from:` says what it starts from
  description: The web server on Fedora.
  from: fedora-image
  package: [nginx]
  mount:
    site: {path: /srv/www}          # a volume for its data

fedora-image:
  source:
    description: The Fedora base image.
    oci: quay.io/fedora/fedora:44
    os: fedora
fedora:
  os:
    description: Fedora Linux.
    family: fedora
    package_manager: dnf
    init: {container: supervisord, system: systemd}
supervisord: {init: {description: Runs services in a container., format: supervisord}}
systemd: {init: {description: Runs services on a booted system., format: systemd}}
```

In its directory, start the box as a pod called `shop`, and remove the pod again:

```sh
charly deploy add shop web
charly deploy del shop
```

`add` writes the deployment into this machine's own document, `~/.config/charly/charly.yml`, with the place
of each of its volumes: `site` is in `~/.local/share/charly/volume/shop--site`. **`del` removes the deployment
with the volumes of its own, so save the data you need first.** Your project stays as it is.

Full reference: https://opencharly.ai/reference/plugin/github-com-opencharly-plugin-deploy/plugin-deploy/

## OpenCharly

**The hive coding tool for you and your agents.**

- Documentation: https://opencharly.ai
- Development happens in the [opencharly/opencharly](https://github.com/opencharly/opencharly) umbrella: its README is the development setup, its `AGENTS.md` is the rulebook.
- Issues: file them in this repository, through the org issue form.
