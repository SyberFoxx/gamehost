package minecraft

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Values the environment field of a mod manifest can hold.
const (
	EnvClient = "client"
	EnvServer = "server"
	EnvBoth   = "*"
)

// Sides a mod can be installed on.
const (
	SideClient  = "client"
	SideServer  = "server"
	SideBoth    = "both"
	SideUnknown = "unknown"
)

// ErrNotAMod reports a jar with none of the manifests a loader reads.
var ErrNotAMod = errors.New("no mod metadata: the jar has no fabric.mod.json, mods.toml or mcmod.info")

// builtinDependencies are the ids the loader provides itself, so a mod
// depending on one is never "missing".
var builtinDependencies = map[string]bool{
	"minecraft":     true,
	"fabricloader":  true,
	"fabric-loader": true,
	"fabric":        true,
	"java":          true,
	// The loader bundles MixinExtras and exposes it as a mod of its own.
	"mixinextras": true,
	// A Forge or NeoForge mod depends on the loader that way.
	"forge":    true,
	"neoforge": true,
}

// maxManifest caps the metadata read from one jar.
const maxManifest = 1 << 20

// maxNested caps one jar bundled inside another. Fabric API and the Forge
// jar-in-jar packages ship real jars here, so the cap is far larger than the
// metadata one and still bounded.
const maxNested = 32 << 20

// Mod is one jar found in a mods folder.
type Mod struct {
	File        string
	ID          string
	Name        string
	Version     string
	Environment string
	Depends     map[string]string
	Breaks      map[string]string
	Conflicts   map[string]string
	// Provides lists the ids this jar also satisfies, which is how a bundle
	// such as Fabric API answers for many modules.
	Provides []string
	// Nested lists the ids of the jars bundled inside this one, which is what
	// Fabric API really uses to provide its modules.
	Nested []string

	// nestedFiles are the jars the manifest declares; ReadMod reads them.
	nestedFiles []string

	mainEntrypoints   int
	clientEntrypoints int
	serverEntrypoints int

	// SHA512 identifies the jar in Modrinth, so the curated side can win over
	// what the manifest claims.
	SHA512 string
	// Remote is what Modrinth says about this jar, nil when it did not answer.
	Remote *Remote

	// Loader is fabric, forge or neoforge, taken from the manifest found.
	Loader string

	// Problem is why the jar could not be read; empty for a readable mod.
	Problem string
}

// ScanDir reads every jar in dir. A jar that cannot be read keeps its place in
// the result with Problem set, so one broken download never hides the rest.
func ScanDir(dir string) ([]Mod, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read mods folder %s: %w", dir, err)
	}

	mods := make([]Mod, 0, len(entries))
	for _, entry := range entries {
		// Dotfiles are staging or editor leftovers, never mods the server reads.
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !strings.EqualFold(filepath.Ext(entry.Name()), ".jar") {
			continue
		}
		mod, err := ReadMod(filepath.Join(dir, entry.Name()))
		if err != nil {
			mod = Mod{File: entry.Name(), Problem: err.Error()}
		}
		if mod.SHA512, err = hashFile(filepath.Join(dir, entry.Name())); err != nil {
			mod.SHA512 = ""
		}
		mods = append(mods, mod)
	}

	sort.SliceStable(mods, func(i, j int) bool {
		left, right := mods[i], mods[j]
		if left.Name != right.Name {
			return strings.ToLower(left.Name) < strings.ToLower(right.Name)
		}
		return left.File < right.File
	})
	return mods, nil
}

// ReadMod reads the manifest of one jar and the ids of the jars it bundles.
func ReadMod(path string) (Mod, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return Mod{}, fmt.Errorf("open jar: %w", err)
	}
	defer func() { _ = reader.Close() }()

	mod, err := manifestMod(&reader.Reader)
	if err != nil {
		// A standalone jar-in-jar wrapper has no top-level manifest; the mod
		// it carries is the one the loader installs.
		if !errors.Is(err, ErrNotAMod) {
			return Mod{}, err
		}
		inner := jarJarMods(&reader.Reader)
		if len(inner) == 0 {
			return Mod{}, err
		}
		mod = inner[0]
	}
	mod.File = filepath.Base(path)
	if mod.Loader == LoaderFabric {
		readNested(&reader.Reader, &mod)
	} else {
		readJarJar(&reader.Reader, &mod)
	}
	return mod, nil
}

