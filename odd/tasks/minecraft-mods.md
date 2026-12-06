# Minecraft mod manager

Feature: a Modrinth-backed mod manager for Minecraft servers, with the same commands and the same
answers in the CLI and the lobby. Branch: `feat/minecraft-driver`. Runner: `go test -race ./...`.
Delivery: commits on the current feature branch; no pull request until the user asks, and the slice
boundaries recorded here are the future chain.

## Specs

- **S1.** Modrinth is the only provider in this feature. The code must talk to it through a small
  provider interface so a CurseForge provider can be added later without touching the commands, the
  lobby or the manager. Nothing may hardcode a project list, a slug table or a version map: every
  answer comes from the live API.
- **S2.** A mod is only offered when it publishes a version for **this server's** Minecraft version
  and loader. Fabric servers ask Modrinth for `fabric`; Forge for `forge`; NeoForge for `neoforge`.
  A vanilla or Paper server has no mod loader and must refuse the operation with a sentence that
  says so, not with a generic failure.
- **S3.** Version choice takes the newest `release` by `date_published`. When the project publishes
  only `beta` or `alpha`, the command refuses and names those channels and the newest build instead
  of silently installing an unstable one; `--version` pins an exact `version_number`.
- **S4.** The server side decides. A project whose `environment` is client-only (`client_only`,
  `client_only_server_optional`, `singleplayer_only`) is refused: `"<name> is client-only and a
  server does not load it"`. `server_only`, `server_only_client_optional` and
  `dedicated_server_only` are accepted. `unknown` is accepted with a note that the side is unknown.
- **S5.** Required dependencies are installed too, recursively, bounded to 64 downloads per
  command. A required dependency takes its newest published build even when it is a beta: the
  chosen mod explicitly needs it, and refusing it would make the mod impossible to install. `optional` dependencies are reported, never installed. `incompatible` dependencies are a
  refusal. `embedded` dependencies are already inside the jar and are skipped. A dependency already
  installed (same project id) is not downloaded again, and a cycle terminates.
- **S6.** Every download is verified against the `sha512` the API publishes and written with the
  same atomic replacement the installer uses. A mismatch or a network error leaves the mods folder
  exactly as it was: no partial jar, no half-replaced version.
- **S7.** Adding a mod that is already installed replaces it in one step: the new jar is downloaded
  and verified first, then the old jar is removed and the new one renamed into place. A failure
  before that point keeps the old jar working.
- **S8.** `mods list <server>` prints one row per jar with the file name, the mod id, the name, the
  version, the side and a status. The status is `ok`, or the first blocker the scanner reports
  (`missing: <id>`, the game mismatch, the Java requirement). `--offline` skips Modrinth, so the
  side reads `unknown` instead of pretending the jar declared it.
- **S9.** `mods remove <server> <ref>` accepts a jar file name, a mod id from the jar metadata, a
  Modrinth slug or a Modrinth project URL. It removes exactly one jar and says which one. When the
  reference matches nothing it fails listing the installed ids. It requires a stopped server.
- **S10.** `mods add <server> <ref> [--version <version_number>]` accepts a Modrinth slug, a project
  id, a Modrinth project URL or a local `.jar` path. A local jar is copied like any other mod (installed through the same
  verification path, with its own hash) and needs no network. Add and remove require a stopped
  server, like the other games' mod commands.
- **S11.** `mods search <server> <query>` asks Modrinth for projects filtered by this server's
  Minecraft version and loader, newest first, and prints slug, name, side and downloads. It is
  read-only: it never touches the instance. `--limit` defaults to 10 and is capped at 25.
- **S12.** The lobby offers the same three operations for Minecraft: a list with the same columns,
  an add field that accepts the same references, and removing the selected row with a confirmation.
  Search is a row on the same screen that shows its results and installs the selected one. The TUI
  parses nothing and never writes to stdout; it calls backend functions that reuse the CLI helpers.
- **S13.** The provider is injectable: unit tests drive the manager and the commands with a fake
  provider and a temp directory, never the network. The live API is exercised only by the manual
  verification recorded in the log.
- **S14.** `docs/design.md` records the Modrinth contract (endpoints, version rule, side rule,
  dependencies, atomic write) and `docs/manual.md` gains its Minecraft section, including mods, in
  the same change.
- **S15.** A mod whose manifest has no side keeps the honest behaviour already shipped: with
  `--offline` it is `unknown`, and the private status says so.
- **S16.** Forge and NeoForge load the jars the manager installs. The check is a real boot of each
  loader with JEI installed, read from the server log (the mod list and `Done`), not an assumption
  from the shared install path.
