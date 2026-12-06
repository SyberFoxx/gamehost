package minecraft

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

// openerFunc adapts a function to the Opener interface.
type openerFunc func(context.Context, string) (io.ReadCloser, error)

func (f openerFunc) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	return f(ctx, url)
}

// modrinthProject is the project record the client reads.
type modrinthProject struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Environment []string `json:"environment"`
	ClientSide  string   `json:"client_side"`
	ServerSide  string   `json:"server_side"`
}

// modrinthFile is one downloadable file of a version.
type modrinthFile struct {
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Hashes   map[string]string `json:"hashes"`
}

// modrinthVersion is one file release and the projects it needs.
type modrinthVersion struct {
	ID            string         `json:"id"`
	ProjectID     string         `json:"project_id"`
	Name          string         `json:"name"`
	VersionNumber string         `json:"version_number"`
	VersionType   string         `json:"version_type"`
	DatePublished time.Time      `json:"date_published"`
	Environment   string         `json:"environment"`
	Loaders       []string       `json:"loaders"`
	GameVersions  []string       `json:"game_versions"`
	Files         []modrinthFile `json:"files"`
	Dependencies  []struct {
		VersionID      string `json:"version_id"`
		ProjectID      string `json:"project_id"`
		FileName       string `json:"file_name"`
		DependencyType string `json:"dependency_type"`
	} `json:"dependencies"`
}

