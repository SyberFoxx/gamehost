package minecraft

import (
	"archive/zip"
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

// ErrNotAMod reports a jar without a fabric.mod.json at its root.
var ErrNotAMod = errors.New("no fabric.mod.json")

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
}

// maxManifest caps the metadata read from one jar.
const maxManifest = 1 << 20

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

	mainEntrypoints   int
	clientEntrypoints int
	serverEntrypoints int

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
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".jar") {
			continue
		}
		mod, err := ReadMod(filepath.Join(dir, entry.Name()))
		if err != nil {
			mod = Mod{File: entry.Name(), Problem: err.Error()}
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

// ReadMod reads the Fabric metadata of one jar.
func ReadMod(path string) (Mod, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return Mod{}, fmt.Errorf("open jar: %w", err)
	}
	defer func() { _ = reader.Close() }()

	for _, file := range reader.File {
		if file.Name != "fabric.mod.json" {
			continue
		}
		body, err := readEntry(file)
		if err != nil {
			return Mod{}, err
		}
		mod, err := DecodeMod(body)
		if err != nil {
			return Mod{}, err
		}
		mod.File = filepath.Base(path)
		return mod, nil
	}
	return Mod{}, ErrNotAMod
}

// readEntry reads one zip entry with a cap, so a hostile jar cannot fill memory.
func readEntry(file *zip.File) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open fabric.mod.json: %w", err)
	}
	defer func() { _ = rc.Close() }()

	body, err := io.ReadAll(io.LimitReader(rc, maxManifest))
	if err != nil {
		return nil, fmt.Errorf("read fabric.mod.json: %w", err)
	}
	return body, nil
}

// DecodeMod parses one fabric.mod.json body.
func DecodeMod(body []byte) (Mod, error) {
	var doc struct {
		ID          string                     `json:"id"`
		Name        string                     `json:"name"`
		Version     string                     `json:"version"`
		Environment string                     `json:"environment"`
		Depends     map[string]string          `json:"depends"`
		Breaks      map[string]string          `json:"breaks"`
		Conflicts   map[string]string          `json:"conflicts"`
		Entrypoints map[string]json.RawMessage `json:"entrypoints"`
		Provides    []providedID               `json:"provides"`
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
		Environment: doc.Environment,
		Depends:     doc.Depends,
		Breaks:      doc.Breaks,
		Conflicts:   doc.Conflicts,
	}
	if mod.Name == "" {
		mod.Name = mod.ID
	}
	for _, provided := range doc.Provides {
		if provided.ID != "" {
			mod.Provides = append(mod.Provides, provided.ID)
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

// Target is what a mod is checked against.
type Target struct {
	Game   string
	Loader string
	Java   int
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
