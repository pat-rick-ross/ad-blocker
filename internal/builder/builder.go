package builder

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"ad-blocker/internal/rules"
)

// Target represents a browser build target.
type Target string

const (
	TargetChrome  Target = "chrome"
	TargetFirefox Target = "firefox"
)

// Config controls how extension bundles are built.
type Config struct {
	RootDir  string
	DistDir  string
	Version  string
	ZipPacks bool
}

// BuildResult summarizes a completed browser build.
type BuildResult struct {
	Target       Target
	OutputDir    string
	ArchivePath  string
	GeneralRules int
	YouTubeRules int
}

type rulesetSpec struct {
	ID       string
	FileName string
	Inputs   []string
}

var rulesets = []rulesetSpec{
	{
		ID:       "general_ads",
		FileName: "rules/general.json",
		Inputs:   []string{"lists/general.txt", "lists/custom.txt"},
	},
	{
		ID:       "youtube_ads",
		FileName: "rules/youtube.json",
		Inputs:   []string{"lists/youtube.txt"},
	},
}

// BuildAll builds extension bundles for both Chrome and Firefox.
func BuildAll(cfg Config) ([]BuildResult, error) {
	if cfg.Version == "" {
		cfg.Version = "1.0.0"
	}
	if cfg.DistDir == "" {
		cfg.DistDir = filepath.Join(cfg.RootDir, "dist")
	}

	compiled, counts, err := compileAllRulesets(cfg.RootDir)
	if err != nil {
		return nil, err
	}

	icons, err := generateIcons([]int{16, 32, 48, 128})
	if err != nil {
		return nil, fmt.Errorf("generate icons: %w", err)
	}

	targets := []Target{TargetChrome, TargetFirefox}
	results := make([]BuildResult, 0, len(targets))

	for _, target := range targets {
		res, err := buildTarget(cfg, target, compiled, counts, icons)
		if err != nil {
			return nil, fmt.Errorf("build %s: %w", target, err)
		}
		results = append(results, res)
	}
	return results, nil
}

// ValidateRules compiles all filter lists in memory and checks MV3 constraints.
func ValidateRules(rootDir string) (map[string]int, error) {
	_, counts, err := compileAllRulesets(rootDir)
	return counts, err
}

func compileAllRulesets(rootDir string) (map[string][]byte, map[string]int, error) {
	out := make(map[string][]byte, len(rulesets))
	counts := make(map[string]int, len(rulesets))

	for _, rs := range rulesets {
		var combined strings.Builder
		for _, relPath := range rs.Inputs {
			fullPath := filepath.Join(rootDir, relPath)
			data, err := os.ReadFile(fullPath)
			if err != nil {
				if os.IsNotExist(err) && relPath == "lists/custom.txt" {
					continue
				}
				return nil, nil, fmt.Errorf("read %s: %w", fullPath, err)
			}
			combined.Write(data)
			combined.WriteByte('\n')
		}

		compiled, stats, err := rules.CompileReader(strings.NewReader(combined.String()), rules.CompileOptions{
			StartID:         1,
			DefaultPriority: 1,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("compile %s: %w", rs.ID, err)
		}
		encoded, err := rules.MarshalRules(compiled)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal %s: %w", rs.ID, err)
		}

		out[rs.FileName] = encoded
		counts[rs.ID] = stats.RulesCount
	}

	return out, counts, nil
}

func buildTarget(
	cfg Config,
	target Target,
	compiledRules map[string][]byte,
	counts map[string]int,
	icons map[int][]byte,
) (BuildResult, error) {
	outDir := filepath.Join(cfg.DistDir, string(target))
	if err := os.RemoveAll(outDir); err != nil {
		return BuildResult{}, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return BuildResult{}, err
	}

	extSrc := filepath.Join(cfg.RootDir, "extension")
	if err := copyDir(extSrc, outDir); err != nil {
		return BuildResult{}, fmt.Errorf("copy extension files: %w", err)
	}

	for relPath, data := range compiledRules {
		dest := filepath.Join(outDir, relPath)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return BuildResult{}, err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return BuildResult{}, err
		}
	}

	for size, pngBytes := range icons {
		iconPath := filepath.Join(outDir, "icons", fmt.Sprintf("icon%d.png", size))
		if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
			return BuildResult{}, err
		}
		if err := os.WriteFile(iconPath, pngBytes, 0o644); err != nil {
			return BuildResult{}, err
		}
	}

	manifestBytes, err := buildManifest(target, cfg.Version)
	if err != nil {
		return BuildResult{}, fmt.Errorf("build manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return BuildResult{}, err
	}

	res := BuildResult{
		Target:       target,
		OutputDir:    outDir,
		GeneralRules: counts["general_ads"],
		YouTubeRules: counts["youtube_ads"],
	}

	if cfg.ZipPacks {
		ext := ".zip"
		if target == TargetFirefox {
			ext = ".xpi"
		}
		archivePath := filepath.Join(cfg.DistDir, fmt.Sprintf("shieldflow-%s-%s%s", target, cfg.Version, ext))
		if err := zipDirectory(outDir, archivePath); err != nil {
			return BuildResult{}, fmt.Errorf("create archive: %w", err)
		}
		res.ArchivePath = archivePath
	}

	return res, nil
}

