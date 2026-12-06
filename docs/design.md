# gamehost — design

A terminal-first manager for dedicated game servers, written in Go, starting with **Core Keeper**,
**Project Zomboid** and **Don't Starve Together**.

The project doubles as a learning vehicle: every milestone introduces a Go concept that a real
program needs (process control, signals, concurrency, `net/http`, tests with `-race`), instead of
synthetic exercises.

**Status:** M0–M16 implemented (`doctor`, instance model and store, `install`/`update`,
`start`/`status` with join information, `start --detach`, `stop`, `logs`/`logs -f`,
`backup`/`restore`, `serve` with the HTTP API and panel, two more game drivers, `import-world`,
the per-instance lock, `config`, API backups, scheduled backup windows, and the lobby that reaches
every one of them).

## 1. Goals and non-goals

**Goals (MVP)**

- Install and update a Core Keeper dedicated server with SteamCMD.
- Create and manage server instances (world name, seed, mode, player limit, network mode).
- Start, stop and inspect a server process reliably, with graceful shutdown.
- Stream and follow the server log.
- Back up and restore world data.
- Reach every capability from a didactic lobby for people who do not live in a terminal, without
  removing the commands that scripts and services depend on.
- Keep the code idiomatic: small packages, explicit errors, no hidden global state.

**Non-goals (for now)**

- Docker or Podman orchestration.
- Automatic mod.io downloads: the API needs a user key, so `mods add` installs a downloaded `.zip`
  or folder.
- Discord webhooks and metrics. Scheduled jobs are limited to the backup window described below.
- A third game driver before the first two are solid.
- A mouse-driven UI. The lobby is keyboard-only; a terminal multiplexer that sends clicks does not
  need a second interaction model.
- The lobby replacing the non-interactive commands. Scripts, systemd units and the HTTP API keep
  the flags and the exit codes they already had.

## 2. Verified facts about the supported games

### Core Keeper

Primary source: the `ARGUMENTS.txt` and launch scripts shipped **inside the game files**
(`CoreKeeperServer` install directory), which are authoritative. Secondary source:
[`escapingnetwork/core-keeper-dedicated`](https://github.com/escapingnetwork/core-keeper-dedicated),
the widely used container image.

| Fact | Value |
| --- | --- |
| Dedicated server Steam app | `1963720` |
| Companion app installed by the image | `1007` (Steam client libraries, loaded from `steamcmd/linux64`) |
| Steam login | `anonymous` |
| Binary | `CoreKeeperServer` in the install directory, run with that directory as cwd |
| Join credentials | `GameInfo.txt` next to the binary, containing `GameID: <id>`; `GameID.txt` also appears |
| Session log line | `Started session with info: <id>` |
| World data | directory passed with `-datapath`; without it, a `DedicatedServer` subfolder of the normal save location |
| Files inside `-datapath` | `ServerConfig.json`, `Admins.json`, `mods/`, `modloader/`, world saves |
| Mods | `<install>/CoreKeeperServer_Data/StreamingAssets/Mods/<folder>`, one `ModManifest.json` per mod at the folder root |
| Player count | default `8`; the shipped guide warns that raising it may make sessions unstable |

Launch flags:

```
-batchmode -logfile <path> -world <0-29> -worldname <name> -worldseed <seed>
-worldmode <Normal|Hard|Creative|Casual> -hashedworldseed <uint32> -gameid <id>
-datapath <dir> -maxplayers <n> -season <name> -ip <addr> -port <port>
-password <pw> -allowonlyplatform <Steam|Epic|Microsoft|GOG>
-activatecontent <list> -activateallcontent
```

Corrections found by reading the shipped guide instead of the container recipe:

- `-worldmode` takes **names**, not numbers. `ServerConfig.json` stores numbers; the flag does not.
- Game IDs are alphanumeric but **must not contain `Y`, `y`, `x`, `0` or `O`**, 15–28 characters.
- `-ip` has no effect without `-port`, and `-allowonlyplatform` only applies to direct connections.
- `-logfile /dev/stdout` works: the server writes everything to stdout, so the manager can tee it.

Network modes:

- **SDR** (no `-port`): traffic goes through Steam relay, no port forwarding. Default for a small
  friend group.
- **Direct connect** (`-port` set): lower latency, requires opening and forwarding UDP ports.

Validated by running it on this machine:

- The binary starts with `-batchmode` and no `-nographics`. On the build verified on 2026-11-06 no
  window ever appears: the X session was polled every 500 ms for the first 20 s and inspected while
  the server ran, and the only client was an unrelated application. An earlier run of the project
  reported a window, so the display export and the Xvfb guidance stay as a guard for other builds.
  The server reaches `Started session with info: <game id>` regardless.
- No missing shared libraries: the launch needs neither app `1007` nor a custom `LD_LIBRARY_PATH`
  when the desktop session provides the graphics stack.

Still open:

1. Whether a build that opens a window needs Xvfb, or whether keeping the desktop `DISPLAY` is
   enough. The verified build opens none, so Xvfb is not required for it.

Verified end to end on 2026-11-06 (Nobara Linux 44, x86_64, 12 cores, 30 GB RAM, SteamCMD
`1792617903` running from `~/.local/share/steamcmd/steamcmd.sh`):

- `gamehost install corekeeper` drives SteamCMD anonymously and ends with
  `Success! App '1963720' fully installed.`; `files/` measures 568 MB and contains
  `CoreKeeperServer`, `CoreKeeperServer_Data/`, `GameID.txt`, `GameInfo.txt` and the shipped
  `ARGUMENTS.txt` and launch scripts.
- `gamehost update corekeeper` writes `backups/pre-update_<timestamp>.tar.gz` first (4.7 MB for the
  5 MB data directory), then revalidates in 6.3 s on a warm cache.
- The data directory holds `ServerConfig.json`, `Admins.json`, `PlayerBans.json`, `mods/`,
  `modloader/` and `worlds/0.world.gzip`; that answers the layout question this section used to
  leave open.
- The mod loader reads `<install>/CoreKeeperServer_Data/StreamingAssets/Mods/`: a folder with only
  `ModManifest.json` made the log print `loaded mod zzz-test at .../StreamingAssets/Mods/zzz-test`.
  The data directory's `mods/README.txt` says "MODS ARE NOT LOADED FROM HERE" (it holds
  configuration), and `modloader/config.json` carries `disabledMods` and `preferredLoadOrder`; a
  `disabledMods` entry did not stop the folder from loading, so the manager adds and removes folders
  instead of editing that file.
- `https://api.mod.io/v1/games/@corekeeper/mods` answers `401` without a user `api_key`, which is
  why automatic downloads stay out and `mods add` takes a local `.zip` or folder.
- `doctor` reports `platform`, `data root`, `steamcmd` and `display` as `ok` on the desktop session.
- The lobby drove the same operations in a real pty: the install stream showed SteamCMD lines, a
  backup created through the retention form landed in `backups/`, and the panel answered on
  `127.0.0.1:8080` until `Esc`.

### Project Zomboid

