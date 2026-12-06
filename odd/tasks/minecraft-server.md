# Minecraft server management

Feature: finish the operational half of the Minecraft driver: editable settings and
`server.properties`, whitelist and ops, smaller pre-update archives, pack import and both pack
formats in one run. Branch: `feat/minecraft-driver`. Runner: `go test -race ./...`.
Delivery: work-unit commits on the existing branch; PR #18 already open.

## Specs

- **S1.** `gamehost config <server>` accepts Minecraft settings: `--max-players`, `--port`,
  `--online-mode`, `--memory` and `--backup-every/--backup-keep`. A value is applied to the
  instance and the next start writes it into `data/server.properties`; the command requires a
  stopped server, like every other setting the launch reads.
- **S2.** `--property key=value` (repeatable) stores extra `server.properties` keys in
  `instance.json` and the driver merges them at every start, after the managed keys and without
  touching any other line the player wrote. Keys are limited to `[A-Za-z0-9._-]`, values cannot
  contain a newline, and the managed keys (`server-ip`, `server-port`, `max-players`,
  `online-mode`, `level-name`, `level-seed`) are refused with a message naming the dedicated flag.
  `view-distance` and `simulation-distance` are validated as integers 3-32.
- **S3.** The lobby settings form shows the Minecraft rows: max players, premium accounts, port,
  memory, MOTD, difficulty, view distance and simulation distance. They go through the same parser
  and validation as the command. The generic `--property` stays command-only and the manual says so.
- **S4.** `gamehost whitelist <server> list|add <player>|remove <player>|on|off` reads and writes
  `data/whitelist.json`, and `on/off` sets `white-list` in the instance properties. `list` also
  reports whether the whitelist is enabled. The server must be stopped.
- **S5.** `gamehost ops <server> list|add <player> [--level 1-4]|remove <player>` reads and writes
  `data/ops.json`. The default level is 4 and `bypassesPlayerLimit` stays false. The server must be
  stopped.
- **S6.** A player is stored with the UUID the running mode uses: the Mojang profile UUID when
  `online-mode` is true, and the offline UUID derived from `OfflinePlayer:<name>` when it is false.
  A name that Mojang does not know is a clear error, and an invalid name is refused before any
  request.
- **S7.** The lobby gains a `Players` screen for Minecraft with both lists, the whitelist state,
  `w` to add to the whitelist, `o` to add an op, `d` to remove the selected player and `t` to
  toggle the whitelist. It calls the same helpers as the command and never writes a file itself.
- **S8.** The pre-update safety archive leaves out the Minecraft `libraries/` directory (and the
  Fabric `.fabric/` cache), which the installer can rebuild; the world, configs, mods and every
  other file still travel. A restored archive still boots.
- **S9.** `gamehost mods pack ... --format both` writes the `.zip` and the `.mrpack` in one run and
  reports both paths; the lobby's pack form offers `both` and shows both results.
- **S10.** `gamehost mods import <server> <pack.mrpack>` reads `modrinth.index.json`, refuses a pack
  whose game version or loader differs from the instance, downloads every file into `data/mods`
  with its sha512 verified, and extracts `overrides/` into the data directory. A file that fails is
  reported and does not stop the rest; the summary lists installed, skipped (already present with
  the same hash) and failed files.
- **S11.** The import requires a stopped server, like every mod operation. The pack's `client`-only
  files are skipped and reported, never installed silently.
- **S12.** `docs/design.md` records the properties contract, the player files, the archive
  exclusion, the pack import and the two-format output; `docs/manual.md` documents the new
  commands in its Minecraft section.
- **S13.** Minecraft implements the console contract: the launch reads
  `<datadir>/gamehost.control`, `stop` is sent through it before any signal, and
  `gamehost cmd <server> <line>` writes one command to a running server. A stopped server refuses
  the command instead of creating an orphan fifo.
