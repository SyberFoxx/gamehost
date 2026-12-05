package minecraft

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// route is one canned API answer, keyed by a URL prefix.
type route struct {
	prefix string
	body   string
}

// fakeGet answers the routes in order and fails on anything else.
func fakeGet(t *testing.T, routes []route) func(context.Context, string) ([]byte, error) {
	t.Helper()

	return func(_ context.Context, target string) ([]byte, error) {
		for _, item := range routes {
			if strings.HasPrefix(target, item.prefix) {
				return []byte(item.body), nil
			}
		}
		t.Errorf("unexpected request %s", target)
		return nil, fmt.Errorf("unexpected request %s", target)
	}
}

// bodyOpener serves one body per URL, in memory.
type bodyOpener map[string]string

func (o bodyOpener) Open(_ context.Context, target string) (io.ReadCloser, error) {
	body, ok := o[target]
	if !ok {
		return nil, fmt.Errorf("no body for %s", target)
	}
	return io.NopCloser(strings.NewReader(body)), nil
}

// covers a search filtered by the server's game and loader
func TestModrinthSearch(t *testing.T) {
	t.Parallel()

	var asked string
	get := func(_ context.Context, target string) ([]byte, error) {
		asked = target
		return []byte(`{"hits":[
			{"project_id":"P1","slug":"jei","title":"Just Enough Items","downloads":10,"environment":["client_and_server"]},
			{"project_id":"P2","slug":"sodium","title":"Sodium","downloads":9,"client_side":"required","server_side":"unsupported"},
			{"project_id":"P3","slug":"mystery","title":"Mystery","downloads":8}
		]}`), nil
	}

	choices, err := Modrinth{Get: get}.Search(context.Background(), "jei", Filter{Game: "1.20.1", Loader: LoaderForge}, 7)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(choices) != 3 {
		t.Fatalf("choices = %+v", choices)
	}
	if choices[0].Slug != "jei" || choices[0].Side != SideBoth {
		t.Errorf("first choice = %+v", choices[0])
	}
	if choices[1].Side != SideClient {
		t.Errorf("sodium side = %q, want client", choices[1].Side)
	}
	if choices[2].Side != SideUnknown {
		t.Errorf("mystery side = %q, want unknown", choices[2].Side)
	}

	decoded, err := url.QueryUnescape(asked)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"project_type:mod", "versions:1.20.1", "categories:forge", "limit=7"} {
		if !strings.Contains(decoded, want) {
			t.Errorf("request %q lacks %q", decoded, want)
		}
	}
}

const jeiProject = `{"id":"P1","slug":"jei","title":"Just Enough Items","environment":["client_and_server"]}`

const jeiVersions = `[
	{"id":"V1","project_id":"P1","name":"JEI 1.0","version_number":"1.0.0","version_type":"release","date_published":"2024-01-01T00:00:00Z","environment":"client_and_server","loaders":["forge"],"game_versions":["1.20.1"],
	 "files":[{"url":"https://cdn.example/jei-1.0.0.jar","filename":"jei-1.0.0.jar","primary":true,"size":10,"hashes":{"sha512":"aa"}}],
	 "dependencies":[{"version_id":null,"project_id":"P2","file_name":null,"dependency_type":"required"},{"version_id":null,"project_id":"P3","file_name":null,"dependency_type":"optional"}]},
	{"id":"V2","project_id":"P1","name":"JEI 2.0 beta","version_number":"2.0.0","version_type":"beta","date_published":"2025-01-01T00:00:00Z","environment":"client_and_server","loaders":["forge"],"game_versions":["1.20.1"],
	 "files":[{"url":"https://cdn.example/jei-2.0.0.jar","filename":"jei-2.0.0.jar","primary":true,"size":10,"hashes":{"sha512":"bb"}}],
	 "dependencies":[]}
]`

// covers picking the newest release over a newer beta, with its dependencies
func TestModrinthRelease(t *testing.T) {
	t.Parallel()

	var asked string
	get := func(_ context.Context, target string) ([]byte, error) {
		switch {
		case strings.Contains(target, "/project/P1/version"):
			asked = target
			return []byte(jeiVersions), nil
		case strings.HasSuffix(target, "/project/jei"):
			return []byte(jeiProject), nil
		default:
			t.Errorf("unexpected request %s", target)
			return nil, fmt.Errorf("unexpected request %s", target)
		}
	}

	release, err := Modrinth{Get: get}.Release(context.Background(), "jei", Filter{Game: "1.20.1", Loader: LoaderForge})
	if err != nil {
		t.Fatalf("Release() error = %v", err)
	}
	if release.Version != "1.0.0" || release.File != "jei-1.0.0.jar" || release.URL != "https://cdn.example/jei-1.0.0.jar" {
		t.Errorf("release = %+v", release)
	}
	if release.Name != "Just Enough Items" || release.Slug != "jei" || release.Side != SideBoth {
		t.Errorf("release = %+v", release)
	}
	if len(release.Dependencies) != 2 || release.Dependencies[0].Kind != DepRequired || release.Dependencies[0].ProjectID != "P2" {
		t.Errorf("dependencies = %+v", release.Dependencies)
	}

	decoded, _ := url.QueryUnescape(asked)
	for _, want := range []string{`loaders=["forge"]`, `game_versions=["1.20.1"]`, "include_changelog=false"} {
		if !strings.Contains(decoded, want) {
			t.Errorf("request %q lacks %q", decoded, want)
		}
	}
}

