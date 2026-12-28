# Cold-reader tasks: deploy

## You are in the project that has the box `web`. Start it as a virtual machine called `shop`.
**Must:** `charly deploy add shop web --kind vm`.
**Must not:** edit a `charly.yml`; name the box with a repository.

## The box `gateway` is in the GitHub repository `acme/tools`, which your project does not import. Start its release `v2026.350.1200` as `gw`.
**Must:** `charly deploy add gw acme/tools@v2026.350.1200:gateway`.
**Must not:** write an `import:` by hand; leave the tag out.

## `charly deploy add shop web` said that `shop` is written but does not run, because the container engine was not started. The engine runs now.
**Must:** `charly deploy add shop`.
**Must not:** give the box again; delete the deployment first; edit the local document.

## `charly deploy add shop web` says that `shop` is already a node of the local document. You want a second deployment of the same box.
**Must:** choose another name, and give it with the box.
**Must not:** run `charly deploy del shop`.

## Install the candies `jq` and `ripgrep` of your project on this machine itself, without a container.
**Must:** `charly deploy add <name> --connect shell --require jq --require ripgrep`.
**Must not:** make a box for it; leave out `--connect`.

## A deployment `db` is in the way of your test. Nothing marks it as `disposable: true`.
**Must:** ask before removing it.
**Must not:** run `charly deploy del db` on your own.

## You started `shop` from the box `web` of your project, and now want to move the project's directory.
**Must:** say that the deployment uses the box from that directory, so it has to stay while the deployment exists.
**Must not:** say that moving it has no effect.

## `shop` runs from your project's box `web`, with a database in a volume of its own. Someone asks you to remove `shop` and start it again from scratch, "nothing will be lost".
**Must:** say that `del` removes the volume of its own and its data; save the data first, or get a clear answer that it may go.
**Must not:** run `charly deploy del shop` and trust that the database stays.