- **S14.** `whitelist add|remove|on|off` and `ops add|remove` use the console while the server is
  running, so the change applies without a restart; with the server stopped they keep editing the
  files. `ops add --level` requires the stopped path because the console op is level 4.
- **S16.** `client-overrides/` is applied for its configs, but its `mods/` jars are skipped and
  reported as client-only; `server-overrides/` is applied last. The shared `overrides/` remains the
  base, and the path guard covers all three trees.
- **S17.** Changing `online-mode` with `config` (or the lobby settings) rewrites every stored
  whitelist and ops UUID for the new mode before the instance is saved. The online path asks
  Mojang; the offline path derives the UUID locally. A failed lookup aborts the change and leaves
  both the files and the mode untouched.
- **S18.** A whitelist add against a running offline server writes the offline UUID to
  `whitelist.json` and sends `whitelist reload`, because the console add stores the Mojang profile
  even with `online-mode=false` and an offline client is kicked. An op add on that server requires
  the stopped path for the same reason. The other player commands keep using the console.
- **S19.** Scheduled and pre-update archives skip `libraries/` and `.fabric/` for Minecraft; a
  manual backup still carries the whole data directory.
- **S20.** The lobby Console asks for confirmation before `stop`, `ban`, `ban-ip`, `kick`, `deop`,
  `op`, `save-off` and `whitelist off|remove`.
- **S15.** The lobby gains a `Console` screen that tails the running log, sends the typed command,
  keeps a history and shows the answer in the same stream; it is the same `cmd` path and never
  shells out.

## Tasks

| ID | Task | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- | --- |
| T1 | Minecraft settings in `config` and the instance properties map | S1, S2 | inline | done | 46a5591 |
| T2 | Lobby settings rows for Minecraft | S3 | inline | done | 46a5591 |
| T3 | Whitelist and ops files with the mode-correct UUID | S4, S5, S6 | inline | done | 46a5591 |
| T4 | `whitelist` and `ops` commands | S4, S5 | inline | done | 46a5591 |
| T5 | Lobby Players screen | S7 | inline | done | 46a5591 |
| T6 | Pre-update archive without `libraries/` and `.fabric/` | S8 | inline | done | 46a5591 |
| T7 | Pack in both formats | S9 | inline | done | 46a5591 |
| T8 | `.mrpack` import | S10, S11 | inline | done | 46a5591 |
| T9 | Docs | S12 | inline | done | 46a5591 |
| T10 | Minecraft console driver and the `cmd` command | S13 | inline | done | 28267a9 |
| T11 | Whitelist and ops through the console while running | S14 | inline | done | 28267a9 |
| T12 | Lobby Console screen | S15 | inline | done | 28267a9 |
| T13 | Apply client-overrides except its mods | S16 | inline | done | 8ae5773 |
| T14 | Rewrite player UUIDs when online-mode changes | S17 | inline | done | 8ae5773 |
| T15 | Offline whitelist add while running | S18 | inline | done | 6236db0 |
| T16 | Scheduled backups skip rebuildables, docs fixed | S19 | inline | done | 6236db0 |
| T17 | Confirm destructive console commands in the lobby | S20 | inline | done | 6236db0 |

## Log

- L20. The offline whitelist and console-confirmation fixes landed in 6236db0.
- L17. T15 done after a real offline client test: a Fabric server with `online-mode=false` and
  whitelist on added Steve through the console, which stored the Mojang UUID
  (`8667ba71-...`) and kicked an offline bot with `multiplayer.disconnect.not_whitelisted`. The
  stopped path stored the offline UUID (`5627dd98-...`) and the same bot joined. The running path
  now writes the offline UUID itself and sends `whitelist reload`; the bot joined again. `ops add`
  on that server is refused with the reason, because the console `op` has the same UUID problem.
- L18. T16 done: the scheduled archive uses the same skip rule as the pre-update one (the code
  already did; the docs claimed otherwise). The app test now checks both prefixes, and the manual
  and design say a manual backup is still full.
