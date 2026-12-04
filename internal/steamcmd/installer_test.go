package steamcmd

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// covers the app arguments reaching SteamCMD and the server path lookup
func TestAppInstall(t *testing.T) {
	script := writeScript(t, `for arg in "$@"; do echo "arg:$arg"; done`)
	t.Setenv(EnvPath, script)

	app := App{
		ID:     "123",
		Args:   func(dir string) []string { return []string{"+force_install_dir", dir, "+app_update", "123", "+quit"} },
		Server: func(dir string) string { return dir + "/server" },
	}

	var out bytes.Buffer
	if err := app.Install(context.Background(), instance.Instance{InstallDir: "/games/mc"}, &out); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	got := out.String()
	for _, want := range []string{"arg:+force_install_dir", "arg:/games/mc", "arg:+app_update", "arg:123"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if want := "/games/mc/server"; app.ServerPath("/games/mc") != want {
		t.Errorf("ServerPath() = %q, want %q", app.ServerPath("/games/mc"), want)
	}
}