func buildManifest(target Target, version string) ([]byte, error) {
	iconMap := map[string]string{
		"16":  "icons/icon16.png",
		"32":  "icons/icon32.png",
		"48":  "icons/icon48.png",
		"128": "icons/icon128.png",
	}

	permissions := []string{
		"declarativeNetRequest",
		"storage",
		"tabs",
	}
	if target == TargetChrome {
		permissions = append(permissions, "declarativeNetRequestFeedback")
	}

	var background map[string]any
	if target == TargetFirefox {
		background = map[string]any{
			"scripts": []string{"background.js"},
		}
	} else {
		background = map[string]any{
			"service_worker": "background.js",
		}
	}

	manifest := map[string]any{
		"manifest_version": 3,
		"name":             "ShieldFlow Ad Blocker",
		"version":          version,
		"description":      "Lightweight Go-built ad and YouTube video ad blocker for Chrome and Firefox.",
		"icons":            iconMap,
		"permissions":      permissions,
		"host_permissions": []string{"<all_urls>"},
		"background":       background,
		"action": map[string]any{
			"default_title": "ShieldFlow Ad Blocker",
			"default_popup": "popup.html",
			"default_icon":  iconMap,
		},
		"declarative_net_request": map[string]any{
			"rule_resources": []map[string]any{
				{
					"id":      "general_ads",
					"enabled": true,
					"path":    "rules/general.json",
				},
				{
					"id":      "youtube_ads",
					"enabled": true,
					"path":    "rules/youtube.json",
				},
			},
		},
		"content_scripts": []map[string]any{
			{
				"matches":    []string{"*://*.youtube.com/*", "*://youtube.com/*"},
				"js":         []string{"content/yt_main.js"},
				"run_at":     "document_start",
				"world":      "MAIN",
				"all_frames": true,
			},
			{
				"matches":    []string{"*://*.youtube.com/*", "*://youtube.com/*"},
				"js":         []string{"content/yt_content.js"},
				"css":        []string{"content/yt_cosmetic.css"},
				"run_at":     "document_start",
				"all_frames": true,
			},
			{
				"matches":         []string{"http://*/*", "https://*/*"},
				"exclude_matches": []string{"*://*.youtube.com/*", "*://youtube.com/*"},
				"js":              []string{"content/cosmetic_general.js"},
				"css":             []string{"content/cosmetic_general.css"},
				"run_at":          "document_start",
			},
		},
	}

	if target == TargetFirefox {
		manifest["browser_specific_settings"] = map[string]any{
			"gecko": map[string]any{
				"id":                 "shieldflow-adblocker@local.dev",
				"strict_min_version": "128.0",
			},
		}
	}

	return json.MarshalIndent(manifest, "", "  ")
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		targetPath := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(targetPath, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(targetPath, data, 0o644)
	})
}

func zipDirectory(srcDir, archivePath string) error {
	f, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	defer zw.Close()

	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		w, err := zw.Create(rel)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
}

// generateIcons renders clean shield icons in PNG format using Go's image stdlib.
func generateIcons(sizes []int) (map[int][]byte, error) {
	out := make(map[int][]byte, len(sizes))
	for _, size := range sizes {
		img := renderShieldIcon(size)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		out[size] = buf.Bytes()
	}
	return out, nil
}

func renderShieldIcon(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bgShield := color.NRGBA{R: 225, G: 29, B: 72, A: 255}     // Rose-600
	innerShield := color.NRGBA{R: 190, G: 18, B: 60, A: 255} // Rose-700
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}

	s := float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			nx := (float64(x) + 0.5) / s
			ny := (float64(y) + 0.5) / s

			if insideShield(nx, ny, 0.08) {
				c := bgShield
				if nx > 0.5 {
					c = innerShield
				}
				// Draw clean "no/slash" ring inside the shield.
				dx := nx - 0.5
				dy := ny - 0.47
				dist := math.Hypot(dx, dy)
				inRing := dist >= 0.14 && dist <= 0.22
				onSlash := math.Abs(dx+dy) < 0.05 && dist <= 0.21
				if inRing || onSlash {
					c = white
				}
				img.SetNRGBA(x, y, c)
			}
		}
	}
	return img
}

func insideShield(nx, ny, margin float64) bool {
	if ny < margin || ny > 1.0-margin {
		return false
	}
	// Top flat edge down to mid-height, then tapers to a shield point at bottom.
	halfWidth := 0.5 - margin
	if ny > 0.52 {
		t := (ny - 0.52) / (1.0 - margin - 0.52)
		halfWidth *= (1.0 - t*t)
	}
	return math.Abs(nx-0.5) <= halfWidth
}
