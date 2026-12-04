package minecraft

import (
	"encoding/json"
	"fmt"
	"strings"
)

// mcmodInfo is the metadata Forge read before 1.13. The mods of that era are
// still played, so the scan reads it after the modern manifests.
type mcmodInfo struct {
	ModID        string   `json:"modid"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	MCVersion    string   `json:"mcversion"`
	RequiredMods []string `json:"requiredMods"`
}

// decodeMcmodInfo turns one mcmod.info body into a Mod. The file holds either
// an array of mods or an object with a modList, and the first mod is the one
// the jar provides.
func decodeMcmodInfo(body []byte) (Mod, error) {
	var entries []mcmodInfo
	if err := json.Unmarshal(body, &entries); err != nil {
		var doc struct {
			ModList []mcmodInfo `json:"modList"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			return Mod{}, fmt.Errorf("decode mcmod.info: %w", err)
		}
		entries = doc.ModList
	}
	if len(entries) == 0 || entries[0].ModID == "" {
		return Mod{}, fmt.Errorf("mcmod.info declares no mod")
	}

	first := entries[0]
	mod := Mod{
		ID:      first.ModID,
		Name:    first.Name,
		Version: first.Version,
		Loader:  LoaderForge,
		Depends: make(map[string]string),
	}
	if mod.Name == "" {
		mod.Name = mod.ID
	}
	if first.MCVersion != "" {
		mod.Depends["minecraft"] = first.MCVersion
	}
	// Each requirement is an id, or an id and a range joined by @.
	for _, required := range first.RequiredMods {
		id, want, _ := strings.Cut(required, "@")
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		mod.Depends[id] = strings.TrimSpace(want)
	}
	return mod, nil
}

// javaRequirement is the Java major a Forge or NeoForge mod asks for, if any.
// Those loaders do not always enforce it, so the scan reports it as a blocker
// only when the target names its Java.
func (m Mod) javaRequirement() (string, bool) {
	want, ok := m.Depends["java"]
	if !ok || want == "" {
		return "", false
	}
	return want, true
}