Primary source: [PZwiki, Dedicated server](https://pzwiki.net/wiki/Dedicated_server) and
[PZwiki, Startup parameters](https://pzwiki.net/wiki/Startup_parameters), both current for build
42.21.

| Fact | Value |
| --- | --- |
| Dedicated server Steam app | `380870` |
| Steam login | `anonymous` |
| Launch | `bash start-server.sh` from the install directory, arguments forwarded to the server |
| Session name | `-servername <name>`, which is also the ini and save name |
| Admin | `-adminpassword <pw>` creates the default admin, bypassing the first-run prompt |
| Ports | `-port` overrides `DefaultPort` (`16261` UDP); `-udpport` overrides `UDPPort` (`16262` UDP) |
| World data | `-cachedir=<dir>`; default `~/Zomboid` |
| Files inside the cache | `Server/<name>.ini` plus `.lua` files, `Saves/Multiplayer/<name>/`, `db/`, `Logs/` |
| Join | No game ID: players add the address and port in the Favorites tab |
| Player limit and join password | `MaxPlayers=` and `Password=` in `Server/<name>.ini`, no launch flag; gamehost rewrites those two lines before a launch |
| Mods | `WorkshopItems=<id>;<id>` and `Mods=<id>;<id>` at the top of `Server/<name>.ini` |
| Console | commands arrive on the server's stdin; gamehost creates `<cachedir>/gamehost.control` as a fifo and the launch reads it, which is the documented `echo save > ...` / `echo quit > ...` path |
| Stop | `save`, then `quit` on the console; `SIGTERM` and `SIGKILL` only for a server that ignores it |

The driver passes only what a flag can express: server name, both ports, cache directory and the
admin password. The player limit and the join password have no launch flag, so the instance stores
them and the driver writes `MaxPlayers=` and `Password=` into the ini before every launch, line by
line. The server rewrites other keys of that file; these two are gamehost's, and an instance that
does not set them leaves whatever the server wrote — its own default is 32 players and no password.

The console is how a Project Zomboid server is asked to stop. gamehost creates
`<cachedir>/gamehost.control` as a fifo and hands its read end to the launch as standard input; the
supervisor keeps a read-write handle open, so opening the fifo never blocks, the server never reads
EOF between two commands, and a writer never waits for a reader to appear. `stop`, Ctrl+C and the
scheduled backup window write `save` and `quit`, and only fall back to the signal path when the
server has not left after 30 seconds. A game without a console never opens one and keeps the signal
stop unchanged.

The ini is not entirely the server's: gamehost owns five keys. `mods add` and `mods remove` rewrite
only `WorkshopItems=` and `Mods=`, leave every other byte in place and run only while the server is
stopped; `mods list` reads the same two lines. The autosave interval, the player limit and the join
password are written by the driver before every launch, again line by line and only when the
instance sets them, so the game keeps its own default for a value nobody chose. A missing ini means
the server has never started, and `mods` says so instead of inventing a file.

### Don't Starve Together

Primary source: [Klei, Dedicated Server Command Line Options Guide](https://support.klei.com/hc/en-us/articles/360029556192-Dedicated-Server-Command-Line-Options-Guide)
and [Don't Starve Wiki, Dedicated Servers](https://dontstarve.wiki.gg/wiki/Guides/Don%E2%80%99t_Starve_Together_Dedicated_Servers),
checked against a real install (build `762172`) on this machine.

| Fact | Value |
| --- | --- |
| Dedicated server Steam app | `343050` (~4.6 GB) |
| Steam login | `anonymous` |
| Binary | `bin64/dontstarve_dedicated_server_nullrenderer_x64`, run with `bin64` as working directory |
| Storage root | `-persistent_storage_root <dir>` replaces `~/.klei/DoNotStarveTogether` |
| Cluster | `-conf_dir <name>` is a directory inside the storage root; `-cluster <cluster>` selects one of its children |
| Shard | `-shard Master`; a single shard needs no `cluster_key` and no Caves shard |
| Files | `<root>/<conf_dir>/<cluster>/cluster.ini`, `cluster_token.txt`, `adminlist.txt`; `<cluster>/Master/server.ini` |
| World data | `<cluster>/Master/save/`, plus `server_log.txt` and `backup/` next to it |
| Session id | the Master prints `Telling Client our new session identifier: <hex>` in `<cluster>/Master/server_log.txt`; a new one per start, so gamehost reads the last matching line and shows it as `session id`, falling back to `cluster` before the first start |
| Caves | a second process with `-shard Caves`, `<cluster>/Caves/server.ini`, `[SHARD]` in `cluster.ini` and internal port `10888` |
| Admin list | one Klei user id (`KU_...`) per line in `<cluster>/adminlist.txt`; the server reads it at startup |
| Mod install | `<install>/mods/dedicated_server_mods_setup.lua`: one `ServerModSetup("<id>")` per Workshop id; `ServerModCollectionSetup` and manual mods stay for the player to edit |
| Mod enable | `<cluster>/Master/modoverrides.lua`, plus `<cluster>/Caves/modoverrides.lua` when Caves runs: `["workshop-<id>"] = { enabled = true }` |
| Port | `-port` overrides `[NETWORK] server_port`, default `10999` UDP |
| Players | `-players` overrides `[GAMEPLAY] max_players`, 1–64 |
| Online cluster | Needs a token from `accounts.klei.com` in `cluster_token.txt`; without it the server exits |
| Offline cluster | `offline_cluster = true` plus `-offline`; LAN only and the port must be 10998–11018 |
| Join | No game ID: the cluster appears in the server browser by `cluster_name`, or players connect to IP:port |
| Runtime dependency | `libcurl-gnutls.so.4`, which Fedora and Nobara do not ship |

What the real run confirmed: the server generated a world (`World generated on build 762172`),
printed `Telling Client our new session identifier: D8835938996F494F`, wrote the save under
`<cluster>/Master/save/`, appended `[ACCOUNT] encode_user_path = true` to `server.ini` without
touching the rest, and stopped cleanly on `SIGTERM` with exit 0. A `backup` of that data directory
was 1.1 MB for 6.3 MB of files. An online cluster with a real Klei token logged
`Token retrieved from: .../cluster_token.txt`, a new session id and
`Server registered via geo DNS in us-east-1`, so registration works without extra flags.

With `--caves` the driver writes the shard section of `cluster.ini` (once, preserving what the
player wrote), renders `Caves/server.ini` with `is_master = false`, and starts both shards in one
process group. The Caves shard listens on the next UDP port (`port + 1`), so an offline cluster keeps
both ports inside the 10998–11018 range. The pid in `state.json` is the Master, and every stop
signal targets the shared group; a shard that dies without being asked takes the instance down
instead of leaving a surface world whose portals point at nothing.

`gamehost` owns only what the flags and a missing file need: it creates `cluster.ini` and
`server.ini` when they do not exist and refreshes `cluster_token.txt` (mode `0600`) for an online
cluster. Once a file exists, the server and the player own it; the driver never rewrites the ini
files. Mode, PvP, the join password and the cluster description stay in `cluster.ini`.

### Minecraft Java (in progress)

The server is not on Steam, so it installs itself. Facts checked live on 2026-12-04, because the
version scheme changed since the driver was first planned:

- The Mojang manifest is `https://launchermeta.mojang.com/mc/game/version_manifest_v2.json`; it
  answers with `latest.release = "26.3"`, 929 versions, and releases named by year (`26.3`, `26.2`,
  `26.1.2`). No version list may be embedded: the catalog is read from the manifest, and each entry
  carries a `url` whose JSON holds `downloads.server.url` and `.sha1`.
- Paper's v2 API answers `410 sunset`. The live one is `https://fill.papermc.io/v3/projects/paper`:
  `.versions` groups minor ids under a major (`26.3`, `26.1` → `26.1.2`), and
  `/versions/{version}/builds` returns newest first with `channel`, `downloads["server:default"].url`
  and `checksums.sha256`. Example: `1.21.11` build `132` is a 54,846,016-byte jar.
- Each Mojang version JSON carries `javaVersion.majorVersion`, so the runtime is read, not guessed:
  `26.3` → 25, `1.21.11` → 21, `1.20.4` → 17, `1.17.1` → 16. Paper's API does not publish it, but a
  Paper version shares its id with the Vanilla release it forks, so the manifest answers for it.
- A machine can lack Java entirely (the development one did: no `java` on `PATH`, no `/usr/lib/jvm`),
  so `doctor` has to report it before any launch is attempted. `JVM(major)` resolves
  `GAMEHOST_JAVA`, then `/usr/lib/jvm/java-<major>-openjdk/bin/java` and its usual aliases, then the
  `java` on `PATH`, and its error names the package to install (`jdk25-openjdk` on Arch).
- Runtime layout: the verified jar stays at `files/server.jar` and the process runs with `data/` as
  its working directory, so `server.properties`, `eula.txt`, the level directories, `plugins/` and
  the server logs all land under the data directory the backup and reset commands already own.
- The launch is `java -Xms<heap> -Xmx<heap> -XX:+UseG1GC -jar <abs>/server.jar nogui`; the heap is
  the instance `memory` setting, `2g` by default, and `nogui` is mandatory on a headless machine.
- `Prepare` refuses to start without `eula=true` and writes the licence only for an instance that
  recorded the acceptance; `server.properties` gets `server-port`, `server-ip` (empty, so the LAN and
  ZeroTier both reach it), `max-players`, `level-name` and `level-seed`, written in place so the
  lines the player added survive every start.
- Verified end to end on 2026-12-04 with Paper `26.3` on Java 25: the jar downloaded in 1.5 s and
  passed its sha256, the world generated in 4.4 s, and `stop` ended the process with exit 143 after
  the chunks were saved.
- `create --game minecraft` is a question flow: build (Paper or Vanilla), version (the newest
  releases the catalog lists; older ids need `--mc-version`), mods (explained as arriving with a
  later loader), the EULA, and premium accounts. A flag that already answers a question skips it, and
  a plan complete through flags asks nothing and touches no network. The answers live on the
  instance: publisher, version, Java major, `eula` and `online_mode`.
- Fabric is a third publisher: `--mc-publisher fabric` resolves the newest stable loader for the
  chosen game version from `https://meta.fabricmc.net/v2/versions/loader/{game}`, takes the newest
  installer from `/v2/versions/installer`, and downloads `/server/jar` as `files/server.jar`. That jar
  is a 178 KB launcher: on its first run it puts the Vanilla server, the loader and the libraries
  under `data/.fabric/` and `data/libraries/`, so the layout and the backup already cover them.
  Fabric publishes no checksum for that endpoint; the install says so instead of pretending to verify.
- A mod folder can be scanned without starting anything: each jar's `fabric.mod.json` gives the id,
  version, `environment`, `depends`, `provides`, `breaks` and entrypoints. The game, loader and Java
  are checked with the Fabric version predicate (space separated terms, `~`, `^`, `x` wildcards, a
  bare short version is a prefix range). A mod that states no Minecraft version is reported as
  unverified, not as compatible. Fabric API's dozens of module ids collapse into one requirement, and
  MixinExtras counts as provided by the loader, which is what the real Sodium and Lithium jars needed.
- A pack is written from the same scan. The command asks whether it carries all mods, only the
  server side or only the client side; a mod nobody could classify stays out of a one-sided pack
  instead of being guessed, but only after the flow counts those mods and asks whether to keep them. The `.zip` holds `mods/`, a `config/` folder when one sits next to the
  jars, and a readme in Spanish, because the reader is a friend and not a developer. The `.mrpack`
  holds `modrinth.index.json` with each Modrinth download, hash and side, plus `overrides/mods/` for
  a jar no index knows, so a friend's launcher installs Minecraft and Fabric itself.
- The lobby reaches the same mods work, with nothing left to the command line: the create form
  offers Fabric, `Mods folder` takes the folder, the game, the loader, the Java major, the side
  filter and the online switch, and `Pack mods` asks the format, the side and the online switch. A
  form submit may push a screen, so the scan report and the pack review open on top of the form the
  player used and esc returns to it. The review names how many mods have no side, `u` decides, and
  only `enter` writes; it then reports the mods carried, the jars embedded and the ones left out.
- A server that loads mods from a folder keeps its jars in `<datadir>/mods`, because the launch runs
  with the data directory as working directory. `game.ModManager` is the contract the CLI and the
  lobby assert: installed jars with their status, install (which also installs the required
  projects) and remove. The older `game.ModStore` stays for the games whose server reads an id list.
- The index is a three-method `Source` seam inside the Minecraft driver: search, resolve one
  release, download one file. Modrinth implements it. A CurseForge provider was deliberately left
  out of this change: its API needs a per-user, non-transferable key, its CDN now rejects direct
  downloads without that key, and its authors can forbid third-party distribution, so it is a later
  provider rather than a rewrite of the commands.
- A search is filtered by facets the server already answers: `project_type:mod`, the instance's
  Minecraft version and its loader (`fabric`, `forge`, `neoforge`). A vanilla or Paper server has no
  loader and the command refuses with that sentence instead of failing later.
- Version choice takes the newest `release` by publication date. A project that only publishes a
  beta or an alpha is refused, naming the channel and the newest build, because a server should not
  silently run an unstable jar; `--version` pins an exact `version_number`. A required dependency is
  different: the chosen mod explicitly needs it, so the manager takes its newest build even when
  that build is a beta, or the mod would be impossible to install. The returned loaders and game
  versions are checked again locally, so a stale cache cannot install the wrong one.
- The side decides whether the jar goes in at all: `client_only`, `client_only_server_optional` and
  `singleplayer_only` are refused, the server variants are accepted, and `unknown` is installed with
  a note. A project and a search hit carry `environment` as a list, a version carries one string;
  the legacy `client_side`/`server_side` pair is the fallback for an older response.
- Required dependencies are installed recursively, depth-first, before the mod that asks for them;
  `optional` is reported, `incompatible` is a refusal and `embedded` is skipped. A visited set makes
  a cycle terminate and one add is capped at 64 downloads. The download is checked against the
  sha512 Modrinth publishes and renamed only after it matches, so a broken dependency never replaces
  a working jar.
- A `fabric.mod.json` may declare a dependency or a break as one range or as a list of
  alternatives. The scan joins the list with `||`, and `satisfies` now evaluates the alternatives
  left to right, so a jar such as JEI, whose `breaks` names `mezz_config_gui`, is read instead of
  failing the whole manifest.
- A standalone jar-in-jar wrapper such as MezzConfig ships no manifest of its own: its
  `META-INF/jarjar/` holds the real mod. `ReadMod` falls back to the first inner manifest, so the
  wrapper is identified, checked and listed as the mod it carries, and NeoForge loads it as a
  game library with the inner mod inside.
- `mods outdated` is read-only. One request per mod is enough: the project's version list already
  carries every channel and each build's publication date, so the check costs one call per jar and
  runs four at a time instead of a project lookup plus two release lookups per mod. A jar at the
  newest release or newest build is `ok`; a newer release is `update` with the release channel; a
  newer beta is `update` with the beta channel; a version the history cannot place is `unknown
  build`; a jar Modrinth does not know is `not on Modrinth`; a failed lookup is `check failed` and
  never hides the rest. The installed version is matched ignoring the loader suffix and case: a
  manifest says `9.2.14` where the index says `9.2.14+fabric`, and `1.20.1-85-FABRIC` is the same
  build as `1.20.1-85-fabric`. The lobby counts the updates behind the table and shows one line when there
  are any, and `u` opens the full report.
- A second add of the same project replaces it in one step: the new jar is downloaded and verified
  under a staging name first, then renamed into place, and only then are the older jars of the same
  mod id (or the same Modrinth project) removed. A local jar goes through the same placement, so the
  offline path and the index path cannot disagree about duplicates.
- `mods remove` accepts a file name, a mod id, a Modrinth slug or a project URL, removes exactly one
  jar and requires a stopped server, like every other game's mod command. `mods list` prints the
  file, id, name, version, side and the first blocker (`missing: <id>`, the loader or game
  mismatch, the Java requirement); `--offline` skips Modrinth and leaves the side as `unknown`.
- The lobby renders the same table and calls the same helpers: `a` opens a form with the reference
  and an optional version, `s` searches and installs the selected hit, `d` confirms the selected
  jar. The results screen pushes on top of the query form and closes both on success, so the list is
  visible again and reloaded.
- A folder game whose mods are not jars goes through the same `ModManager`: `mods add` takes a local
  `.zip` or folder, `mods list` prints the folder, name, version, side and status, and `mods remove`
  matches the folder or the manifest name. Core Keeper installs into
  `<install>/CoreKeeperServer_Data/StreamingAssets/Mods/<mod>` after refusing a zip without
  `ModManifest.json` at its root or inside one top-level folder, an entry that escapes the folder or
  a symbolic link; the replacement is staged and renamed into place, so a failed install keeps the
  previous mod. A folder carrying the same manifest name under another name is replaced as well, so a
  manual install cannot leave two copies loading. `--version` is refused because the file carries its
  own version, and the lobby hides search, updates, pack import and the version field, which the game
  does not have. The add note says the server and every client must run the same mods, because a
  dedicated server sends nothing to the players.
- NeoForge and Forge install through their own installer, run once as
  `java -jar <installer> --installServer .`: it writes `libraries/`, `run.sh`, `run.bat` and
  `user_jvm_args.txt`, and the launch is `java <heap> @user_jvm_args.txt @<args file> nogui`. Those
  paths are relative, so the working directory must be the directory holding `libraries/`; for these
  two publishers that is the data directory, and `Installer.ServerPath` answers from there. The
  install verifies the sha1 maven publishes next to the installer.
- NeoForge builds come from `maven-metadata.xml` and encode the game (`26.3.0.119`, `21.1.268`), so
  the newest build of a game is the last matching id, not the newest id. Forge builds come from
  `promotions_slim.json`, where the recommended build wins over the latest.
- The version list is the loader's own: Forge and NeoForge only show the Minecraft releases they
  publish a build for (`Catalog.Supported`, read from the promotions file and the maven metadata),
  so picking a version the loader cannot run fails at the list instead of after the answer.
- A loader build can be pinned with `--mc-loader` (and the lobby's `Loader build` row). It is
  checked against the published builds before anything downloads, so a typo never becomes a 404
  during an install. A catalog that cannot be read only warns, because an offline machine still has
  to be able to create its server. NeoForge's default is the newest stable build, not the newest beta, and Forge
  keeps the recommended one.
- Forge before 1.17 has another layout: the installer writes `forge-<game>-<build>.jar` beside the
  vanilla jar and no `run.sh`, so the install verifies that jar and the launch is
  `java <heap> -jar forge-<game>-<build>.jar nogui` from the data directory. The launcher-based
  layout (run script plus `unix_args.txt`) starts at 1.17.
- A jar is identified by the manifest its loader reads: `fabric.mod.json`, `META-INF/mods.toml`,
  `META-INF/neoforge.mods.toml` or `mcmod.info`, the last being the metadata Forge read before
  1.13 and still carried by the 1.12.2 mods.
- The 1.20.1 NeoForge line is published under the Forge artifact it inherited
  (`net/neoforged/forge`, ids `1.20.1-47.1.106`), not under `net/neoforged/neoforge`. The catalog
  tries both coordinates for a game, and the installer, the argument file and the launch all read
  the artifact the id belongs to, so the install and the launch never disagree.
- The two TOML shapes differ in how they mark a required dependency (`mandatory` versus `type`) and
  use Maven ranges (`[1.21, 1.21.1)`, `[26.3]`), so `satisfiesRange` handles both dialects. A Forge
  range often ends just under the version it targets, so a mismatch inside the same major.minor is a
  warning; another family is a blocker. A TOML `java` dependency is checked against the server's
  Java; `fml`, `forge` and `neoforge` are provided by the loader, never missing.
- A Forge or NeoForge mod can carry a dependency inside itself under `META-INF/jarjar/`; the scan
  reads those jars and records the ids they declare, so a bundled dependency is not reported as
  missing. Fabric does the same with the jars its manifest names.
- Neither TOML nor `mcmod.info` declares a side, so the side stays unknown until Modrinth answers.
  The offline scan says so instead of pretending the jars told it something.
- A jar built for another loader is a blocker, not a warning: "is built for Forge, this server runs
  NeoForge". The check runs whenever the target names its loader (`Target.Kind`); a scan without a
  server in mind keeps checking only the jars.
- A pack names the loader in `dependencies` (`fabric-loader`, `neoforge`, `forge`). The kind comes
  from the publisher the player named (`--mc-publisher`, same row in the lobby) or from an
  unambiguous scan; a folder that says nothing is refused instead of being guessed, and a folder
  that mixes two loaders is refused because a pack installs exactly one. An `.mrpack` also needs
  the loader version, because a launcher installs the build it names.
- `online-mode` is a managed property, written `true` unless the player chose to let cracked clients
  in. The EULA is a separate thing: it is always shown, its default answer is yes because a server
  cannot start without it, and it is never accepted without the player seeing it.
- `config` edits the Minecraft settings the launch reads (`--max-players`, `--port`,
  `--online-mode`, `--memory`) and stores extra `server.properties` keys from repeatable
  `--property key=value` in `instance.json`. The driver merges the managed keys first and the extra
  ones after, so a start never erases a line the player wrote and a managed key always wins. Keys
  are limited to `[A-Za-z0-9._-]`, values cannot contain a newline, `view-distance` and
  `simulation-distance` must be 3-32, and the managed keys are refused with the flag that owns
  them. The lobby settings form exposes max players, premium, port, memory, MOTD, difficulty, view
  distance and simulation distance through the same parser; the generic `--property` is
  command-only.
- Minecraft reads commands from its standard input, so the driver implements `game.Console` with
  `<datadir>/gamehost.control` and `stop` as the clean shutdown. Every stop therefore asks the
  server to save and stop through its console before any signal, and `gamehost cmd <name> <line>`
  writes one command to that fifo. `whitelist remove|on|off` and `ops remove` use the console when
  the server is running. `whitelist add` on an offline server writes the offline UUID to the file
  and sends `whitelist reload`, because the console add stores the Mojang profile even with
  `online-mode=false` and would kick the offline player; on a premium server it uses the console.
  `ops add` on an offline server requires the stopped path for the same reason, along with
  `--level`, because the console `op` is level 4. The lobby `Console` screen tails the log and
  sends the typed command, with history, and asks for confirmation before `stop`, `ban`, `kick`,
  `op`, `deop`, `save-off` and `whitelist off|remove`.
- `whitelist` and `ops` write `data/whitelist.json` and `data/ops.json` while the server is
  stopped. A player is stored with the UUID the running mode uses: the Mojang profile UUID when
  `online-mode` is true, or the offline UUID (`OfflinePlayer:<name>`, MD5 with the version bits) when
  it is false. Ops default to level 4 and keep `bypassesPlayerLimit` false; the whitelist switch is
  `white-list` in the instance properties, with `enforce-whitelist` following it. Changing
  Changing `online-mode` rewrites every stored name for the new mode before the instance is saved:
  the online path asks Mojang, the offline path derives the UUID locally, and a failed lookup
  aborts the change with both files untouched. The lobby `Players` screen lists both, adds with
  `w`/`o`, removes with `d` and toggles with `t`.
- The pre-update safety archive leaves out `libraries/` and the Fabric `.fabric/` cache, which the
  installer rebuilds. The scheduled backup uses the same rule; a manual `backup` still carries the
  whole data directory. A restored safety archive still boots.
- A pack can be written as `--format both`: the `.zip` and the `.mrpack` are produced in one run,
  the second one only after the first succeeded, and both paths are reported. The lobby offers the
  same choice. `mods import <server> <pack.mrpack>` reads `modrinth.index.json`, refuses a pack
  whose Minecraft version or loader build differs from the instance, verifies each `mods/` entry
  against its sha512 and skips a file already present with the same hash, a client-only file, or a
  path that is not a mod. `overrides/` is extracted into the data directory with the same
  path-escape guard as the backup restore. `client-overrides/` is applied on top of the shared
  overrides for its configs, but its `mods/` jars are skipped and reported: a client-only jar on a
  server is the same mistake as installing Sodium with `mods add`. `server-overrides/` wins last.
  A failed file is reported and does not stop the rest.
- The lobby wizard carries the same rows. The version row is loaded from the catalog while the form
  is open, so the game or the build can be changed and the list follows; a spinner runs while it
  reads, and a catalog failure is drawn in the row instead of leaving an empty choice.

## 3. Architecture

```mermaid
graph TD
    A["cmd/gamehost main"] --> B["internal/app"]
    B --> C["internal/instance"]
    B --> K["internal/games"]
    B --> M["internal/tui"]
    K --> D["internal/corekeeper"]
    K --> L["internal/projectzomboid"]
    K --> N["internal/dontstarvetogether"]
    D --> E["internal/steamcmd"]
    L --> E
    N --> E
    B --> F["internal/backup"]
    B --> G["internal/httpapi"]
    C --> H["internal/store"]
    D --> I["internal/process"]
    E --> I
    I --> J["internal/logs"]
    G --> H
    G --> I
    G --> J
```

| Package | Responsibility | Introduced |
| --- | --- | --- |
| `internal/app` | parse args, dispatch commands, own exit codes | M0 |
| `internal/store` | load/save instance config and runtime state | M2 |
| `internal/atomicfile` | replace a file atomically through a temp file and rename | M2 |
| `internal/instance` | domain model and validation | M2 |
| `internal/process` | supervise one OS process: start, signal, wait, state | M3 |
| `internal/logs` | log file plus in-memory ring buffer and subscribers | M4 |
| `internal/game` | driver contracts: install, launch, join, session id and optional startup files | M7, M14, M15 |
| `internal/games` | registry that resolves a game name to its driver | M7 |
| `internal/corekeeper` | Core Keeper driver: args, binary, `GameID.txt` | M3 |
| `internal/projectzomboid` | Project Zomboid driver: Steam app, `start-server.sh`, ports, launcher heap | M7, M17 |
| `internal/dontstarvetogether` | Don't Starve Together driver: Steam app, cluster files, token, offline mode | M14 |
| `internal/steamcmd` | the SteamCMD implementation of `game.Installer` | M1, M15 |
| `internal/minecraft` | Minecraft driver: version catalogs, server jar, properties, mods | M15 |
| `internal/backup` | tar.gz snapshots of the data directory with retention | M5 |
| `internal/httpapi` | HTTP API plus SSE log stream and embedded UI | M6 |
| `internal/admins` | read and write the Core Keeper `Admins.json` safely | M10 |
| `internal/service` | render the systemd user units of one instance | M11 |
| `internal/tui` | render the interactive lobby: screen stack, forms, log follower, streamed operations | M12, M13 |

Rules that keep the project idiomatic:

- Interfaces are declared where they are consumed and stay at 1–3 methods.
- Constructors take dependencies, return concrete types.
- `context.Context` first parameter on anything that blocks or does I/O.
- Errors are wrapped with `%w` and the operation that failed.
- No `init`, no mutable package-level state; the config root is injected.

## 4. Domain model

```go
type Instance struct {
    Name          string
    Game          string // corekeeper | projectzomboid | dontstarvetogether
    InstallDir    string
    DataDir       string
    World         World
    Network       Network
    MaxPlayers    int    // corekeeper and dontstarvetogether
    GameID        string // corekeeper only
    AdminPassword string // projectzomboid only
    Memory        string // projectzomboid only: the JVM heap, such as "4g"
    ClusterToken  string // dontstarvetogether online only
    Caves         bool   // dontstarvetogether only
}

type World struct {
    Index int
    Name  string
    Seed  string
    Mode  string // normal | hard | creative | casual
}

type Network struct {
    Mode     string // sdr | direct | online | offline
    Port     int
    UDPPort  int    // projectzomboid only
    Password string // corekeeper only
}

type Backup struct {
    Every string // a duration such as "24h"; empty disables the window
    Keep  int    // archives kept, default 5
}
```

Three fields are game-specific: `AdminPassword` and `Memory` (Project Zomboid) and
`Network.UDPPort` (Project Zomboid's direct port). Validation is per game, so a Core Keeper instance
rejects them and a Project Zomboid one rejects world index, seed, mode, game ID and join password.

Runtime state is separate from configuration, so a crashed server never corrupts the config:

```go
type State struct {
    Phase     Phase     // stopped | starting | running | stopping | crashed
    PID       int
    StartedAt time.Time
    ExitCode  int
    GameID    string
}
```

```mermaid
stateDiagram-v2
    [*] --> stopped
    stopped --> starting: start --detach
    stopped --> running: start
    starting --> running: supervisor launched the server
    starting --> crashed: launch failed
    running --> stopping: stop or SIGINT/SIGTERM
    stopping --> stopped: exit within grace period
    stopping --> crashed: killed after timeout
    running --> crashed: unexpected exit
    crashed --> starting: start
```

`stopping` is not persisted: the supervisor is inside the grace period, and `status` still reports
`running` because the process is alive. The next write is the terminal phase.

## 5. Runtime layout

Single root, overridable with `GAMEHOST_HOME`:

```
$XDG_DATA_HOME/gamehost/            default ~/.local/share/gamehost
└── servers/<name>/
    ├── instance.json               user configuration
    ├── state.json                  runtime state, rewritten on every transition
    ├── files/                      SteamCMD install dir (-force_install_dir)
    ├── data/                       -datapath (Core Keeper), -cachedir (Project Zomboid), storage root (Don't Starve Together)
    ├── logs/<timestamp>.log        one file per run, newest ten kept
    ├── backups/                    <timestamp>.tar.gz, pre-restore_<timestamp>.tar.gz
    └── run.lock                    flock held by the running server or a data command
```

Nothing generated by the manager lives inside the git repository.

## 6. Command line

| Command | Behavior | Milestone |
| --- | --- | --- |
| `gamehost` | open the interactive lobby, the front end of every command below; only when stdin and stdout are terminals | M12, M13 |
| `gamehost version` | print build version | M0 |
| `gamehost doctor` | check SteamCMD, write permissions, disk space, display | M0 |
| `gamehost install <name>` | create the instance directories if needed and download the game's Steam app | M1 |
| `gamehost update <name>` | archive `data/`, then SteamCMD `app_update ... validate`; stopped only | M1 |
| `gamehost create <name>` | write `instance.json` from flags | M2 |
| `gamehost list` | table of instances and phases | M2 |
| `gamehost show <name>` | config plus last known state | M2 |
| `gamehost start <name>` | run in foreground, log to stdout and file; Ctrl+C or a closed terminal stops | M3 |
| `gamehost start <name> --detach` | re-exec a supervisor child, log to file only | M3b |
| `gamehost status <name>` | phase, pid, uptime, game ID | M3 |
| `gamehost stop <name>` | SIGTERM, wait grace period, SIGKILL | M3b |
| `gamehost logs <name> [-f]` | tail or follow the current log | M4 |
| `gamehost backup <name>` | snapshot `data/`, apply retention | M5 |
| `gamehost restore <name> <archive>` | archive `data/`, then unpack the backup over it; stopped only | M5 |
| `gamehost import-world <name> <file>` | copy a `.world.gzip` save into the instance slot; stopped only | M8 |
| `gamehost config <name> [flags]` | print or change the settings the launch flags express; stopped only | M9 |
| `gamehost serve [--addr] [--start NAME]` | HTTP API, UI, the backup schedule and the boot start | M6, M10 |
| `gamehost mods list <name>` | print the Workshop ids and enabled mods; safe while running | M20 |
| `gamehost mods add <name> <id> [--workshop]` | install a Workshop id and enable it on every shard; stopped only | M20 |
| `gamehost mods remove <name> <id> [--workshop]` | uninstall a Workshop id or disable a mod; stopped only | M20 |
| `gamehost world recreate <name> --yes` | archive `data/`, delete the generated save folders; stopped only, DST only | — |
| `gamehost world rollback <name> <archive>` | named entry point to `restore`; stopped only | — |
| `gamehost admin list <name>` | print the admin list; safe while running | M10, M15 |
| `gamehost admin add <name> <id> [--name NAME] [--limited]` | insert or update one admin; Steam ID for Core Keeper, `KU_...` for Don't Starve Together; stopped only | M10, M15 |
| `gamehost admin remove <name> <id>` | delete one admin; stopped only | M10, M15 |
| `gamehost service install <name> [--enable]` | write the systemd user units, optionally enable and start them | M11 |
| `gamehost service uninstall <name>` | disable, stop and remove the units | M11 |

`start` runs in the foreground first on purpose: one process, one log stream, no PID guessing.
The detached supervisor was a separate milestone because it is the hardest concurrency problem in
the project and deserved its own design and tests.

### Detached supervision

`start --detach` re-executes the same binary as a hidden `__supervise` command:

```
gamehost start X --detach
  └─ gamehost __supervise X --log <path>   (new session, stdout = log file)
       └─ CoreKeeperServer                 (new process group, stdout = supervisor stdout)
```

Why this shape:

- **One implementation of the lifecycle.** The foreground run and the supervisor call the same
  `serve` function, so signals, exit codes and state writes cannot drift apart.
- **A new session, not a double fork.** `Setsid` removes the controlling terminal, so closing the
  terminal does not send `SIGHUP`, and the child survives its parent without PID files.
- **The supervisor stays alive while the server runs.** It is the only writer of `state.json` during
  the run, which keeps phases consistent and lets `status` detect crashes.
- **`stop` signals the server's process group**, not the supervisor. The supervisor observes the exit
  and records it, so a stop looks exactly like a clean shutdown. A game with a console is asked to
  `save` and `quit` first, and only a server that ignores it is signalled.
- **A signal from outside counts as a clean stop.** If the server dies from `SIGTERM` or `SIGINT`,
  `process.Result.Stopped` is true; otherwise an external `stop` would be reported as a crash.
- **A closed terminal is a stop, not an orphan.** The foreground run handles `SIGHUP` as well, so
  closing the window saves the world instead of killing gamehost and leaving the server behind with
  nobody to stop it. The detached supervisor needs no handler: `Setsid` already removed the
  controlling terminal. The server's output goes to the log file before stdout, and a dead stdout is
  ignored, so a hangup cannot cut the shutdown lines short or wedge the copy that drains the server.
- **A zombie is not a running server.** `Alive` reads `/proc/<pid>/stat` and treats state `Z` as dead,
  so `stop` does not wait the full grace period for a process that is already gone.

Tradeoffs accepted:

- The supervisor is a hidden command in the public CLI surface. It is undocumented in `usage` and
  refuses anything but an instance name.
- `--detach` needs a real binary: `go run` produces a temporary executable that disappears, so
  detaching from `go run` is not supported.
- PID reuse can fool the liveness check. The window is small and the consequence is refusing to
  start or stopping an unrelated process; a stronger scheme would store the process start time.

### One instance, one lock

`state.json` alone cannot stop two starts: both can read `stopped` before either writes. The
instance therefore owns an advisory lock, `run.lock`, taken with `flock(LOCK_EX|LOCK_NB)`:

- `serve` (foreground or supervisor) holds it for the whole run, so the second launch fails before
  `exec` and never touches the world.
- `backup`, `update`, `restore` and `import-world` hold it for their duration, so a start cannot
  slip in while the data is being archived or replaced.
- The kernel drops the lock when the holder dies, so a `kill -9` leaves no stale lock to clean up;
  the file itself carries no state and is never read.
- A refused start reports `ErrRunning`, which is what the user needs to know; the lock, not the
  state file, is the authority.

The lock is per instance directory, not per user, so it also covers two `gamehost` processes from
other terminals or from the HTTP API.

### systemd user units

`service install` renders the units instead of shipping a hand-edited file:

- `gamehost-<name>.service` runs `gamehost start <name>` in the foreground. `Type=simple` makes
  systemd the supervisor of the supervisor, `Restart=on-failure` brings a crashed server back, and
  `KillMode=mixed` gives gamehost the `SIGTERM` and the full grace period before the cgroup dies;
  `TimeoutStopSec=90` covers the 60s save window plus the state write.
- There is no backup unit and no backup timer: the schedule belongs to the process that runs the
  server, so the main unit covers every way an instance starts. `service install` removes a timer
  or unit left by an older install.

The renderer doubles `%` (a specifier) and `$` (a variable), quotes every argument outside a small
safe set, and exports `GAMEHOST_HOME`, so the unit reads the same data as the terminal even when  systemd's environment differs. It also exports the `DISPLAY` it was installed from: the verified
  build opens no window with `-batchmode`, but a build that initializes graphics would need that
  session, so a headless host keeps the option of `Xvfb` and a reinstall with `DISPLAY=:99`. It never runs `systemctl`: enabling, starting and removing are CLI decisions. `service uninstall` disables before deleting, so no `.wants` link survives.

### Configuration and the backup window

`config` edits `instance.json` for the fields the launch command actually consumes: max players, world
mode, network mode and port, join password, game ID, admin password, the Project Zomboid heap, its
world autosave interval and the backup schedule. It prints the same fields when called without
flags. Two decisions shape it:

- **It never writes the game's own files.** `ServerConfig.json`, the Project Zomboid ini and
  `Admins.json` belong to the server, which rewrites them; gamehost would be guessing keys it does
  not own. `-maxplayers` and `-worldmode` are flags, so they are safe to change. The exceptions are
  `admin`, which owns no schema of its own — it edits the exact document the server writes, only
  while stopped, and renumbers the entries the way the server does — `mods`, which rewrites the two
  mod lines in place, and the three Project Zomboid ini values the driver writes before a launch:
  the world autosave interval (`SaveWorldEveryMinutes=`), the player limit (`MaxPlayers=`) and the
  join password (`Password=`). Each of them is a single-line replacement, and only for a value the
  instance actually sets.
- **It distinguishes what a launch reads from what the supervisor reads.** The launch flags
  (`--port`, `--admin-password`, …) still need a stopped server. The backup schedule applies live:
  the supervisor reloads the instance every tick. A Project Zomboid heap, autosave, player limit or
  join password change is validated and then applied by restarting a running server, so the setting
  never waits silently for the next unrelated restart.
- **The world index is immutable; the name is a launch flag.** `-worldname` is passed on every
  start, so `config --world-name` renames what players see without touching the save. The index
  selects `worlds/<index>.world.gzip` and a different one is a different world, not a setting. The
  seed only matters while a world is being generated, so `config` leaves it alone.

A due backup runs as a maintenance window owned by the supervisor, the process alive exactly while
the server runs, so `start --detach`, the lobby and systemd all get it:

1. The scheduler compares the newest archive (or the start of the run, when there is none) with the
   configured interval.
2. It stops the server with the normal graceful stop, so the world is closed, and marks the phase
   `stopping` so a user stop can tell itself apart from the window.
3. It archives `data/` and applies retention. Retention is per class: scheduled archives keep
   `keep` newest, and the `pre-*` safety archives keep their own `keep`, ordered by modification
   time. A burst of safety archives never costs a routine snapshot.
4. It starts the server again, even when the archive failed, unless the phase is no longer
   `stopping`: a stop the user asked for during the window wins and the server stays down.

Every step is written to the run log the supervisor already owns, so `gamehost logs` and the lobby
Logs screen show the archive and each pruned file.

The window costs a few seconds of downtime per interval. The alternative, archiving a live directory,
can capture a half-written save, which is the failure this project exists to avoid.

### HTTP API

`serve` exposes the lifecycle the CLI already drives, on loopback by default:

| Endpoint | Behavior |
| --- | --- |
| `GET /` | embedded panel |
| `GET /api/instances` | every instance with its resolved phase |
| `GET /api/instances/{name}` | one instance with its resolved phase |
| `POST /api/instances/{name}/start` | start in the background, return once it runs |
| `POST /api/instances/{name}/stop` | stop with the same grace period as `stop` |
| `GET /api/instances/{name}/logs?tail=N` | server-sent events, replaying the last `N` lines (default 100) |
| `GET /api/instances/{name}/backups` | archives, newest first |
| `POST /api/instances/{name}/backup` | archive a stopped instance, return the new file |
| `POST /api/instances/{name}/restore` | restore the bare archive name in the JSON body |

Why this shape:

- **The API is a front end, not a second implementation.** Handlers delegate start and stop to the
  same helpers the CLI uses, so phases, grace periods and error messages cannot drift apart.
- **Loopback by default, no authentication.** A manager that can stop a server should not be
  reachable from the network by default; `--addr` is opt-in and a reverse proxy that adds
  authentication is the way to expose it.
- **SSE instead of WebSockets.** The log stream is one-way text; `text/event-stream` needs no
  handshake, retries in the browser and reuses `logs.Follow` unchanged.
- **The panel is embedded.** `//go:embed` keeps `gamehost serve` a single binary with no asset
  directory to deploy.
- **Graceful shutdown.** `SIGINT` stops accepting requests, waits five seconds and then closes
  the log streams that outlive the grace period.

## 7. Milestones

| # | Deliverable | Acceptance | Go concepts |
| --- | --- | --- | --- |
| M0 | skeleton, `version`, `doctor` | `go build`, `go test -race`, `doctor` reports missing SteamCMD on this machine | packages, `io.Writer` injection, error wrapping, table tests |
| M1 | `install`, `update` | server binary and Steam libs present, update is idempotent | `os/exec`, pipes, context cancellation, exit codes |
| M2 | `create`, `list`, `show` | validation rejects bad names, ports and player counts; config survives restart | structs, JSON, atomic writes, `t.TempDir` |
| M3 | `start`, `status` | foreground run, SIGINT and SIGHUP shutdown, crashed state detected after `kill -9`, join id reported | process groups, signals, `exec.Cmd`, timeouts |
| M3b | `--detach`, `stop` | `start` returns, `status` sees the server, `stop` saves and exits, no orphans | re-exec, `Setsid`, process groups, `/proc` |
| M4 | `logs` | `-f` follows live output without losing lines | `bufio.Scanner`, ring buffer, `ReadAt`, ticker |
| M5 | `backup`, `restore` | archive restores into a working world | `archive/tar`, `compress/gzip`, `filepath.WalkDir` |
| M6 | `serve` | start/stop/status from the browser, live log via SSE | `net/http`, `Server.Shutdown`, `embed` |
| M7 | second game driver | `game.Installer` and `game.Runner` with two implementations | interfaces at the consumer, registry instead of branches |
| M8 | operation: import, lock, retention | an existing save runs, a second start is refused by the kernel, old logs disappear | `syscall.Flock`, `io.Copy` into an atomic replace, retention |
| M9 | config, API backups, schedule | settings change without JSON, the panel archives and restores, a window archives and restarts | `time.Duration` config, ticker loop, `os.ReadDir` ordering |
| M10 | operators: admins, same-origin writes, boot start | a Steam ID becomes an admin without editing JSON, a foreign page cannot stop a world, one unit restores the server after a reboot | struct tags for an external format, `Origin` checks, repeatable flags |
| M11 | systemd units: `service install`, `service uninstall` | one command writes, enables and starts the server; uninstall leaves no dangling link and no stale timer | text rendering with escaping, `os/exec` for systemctl, filesystem tests |
| M12 | interactive lobby | `gamehost` with no arguments on a terminal shows the banner, the selected instance and a menu; start, stop, backup and logs work without typing a flag; a pipe still gets the usage text | the Elm architecture, terminal state ownership, presentation isolated behind a function-valued backend |
| M13 | the lobby is the whole program | every command is reachable from the lobby: create and edit an instance, install/update with live output, follow the log with a selectable tail, list/create/restore/import backups with the retention form, admins, systemd units with `dir`/`binary`/`systemctl`, `doctor` with the build version and the web panel with the backup schedule and a boot start; destructive actions confirm; `?` shows the command each key replaces | screen stack, streaming over channels, modal state, textinput, form validation at the adapter |
| M14 | Don't Starve Together driver | a cluster creates, installs, starts offline without a token, writes `cluster.ini`/`server.ini` once, backs up and stops cleanly; an online cluster requires a Klei token and the wizard asks for it | driver-owned files behind `game.Preparer`, per-game validation, a token that stays out of the process argv |
| M15 | Caves shard and DST admins | `--caves` starts both shards, one stop reaches both, a dying shard takes the instance down, and the lobby adds or removes `KU_...` admins in `adminlist.txt` | multi-process supervision in one process group, driver-owned admin files behind a small interface, per-game id validation |
| M16 | Project Zomboid mods | `mods add`, `remove` and `list` edit only the two mod lines of the server ini, the lobby has a Mods screen, and every other ini line survives byte for byte | text file editing with in-place line replacement, driver-owned mod store, validation before writing |
| M17 | configurable server memory | `--memory 4g` and the lobby field change the Project Zomboid heap, the value survives `update` and a restart, every other vmArg is preserved, and an impossible heap is refused before the launcher runs | driver-owned json rewrite behind `game.Preparer`, JVM size parsing shared with the model, `/proc/meminfo` as the sanity bound |
| M18 | supervisor-owned schedule and live settings | the scheduled window runs for a TUI, detached or systemd server, archives, prunes per class and restarts, every step in the run log; the TUI Backups screen shows the schedule and the newest archive and `e` edits it live; a Project Zomboid heap is always stored, changing it restarts a running server, and `--autosave` sets `SaveWorldEveryMinutes` | a loop behind the existing supervisor, reload-on-tick for live settings, driver-owned ini line rewrite, retention split by archive class |
| M19 | Project Zomboid console channel | a launch reads `<cachedir>/gamehost.control`, `stop`, Ctrl+C and the backup window save and quit through it, a hung server still ends by signal, and a game without a console keeps the signal stop | a fifo held read-write, an optional driver interface the lifecycle asserts, escalation only after a bounded window |
| M20 | Project Zomboid player limit and join password | `--max-players` and `--password` are stored on the instance and written into `Server/<name>.ini` as `MaxPlayers=` and `Password=` before every launch, every other byte survives, an unset value keeps the game's own, and `config` restarts a running server for it | driver-owned ini line rewrite behind `game.Preparer`, values checked against the documented range before the server is stopped |

Each milestone is one work unit: code, tests and doc updates in the same commit.

## 8. Testing strategy

- Table-driven tests, `t.Run`, `t.Parallel` where there is no shared state.
- Always `go test -race ./...`.
- Filesystem tests use `t.TempDir()`; no test writes into the repository.
- External processes are replaced by small hand-written fakes behind a 1–3 method interface.
- `steamcmd` and the real server are exercised by a manual checklist, not by the default test
  suite; anything network or multi-gigabyte gets a `//go:build integration` tag.
- The log follower is tested with a mutex-guarded buffer: the writer appends from the test, the
  reader follows in another goroutine, and a bounded wait keeps the test deterministic.
- `doctor` is the first command because it makes the environment explicit and testable.

## 9. Risks

| Risk | Mitigation |
| --- | --- |
| SteamCMD not installed on Nobara (checked: absent) | `doctor` explains the two install paths; M1 documents the working one |
| Native server needs libraries from app `1007` | validate `LD_LIBRARY_PATH` in M1 before writing the supervisor |
| Server needs a display despite `-batchmode` | M3 smoke test; fall back to Xvfb only if proven necessary |
| Hosting and playing on the same machine | measure RAM/CPU during a 5-player session; `status` reports resource hints later |
| Direct-connect mode requires router changes | default to SDR (no `-port`) |
| Save corruption from hard kills | graceful stop with timeout, backup before update |
| Two processes on one data directory | `run.lock` per instance, taken by `serve` and every data command |
| Scheduled backups need downtime | the window stops, archives and restarts; a failed archive still restarts |
| A schedule surprises the user with a restart | opt-in per instance, `off` by default, documented in `config` output |

## 10. Decisions

- **Native process over containers.** Podman would outsource lifecycle, signals and I/O to the
  engine, which is exactly the part worth learning in Go. A container backend can be added later
  behind the same `process` interface.
- **JSON config, no dependency.** The standard library covers it; the CLI is the primary editor.
  TOML would add a dependency before it earns its place.
- **Foreground before daemon.** A visible process and a plain log file are easier to debug and to
  test than a detached supervisor, so `start` shipped first.
- **Re-exec instead of a double fork.** One lifecycle implementation, called by both the foreground
  command and the detached supervisor. A double fork would duplicate the supervisor logic in a
  second binary or a second code path.
- **Backups need a stopped server.** Core Keeper writes the world in place; archiving a live
  directory can capture a half-written save. Refusing while the server runs is simpler and safer
  than pretending a live tar is consistent.
- **An update archives first.** SteamCMD rewrites files under the instance, so `update` refuses a
  running server and writes `backups/pre-update_<timestamp>.tar.gz` before it starts. A bad update
  is a `restore`, not a lost world.
- **Restore keeps the previous data.** The archive is extracted into a staging directory, the
  current `data/` is moved aside, and only then the staging directory takes its name. A failed
  extraction never touches the world, and a bad archive can be undone with the pre-restore copy.
- **Archive entries that escape the target are rejected.** A tar can name `../x` or an absolute
  path; the extractor refuses anything that is not local to the restore directory.
- **One root directory.** All mutable state under `GAMEHOST_HOME`, so the repository stays clean
  and backups are a single path.
- **The HTTP API shares the CLI lifecycle.** The panel and the terminal must not disagree about a
  phase or a grace period, so both call the same start and stop helpers instead of a parallel
  implementation.
- **Games are drivers, not branches.** `internal/game` holds two small interfaces (`Installer`,
  `Runner`) and `internal/games` maps a name to one registration, so the CLI and the API ask for an
  install, a launch command and join information without knowing the game. Adding a game means one
  package and one registry entry.
- **A catalog is fetched, never embedded.** Minecraft versions are read from the Mojang manifest and
  Paper's `fill` v3 API through a `Fetcher`, so a new release needs no code change. `Cached` keeps
  each body under the data directory with a TTL and falls back to the stale copy when the publisher
  is unreachable; a cache write never fails the read.
- **The installer owns its download.** `game.Installer` is `Install(ctx, inst, out)` plus
  `ServerPath(dir)`, so a game distributed outside Steam brings its own fetch instead of pretending
  to be SteamCMD arguments. `internal/steamcmd.App` is the one Steam implementation; the app layer
  never locates SteamCMD, and a Steam-less driver installs without it.
- **The admin list belongs to the server.** Core Keeper rewrites `Admins.json` on exit, so the
  manager only edits it while stopped, keeps the server's own shape (`index`, `privileges`, `name`,
  numeric `steamId`), renumbers from one and writes atomically. It never imports a Steam ID as text:
  the file carries a JSON number.
- **The panel only accepts same-origin writes.** A mutation must carry an `Origin` matching the
  request host, or no browser headers at all, and never `Sec-Fetch-Site: cross-site`. Reads stay
  open. A local tool still needs this: any page you visit can post to `127.0.0.1`.
- **Units are rendered, not executed.** `internal/service` returns file content, so the layout is
  tested with `t.TempDir()` without a running systemd, and the CLI is the only caller of
  `systemctl`. The unit runs the foreground command, not `serve`, so a crash is restarted by
  systemd instead of waiting for a daemon loop, and the supervisor inside it owns the backup
  window like any other start.
- **The kernel holds the instance lock.** A lock file plus `flock` needs no PID bookkeeping and
  survives crashes: the OS releases it when the process dies. Checking `state.json` first is still
  useful for a clear error, but it is not the guarantee.
- **Imports validate before they touch data.** `import-world` requires a `.world.gzip` name, a
  regular file and a non-empty body, then archives the current `data/` and writes the save through
  a temporary file. The save format is version-specific and does not match its name, so the server
  is the authority on the contents and the pre-import archive is the way back.
- **The schedule lives in the supervisor, not in a daemon or a timer.** A backup needs a stopped
  server, and the supervisor is the one process guaranteed to be alive exactly while the server
  runs, whatever started it. It already holds `run.lock` for the whole lifetime and already owns
  the run log, so the window reuses the lifecycle it runs instead of teaching a daemon, a systemd
  timer and the TUI three copies of the same job.
- **Live settings reload instead of waiting.** The supervisor reads `instance.json` on every tick,
  so the schedule can change under a running server; a heap or autosave change cannot apply without
  a launch, so `config` validates it and restarts the server itself rather than leaving `show`
  disagreeing with the live process.
- **The heap is always explicit.** An empty Project Zomboid heap used to mean "whatever
  `ProjectZomboid64.json` currently has"; since `update` restores that file, the real value was
  invisible. `instance.New` now stores the shipped default (`8g`), so `show`, the form and the
  launcher agree.
- **The world autosave is the driver's one extra ini line.** Project Zomboid reads
  `SaveWorldEveryMinutes=` from the ini it owns; gamehost writes only that line before a launch,
  like the heap, and skips a missing ini because the server creates it on the first start.
- **Game-specific settings stay in the game's own files when the game owns them.** Project Zomboid
  rewrites its ini, so max players and the join password stay there; gamehost only manages what the
  startup flags can express.
- **A game that can be asked to stop is asked, not signalled.** Project Zomboid reads console
  commands from its standard input, and its documentation stops the server with `save` and `quit`
  while the devs explicitly discourage the systemd unit that signals instead. The launch therefore
  reads a fifo gamehost creates under the instance's cache directory, held read-write by the
  supervisor: opening it never blocks, the server never reads EOF between two commands, and `stop`
  in another process never waits for a reader to appear. The signals stay as the escalation, so a
  console that refuses a command, a server that ignores it for 30 seconds, or a build without a
  console ends exactly the way it did before. The wiki's alternative — a systemd socket unit in
  `/etc` — would move the same fifo outside the instance and make `gamehost stop` depend on systemd.
- **One instance can be more than one process.** Don't Starve Together splits the world into a
  Master and an optional Caves shard, and the game requires two processes. The second one joins the
  process group of the first, so the pid already stored, the existing stop signal and the systemd
  `KillMode=mixed` keep working unchanged; the supervisor waits for both and treats a shard that
  dies unasked as a crash. A second pid file would have duplicated the lock and the state machine
  for no gain.
- **Mods are the one ini write gamehost allows.** Project Zomboid has no flag for mods: the server
  reads `WorkshopItems=` and `Mods=` from its ini and preserves unknown lines when it rewrites the
  file. Rather than keep a second copy of the list in `instance.json` that the server would ignore,
  the driver edits exactly those two lines in place, keeps every other byte and refuses to run
  while the server is up. `game.ModStore` keeps the CLI and the lobby free of the file format.
- **The admin list belongs to the driver.** Core Keeper writes `Admins.json` with Steam IDs and
  privileges, Don't Starve Together writes `adminlist.txt` with Klei IDs and no privileges. A small
  `game.AdminStore` keeps both behind one interface, so the CLI and the lobby never branch on the
  game name and a new game only implements three methods.
- **A driver that needs files writes them at start, through `game.Preparer`.** Don't Starve Together
  refuses to boot without `cluster.ini`, `server.ini` and, online, `cluster_token.txt`. The token is
  written with mode `0600` immediately before the launch instead of travelling in the argv, where
  `ps` would show it to every user. The ini files are created only when missing: the server appends
  its own sections and the player owns every setting gamehost does not model, so a rewrite would be
  a data loss bug dressed as idempotence.
- **The Project Zomboid heap lives in the launcher json.** The dedicated server takes `-Xmx` from
  `vmArgs` in `ProjectZomboid64.json`, not from a startup flag, and `update` restores the file
  SteamCMD ships. The driver therefore rewrites exactly that entry before every start, through the
  same `Preparer` hook; every other key and every other vmArg survives, including future ones, and
  the file is written only when the value changes. gamehost owns `-Xmx` and nothing else: `-Xms`
  and the rest stay as the game wrote them. The file's key order may change on the first rewrite,
  which the launcher does not care about. A heap larger than the machine's `MemTotal` is refused
  before the process exists, because the JVM would only fail later with an opaque message.
- **The lobby is a front end, not a second program.** `internal/tui` imports nothing from this
  project: it receives a `Backend` whose fields are functions, and `internal/app` fills them with
  the same helpers the commands call. The lobby never shells out to `gamehost`, so a phase, a grace
  period or a backup can never disagree with the CLI. A function-valued struct also keeps the
  dependency seam smaller than a six-method interface would.
- **The terminal library owns the terminal.** Bubble Tea v2 and Lip Gloss v2 come from
  `charm.land`, the module path v2 moved to. Raw mode, the alternate screen, resize and cleanup are
  around four hundred lines of delicate ANSI and termios work; the dependency buys that code, its
  tests and its portability, and stays confined to `internal/tui`. The gate uses
  `charmbracelet/x/term`, because `ModeCharDevice` also matches `/dev/null`.
- **The lobby only opens for a person.** `app.Run` opens it when there are no arguments and both
  stdin and stdout are terminals. A pipe, a redirect or a test buffer keeps the previous behaviour:
  usage text on stderr, `ErrUsage`, exit code 2. That is why the existing tests never needed a
  change.
- **The lobby is the front end, not the only entry point.** Every capability is a screen, but the
  commands stay: the systemd units run `gamehost start <name>` in a session with no terminal, the
  API drives the same helpers, and a script has no way to press `Enter`. Forcing the TUI on a
  non-terminal would turn a working service into a unit that prints usage and exits.
- **Screens are a stack, not a mode field.** Each screen implements `Init`, `Update` and `View`, and
  the root model owns the stack, the footer note, the help overlay and the confirmation dialog.
  A `mode` enum plus a `switch` in `Update` would put every screen's state in one struct and make
  the log follower, the forms and the backup list share fields they do not use.
- **Long operations stream events.** `install`, `update` and `logs` return a `<-chan Event`; the
  screen redeems one event per command, which is the canonical Bubble Tea pattern and keeps every
  model mutation on the UI goroutine. The screen owns the context, so `Esc` cancels the download and
  the child process stops with it, and a closed channel is a normal end, not an error.
- **Forms carry strings and the adapter parses them.** The wizard and the settings screen send a
  `Settings` of strings; `internal/app` converts it with the same parsers, defaults and messages as
  `create` and `config`. Parsing in the presentation package would duplicate the validation rules
  and give the lobby a second, drifting idea of a valid port or world mode.
- **Choices hide, they do not clear.** Changing the game shows the fields of that game and hides the
  rest, but the hidden values stay in the form, so switching back and forth does not silently drop
  an admin password the user already typed. `textinput` from `charm.land/bubbles/v2` handles the
  editing: cursor movement, deletion, paste and width are the kind of code that looks right and
  breaks on an accented password.
- **The lobby owns its panel.** The web panel screen calls the same `httpapi` handler as `serve`
  through a goroutine, keeps the stop function and closes the listener when the screen or the lobby
  ends. The lobby context is the panel's lifetime, so quitting the TUI can never leave a listener
  answering requests. It also runs the same backup scheduler and boot start, so opening the panel
  from the lobby is `serve` with a face, not a weaker version of it.
- **A reloaded follower retires its predecessor.** Changing the log tail cancels the old context and
  starts a new stream from the same screen. A sequence number travels in every streamed message, so
  the closed old channel cannot mark the new stream as done or append a line twice.
- **Per-run options are small forms, not hidden constants.** `backup --keep` asks for the retention
  and prefills it with the instance's scheduled keep; `service install` and `service uninstall`
  offer `--dir`, `--binary` and `--systemctl` in an options form prefilled with the defaults. The
  lobby never invents a value the command would not accept.
- **Foreground `start` has no screen.** The alternate screen owns the terminal, so a server that
  writes to stdout would corrupt the frame. The lobby always uses the detached supervisor, which is
  the same path as `start --detach`.
- **A destructive action asks first.** Stop, update, restore, import, uninstall and remove-admin
  replace the screen with a question that names the instance and the consequence. The dialog is a
  full screen rather than an overlay because compositing a box over styled content needs cell-level
  math that the terminal width makes fragile.
- **Don't Starve Together keeps the signal stop.** A real run ended cleanly on `SIGTERM` with exit
  0, the wiki's Linux service example stops the server with `kill`, and Klei documents no shutdown
  flag. The documented `-console` feeds only the primary process: with `--caves`, the second shard
  is an `Extra` launch with no stdin, so a Lua `c_shutdown()` there would leave players in a dead
  portal. Adding a console channel would trade a verified path for one that cannot reach every
  shard.
- **World recreation deletes only the generated saves.** DST creates `<cluster>/Master/save/` (and
  `Caves/save/` when that shard runs) from `leveldataoverride.lua` on first start. Removing just
  those folders and restarting regenerates the map while the ini, token, admin list, logs and
  backups stay. A `pre-recreate_` archive comes first, and the CLI requires `--yes` because nothing
  in the game can undo a new map.
- **Rollback is a restore, not `c_rollback`.** Klei documents the in-game console commands but not
  the layout of their internal snapshots, so claiming to drive them would be guesswork. `world
  rollback` is a named entry point to the archive path gamehost already verifies: stopped only,
  safety archive first, path-traversal-safe extractor. The `world` commands are command-only for now;
  the lobby's backup screen already reaches the same restore helper.
- **One palette across the README and the TUI.** The banner and badges use white, sky and deep blue
  (`#FFFFFF`, `#7DD3FC`, `#38BDF8`, `#0EA5E9`, `#0369A1`), so the lobby styles those exact values
  instead of terminal defaults. Status verdicts stay inside the same scale: weight and the ✓/!✗
  markers distinguish ok, warn and error, which keeps the identity without a second hue competing
  with it. `TestStylesUseTheProfessionalPalette` pins the mapping.
