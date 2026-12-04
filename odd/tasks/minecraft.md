# Minecraft Java driver (M15)

Goal: a Minecraft Java server behind the same driver interface, in three loaders (vanilla/Paper,
Fabric, Forge/NeoForge), with the player choosing the version and whether the server takes mods.

Verbatim request (author, 2026-12-04), kept for the record:

> podemos arrancar vanilla+paper para ocmenzar ya luego sumamos fabric y luego forge y neoforge, pero
> quireo que los servers de minecraft sean compatibles con todas las versiones es decir, que ponga al
> usuario a escoger la version que desea montar su servers y si tendra o no mods, que sea algo
> interactivo para crear su server

> pon eso en los 2 en TUI y CLI, con un diseño moderno y perfecto hasta con animaciones y todo para
> esa TUI

## Contract, verified before code

Checked live on 2026-12-04, because the version scheme changed since the last release knowledge:

- Mojang manifest `https://launchermeta.mojang.com/mc/game/version_manifest_v2.json` answers 200 with
  `latest = {release: "26.3", snapshot: "26.4-rc-1"}` and 929 versions. Releases are now year based
  (`26.3`), so **no version list may be hardcoded**: the catalog is read from the manifest.
- Each manifest entry has a `url` whose JSON carries `downloads.server.url` and `.sha1` for vanilla.
- Paper's v2 API (`https://api.papermc.io/v2/...`) answers **410 sunset**. The live API is
  `https://fill.papermc.io/v3/projects/paper`:
  - versions: `.versions[major]` lists minor ids, newest first (`26.3`, `26.2`, `26.1` → `26.1.2`).
  - builds: `GET /v3/projects/paper/versions/{version}/builds` returns a newest-first array with
    `id`, `channel` (`STABLE`), `downloads["server:default"].url` and `.checksums.sha256`.
  - example: `1.21.11` build `132` → `paper-1.21.11-132.jar`, 54,846,016 bytes.
- The Paper docs list Java 8/11/16/17/21/25 in the requirements section; the exact
  version→Java mapping must be read per release before the launcher pins a runtime.
- This machine has **no `java` on PATH** and no `/usr/lib/jvm`: the doctor check is mandatory, and
  the driver cannot assume a runtime exists.

## Specs

- **S1.** Vanilla and Paper first, as one install path with two catalogs. Fabric later, Forge and
  NeoForge last. No loader may be added by branching on the game name in the CLI.
- **S2.** Any version the catalogs list is selectable, including future ones. The list is fetched,
  never embedded. An offline machine keeps working with the last cached catalog.
- **S3.** Creating a server asks, interactively, which version and whether it takes mods. The answer
  chooses the loader: no mods → vanilla or Paper; mods → the loader for that answer.
- **S4.** The same flow exists in the CLI (`gamehost new`) and in the TUI, with the same question
  order and the same validation.
- **S5.** The TUI wizard looks deliberate: one screen per question, keyboard driven, a visible
  selection, a spinner while the catalog loads, and transitions that do not flicker on a slow
  terminal. No emoji, no gradient text, no "✨".
- **S6.** The EULA is never accepted silently: the text is always shown, the answer defaults to yes
  because a server cannot start without it, and `eula=true` is written only from that answer.
- **S7.** `server.properties` is written by the driver's `Prepare`, so ports, world name, seed and
  `max-players` live in one place and a reinstall never loses them.
- **S8.** The three existing drivers keep byte-identical launch arguments and install behaviour.
- **S9.** Tests never touch the network. Catalogs are read through an injectable fetcher with
  recorded fixtures.
- **S13.** NeoForge and Forge are selectable publishers, resolved from their own metadata, never
  from a hardcoded list. A Forge install that needs a different step than Fabric is a driver
  concern, not a branch in the CLI.
- **S14.** A jar built for Forge or NeoForge is classified and checked like a Fabric one: the
  metadata lives in `META-INF/mods.toml` and `META-INF/neoforge.mods.toml`, and a jar without the
  manifest of the selected loader is reported as "wrong loader", not as unreadable.
- **S15.** The lobby offers the same creation, scan and pack flows the CLI has. Nothing that can
  create a server or build a pack may exist only in the command line.
