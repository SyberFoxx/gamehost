package minecraft

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
)

// modrinthAPI is the public index that knows which side a project supports.
const modrinthAPI = "https://api.modrinth.com/v2"

// lookupBatch is the most hashes the API accepts in one call.
const lookupBatch = 100

// Remote is what Modrinth knows about one jar.
type Remote struct {
	Project    string
	Slug       string
	Title      string
	ClientSide string
	ServerSide string
}

// Modrinth looks jars up by hash, which is the only reliable way to learn the
// side of a mod whose manifest claims both.
type Modrinth struct {
	// Get and Post are optional; nil uses the public API over HTTPS.
	Get  func(ctx context.Context, url string) ([]byte, error)
	Post func(ctx context.Context, url string, body []byte) ([]byte, error)
}

// NewModrinth returns a client for the public API.
func NewModrinth() Modrinth {
	fetch := HTTPFetcher{}
	return Modrinth{Get: fetch.Get, Post: fetch.Post}
}

// Lookup returns the remote data of the jars whose sha512 is known. A hash the
// API does not know is simply absent from the result.
func (m Modrinth) Lookup(ctx context.Context, hashes []string) (map[string]Remote, error) {
	get, post := m.Get, m.Post
	if get == nil || post == nil {
		fetch := HTTPFetcher{}
		get, post = fetch.Get, fetch.Post
	}

	unique := make([]string, 0, len(hashes))
	seen := make(map[string]bool, len(hashes))
	for _, hash := range hashes {
		if hash == "" || seen[hash] {
			continue
		}
		seen[hash] = true
		unique = append(unique, hash)
	}
	sort.Strings(unique)

	projects := make(map[string]string) // hash -> project id
	for start := 0; start < len(unique); start += lookupBatch {
		end := min(start+lookupBatch, len(unique))
		body, err := json.Marshal(map[string]any{
			"hashes":    unique[start:end],
			"algorithm": "sha512",
		})
		if err != nil {
			return nil, err
		}
		answer, err := post(ctx, modrinthAPI+"/version_files", body)
		if err != nil {
			return nil, fmt.Errorf("look up mod hashes: %w", err)
		}

		var found map[string]struct {
			ProjectID string `json:"project_id"`
		}
		if err := json.Unmarshal(answer, &found); err != nil {
			return nil, fmt.Errorf("decode the mod lookup: %w", err)
		}
		for hash, version := range found {
			if version.ProjectID != "" {
				projects[hash] = version.ProjectID
			}
		}
	}

	if len(projects) == 0 {
		return map[string]Remote{}, nil
	}

	ids := make([]string, 0, len(projects))
	for _, id := range projects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	answer, err := get(ctx, modrinthAPI+"/projects?ids="+url.QueryEscape(string(encoded)))
	if err != nil {
		return nil, fmt.Errorf("read the mod projects: %w", err)
	}

	var list []struct {
		ID         string `json:"id"`
		Slug       string `json:"slug"`
		Title      string `json:"title"`
		ClientSide string `json:"client_side"`
		ServerSide string `json:"server_side"`
	}
	if err := json.Unmarshal(answer, &list); err != nil {
		return nil, fmt.Errorf("decode the mod projects: %w", err)
	}

	byID := make(map[string]Remote, len(list))
	for _, project := range list {
		byID[project.ID] = Remote{
			Project:    project.ID,
			Slug:       project.Slug,
			Title:      project.Title,
			ClientSide: project.ClientSide,
			ServerSide: project.ServerSide,
		}
	}

	out := make(map[string]Remote, len(projects))
	for hash, id := range projects {
		if remote, ok := byID[id]; ok {
			out[hash] = remote
		}
	}
	return out, nil
}

// sideOfRemote turns the two API fields into one side.
func sideOfRemote(remote Remote) (string, bool) {
	client := remote.ClientSide != "unsupported"
	server := remote.ServerSide != "unsupported"
	switch {
	case client && server:
		return SideBoth, true
	case client:
		return SideClient, true
	case server:
		return SideServer, true
	default:
		return SideUnknown, false
	}
}