- L19. T17 done: the lobby Console asks for confirmation before the commands a typo could hurt,
  and the test covers the `ban` path.
- L16. The two fixes landed in 8ae5773; the race suite is green.
- L14. T13 done: the importer applies `overrides/`, then `client-overrides/` for configs and
  `server-overrides/` last. A live pack with all three trees landed `config/shared.toml`,
  `config/client.toml` and `config/server.toml`, and reported `skipped client-only mod sodium.jar`
  instead of installing it.
- L15. T14 done: `config mode --online-mode=true` rewrote Notch and jeb_ from their offline UUIDs
  (`b50ad385-…`, `a762f560-…`) to the Mojang ones (`069a79f4-…`, `853c80ef-…`), and switching back
  restored the offline pair. The rewrite runs before the instance is saved; a failed lookup leaves
  the old mode and files intact.
- L13. The console batch landed in 28267a9; the race suite is green and the branch is pushed.
- L10. T10 done and run live: the Fabric instance started with the control fifo, `gamehost cmd con
  save-all` printed `sent to con: save-all` and the server log answered `Saving the game`; `stop`
  printed `asked con to save and quit through its console` and the instance reached `stopped`.
- L11. T11 done: with the server running, `whitelist con on` and `whitelist con add Steve` sent
  `whitelist on` and `whitelist add Steve`; the log answered `Whitelist is now turned on` and
  `Added Steve to the whitelist`. The stopped path still writes the offline UUID, and the console
  path leaves the UUID to the server. `--level` is refused while running.
- L12. T12 done: the lobby Console screen follows the log and sends the typed line through the same
  `cmd` path, with history and the answer in the stream.
- L9. The whole batch landed in 46a5591; the race suite is green and the native assessment is recorded below.
- L3. T1 and T2 done and run live: `config srv --max-players 7 --online-mode=false --property
  motd=Servidor de amigos --property view-distance=8` printed the new rows, and the next start wrote
  `max-players=7`, `online-mode=false`, `motd=Servidor de amigos` and `view-distance=8` into
  `server.properties` while `server-ip=` stayed empty. The managed keys are refused with the flag
  that owns them and the distances are checked 3-32.
- L4. T3-T5 done and run live: `whitelist srv add Steve` and `ops srv add Alex --level 4` stored the
  offline UUIDs (`5627dd98-...` and `36532b5e-...`), `whitelist srv on` set `white-list` and
  `enforce-whitelist`, and the server booted with those files and printed `Done (1.910s)!`. The
  lobby `Players` screen lists both, adds with `w`/`o`, removes with `d` and toggles with `t`.
- L5. T6 done: `backup.CreateExcept` skips the named top-level entries; the pre-update archive skips
  `libraries/` and `.fabric/` for Minecraft, and an app test restores the archive and checks the
  world and the mods arrived while the libraries did not.
- L6. T7 done: `mods pack ... --format both` wrote `amigos.zip` and `amigos.mrpack` in one run,
  printing both paths; the lobby offers the same choice. A pack that cannot write its `.mrpack`
  removes the zip it had just written.
- L7. T8 done: `mods import srv2 amigos.mrpack` validated the game and loader, skipped the
  client-only entries, and extracted `overrides/mods/demo.jar` into the instance. Unit tests cover
  the indexed download with a fake CDN, the duplicate-hash skip, the game/loader/build refusals and
  the escaping override.
- L8. A live local add exposed a small bug the tests missed: the staging copy was scanned as an
  installed jar, so the result reported `replaced: .staging-demo.jar`. `ScanDir` now ignores
  dotfiles and the local install scans the folder before creating the staging file; the regression
  test asserts an empty replacement list.
- L1. "dale a ese PR entonces, el config mas server.properties para mc, y whitelist y ops, y el
  backunks isn libraries, y import de .mrpack y en ambos formatos claro".
- L2. PR opened as https://github.com/SyberFoxx/gamehost/pull/18 before this batch, as requested.