- **S17.** A jar that carries no top-level manifest but holds the real mod under `META-INF/jarjar/`
  (the standalone MezzConfig) is read as its inner mod: id, name, version and loader come from
  there, so the jar is listed, checked and installed like any other mod instead of being refused
  as "not a mod".
- **S18.** An optional dependency is reported by the project name Modrinth publishes, with its id
  as the fallback when the index cannot answer. The note never blocks the install.
- **S19.** `mods outdated <server>` is read-only and never downloads or deletes. It compares each
  installed jar with the newest release and the newest build of any channel, using the installed
  version's publication date from the project history: `ok` at the newest release or newest build,
  `update` with the channel of the newer build, `unknown build` when the index cannot place it,
  `not on Modrinth` for a local jar and `check failed` when that one lookup fails. The lobby shows
  the same report with `u`.
- **S20.** The check is a notice, never an automatic update. It costs one request per installed jar,
  at most four in flight, and the lobby draws the table first and adds a count line when the answer
  arrives, so opening `Mods` never waits for Modrinth.

## Tasks

| ID | Task | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- | --- |
| T1 | Provider interface and the Modrinth client: search, project, versions, download | S1, S2, S3, S13 | inline | done | 8d9a70e |
| T2 | Minecraft mod manager: list, install with dependencies, replace, remove | S4, S5, S6, S7, S9, S10 | inline | done | e4603c7 |
| T3 | CLI: list, add, remove, search for Minecraft through the generic commands | S8, S9, S10, S11 | inline | done | 2cc1792 |
| T4 | Lobby: Minecraft mods screen with list, add, search and remove | S12 | inline | done | 2cc1792 |
| T5 | Docs: design contract and the manual's Minecraft section | S14 | inline | done | 2cc1792 |
| T6 | Live verification against the public API and a real server instance | S2, S3, S4, S5, S6 | inline | done | 2cc1792 |
| T7 | Boot Forge 1.20.1 and NeoForge 1.21.1 with the installed jars | S16 | inline | done | d6abcbb |
| T8 | Read a standalone jar-in-jar wrapper as its inner mod | S17 | inline | done | d6abcbb |
| T9 | Report optional dependencies by name | S18 | inline | done | d6abcbb |
| T10 | Outdated check in the CLI and the lobby | S19 | inline | done | d6abcbb |
| T11 | One request per mod, parallel, with the lobby notice | S20 | inline | done | 206bae0 |

## Log

- L15. T11 done after the user asked for a notice rather than an automatic update, and for a faster
  check. The old check made up to six requests per mod (a project lookup and two release lookups,
  plus the history); the project's version list already carries every channel and publication date,
  so the history goes straight to `/project/{id|slug}/version` and the check is one request per mod,
  four at a time. The lobby starts that check behind the table and shows `N update(s) available · u`
  when it answers; the table never waits. The `ahead` status disappeared with the faster algorithm
  because a published history can no longer prove it, and a failed lookup now marks only that row
  as `check failed`. A version matches the index ignoring the loader suffix and case, because the
  first live run marked Architectury, Cloth Config, JourneyMap and Patchouli `unknown build` only
  because their manifest said `9.2.14` or `1.20.1-85-FABRIC` where Modrinth said
  `9.2.14+fabric` and `1.20.1-85-fabric`. After the fix, seven installed jars checked in 0.486 s
  and all read `ok`.
- L11. T7 done with two real boots: Forge 1.20.1 (build 47.2.0) started with JEI 15.56.0.205,
  logged `Forge mod loading ... 47.2.0`, corrected JEI's server config and printed `Done (8.758s)!`.
  NeoForge 1.21.1 (21.1.268) started with JEI 19.64.0.455 and MezzConfig, found both in the mods
  folder locator, loaded `mezz_config` from the jar-in-jar wrapper and printed `Done (3.021s)!`.
  The NeoForge boot is also the check that the wrapper is installable.
- L12. T8 done after that boot failed the first time: MezzConfig ships as a standalone wrapper with
  no top-level manifest, only `META-INF/jarjar/mezz_config-...jar`, and the manager refused it as
  "not a mod". `ReadMod` now falls back to the first inner manifest, which is the mod NeoForge
  loads; the wrapper is identified as `mezz_config` 0.7.1 and `mods list` no longer marks it
  broken.
- L13. T9 done: the optional dependency of JEI (`BOHUKqOz`) is reported as `optional:
  MezzConfigGUI` through a one-method `ProjectNamer` seam; the id stays as the fallback.
