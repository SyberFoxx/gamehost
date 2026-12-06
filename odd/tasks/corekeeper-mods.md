# Core Keeper mods

Feature: make the Core Keeper driver manage the mods its dedicated server loads, from the CLI and
the lobby. Branch: `feat/corekeeper-mods`. Runner: `go test -race ./...`. Delivery: work-unit
commits on the branch, one pull request.

## Specs

- **S1.** The Core Keeper server loads mods from
  `<install>/CoreKeeperServer_Data/StreamingAssets/Mods/<folder>/`, and each folder carries a
  `ModManifest.json`. `gamehost mods list <server>` reads that folder and prints one row per mod
  with its folder, name, version, side (`unknown`) and status; a folder without a readable
  `ModManifest.json` appears with the problem as its status instead of being hidden. A missing mods
  folder is an empty list, not an error.
- **S2.** `gamehost mods add <server> <path.zip|dir>` installs one local mod and requires a stopped
  server. The `.zip` must carry `ModManifest.json` at its root or inside a single top-level folder;
  a directory must contain it at its root. The mod lands in its own folder under the mods directory,
  named from the manifest, replacing an earlier install of the same name atomically; paths that
  escape the target are refused, and an install that fails leaves the previous mod untouched.
- **S3.** `gamehost mods remove <server> <folder|name>` drops one mod folder and requires a stopped
  server. An unknown name is an error and names the folder that was searched.
- **S4.** `mods add` reports the honest caveats: the server and every client must run the same mods,
  a client-only mod can keep the dedicated server from starting, and dependencies are not installed
  automatically. `--version` is refused because
  the local `.zip` or folder carries its own version, and `mods search`, `mods outdated` and
  `mods import` say the game has no index instead of inventing one.
- **S5.** The lobby `Mods` screen lists, adds (from a `.zip` or folder path) and removes Core Keeper
  mods with the same helpers as the command, and hides the search, update, pack and version actions
  the game does not have.
- **S6.** `docs/design.md` records the verified mod path, manifest and the mod.io fact: the API
  answers `401` without a user key, so automatic mod.io downloads stay out and the manual explains
  installing a downloaded `.zip`. The `ModManager` contract no longer says "jars" only.

## Tasks

| Task | What | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- | --- |
| T1 | Core Keeper mods folder: list, install from zip/dir, remove | S1, S2, S3 | inline | done | a527d7a |
| T2 | Command output and `--version` refusal | S4 | inline | done | a527d7a |
| T3 | Lobby mods capabilities and Core Keeper add form | S5 | inline | done | a527d7a |
| T4 | Design, manual and help text | S6 | inline | done | a527d7a |
| T5 | Verification: unit, app and live load | S1-S6 | inline | done | a527d7a |

## Log

- L1. The user asked: "con referente a corekeepr y el server, es compatible con mods?, puedes
  hacerlo compatible con mods?"
- L2. Verified on the installed dedicated server (Steam app `1963720`): the log says
  `loaded mod zzz-test at .../files/CoreKeeperServer_Data/StreamingAssets/Mods/zzz-test` for a
  folder with only `ModManifest.json` (`{"name":"zzz-test","version":"1.0.0"}`). The data directory
  `mods/README.txt` says "MODS ARE NOT LOADED FROM HERE"; `modloader/config.json` holds
  `disabledMods` and `preferredLoadOrder`, and a `disabledMods` entry did not stop the mod from
  loading, so the manager moves folders instead of editing that file.
- L3. `https://api.mod.io/v1/games/@corekeeper/mods` answers `401` without an `api_key`; the
  escapingnetwork container documents a user key plus a `MODIO_API_URL`. Automatic mod.io downloads
  need a user key, so this feature installs local `.zip` files and folders and says so.
- L4. Scope: list/add/remove only. Disabling a mod without deleting it is not part of this slice;
  `mods remove` plus reinstall covers the same need today.
- L5. T1, T2 and T4 done: the driver installs a zip or a folder, lists the folder and removes it by
  folder or manifest name; the command refuses `--version`; the design, the manual and the help text
  name the new paths. `go vet ./...` and `go test -race ./...` pass.
- L6. Live end to end on the installed dedicated server: `gamehost mods add corekeeper zzz.zip`
  printed `added zzz-test 1.0.0 -> zzz-test` and `mods list` showed `zzz-test  1.0.0  unknown  ok`;
  the next start logged `loaded mod zzz-test at
  .../files/CoreKeeperServer_Data/StreamingAssets/Mods/zzz-test`, and `mods remove` emptied the list.
- L7. T3 done: the lobby lists, adds from a path and removes with the same helpers, and only shows
  search, updates, pack import and the version field when the game has them.
- L8. T5 done: `go vet ./...` and `go test -race ./...` are green, and the live server loaded the
  installed mod. The delivery is commit a527d7a on `feat/corekeeper-mods`.
- L9. An install replaces not only the folder with the same slug but any folder carrying the same
  manifest name, so a manual install under another name cannot leave two copies loading. The driver
  test covers it.
- L10. The Fast Auto Fishing Workshop mod (internal name `mikufish`) installed on the real server
  makes the same-mods rule concrete: its README says "install on the host/server and all clients"
  and its scripts run on client and server. The add note now says that rule first.