// Search asks Modrinth for projects that run on this server.
func (m Modrinth) Search(ctx context.Context, query string, filter Filter, limit int) ([]Choice, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	facets := [][]string{{"project_type:mod"}}
	if filter.Game != "" {
		facets = append(facets, []string{"versions:" + filter.Game})
	}
	if filter.Loader != "" {
		facets = append(facets, []string{"categories:" + filter.Loader})
	}
	encoded, err := json.Marshal(facets)
	if err != nil {
		return nil, err
	}
	target := fmt.Sprintf("%s/search?query=%s&index=relevance&limit=%d&facets=%s",
		modrinthAPI, url.QueryEscape(query), limit, url.QueryEscape(string(encoded)))

	answer, err := m.get()(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("search Modrinth: %w", err)
	}
	var found struct {
		Hits []struct {
			Slug        string   `json:"slug"`
			Title       string   `json:"title"`
			Downloads   int64    `json:"downloads"`
			Environment []string `json:"environment"`
			ClientSide  string   `json:"client_side"`
			ServerSide  string   `json:"server_side"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(answer, &found); err != nil {
		return nil, fmt.Errorf("decode the Modrinth search: %w", err)
	}

	choices := make([]Choice, 0, len(found.Hits))
	for _, hit := range found.Hits {
		side, ok := sideOfEnvironments(hit.Environment)
		if !ok {
			side, ok = sideOfRemote(Remote{ClientSide: hit.ClientSide, ServerSide: hit.ServerSide})
		}
		if !ok {
			side = SideUnknown
		}
		choices = append(choices, Choice{
			Slug:      hit.Slug,
			Title:     hit.Title,
			Side:      side,
			Downloads: hit.Downloads,
		})
	}
	return choices, nil
}

// Release picks the file this server can install and the projects it needs.
func (m Modrinth) Release(ctx context.Context, ref string, filter Filter) (Release, error) {
	if filter.Game == "" || filter.Loader == "" {
		return Release{}, fmt.Errorf("a mod needs a Minecraft version and a loader")
	}
	project, err := m.project(ctx, ref)
	if err != nil {
		return Release{}, err
	}
	get := m.get()

	versions, err := m.versions(ctx, get, project.ID, filter)
	if err != nil {
		return Release{}, err
	}
	version, err := chooseVersion(versions, filter)
	if err != nil {
		return Release{}, fmt.Errorf("%s: %w", projectName(project), err)
	}

	file, ok := primaryFile(version)
	if !ok {
		return Release{}, fmt.Errorf("%s %s publishes no file: %w", projectName(project), version.VersionNumber, ErrNoRelease)
	}
	side, declared := releaseSide(version, project)
	return Release{
		Project:      project.ID,
		Slug:         project.Slug,
		Name:         projectName(project),
		Version:      version.VersionNumber,
		File:         file.Filename,
		URL:          file.URL,
		SHA512:       file.Hashes["sha512"],
		Side:         side,
		Channel:      version.VersionType,
		Published:    version.DatePublished,
		MissingSide:  !declared,
		Dependencies: dependencies(version),
	}, nil
}

// History lists every build the filter matches, whatever its channel. It asks
// for the project's versions directly, so the outdated check costs one request
// per mod instead of a project lookup plus a version list.
func (m Modrinth) History(ctx context.Context, ref string, filter Filter) ([]ReleaseNote, error) {
	versions, err := m.versions(ctx, m.get(), projectRef(ref), filter)
	if err != nil {
		return nil, err
	}
	notes := make([]ReleaseNote, 0, len(versions))
	for _, version := range versions {
		notes = append(notes, ReleaseNote{
			Version:   version.VersionNumber,
			Channel:   version.VersionType,
			Published: version.DatePublished,
		})
	}
	return notes, nil
}

// project reads one project record.
func (m Modrinth) project(ctx context.Context, ref string) (modrinthProject, error) {
	id := projectRef(ref)
	if id == "" {
		return modrinthProject{}, fmt.Errorf("a mod needs a project")
	}
	body, err := m.get()(ctx, modrinthAPI+"/project/"+url.PathEscape(id))
	if err != nil {
		return modrinthProject{}, fmt.Errorf("read Modrinth project %q: %w", ref, err)
	}
	var project modrinthProject
	if err := json.Unmarshal(body, &project); err != nil {
		return modrinthProject{}, fmt.Errorf("decode the Modrinth project %q: %w", ref, err)
	}
	if project.ID == "" {
		return modrinthProject{}, fmt.Errorf("Modrinth has no project %q: %w", ref, ErrNoRelease)
	}
	return project, nil
}

// ProjectName returns the title of one project, for the optional dependencies
// that are reported by name.
func (m Modrinth) ProjectName(ctx context.Context, id string) (string, error) {
	body, err := m.get()(ctx, modrinthAPI+"/project/"+url.PathEscape(id))
	if err != nil {
		return "", fmt.Errorf("read Modrinth project %q: %w", id, err)
	}
	var project modrinthProject
	if err := json.Unmarshal(body, &project); err != nil {
		return "", fmt.Errorf("decode the Modrinth project %q: %w", id, err)
	}
	return projectName(project), nil
}

// Download writes one release to target after checking its sha512.
func (m Modrinth) Download(ctx context.Context, release Release, target string) error {
	open := m.Open
	if open == nil {
		open = HTTPOpener{}.Open
	}
	return downloadMod(ctx, openerFunc(open), release, target)
}

// versions reads the project releases and keeps only the ones that match the
// server, so a stale or misbehaving index can never install the wrong loader.
func (m Modrinth) versions(ctx context.Context, get func(context.Context, string) ([]byte, error), id string, filter Filter) ([]modrinthVersion, error) {
	loaders, err := json.Marshal([]string{filter.Loader})
	if err != nil {
		return nil, err
	}
	games, err := json.Marshal([]string{filter.Game})
	if err != nil {
		return nil, err
	}
	target := fmt.Sprintf("%s/project/%s/version?loaders=%s&game_versions=%s&include_changelog=false",
		modrinthAPI, url.PathEscape(id), url.QueryEscape(string(loaders)), url.QueryEscape(string(games)))

	body, err := get(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("read the versions of %s: %w", id, err)
	}
	var list []modrinthVersion
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("decode the versions of %s: %w", id, err)
	}

	matching := make([]modrinthVersion, 0, len(list))
	for _, version := range list {
		if len(version.Loaders) > 0 && !hasValue(version.Loaders, filter.Loader) {
			continue
		}
		if len(version.GameVersions) > 0 && !hasValue(version.GameVersions, filter.Game) {
			continue
		}
		matching = append(matching, version)
	}
	return matching, nil
}

// chooseVersion takes the newest release, an exact pin, or refuses a project
// that only ships unstable builds.
func chooseVersion(versions []modrinthVersion, filter Filter) (modrinthVersion, error) {
	if filter.Version != "" {
		for _, version := range versions {
			if version.VersionNumber == filter.Version {
				return version, nil
			}
		}
		return modrinthVersion{}, fmt.Errorf("has no version %q for Minecraft %s on %s: %w",
			filter.Version, filter.Game, filter.Loader, ErrNoRelease)
	}

	var newest, newestAny modrinthVersion
	channels := make(map[string]bool)
	for _, version := range versions {
		channels[version.VersionType] = true
		if newestAny.ID == "" || version.DatePublished.After(newestAny.DatePublished) {
			newestAny = version
		}
		if version.VersionType != "release" {
			continue
		}
		if newest.ID == "" || version.DatePublished.After(newest.DatePublished) {
			newest = version
		}
	}
	if newest.ID != "" {
		return newest, nil
	}
	if filter.Any && newestAny.ID != "" {
		return newestAny, nil
	}
	if len(versions) == 0 {
		return modrinthVersion{}, fmt.Errorf("has no version for Minecraft %s on %s: %w",
			filter.Game, filter.Loader, ErrNoRelease)
	}
	names := make([]string, 0, len(channels))
	for name := range channels {
		names = append(names, name)
	}
	return modrinthVersion{}, fmt.Errorf("publishes only %s builds for Minecraft %s on %s (newest %s); pass --version to pick one: %w",
		strings.Join(names, ", "), filter.Game, filter.Loader, newestAny.VersionNumber, ErrNoRelease)
}

// primaryFile returns the file a launcher installs, falling back to the first.
func primaryFile(version modrinthVersion) (modrinthFile, bool) {
	for _, file := range version.Files {
		if file.Primary && file.URL != "" {
			return file, true
		}
	}
	for _, file := range version.Files {
		if file.URL != "" {
			return file, true
		}
	}
	return modrinthFile{}, false
}

// releaseSide prefers the version's environment, then the project's.
func releaseSide(version modrinthVersion, project modrinthProject) (string, bool) {
	if side, ok := sideOfEnvironment(version.Environment); ok {
		return side, true
	}
	if side, ok := sideOfEnvironments(project.Environment); ok {
		return side, true
	}
	if side, ok := sideOfRemote(Remote{ClientSide: project.ClientSide, ServerSide: project.ServerSide}); ok {
		return side, true
	}
	return SideUnknown, false
}

// dependencies copies the declared projects into the manager's shape.
func dependencies(version modrinthVersion) []Dependency {
	out := make([]Dependency, 0, len(version.Dependencies))
	for _, dep := range version.Dependencies {
		if dep.ProjectID == "" {
			continue
		}
		out = append(out, Dependency{
			ProjectID: dep.ProjectID,
			VersionID: dep.VersionID,
			Kind:      dep.DependencyType,
		})
	}
	return out
}

// projectName is the name a person reads, never empty.
func projectName(project modrinthProject) string {
	if project.Title != "" {
		return project.Title
	}
	if project.Slug != "" {
		return project.Slug
	}
	return project.ID
}

// contains reports whether list holds value.
func hasValue(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