// manifestMod reads the manifest a jar declares, without following the jars
// bundled inside it.
func manifestMod(reader *zip.Reader) (Mod, error) {
	entries := make(map[string]*zip.File, len(reader.File))
	for _, file := range reader.File {
		entries[file.Name] = file
	}

	for _, manifest := range modManifests {
		file, ok := entries[manifest.path]
		if !ok {
			continue
		}
		body, err := readEntry(file)
		if err != nil {
			return Mod{}, err
		}
		switch manifest.path {
		case "fabric.mod.json":
			return DecodeMod(body)
		case "mcmod.info":
			return decodeMcmodInfo(body)
		default:
			return decodeModsToml(body, manifest.loader)
		}
	}
	return Mod{}, ErrNotAMod
}

// readEntry reads one zip entry with a cap, so a hostile jar cannot fill memory.
func readEntry(file *zip.File) ([]byte, error) {
	return readEntryLimit(file, maxManifest)
}

// readEntryLimit reads one zip entry up to limit bytes.
func readEntryLimit(file *zip.File, limit int64) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", file.Name, err)
	}
	defer func() { _ = rc.Close() }()

	body, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file.Name, err)
	}
	return body, nil
}

// DecodeMod parses one fabric.mod.json body.
// versionRanges is one range or a list of alternatives, which is what
// fabric.mod.json allows for every dependency map.
type versionRanges []string

