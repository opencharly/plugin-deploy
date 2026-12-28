# plugin-deploy — agent rules

> The org rulebook is the umbrella [`AGENTS.md`](https://github.com/opencharly/opencharly/blob/main/AGENTS.md)
> (opencharly/opencharly). It governs this repo. This file adds the rules only this repo has; read
> the org rulebook first. The D-numbers are rows of the umbrella's
> [`DESIGN.md`](https://github.com/opencharly/opencharly/blob/main/DESIGN.md).

## C0 for this repo

- `/charly-internals:plugin` — before any change to the command or the manifest.
- `/charly-internals:go` — before any change to Go code or to `schema/*.cue`.
- `.agents/skills/deploy/SKILL.md` — before a subcommand is added or changed.

## The command writes and asks, core does

*Enforces: C4 (D-ROLE-7, D-DEP-4).* **When:** a subcommand has to make a deployment start, stop or change.
**Do:** ask core for the `transition`. Never call an engine, a driver or a kind from here, and never
derive what core resolves: a box's volumes come from `project`. **Done when:** the plugin starts no process
and opens no file but the project's root document.

## Each write of the local document is one change of what is there

*Enforces: C8 (D-DOC-4, D-PROTO-19).* **When:** a subcommand changes the local document. **Do:** make the
change in the function given to `update`, from the tree it gets and nothing read before, because it runs
again when another command was faster. Check there again whether the name is free. **Done when:** a test makes
another command's change come in between, and `TestManyCommandsAtOnceLoseNothing` passes.

## The gate

Before a push, run the commands of every class the change has, in this repository's root.

| Change class | Command |
|---|---|
| Go code or the schema | `go vet ./...`, `golangci-lint run ./...`, `go test -race ./...` |
| A `charly.yml` | `charly box validate` |

## Where things are documented

- `README.md` — what the command does.
- `schema/` — the arguments of the command.
- `.agents/skills/deploy/SKILL.md` — how the command is used.
