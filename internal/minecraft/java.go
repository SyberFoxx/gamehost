package minecraft

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// EnvJava overrides the JVM of every instance when set.
const EnvJava = "GAMEHOST_JAVA"

// jvmRoots are the directories a packaged JDK lives under on Linux.
var jvmRoots = []string{"/usr/lib/jvm", "/usr/java", "/opt/java"}

// JVM returns the java binary of one major version, e.g. 25.
// Order: GAMEHOST_JAVA, a JDK under jvmRoots, the java on PATH.
func JVM(major int) (string, error) {
	return jvm(major, jvmRoots, exec.LookPath, os.Getenv)
}

// jvm resolves the binary with injected roots and lookups, so it is testable.
func jvm(major int, roots []string, look func(string) (string, error), getenv func(string) string) (string, error) {
	if path := getenv(EnvJava); path != "" {
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("%s=%s: %w", EnvJava, path, err)
		}
		return path, nil
	}

	if major > 0 {
		names := []string{
			fmt.Sprintf("java-%d-openjdk", major),
			fmt.Sprintf("jdk-%d", major),
			fmt.Sprintf("java-%d", major),
			fmt.Sprintf("jdk%d", major),
		}
		for _, root := range roots {
			for _, name := range names {
				path := filepath.Join(root, name, "bin", "java")
				if info, err := os.Stat(path); err == nil && !info.IsDir() {
					return path, nil
				}
			}
		}
	}

	path, err := look("java")
	if err != nil {
		if major > 0 {
			return "", fmt.Errorf("java %d not found: install jdk%d-openjdk or set %s", major, major, EnvJava)
		}
		return "", fmt.Errorf("java not found: install a JDK or set %s", EnvJava)
	}
	return path, nil
}

// javaCommand is the launch command of one server jar.
func javaCommand(bin, jar string, heapMB int) []string {
	heap := strconv.Itoa(heapMB) + "M"
	return []string{
		"-Xms" + heap,
		"-Xmx" + heap,
		"-XX:+UseG1GC",
		"-jar", jar,
		"nogui",
	}
}
