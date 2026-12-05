package minecraft

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrNoRelease reports a project that publishes nothing this server can run.
var ErrNoRelease = errors.New("no release for this server")

// Dependency kinds Modrinth publishes for a version.
const (
	DepRequired     = "required"
	DepOptional     = "optional"
	DepIncompatible = "incompatible"
	DepEmbedded     = "embedded"
)

// Filter is the Minecraft version and loader a mod has to match. Version pins
// an exact version_number; empty takes the newest release. Any accepts a beta
// or alpha when a pinned or required mod only ships those.
type Filter struct {
	Game    string
	Loader  string
	Version string
	Any     bool
}

// Choice is one search hit.
type Choice struct {
	Slug      string
	Title     string
	Side      string
	Downloads int64
}

// Dependency is one project a release needs.
type Dependency struct {
	ProjectID string
	VersionID string
	Kind      string
}

// Release is one installable file and the projects it needs.
type Release struct {
	Project string
	Slug    string
	Name    string
	Version string
	File    string
	URL     string
	SHA512  string
	Side    string
	// Channel is release, beta or alpha; Published is when it went out.
	Channel   string
	Published time.Time
	// MissingSide says the index declared no side for this project.
	MissingSide  bool
	Dependencies []Dependency
}

// ReleaseNote is one published build, without the files, which is what the
// outdated check needs to compare the installed version with the published one.
type ReleaseNote struct {
	Version   string
	Channel   string
	Published time.Time
}

// ReleaseHistory lists every published build the server can run.
type ReleaseHistory interface {
	History(ctx context.Context, ref string, filter Filter) ([]ReleaseNote, error)
}

// ProjectNamer resolves a project id to the name a person reads, which is what
// an optional dependency shows instead of an opaque base62 id.
type ProjectNamer interface {
	ProjectName(ctx context.Context, id string) (string, error)
}

// Source is the mod index the manager reads. Modrinth implements it; a
// CurseForge provider can join later without the manager changing.
type Source interface {
	Search(ctx context.Context, query string, filter Filter, limit int) ([]Choice, error)
	Release(ctx context.Context, ref string, filter Filter) (Release, error)
	Download(ctx context.Context, release Release, target string) error
}

// sameVersion compares two build numbers the way the jars spell them: a
// manifest often drops the loader suffix the index adds (9.2.14 against
// 9.2.14+fabric) and the case of a suffix is not stable.
func sameVersion(left, right string) bool {
	return strings.EqualFold(buildless(left), buildless(right))
}

// buildless drops the +metadata suffix a version may carry.
func buildless(version string) string {
	base, _, _ := strings.Cut(version, "+")
	return strings.TrimSpace(base)
}

// projectRef turns a slug, an id or a Modrinth URL into the id the API takes.
func projectRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if !strings.Contains(ref, "://") {
		return ref
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for index, part := range parts {
		if (part == "mod" || part == "project") && index+1 < len(parts) {
			return parts[index+1]
		}
	}
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return ref
}

// sideOfEnvironments combines the modern environment list into one side. The
// project and search records carry a list; a version carries one string.
func sideOfEnvironments(environments []string) (string, bool) {
	side := ""
	for _, environment := range environments {
		found, ok := sideOfEnvironment(environment)
		if !ok {
			continue
		}
		switch {
		case side == "":
			side = found
		case side == found:
		default:
			side = SideBoth
		}
	}
	if side == "" {
		return SideUnknown, false
	}
	return side, true
}

// sideOfEnvironment turns the modern environment field into one side.
func sideOfEnvironment(environment string) (string, bool) {
	switch environment {
	case "client_and_server", "client_or_server", "client_or_server_prefers_both":
		return SideBoth, true
	case "server_only", "server_only_client_optional", "dedicated_server_only":
		return SideServer, true
	case "client_only", "client_only_server_optional", "singleplayer_only":
		return SideClient, true
	default:
		return SideUnknown, false
	}
}

// downloadMod streams one file, checks the sha512 Modrinth published and only
// then renames it over the target, so a broken download never replaces a mod.
func downloadMod(ctx context.Context, opener Opener, release Release, target string) error {
	if release.SHA512 == "" {
		return fmt.Errorf("%w: Modrinth published no sha512 for %s", ErrHash, release.File)
	}
	body, err := opener.Open(ctx, release.URL)
	if err != nil {
		return fmt.Errorf("download %s: %w", release.File, err)
	}
	defer func() { _ = body.Close() }()

	tmp, err := os.CreateTemp(filepath.Dir(target), ".mod-*")
	if err != nil {
		return fmt.Errorf("create temporary mod: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }() // no-op after a successful rename

	hash := sha512.New()
	if _, err := io.Copy(io.MultiWriter(tmp, hash), body); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("download %s: %w", release.File, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary mod: %w", err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, release.SHA512) {
		return fmt.Errorf("%w: sha512 %s, want %s", ErrHash, got, release.SHA512)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return fmt.Errorf("chmod temporary mod: %w", err)
	}
	if err := os.Rename(name, target); err != nil {
		return fmt.Errorf("install %s: %w", target, err)
	}
	return nil
}