// covers a project that only publishes a beta
func TestModrinthReleaseRefusesBetaOnly(t *testing.T) {
	t.Parallel()

	betaOnly := `[{"id":"V2","project_id":"P1","name":"JEI 2.0 beta","version_number":"2.0.0","version_type":"beta","date_published":"2025-01-01T00:00:00Z","environment":"client_and_server","loaders":["forge"],"game_versions":["1.20.1"],"files":[{"url":"https://cdn.example/jei-2.0.0.jar","filename":"jei-2.0.0.jar","primary":true,"size":10,"hashes":{"sha512":"bb"}}],"dependencies":[]}]`
	get := fakeGet(t, []route{
		{modrinthAPI + "/project/P1/version", betaOnly},
		{modrinthAPI + "/project/jei", jeiProject},
	})

	_, err := Modrinth{Get: get}.Release(context.Background(), "jei", Filter{Game: "1.20.1", Loader: LoaderForge})
	if err == nil {
		t.Fatal("Release() chose a beta")
	}
	if !strings.Contains(err.Error(), "beta") {
		t.Errorf("error %q does not name the channel", err)
	}
	if !strings.Contains(err.Error(), "2.0.0") {
		t.Errorf("error %q does not name the build", err)
	}
}

// covers pinning an exact version
func TestModrinthReleasePinned(t *testing.T) {
	t.Parallel()

	get := fakeGet(t, []route{
		{modrinthAPI + "/project/P1/version", jeiVersions},
		{modrinthAPI + "/project/jei", jeiProject},
	})

	release, err := Modrinth{Get: get}.Release(context.Background(), "jei",
		Filter{Game: "1.20.1", Loader: LoaderForge, Version: "2.0.0"})
	if err != nil {
		t.Fatalf("Release() error = %v", err)
	}
	if release.Version != "2.0.0" {
		t.Errorf("version = %q", release.Version)
	}
}

// covers reading a slug out of a project URL
func TestProjectRef(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"jei":                          "jei",
		"https://modrinth.com/mod/jei": "jei",
		"https://modrinth.com/mod/jei/version/1.0": "jei",
		"https://modrinth.com/project/P1":          "P1",
		"  fabric-api  ":                           "fabric-api",
	}
	for in, want := range cases {
		if got := projectRef(in); got != want {
			t.Errorf("projectRef(%q) = %q, want %q", in, got, want)
		}
	}
}

// covers the verified download and the untouched target on a mismatch
func TestModrinthDownload(t *testing.T) {
	t.Parallel()

	body := "jar-bytes"
	sum := sha512.Sum512([]byte(body))
	release := Release{URL: "https://cdn.example/jei.jar", SHA512: hex.EncodeToString(sum[:])}

	dir := t.TempDir()
	target := filepath.Join(dir, "jei.jar")
	if err := (Modrinth{Open: bodyOpener{release.URL: body}.Open}).Download(context.Background(), release, target); err != nil {
		t.Fatalf("Download() error = %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != body {
		t.Fatalf("target = %q, %v", got, err)
	}

	bad := Release{URL: release.URL, SHA512: "00"}
	target = filepath.Join(dir, "old.jar")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = (Modrinth{Open: bodyOpener{release.URL: body}.Open}).Download(context.Background(), bad, target)
	if err == nil {
		t.Fatal("Download() accepted a wrong hash")
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Errorf("the old jar was touched: %q", got)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".mod-*"))
	if len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

// covers a release without the checksum the API normally publishes
func TestModrinthDownloadNeedsHash(t *testing.T) {
	t.Parallel()

	err := (Modrinth{}).Download(context.Background(), Release{URL: "https://cdn.example/jei.jar"}, filepath.Join(t.TempDir(), "jei.jar"))
	if err == nil || !strings.Contains(err.Error(), "sha512") {
		t.Errorf("Download() error = %v, want a sha512 refusal", err)
	}
}
