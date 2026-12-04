package minecraft

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeLook reports a java on PATH when path is set.
func fakeLook(path string) func(string) (string, error) {
	return func(string) (string, error) {
		if path == "" {
			return "", os.ErrNotExist
		}
		return path, nil
	}
}

// envFor returns a getenv that only knows EnvJava.
func envFor(value string) func(string) string {
	return func(key string) string {
		if key == EnvJava {
			return value
		}
		return ""
	}
}

// writeJVM creates an executable java under root/name/bin.
func writeJVM(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name, "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "java")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// covers the packaged JDK being picked by major version
func TestJVMPackaged(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	want := writeJVM(t, root, "java-25-openjdk")

	got, err := jvm(25, []string{root}, fakeLook(""), envFor(""))
	if err != nil {
		t.Fatalf("jvm() error = %v", err)
	}
	if got != want {
		t.Errorf("jvm() = %q, want %q", got, want)
	}
}

// covers an override winning over the packaged JDK
func TestJVMOverride(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeJVM(t, root, "java-25-openjdk")
	custom := writeJVM(t, t.TempDir(), "custom")

	got, err := jvm(25, []string{root}, fakeLook(""), envFor(custom))
	if err != nil {
		t.Fatalf("jvm() error = %v", err)
	}
	if got != custom {
		t.Errorf("jvm() = %q, want the override %q", got, custom)
	}
}

// covers falling back to the java on PATH
func TestJVMPath(t *testing.T) {
	t.Parallel()

	onPath := writeJVM(t, t.TempDir(), "any")
	got, err := jvm(0, nil, fakeLook(onPath), envFor(""))
	if err != nil {
		t.Fatalf("jvm() error = %v", err)
	}
	if got != onPath {
		t.Errorf("jvm() = %q, want %q", got, onPath)
	}
}

// covers the error naming the package to install
func TestJVMMissing(t *testing.T) {
	t.Parallel()

	_, err := jvm(25, []string{t.TempDir()}, fakeLook(""), envFor(""))
	if err == nil {
		t.Fatal("jvm() error = nil, want a missing JDK error")
	}
	if want := "jdk25-openjdk"; !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to mention %q", err, want)
	}
}

// covers the heap reaching the JVM arguments
func TestJavaCommand(t *testing.T) {
	t.Parallel()

	args := javaCommand("/usr/bin/java", "server.jar", 2048)
	joined := ""
	for _, arg := range args {
		joined += arg + " "
	}
	for _, want := range []string{"-Xmx2048M", "-jar server.jar ", "nogui"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args = %q, missing %q", joined, want)
		}
	}
}