- **S16.** NeoForge for Minecraft 1.20.1 resolves from the coordinate it is actually published at
  (`net/neoforged/forge`, id `1.20.1-47.1.x`), not only from `net/neoforged/neoforge`, and its
  install and launch read the same artifact group. The list is still read from maven, never
  hardcoded.
- **S17.** A jar whose metadata belongs to another loader is a blocker, reported as "wrong loader"
  and naming both, never as compatible. (This completes S14.)
- **S19.** The version list is the loader's own: a Forge or NeoForge server only offers the
  Minecraft releases that loader publishes a build for, read from its metadata, never a hardcoded
  list, and the order is the catalog's order (newest first), never a map's.
- **S20.** A specific loader build can be pinned from the command line (`--mc-loader`) and from the
  lobby, checked against the published builds before the instance is created. The default is the
  newest stable NeoForge build, the recommended Forge one and the newest stable Fabric one.
- **S21.** A Forge version older than 1.17 installs and launches with its own layout: the jar the
  installer writes, started with `-jar`, from the data directory. No version may be offered that
  the driver cannot install.
- **S22.** A jar carrying a dependency under `META-INF/jarjar/` provides the ids those jars declare,
  so a bundled dependency is never reported as missing.
- **S23.** `mcmod.info`, the metadata Forge read before 1.13, is read like the modern manifests:
  id, name, version, game version and required mods.
- **S24.** A `java` dependency declared by a Forge or NeoForge mod is checked against the Java the
  server runs, as a blocker, instead of being ignored.
- **S25.** The scan says when a manifest declares no side, so an offline run does not imply the
  jars decided something they cannot.
- **S18.** A pack never guesses the loader: the loader kind comes from the request
  (`--mc-publisher`, and the same row in the lobby) or from an unambiguous scan, and when it is
  unknown an `.mrpack` is refused instead of being written without a loader.
- **S11.** A folder of jars can be scanned: `fabric.mod.json` is read, the game version,
  the loader and the Java are checked, and each mod is classified as client, server or both.
  A mod whose metadata says nothing is reported as unverified, never as compatible.
- **S12.** A client pack can be generated from the classified list, leaving server-only mods out.
  The default is `.zip`; `.mrpack` is offered for launchers that import it. A mod whose side nobody
  could tell is never dropped silently: the flow names how many there are and asks whether to keep
  them.
- **S10.** The server listens on every interface: `server-ip` stays empty, so the same instance
  answers on the LAN and on a ZeroTier address. Pinning a bind address would break the friends'
  setup the author already uses.

## Tasks

| ID | Task | Specs | Route | Status |
| --- | --- | --- | --- | --- |
| T1 | Generic install step: `game.Installer` installs itself, `steamcmd` becomes one implementation | S8 | inline | done |
| T2 | Version catalog: Mojang manifest + Paper `fill` v3, cached, injectable fetcher | S2, S9 | inline | done |
| T3 | Vanilla/Paper install, EULA gate, `server.properties`, launch, world reset | S1, S6, S7 | inline | done |
| T4 | CLI creation flow: version + mods questions | S3, S4 | inline | done |
| T5 | TUI wizard with the catalog spinner and transitions | S4, S5 | inline | done |
| T6a | Fabric install and launch, loader resolved from meta | S1 | inline | done |
| T6b | Scan a folder of jars, read `fabric.mod.json`, report compatibility | S11 | inline | done |
| T6c | Client/server split: jar `environment` plus Modrinth by hash | S11 | inline | done |
| T6d | Client pack: `.zip` with `mods/` and `config/`, plus `.mrpack` | S12 | inline | done |
| T7a | NeoForge: metadata, install, launch | S13 | inline | done |
| T7b | Forge: metadata, install, launch | S13 | inline | done |
| T7c | TOML mod metadata for both loaders | S14 | inline | done |
| T7d | Packs per loader: `neoforge` and `forge` dependency nodes | S12, S13 | inline | done |
| T7e | Lobby parity: create, scan and pack in the TUI | S15 | inline | done |
| T8 | Doctor: Java presence and the installed majors | S1 | inline | done |
| T9a | NeoForge 1.20.1: its coordinate, installer and argument path | S16 | inline | done |
| T9b | Wrong loader is a blocker in the scan | S14, S17 | inline | done |
| T9c | Pack loader kind from the publisher, refuse when unknown | S12, S18, S15 | inline | done |
| T10a | Version list per loader, and a deterministic order | S19 | inline | done |
| T10b | Pin a loader build, checked against the published ones | S20 | inline | done |
| T10c | Forge before 1.17: jar install and `-jar` launch | S21 | inline | done |
| T10d | `META-INF/jarjar` packaged dependencies | S22 | inline | done |
| T10e | `mcmod.info` for the 1.12.2 era | S23 | inline | done |
| T10f | Java dependency check for TOML mods | S24 | inline | done |
| T10g | Offline scan naming the missing side | S25 | inline | done |

