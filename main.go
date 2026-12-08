package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ad-blocker/internal/builder"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	rootDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error resolving working directory: %v\n", err)
		os.Exit(1)
	}

	cmd := os.Args[1]
	switch cmd {
	case "build":
		fs := flag.NewFlagSet("build", flag.ExitOnError)
		zipPacks := fs.Bool("zip", false, "also create .zip (Chrome) and .xpi (Firefox) packages")
		version := fs.String("version", "1.0.0", "extension manifest version")
		_ = fs.Parse(os.Args[2:])

		results, err := builder.BuildAll(builder.Config{
			RootDir:  rootDir,
			Version:  *version,
			ZipPacks: *zipPacks,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "build failed: %v\n", err)
			os.Exit(1)
		}
		for _, r := range results {
			fmt.Printf("Built %-7s -> %s (general=%d rules, youtube=%d rules)\n",
				r.Target, r.OutputDir, r.GeneralRules, r.YouTubeRules)
			if r.ArchivePath != "" {
				fmt.Printf("  Archive: %s\n", r.ArchivePath)
			}
		}

	case "validate":
		counts, err := builder.ValidateRules(rootDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "validation failed: %v\n", err)
			os.Exit(1)
		}
		for id, count := range counts {
			fmt.Printf("OK %-12s %d rules\n", id, count)
		}

	case "add-rule":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: go run . add-rule <pattern>")
			os.Exit(1)
		}
		pattern := strings.TrimSpace(strings.Join(os.Args[2:], " "))
		if pattern == "" {
			fmt.Fprintln(os.Stderr, "rule pattern cannot be empty")
			os.Exit(1)
		}
		customPath := filepath.Join(rootDir, "lists", "custom.txt")
		f, err := os.OpenFile(customPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open %s: %v\n", customPath, err)
			os.Exit(1)
		}
		_, writeErr := fmt.Fprintln(f, pattern)
		closeErr := f.Close()
		if writeErr != nil {
			fmt.Fprintf(os.Stderr, "write rule: %v\n", writeErr)
			os.Exit(1)
		}
		if closeErr != nil {
			fmt.Fprintf(os.Stderr, "close file: %v\n", closeErr)
			os.Exit(1)
		}
		if _, err := builder.ValidateRules(rootDir); err != nil {
			fmt.Fprintf(os.Stderr, "added rule failed validation: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Added custom rule %q to %s. Run 'go run . build' to update dist/.\n", pattern, customPath)

	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`ShieldFlow Ad Blocker Go CLI

Usage:
  go run . build [-zip] [-version 1.0.0]   Compile filter lists and build Chrome & Firefox bundles
  go run . validate                        Validate all filter lists against MV3 rules
  go run . add-rule <pattern>              Append a custom filter rule to lists/custom.txt`)
}
