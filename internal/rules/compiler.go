package rules

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// MaxStaticRulesPerRuleset is the conservative MV3 static rule limit per ruleset.
const MaxStaticRulesPerRuleset = 30000

// DNRRule represents a single Manifest V3 declarativeNetRequest rule.
type DNRRule struct {
	ID        int          `json:"id"`
	Priority  int          `json:"priority"`
	Action    DNRAction    `json:"action"`
	Condition DNRCondition `json:"condition"`
}

// DNRAction defines what happens when a rule matches.
type DNRAction struct {
	Type string `json:"type"`
}

// DNRCondition defines URL/domain/resource matching criteria.
type DNRCondition struct {
	URLFilter          string   `json:"urlFilter,omitempty"`
	ResourceTypes      []string `json:"resourceTypes,omitempty"`
	ExcludedInitiators []string `json:"excludedInitiatorDomains,omitempty"`
	InitiatorDomains   []string `json:"initiatorDomains,omitempty"`
	IsURLFilterCase    *bool    `json:"isUrlFilterCaseSensitive,omitempty"`
}

var defaultResourceTypes = []string{
	"script",
	"image",
	"xmlhttprequest",
	"sub_frame",
	"media",
	"ping",
	"other",
	"stylesheet",
	"font",
}

// CompileOptions configures filter-list compilation.
type CompileOptions struct {
	StartID int
	// DefaultPriority is used for standard block rules (allow rules get DefaultPriority+10).
	DefaultPriority int
}

// CompileStats summarizes what was compiled from a filter list.
type CompileStats struct {
	TotalLines int
	RulesCount int
	BlockCount int
	AllowCount int
	Skipped    int
}

// CompileReader parses an EasyList/hosts-style filter list and returns DNR rules.
// Supported syntax:
//   - Comments: lines starting with '!' or '#' (unless '#@#'/'##', which are cosmetic rules skipped here)
//   - Allow rules: starting with "@@" (e.g., "@@||example.com^")
//   - Domain rules: "||domain.com^" or plain domain "ads.example.com"
//   - URL path rules: "||youtube.com/pagead/" or "/api/stats/ads"
//   - Optional domain scope suffix: "$domain=youtube.com|youtu.be"
func CompileReader(r io.Reader, opts CompileOptions) ([]DNRRule, CompileStats, error) {
	if opts.StartID <= 0 {
		opts.StartID = 1
	}
	if opts.DefaultPriority <= 0 {
		opts.DefaultPriority = 1
	}

	var (
		rules  []DNRRule
		stats  CompileStats
		seen   = make(map[string]struct{})
		nextID = opts.StartID
	)

	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		stats.TotalLines++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "#") {
			stats.Skipped++
			continue
		}
		// Skip cosmetic selector rules if present in mixed filter lists.
		if strings.Contains(line, "##") || strings.Contains(line, "#@#") {
			stats.Skipped++
			continue
		}

		rule, key, ok, err := parseLine(line, nextID, opts.DefaultPriority)
		if err != nil {
			return nil, stats, fmt.Errorf("line %d (%q): %w", stats.TotalLines, line, err)
		}
		if !ok {
			stats.Skipped++
			continue
		}
		if _, exists := seen[key]; exists {
			stats.Skipped++
			continue
		}
		seen[key] = struct{}{}

		rules = append(rules, rule)
		nextID++
		stats.RulesCount++
		if rule.Action.Type == "allow" {
			stats.AllowCount++
		} else {
			stats.BlockCount++
		}

		if len(rules) > MaxStaticRulesPerRuleset {
			return nil, stats, fmt.Errorf("ruleset exceeds MV3 limit (%d)", MaxStaticRulesPerRuleset)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, stats, fmt.Errorf("read filter list: %w", err)
	}

	return rules, stats, nil
}

func parseLine(line string, id int, defaultPriority int) (DNRRule, string, bool, error) {
	actionType := "block"
	priority := defaultPriority

	if strings.HasPrefix(line, "@@") {
		actionType = "allow"
		priority = defaultPriority + 10
		line = strings.TrimPrefix(line, "@@")
	}

	pattern := line
	var initiatorDomains []string
	var excludedInitiators []string
	var resourceTypes []string

	if idx := strings.Index(line, "$"); idx != -1 {
		pattern = strings.TrimSpace(line[:idx])
		optStr := strings.TrimSpace(line[idx+1:])
		if optStr != "" {
			for _, rawOpt := range strings.Split(optStr, ",") {
				opt := strings.TrimSpace(rawOpt)
				switch {
				case strings.HasPrefix(opt, "domain="):
					domList := strings.TrimPrefix(opt, "domain=")
					for _, d := range strings.Split(domList, "|") {
						d = strings.TrimSpace(d)
						if d == "" {
							continue
						}
						if strings.HasPrefix(d, "~") {
							excludedInitiators = append(excludedInitiators, strings.TrimPrefix(d, "~"))
						} else {
							initiatorDomains = append(initiatorDomains, d)
						}
					}
				case opt == "script", opt == "image", opt == "xmlhttprequest", opt == "sub_frame", opt == "media", opt == "ping", opt == "stylesheet", opt == "font", opt == "other":
					resourceTypes = append(resourceTypes, opt)
				case opt == "third-party", opt == "3p", opt == "important":
					// Accepted modifiers; no-op for basic DNR compilation.
				default:
					return DNRRule{}, "", false, fmt.Errorf("unsupported filter option %q", opt)
				}
			}
		}
	}

	urlFilter := normalizePattern(pattern)
	if urlFilter == "" {
		return DNRRule{}, "", false, nil
	}
	if !isASCII(urlFilter) {
		return DNRRule{}, "", false, fmt.Errorf("urlFilter must be ASCII for MV3 DNR: %q", urlFilter)
	}

	if len(resourceTypes) == 0 {
		resourceTypes = append([]string(nil), defaultResourceTypes...)
	}

	caseSensitive := false
	cond := DNRCondition{
		URLFilter:          urlFilter,
		ResourceTypes:      resourceTypes,
		InitiatorDomains:   initiatorDomains,
		ExcludedInitiators: excludedInitiators,
		IsURLFilterCase:    &caseSensitive,
	}

	rule := DNRRule{
		ID:        id,
		Priority:  priority,
		Action:    DNRAction{Type: actionType},
		Condition: cond,
	}

	dedupKey := fmt.Sprintf("%s|%s|%s|%s",
		actionType,
		urlFilter,
		strings.Join(initiatorDomains, ","),
		strings.Join(resourceTypes, ","),
	)
	return rule, dedupKey, true, nil
}

func normalizePattern(pattern string) string {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return ""
	}
	// Strip hosts-file prefix like "0.0.0.0 " or "127.0.0.1 " if present.
	for _, prefix := range []string{"0.0.0.0 ", "127.0.0.1 "} {
		if strings.HasPrefix(pattern, prefix) {
			pattern = strings.TrimSpace(strings.TrimPrefix(pattern, prefix))
			break
		}
	}
	// Plain domain (no '/', '*', '^', '|') becomes "||domain^".
	if !strings.ContainsAny(pattern, "/*^|") && strings.Contains(pattern, ".") {
		return "||" + pattern + "^"
	}
	return pattern
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

// MarshalRules serializes DNR rules into formatted JSON suitable for browser loading.
func MarshalRules(rules []DNRRule) ([]byte, error) {
	if rules == nil {
		rules = []DNRRule{}
	}
	return json.MarshalIndent(rules, "", "  ")
}
