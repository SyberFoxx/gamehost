package minecraft

import (
	"fmt"
	"strconv"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// Loaders a jar can belong to.
const (
	LoaderFabric   = "fabric"
	LoaderForge    = "forge"
	LoaderNeoForge = "neoforge"
)

// modManifests are the files a loader reads, one per loader.
var modManifests = []struct {
	path   string
	loader string
}{
	{"fabric.mod.json", LoaderFabric},
	{"META-INF/neoforge.mods.toml", LoaderNeoForge},
	{"META-INF/mods.toml", LoaderForge},
	// The metadata Forge read before 1.13, still carried by the 1.12.2 mods.
	{"mcmod.info", LoaderForge},
}

// modsToml is the metadata of a Forge or NeoForge mod. Both loaders share the
// shape; Forge marks a dependency with mandatory, NeoForge with type.
type modsToml struct {
	ModLoader     string `toml:"modLoader"`
	LoaderVersion string `toml:"loaderVersion"`
	Mods          []struct {
		ModID       string `toml:"modId"`
		Version     string `toml:"version"`
		DisplayName string `toml:"displayName"`
	} `toml:"mods"`
	Dependencies map[string][]struct {
		ModID        string `toml:"modId"`
		Mandatory    *bool  `toml:"mandatory"`
		Type         string `toml:"type"`
		VersionRange string `toml:"versionRange"`
		Side         string `toml:"side"`
	} `toml:"dependencies"`
	// Provides is the NeoForge field that names extra ids a jar answers for.
	Provides []string `toml:"provides"`
}

// decodeModsToml turns one mods.toml body into a Mod.
func decodeModsToml(body []byte, loader string) (Mod, error) {
	var doc modsToml
	if err := toml.Unmarshal(body, &doc); err != nil {
		return Mod{}, fmt.Errorf("decode mods.toml: %w", err)
	}
	if len(doc.Mods) == 0 || doc.Mods[0].ModID == "" {
		return Mod{}, fmt.Errorf("mods.toml declares no mod")
	}

	first := doc.Mods[0]
	// Neither loader declares a side in the manifest, so the side stays
	// unknown until Modrinth answers; guessing both would send a client-only
	// mod to a server.
	mod := Mod{
		ID:       first.ModID,
		Name:     first.DisplayName,
		Version:  first.Version,
		Loader:   loader,
		Depends:  make(map[string]string),
		Provides: doc.Provides,
	}
	if mod.Name == "" {
		mod.Name = mod.ID
	}

	// Only a required dependency is one the player has to install. Forge says
	// mandatory, NeoForge says type; a missing block means required.
	for _, deps := range doc.Dependencies {
		for _, dep := range deps {
			if dep.ModID == "" {
				continue
			}
			// Absent marker means required; Forge writes mandatory, NeoForge
			// writes type, and a false mandatory must not read as absent.
			required := true
			switch {
			case dep.Type != "":
				required = dep.Type == "required"
			case dep.Mandatory != nil:
				required = *dep.Mandatory
			}
			if !required {
				continue
			}
			mod.Depends[dep.ModID] = dep.VersionRange
		}
	}
	return mod, nil
}

// satisfiesRange matches a Maven version range such as "[1.21,1.21.1)" or
// "[26.3]", and falls back to the Fabric predicate when it sees no brackets.
func satisfiesRange(versionRange, version string) bool {
	versionRange = strings.TrimSpace(versionRange)
	if versionRange == "" || versionRange == "*" {
		return true
	}
	open := versionRange[0]
	if open != '[' && open != '(' {
		return satisfies(versionRange, version)
	}
	closing := versionRange[len(versionRange)-1]
	if closing != ']' && closing != ')' {
		return satisfies(versionRange, version)
	}

	inner := versionRange[1 : len(versionRange)-1]
	low, high, _ := strings.Cut(inner, ",")
	low = strings.TrimSpace(low)
	high = strings.TrimSpace(high)
	have := parseVersion(version)

	if low != "" {
		if compare(have, parseVersion(low)) < 0 {
			return false
		}
		if open == '(' && compare(have, parseVersion(low)) == 0 {
			return false
		}
	}
	if high != "" {
		if compare(have, parseVersion(high)) > 0 {
			return false
		}
		if closing == ')' && compare(have, parseVersion(high)) == 0 {
			return false
		}
	}
	// "[1.20.1]" with no comma is an exact version.
	if high == "" && !strings.Contains(inner, ",") {
		return compare(have, parseVersion(inner)) == 0
	}
	return true
}

// sameFamily reports whether a range and a version stay inside one
// major.minor, which is where a Forge upper bound is usually off by design.
func sameFamily(versionRange, version string) bool {
	have := parseVersion(version)
	if len(have) < 2 {
		return false
	}
	for _, part := range strings.Split(strings.Trim(versionRange, "[]() "), ",") {
		bound := parseVersion(strings.TrimSpace(part))
		if len(bound) >= 2 && bound[0] == have[0] && bound[1] == have[1] {
			return true
		}
	}
	return false
}

// loaderDependency reports the range a mod requires from the loader itself.
func (m Mod) loaderDependency() (string, string, bool) {
	for _, id := range []string{"neoforge", "forge", "fabricloader"} {
		if want, ok := m.Depends[id]; ok {
			return id, want, true
		}
	}
	return "", "", false
}

// checkModsToml compares a Forge or NeoForge mod against a target.
func (m Mod) checkModsToml(target Target) []Issue {
	var issues []Issue
	if want, ok := m.Depends["minecraft"]; ok {
		if !satisfiesRange(want, target.Game) {
			// A Forge range often ends just under the version it targets
			// ("[1.21, 1.21.1)" for a 1.21.1 build), so a mismatch inside the
			// same major.minor is a warning, not a blocker.
			fatal := !sameFamily(want, target.Game)
			issues = append(issues, Issue{
				Field: "minecraft", Want: want, Have: target.Game, Fatal: fatal,
				Text: "declares Minecraft " + want + ", this server runs " + target.Game,
			})
		}
	} else {
		issues = append(issues, Issue{
			Field: "minecraft", Have: target.Game,
			Text: "declares no Minecraft version, cannot confirm it fits " + target.Game,
		})
	}

	if want, ok := m.javaRequirement(); ok && target.Java > 0 {
		if have := strconv.Itoa(target.Java); !satisfiesRange(want, have) {
			issues = append(issues, Issue{
				Field: "java", Want: want, Have: have, Fatal: true,
				Text: "needs Java " + want + ", this server runs Java " + have,
			})
		}
	}

	if id, want, ok := m.loaderDependency(); ok && target.Loader != "" {
		if !satisfiesRange(want, target.Loader) {
			issues = append(issues, Issue{
				Field: id, Want: want, Have: target.Loader, Fatal: true,
				Text: "needs " + id + " " + want + ", this server runs " + target.Loader,
			})
		}
	}
	return issues
}

// String names a loader for a message.
func loaderName(loader string) string {
	switch loader {
	case LoaderForge:
		return "Forge"
	case LoaderNeoForge:
		return "NeoForge"
	case LoaderFabric:
		return "Fabric"
	default:
		return loader
	}
}
