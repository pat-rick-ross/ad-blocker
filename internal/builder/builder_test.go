package builder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildAll(t *testing.T) {
	tmpRoot := t.TempDir()

	// Create minimal fixture tree matching project layout.
	dirs := []string{
		filepath.Join(tmpRoot, "lists"),
		filepath.Join(tmpRoot, "extension", "content"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	writeFixture(t, filepath.Join(tmpRoot, "lists", "general.txt"), "||doubleclick.net^\n||adnxs.com^\n")
	writeFixture(t, filepath.Join(tmpRoot, "lists", "youtube.txt"), "||youtube.com/pagead/$domain=youtube.com\n")
	writeFixture(t, filepath.Join(tmpRoot, "lists", "custom.txt"), "")
	writeFixture(t, filepath.Join(tmpRoot, "extension", "background.js"), "// bg")
	writeFixture(t, filepath.Join(tmpRoot, "extension", "popup.html"), "<html></html>")
	writeFixture(t, filepath.Join(tmpRoot, "extension", "content", "yt_main.js"), "// yt")

	results, err := BuildAll(Config{
		RootDir:  tmpRoot,
		Version:  "1.2.3",
		ZipPacks: true,
	})
	if err != nil {
		t.Fatalf("BuildAll failed: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 build targets, got %d", len(results))
	}

	for _, res := range results {
		if res.GeneralRules != 2 || res.YouTubeRules != 1 {
			t.Fatalf("unexpected rule counts for %s: %+v", res.Target, res)
		}
		if _, err := os.Stat(res.ArchivePath); err != nil {
			t.Fatalf("missing archive %s: %v", res.ArchivePath, err)
		}
		manifestBytes, err := os.ReadFile(filepath.Join(res.OutputDir, "manifest.json"))
		if err != nil {
			t.Fatalf("missing manifest for %s: %v", res.Target, err)
		}
		var m map[string]any
		if err := json.Unmarshal(manifestBytes, &m); err != nil {
			t.Fatalf("invalid manifest JSON for %s: %v", res.Target, err)
		}
		if res.Target == TargetFirefox {
			if _, ok := m["browser_specific_settings"]; !ok {
				t.Fatalf("firefox manifest missing browser_specific_settings")
			}
		}
	}
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