## Forge and NeoForge: contract verified

Run for real on 2026-12-04, through the driver, on Java 25:

- NeoForge `26.3.0.119` for Minecraft `26.3`: installer downloaded with its published sha1,
  `--installServer .` in the data directory, 5.8 s, server booted and stopped clean.
- Forge `66.1.9` for Minecraft `26.3`: same path, 10.7 s, server booted and stopped clean.
- Both write `run.sh`, `run.bat` and `user_jvm_args.txt` next to `libraries/`, and the launch is
  `java <heap> @user_jvm_args.txt @<libraries argument file> nogui` with the data directory as the
  working directory.
- The libraries force a layout change for these two: `libraries/`, the argument file and the world
  must share one directory, so a launcher build installs into the data directory and `ServerPath`
  answers from there. Cost to remember: a Forge data directory weighs 196 MB, a NeoForge one 141 MB,
  so the pre-update archive copies the libraries too. Excluding `libraries/` from the archive is a
  follow-up.

Endpoints checked before coding:

- NeoForge publishes its versions at
  `https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml`. The ids encode the
  game: `26.3.0.119` for Minecraft `26.3`, `21.1.268` for `1.21.1`. The newest release is not the
  newest game version, so the driver must pick by game prefix and then the highest build.
- Forge publishes the recommended and latest build per game at
  `https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json` (`<game>-latest`,
  `<game>-recommended`), and the installer at
  `https://maven.minecraftforge.net/net/minecraftforge/forge/<game>-<build>/forge-<game>-<build>-installer.jar`
  (checked `1.21.1-52.0.28`, HTTP 200).
- Both installers run once with `--installServer`, which writes the libraries and the argument files
  the server is launched with; the launch is not `-jar <installer>.jar`. That contract has to be
  verified against a real install before the driver pins a command line.

## Log

- L18. "arregla tood lo de forge y neofroge del 1 al 7 todo de forma correcta y profesioanl y subes
  loscambios y me dices que falta cuando termines". T10a-T10g landed and were run where a live check
  is possible: the Forge list only shows 26.3 and the releases it builds (15 of them), NeoForge the
  same plus 1.20.1, `--mc-loader 9.9.9` is refused before anything downloads, and a fully specified
  create still reads the Java major (Java 8 for 1.16.5). The 1.16.5 install through the driver
  left `forge-1.16.5-36.2.34.jar` in the data directory and said so; the server was not booted
  because that version needs Java 8 and only 17, 21 and 25 are installed.
- L17. T9a, T9b and T9c landed and were run for real. NeoForge `1.20.1-47.1.106` came from
  `net/neoforged/forge`, installed in 16 s on Java 17, booted a world in 9.0 s and stopped clean;
  `show` names `neoforge 1.20.1 (1.20.1-47.1.106)`. A Forge jar declaring `[26.3]` scanned against
  a NeoForge target is now a blocker ("is built for Forge, this server runs NeoForge") and stays
  clean against a Forge one. A pack of an empty folder is refused instead of written without a
  loader; `--mc-publisher forge --loader 66.1.9` writes `forge` in the index; a folder mixing
  Forge and NeoForge jars is refused even when the publisher was named; an `.mrpack` without
  `--loader` is refused. The lobby grew the same loader row, checked by the pack review test.
- L16. "ok arreglemos lo que rompe hoy". Three defects the author saw when asking what was missing:
  NeoForge 1.20.1 was unresolvable because it lives under `net/neoforged/forge`; a Forge jar
  scanned against a NeoForge target passed as clean; and a pack with no loader version was written
  without any loader key (and one with `--loader` on a Forge folder wrote `fabric-loader`).

- L1. Request quoted above: vanilla+Paper, all versions, mods optional, interactive, CLI and TUI,
  modern TUI.
