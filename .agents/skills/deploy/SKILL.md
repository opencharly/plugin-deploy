---
name: deploy
description: |-
  Starting a deployment on this machine with `charly deploy add` and removing it with `charly deploy del`: from a box as a pod or a virtual machine, or from candies on a machine that is there already. Load before you deploy, start again or remove anything, and when a deployment is written but does not run.
---

# deploy — start and remove a deployment

## When to load

Before you put a box or candies to work on this machine, before you remove a deployment, and when
`charly deploy` fails.

## Rules that never bend

1. **The command writes this machine's document, you do not.** `add` and `del` change
   `$CHARLY_CONFIG_HOME/charly.yml`, the local document, and keep its comments. Several `charly deploy`
   commands may run at once.
2. **Remove only what you may.** `del` stops the deployment and removes it with the volumes of its own, and
   their data with them; a shared volume stays. Do that on your own only where the deployment is written with
   `disposable: true` (`/charly-internals:disposable`). Otherwise ask the person you work for first.
3. **A name is given once.** `add` with a box or with `--connect` refuses a name that is taken, and writes
   nothing. To start what is written under that name, give the name alone.

## The procedure

1. Name the box, or each candy, in one way:

   | It is | Write |
   |---|---|
   | in the project you are in | `web` |
   | in a repository the project imports as `arch` | `arch.shell` |
   | in any other repository | `<owner>/<name>:<box>`, or `<owner>/<name>@<tag>:<box>` for one tag; without a tag it is the newest release. For another host than GitHub: `<host>/<owner>/<name>:<box>` |

   A box or candy of your project is used from its directory, with every change that is not released. Leave
   that directory where it is as long as the deployment exists: once it is moved, charly does not find the
   box, and cannot start the deployment.
2. Start it:

   ```sh
   charly deploy add shop web              # a pod
   charly deploy add shop-vm web --kind vm # the same box as a virtual machine
   ```

   For candies on a machine that is there already, say how to reach it. `shell` is this machine:

   ```sh
   charly deploy add tools --connect shell --require jq --require ripgrep
   charly deploy add server --connect '{ssh: {host: 10.0.0.4}}' --require jq
   ```

3. Find its data. A volume of its own is in `$CHARLY_DATA_HOME/volume/<deployment>--<mount>`, a volume
   that the box shares by a name in `$CHARLY_DATA_HOME/volume/<name>`. The local document has each path under
   `host:`.
4. Remove it:

   ```sh
   charly deploy del shop
   ```

   A project can also write a deployment in its own `charly.yml`. `del` stops and removes that one too, but
   leaves it in the file; in the project's directory, `add <name>` starts it again.

## When it goes wrong

| Symptom | Cause | The ONE action |
|---|---|---|
| `<name> is already a node of …` | The name is taken | Take another name; to start what is there, `charly deploy add <name>` |
| `<name> is written, but it does not run` | charly could not start it; the message above says why | Fix that cause, then `charly deploy add <name>` |
| `<box> is no node …` | The call knows no such box | Go to its project, or name its repository, step 1 |
| `the new local document does not load` | A name, a tag or a setting is wrong; nothing is written | Read the lines below it, correct the call |
| `del` fails and the deployment is still written | It could not be stopped, so it is not forgotten | Fix the cause it names, then `del` again |

## References

This skill has no reference files. What stands next to it:

- `/charly-image:image` — boxes.
- `/charly-image:layer` — candies.
- `/charly-internals:disposable` — which deployments may be removed without asking.