- L14. T10 done: `mods outdated` after a real downgrade (Forge JEI 15.56.0.205 -> 15.49.0.200)
  printed `15.49.0.200 -> 15.56.0.205 release update`; the NeoForge instance, already at the newest
  release, printed `ok` even though a newer beta exists, and the MezzConfig wrapper compared as
  `0.7.1 beta ok`.
- L10. T6 done on a real Fabric 1.20.1 instance: after `mods add jei` and `mods add rei`, the
  install brought the Fabric server jar, the first boot loaded the installed jars (JEI 15.75.0.244
  and the Fabric API modules appear in the mod list), printed `Done (9.850s)!` and kept port 25599;
  `stop` ended it cleanly. The same instance showed `mods remove` by slug removing a jar whose mod
  id is different (`rei` -> `roughlyenoughitems`). Forge 1.20.1 installed its own JEI jar. The
  remaining live gap is a Forge or NeoForge boot with the downloaded mods: the install path is
  shared, but only the Fabric boot was observed.
- L5. T2 done. The manager keeps jars in `<datadir>/mods`, reads the folder once, installs required
  projects before the mod that asks for them, refuses a client-only project, replaces the older jar
  of the same id or project only after the new one is verified, and removes one jar by file name,
  mod id, slug or project URL. Local jars go through the same placement. Unit tests cover the
  dependency install, the client-only refusal, the replacement, the local jar, the missing
  dependency status, the three removal references and a server without a loader.
- L6. Live API check found two shapes the docs do not spell out: a project and a search hit carry
  `environment` as a **list** while a version carries a **string**, and `fabric.mod.json` may declare
  `depends`/`breaks` as an array of ranges. Both were real: the search failed to decode, and JEI's
  own jar failed to decode because of `"breaks": {"mezz_config_gui": [...]}`. Fixed with a list-aware
  side mapping and a `versionRanges` decoder that joins alternatives with `||`; `satisfies` now
  evaluates them.
- L7. Live check, Fabric 1.20.1: `mods search mcf jei` lists JEI and marks client-only hits; `mods
  add mcf jei` installed the newest release plus Fabric API and MezzConfig; `mods add mcf jei
  --version 15.75.0.244` replaced the jar and kept the same dependencies; `mods add mcf sodium` was
  refused as client-only; `mods add mcf rei` installed Cloth Config, Fabric API and Architectury,
  and `mods remove mcf rei` removed the jar by slug although its mod id is `roughlyenoughitems`.
  `mods list --offline` reads the jars without Modrinth.
- L8. Live check, Forge 1.20.1 with build 47.2.0: `mods add mcf2 jei` installed the Forge jar, and
  `mods add mcf2 fabric-api` was refused because the project publishes no Forge build. A pinned beta
  root may require a beta-only library: refusing the dependency would make the mod impossible, so a
  required dependency takes its newest build even when it is not a release.
- L9. T3 and T4 done. `mods list|add|remove|search` branch on `game.ModManager`, so the id-list
  games keep their old path, and the lobby renders the jar table with `a`, `s` and `d` through the
  same helpers. The search results screen opens on top of the query form and closes both, returning
  to a reloaded list. CLI tests create the instance on disk and exercise a local jar, so they never
  touch the network. Full race suite green.

- L4. T1 done: `Source` (Search, Release, Download) in `modsource.go`, the Modrinth client in
  `modrinth_source.go`, and a verified atomic download shared with the installer's hash rule. The
  client sends the User-Agent Modrinth requires, double-checks loader and game on the returned
  versions, refuses beta-only projects, and accepts a slug, an id or a project URL. Unit tests cover
  the search facets, the release choice, the pin, the URL parsing and the untouched target on a
  sha512 mismatch. RED observed before the implementation, then green.

- L1. "ok, vamos con lo primero los mods, una modstore,  crees que se pueda uno conectar a
  curseforge? o solo sirve modrith para eso?"
- L2. "arranca con modrinth solo seria bueno por ahora, luego nos preocupamos por curseforge".
- L3. Decision, after checking the current CurseForge contract: CurseForge needs a per-user,
  non-transferable API key, its CDN now requires that key for direct downloads, and authors can
  forbid third-party distribution. Modrinth needs no key and covers search, versions,
  dependencies, hashes and packs. This feature ships Modrinth behind a provider seam; CurseForge is
  a later provider, not a rewrite. Checked 2026-12-05 against docs.curseforge.com,
  support.curseforge.com and the CurseForge blog post from June 2026.