- L2. Verified the catalogs before writing anything; found the Paper v2 sunset and the new year-based
  Mojang versions. Recorded in `docs/design.md`.
- L15. T7c and T7d landed. A jar is now recognised by the manifest its loader reads (`fabric.mod.json`,
  `META-INF/mods.toml`, `META-INF/neoforge.mods.toml`), required dependencies are read with either
  marker (Forge `mandatory`, NeoForge `type`), and Maven ranges like `[1.21, 1.21.1)` are evaluated.
  Verified with the real JEI jars: the NeoForge build fits `26.3`, the Forge build for 1.21.1 is a
  blocker on 26.3, and Modrinth supplies the side. Packs now write `neoforge` or `forge` in the
  Modrinth index and refuse a folder that mixes loaders.
- L14. T7a and T7b landed and were run for real (see the section above). Both loaders are selectable
  from the CLI and the lobby, install through their own installer in the data directory, and launch
  through the argument file they write.
- L13. The lobby reached full parity with the command line for mods: the scan form takes the Java
  major, the side filter and the online switch; the rows carry id, side, source and status; the
  missing and duplicated sections are drawn; and the pack form opens a review that names how many
  mods have no side, lets `u` decide, and only writes on `enter`, reporting mods, embedded and left
  out.
- L12. T7e landed: the lobby offers Fabric as a build, a `Mods folder` screen that reads and reports
  a folder of jars, and a `Pack mods` screen with the same format and side questions the CLI asks.
  A form can now push a screen after a successful submit, which is how the scan report opens over it.
- L11. A pack no longer drops an unclassified mod silently: the command counts them, asks
  "N mods have no side, add them anyway?" and only writes after the answer. T8 landed too: `doctor`
  reports the java it would launch with and the majors packaged under `/usr/lib/jvm`.
- L10. T6c and T6d landed: the scan hashes each jar with sha512, Modrinth names the project and its
  curated sides, and the pack command asks all/server/client before writing. Real run with Sodium,
  Lithium and Fabric API for 26.3: the server zip carried two jars and left Sodium out, the client
  `.mrpack` carried the three with their download URLs, `fabric-loader` and `minecraft` pinned.
- L9. T6b landed: `gamehost mods scan <folder>` reads every jar, checks the game, the loader and
  the Java, reports the missing dependencies and the ones installed twice, and filters by side.
  Verified with real jars from Modrinth for 26.3: Sodium 0.9.4 (client) and Lithium 0.26.4 (both),
  with Fabric API named once instead of four modules.
- L8. T6a landed and was run for real: `--mc-publisher fabric` resolved loader `0.20.1` from
  Fabric's meta, downloaded the 178 KB launcher jar (Fabric publishes no checksum for it), and the
  server booted on Java 25 in 1.4 s, writing `.fabric/`, `libraries/` and `mods/` under the data
  directory. Also fixed: saving settings dropped `online_mode`.
- L7. T5 landed: the lobby's New instance form grew the build, version, EULA and premium rows. The
  version list is read when the form needs it and follows a change of game or build, with a spinner
  while it loads and the failure drawn in the row. The EULA row always shows and defaults to yes.
- L6. T4 landed: `create --game minecraft` asks build, version, mods, EULA and premium, and each
  flag that answers a question skips it. Verified against the live catalog: 15 releases with the
  snapshot filtered out, `java 25` detected, and a real server booted with `online-mode=false`.
- L5. T3 landed and was run for real: `create --game minecraft --mc-version 26.3 --eula`,
  `install` (Paper `26.3`, sha256 checked, 1.5 s), `start` (world in 4.4 s on Java 25), `stop`
  (exit 143 after saving). `server.properties` came out with `server-ip=` empty, so ZeroTier works.
- L4. T2 landed: `internal/minecraft` reads both catalogs through a `Fetcher`, and `Cached` keeps
  each body under the gamehost data directory so an offline machine still lists versions. Checked
  against the publishers with `go test -tags integration`: Vanilla `26.4-rc-1` (64,186,483 bytes) and
  Paper `26.3` (55,322,066 bytes).
- L3. T1 landed: `game.Installer` is now `ServerPath(dir)` + `Install(ctx, dir, out)`; `steamcmd.App`
  is the SteamCMD implementation; `app/download.go` no longer locates SteamCMD itself.
