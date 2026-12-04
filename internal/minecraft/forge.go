package minecraft

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// forgeMaven is where Forge publishes installers.
const forgeMaven = "https://maven.minecraftforge.net/net/minecraftforge/forge"

// forgePromotions is the small file that names the latest and recommended
// build of every supported game version.
const forgePromotions = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"

// ForgeBuild is one Forge build of one game version.
type ForgeBuild struct {
	Game   string
	Build  string
	Latest string
}

// forgePromos reads the promotion file once.
func (c Catalog) forgePromos(ctx context.Context) (map[string]string, error) {
	body, err := c.fetch.Get(ctx, forgePromotions)
	if err != nil {
		return nil, fmt.Errorf("read the Forge promotions: %w", err)
	}
	var doc struct {
		Promos map[string]string `json:"promos"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode the Forge promotions: %w", err)
	}
	return doc.Promos, nil
}

// ForgeLatest returns the recommended build of one game version, falling back
// to the latest when no build is marked recommended.
func (c Catalog) ForgeLatest(ctx context.Context, game string) (string, error) {
	promos, err := c.forgePromos(ctx)
	if err != nil {
		return "", err
	}
	if build := promos[game+"-recommended"]; build != "" {
		return build, nil
	}
	if build := promos[game+"-latest"]; build != "" {
		return build, nil
	}
	return "", fmt.Errorf("Forge publishes no build for Minecraft %s: %w", game, ErrVersionNotFound)
}

// ForgeGames lists the game versions Forge supports, newest first by the order
// the promotions file happens to keep.
func (c Catalog) ForgeGames(ctx context.Context) ([]string, error) {
	promos, err := c.forgePromos(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(promos))
	var games []string
	for key := range promos {
		game, _, ok := strings.Cut(key, "-")
		if !ok || seen[game] || game == "1.1" {
			continue
		}
		seen[game] = true
		games = append(games, game)
	}
	return games, nil
}

// ForgeInstaller returns the installer of one Forge build. Maven publishes a
// sha1 next to it, which the install verifies.
func (c Catalog) ForgeInstaller(ctx context.Context, game, build string) (Artifact, error) {
	full := game + "-" + build
	base := fmt.Sprintf("%s/%s/forge-%s-installer.jar", forgeMaven, full, full)
	artifact := Artifact{URL: base}
	if body, err := c.fetch.Get(ctx, base+".sha1"); err == nil {
		artifact.SHA1 = strings.ToLower(strings.TrimSpace(string(body)))
	}
	return artifact, nil
}

// forgeArgs returns the relative argument file a Forge launch reads.
func forgeArgs(game, build string) string {
	return fmt.Sprintf("libraries/net/minecraftforge/forge/%s-%s/unix_args.txt", game, build)
}

// loaderArgs returns the argument file of a launcher-based build.
func loaderArgs(build instance.MinecraftSettings) string {
	if build.Publisher == PublisherForge {
		return forgeArgs(build.Version, build.LoaderVersion)
	}
	return neoForgeArgs(build.LoaderVersion)
}

// loaderInstalled reports whether one instance already has its libraries.
func loaderInstalled(dir string, build instance.MinecraftSettings) bool {
	_, err := os.Stat(filepath.Join(dir, loaderArgs(build)))
	return err == nil
}