// UnmarshalJSON accepts a string or an array of strings.
func (r *versionRanges) UnmarshalJSON(body []byte) error {
	var one string
	if err := json.Unmarshal(body, &one); err == nil {
		*r = versionRanges{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(body, &many); err != nil {
		return fmt.Errorf("a version range must be a string or a list of strings")
	}
	*r = many
	return nil
}

// flattenRanges joins the alternatives the loader allows into one predicate.
func flattenRanges(in map[string]versionRanges) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for id, ranges := range in {
		out[id] = strings.Join(ranges, " || ")
	}
	return out
}

func DecodeMod(body []byte) (Mod, error) {
	var doc struct {
		ID          string                     `json:"id"`
		Name        string                     `json:"name"`
		Version     string                     `json:"version"`
		Environment string                     `json:"environment"`
		Depends     map[string]versionRanges   `json:"depends"`
		Breaks      map[string]versionRanges   `json:"breaks"`
		Conflicts   map[string]versionRanges   `json:"conflicts"`
		Entrypoints map[string]json.RawMessage `json:"entrypoints"`
		Provides    []providedID               `json:"provides"`
		Jars        []struct {
			File string `json:"file"`
		} `json:"jars"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return Mod{}, fmt.Errorf("decode fabric.mod.json: %w", err)
	}
	if doc.ID == "" {
		return Mod{}, fmt.Errorf("fabric.mod.json has no id")
	}

	mod := Mod{
		ID:          doc.ID,
		Name:        doc.Name,
		Version:     doc.Version,
		Loader:      LoaderFabric,
		Environment: doc.Environment,
		Depends:     flattenRanges(doc.Depends),
		Breaks:      flattenRanges(doc.Breaks),
		Conflicts:   flattenRanges(doc.Conflicts),
	}
	if mod.Name == "" {
		mod.Name = mod.ID
	}
	for _, provided := range doc.Provides {
		if provided.ID != "" {
			mod.Provides = append(mod.Provides, provided.ID)
		}
	}
	for _, jar := range doc.Jars {
		if jar.File != "" {
			mod.nestedFiles = append(mod.nestedFiles, jar.File)
		}
	}
	for key, raw := range doc.Entrypoints {
		switch key {
		case "main":
			mod.mainEntrypoints += countEntrypoints(raw)
		case "client":
			mod.clientEntrypoints += countEntrypoints(raw)
		case "server":
			mod.serverEntrypoints += countEntrypoints(raw)
		}
	}
	return mod, nil
}

// providedID reads one entry of provides, which the format allows as a plain id
// or as an object with a version.
type providedID struct {
	ID string
}

// UnmarshalJSON accepts both shapes of a provides entry.
func (p *providedID) UnmarshalJSON(body []byte) error {
	if len(body) > 0 && body[0] == '"' {
		return json.Unmarshal(body, &p.ID)
	}
	var doc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return err
	}
	p.ID = doc.ID
	return nil
}

// readNested reads the ids of the jars a bundle declares. Fabric API ships
// dozens of modules that way, and only the nested manifests name them.
func readNested(reader *zip.Reader, mod *Mod) {
	if len(mod.nestedFiles) == 0 {
		return
	}
	entries := make(map[string]*zip.File, len(reader.File))
	for _, file := range reader.File {
		entries[file.Name] = file
	}
	for _, name := range mod.nestedFiles {
		file, ok := entries[name]
		if !ok {
			continue
		}
		body, err := readEntry(file)
		if err != nil {
			continue
		}
		// The entry is a jar, so its own fabric.mod.json has to be read from
		// inside it before the id means anything.
		nested, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			continue
		}
		for _, inner := range nested.File {
			if inner.Name != "fabric.mod.json" {
				continue
			}
			manifest, err := readEntry(inner)
			if err != nil {
				continue
			}
			module, err := DecodeMod(manifest)
			if err != nil {
				continue
			}
			mod.Nested = append(mod.Nested, module.ID)
			mod.Nested = append(mod.Nested, module.Provides...)
		}
	}
}

// readJarJar records the ids of the jars a Forge or NeoForge mod bundles under
// META-INF/jarjar, which is how those loaders carry a dependency inside a jar.
func readJarJar(reader *zip.Reader, mod *Mod) {
	for _, inner := range jarJarMods(reader) {
		for _, id := range append([]string{inner.ID}, inner.Provides...) {
			if id != "" {
				mod.Nested = appendUnique(mod.Nested, id)
			}
		}
	}
}

// jarJarMods reads the manifests of the jars a mod bundles under
// META-INF/jarjar. A standalone wrapper such as MezzConfig carries no manifest
// of its own, so its inner mod is the one that identifies it.
func jarJarMods(reader *zip.Reader) []Mod {
	var mods []Mod
	for _, file := range reader.File {
		if !strings.HasPrefix(file.Name, "META-INF/jarjar/") || !strings.HasSuffix(file.Name, ".jar") {
			continue
		}
		body, err := readEntryLimit(file, maxNested)
		if err != nil {
			continue
		}
		nested, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			continue
		}
		inner, err := manifestMod(nested)
		if err != nil {
			continue
		}
		inner.File = filepath.Base(file.Name)
		mods = append(mods, inner)
	}
	return mods
}

// countEntrypoints counts the items of one entrypoint list, which the format
// allows as a single value or as an array.
func countEntrypoints(raw json.RawMessage) int {
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err == nil {
		return len(list)
	}
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	return 1
}

// Sides reports where the mod has to be installed. The second result says
// whether the manifest stated it: a mod that declares "*" but only registers a
// client entrypoint is a client mod by inference, not by declaration.
func (m Mod) Sides() (string, bool) {
	// A curated answer beats the manifest, which often claims both when only
	// one side is useful.
	if m.Remote != nil {
		if side, ok := sideOfRemote(*m.Remote); ok {
			return side, true
		}
	}
	switch m.Environment {
	case EnvClient:
		return SideClient, true
	case EnvServer:
		return SideServer, true
	case EnvBoth:
		if m.mainEntrypoints == 0 && m.serverEntrypoints == 0 && m.clientEntrypoints > 0 {
			return SideClient, false
		}
		return SideBoth, true
	default:
		return SideUnknown, false
	}
}

// Source reports where the side came from.
func (m Mod) Source() string {
	if m.Remote != nil {
		return "modrinth"
	}
	return "jar"
}

// hashFile returns the sha512 of one file, the hash Modrinth indexes.
func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	sum := sha512.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// ModIndex is the hash lookup the scan uses. Modrinth implements it; a later
// provider can join without the scan changing.
type ModIndex interface {
	Lookup(ctx context.Context, hashes []string) (map[string]Remote, error)
}

// Identify fills the remote data of every jar the index knows.
func Identify(ctx context.Context, mods []Mod, index ModIndex) (int, error) {
	hashes := make([]string, 0, len(mods))
	for _, mod := range mods {
		if mod.SHA512 != "" {
			hashes = append(hashes, mod.SHA512)
		}
	}
	found, err := index.Lookup(ctx, hashes)
	if err != nil {
		return 0, err
	}
	for i := range mods {
		if remote, ok := found[mods[i].SHA512]; ok {
			mods[i].Remote = &remote
		}
	}
	return len(found), nil
}

// Target is what a mod is checked against.
type Target struct {
	Game   string
	Loader string
	// Kind is the loader the server runs: fabric, forge or neoforge. Empty
	// skips the check, because a folder can be read without a server in mind.
	Kind string
	Java int
}

// Issue is one compatibility finding about a mod.
type Issue struct {
	Field string
	Want  string
	Have  string
	Fatal bool
	Text  string
}

// Check compares one mod against a target. A requirement the manifest does not
// state is reported as unverified instead of passing silently.
func (m Mod) Check(target Target) []Issue {
	if m.Problem != "" {
		return []Issue{{Field: "jar", Text: m.Problem, Fatal: true}}
	}

	// A jar built for another loader cannot load, whatever its ranges say.
	if target.Kind != "" && m.Loader != "" && m.Loader != target.Kind {
		return []Issue{{
			Field: "loader", Want: m.Loader, Have: target.Kind, Fatal: true,
			Text: "is built for " + loaderName(m.Loader) + ", this server runs " + loaderName(target.Kind),
		}}
	}

	if m.Loader == LoaderForge || m.Loader == LoaderNeoForge {
		return m.checkModsToml(target)
	}

	var issues []Issue
	if want, ok := m.Depends["minecraft"]; ok {
		if !satisfies(want, target.Game) {
			issues = append(issues, Issue{
				Field: "minecraft", Want: want, Have: target.Game, Fatal: true,
				Text: "needs Minecraft " + want + ", this server runs " + target.Game,
			})
		}
	} else {
		issues = append(issues, Issue{
			Field: "minecraft", Have: target.Game,
			Text: "declares no Minecraft version, cannot confirm it fits " + target.Game,
		})
	}

	if target.Loader != "" {
		if want, ok := m.Depends["fabricloader"]; ok && !satisfies(want, target.Loader) {
			issues = append(issues, Issue{
				Field: "fabricloader", Want: want, Have: target.Loader, Fatal: true,
				Text: "needs Fabric loader " + want + ", this server runs " + target.Loader,
			})
		}
	}

	if target.Java > 0 {
		if want, ok := m.Depends["java"]; ok && !satisfies(want, strconv.Itoa(target.Java)) {
			issues = append(issues, Issue{
				Field: "java", Want: want, Have: strconv.Itoa(target.Java), Fatal: true,
				Text: "needs Java " + want + ", this server runs Java " + strconv.Itoa(target.Java),
			})
		}
	}

	if want, ok := m.Breaks["minecraft"]; ok && satisfies(want, target.Game) {
		issues = append(issues, Issue{
			Field: "breaks", Want: want, Have: target.Game, Fatal: true,
			Text: "declares it breaks on Minecraft " + target.Game,
		})
	}
	return issues
}

// Missing returns, per mod id, the dependencies no scanned mod provides.
func Missing(mods []Mod) map[string][]string {
	provided := make(map[string]bool, len(mods))
	for _, mod := range mods {
		if mod.ID != "" {
			provided[mod.ID] = true
		}
		for _, id := range mod.Provides {
			provided[id] = true
		}
		for _, id := range mod.Nested {
			provided[id] = true
		}
	}

	missing := make(map[string][]string)
	for _, mod := range mods {
		for id := range mod.Depends {
			if builtinDependencies[id] || provided[id] {
				continue
			}
			// Fabric API ships one jar with dozens of module ids; reporting
			// each one hides the single thing the player has to install.
			if strings.HasPrefix(id, "fabric-") && !provided["fabric-api"] {
				id = "fabric-api"
			}
			missing[mod.ID] = appendUnique(missing[mod.ID], id)
		}
	}
	for id := range missing {
		sort.Strings(missing[id])
	}
	return missing
}

// appendUnique adds a value once and keeps the list ordered.
func appendUnique(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

// Duplicates returns the mod ids installed more than once.
func Duplicates(mods []Mod) map[string][]string {
	seen := make(map[string][]string)
	for _, mod := range mods {
		if mod.ID == "" {
			continue
		}
		seen[mod.ID] = append(seen[mod.ID], mod.File)
	}
	out := make(map[string][]string)
	for id, files := range seen {
		if len(files) > 1 {
			out[id] = files
		}
	}
	return out
}
