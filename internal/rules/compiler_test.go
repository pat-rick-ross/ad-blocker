package rules

import (
	"strings"
	"testing"
)

func TestCompileReader(t *testing.T) {
	input := `
! Comment line
# Hash comment
||doubleclick.net^
||doubleclick.net^
0.0.0.0 ad.example.org
adservice.example.com
@@||trusted.example.com^
||youtube.com/pagead/$domain=youtube.com|~music.youtube.com,script,xmlhttprequest
example.com##.ad-banner
`

	got, stats, err := CompileReader(strings.NewReader(input), CompileOptions{
		StartID:         1,
		DefaultPriority: 1,
	})
	if err != nil {
		t.Fatalf("CompileReader failed: %v", err)
	}

	if stats.RulesCount != 5 {
		t.Fatalf("expected 5 rules (deduplicated), got %d (stats=%+v)", stats.RulesCount, stats)
	}
	if stats.BlockCount != 4 || stats.AllowCount != 1 {
		t.Fatalf("unexpected block/allow counts: %+v", stats)
	}

	if got[0].ID != 1 || got[0].Condition.URLFilter != "||doubleclick.net^" {
		t.Fatalf("unexpected rule[0]: %+v", got[0])
	}
	if got[1].Condition.URLFilter != "||ad.example.org^" {
		t.Fatalf("unexpected hosts-style rule[1]: %+v", got[1])
	}
	if got[2].Condition.URLFilter != "||adservice.example.com^" {
		t.Fatalf("unexpected plain-domain rule[2]: %+v", got[2])
	}
	if got[3].Action.Type != "allow" || got[3].Priority != 11 {
		t.Fatalf("unexpected allow rule[3]: %+v", got[3])
	}

	ytRule := got[4]
	if ytRule.Condition.URLFilter != "||youtube.com/pagead/" {
		t.Fatalf("unexpected yt urlFilter: %q", ytRule.Condition.URLFilter)
	}
	if len(ytRule.Condition.InitiatorDomains) != 1 || ytRule.Condition.InitiatorDomains[0] != "youtube.com" {
		t.Fatalf("unexpected initiatorDomains: %v", ytRule.Condition.InitiatorDomains)
	}
	if len(ytRule.Condition.ExcludedInitiators) != 1 || ytRule.Condition.ExcludedInitiators[0] != "music.youtube.com" {
		t.Fatalf("unexpected excludedInitiatorDomains: %v", ytRule.Condition.ExcludedInitiators)
	}
	if len(ytRule.Condition.ResourceTypes) != 2 {
		t.Fatalf("expected 2 resourceTypes, got %v", ytRule.Condition.ResourceTypes)
	}
}

func TestCompileReaderInvalidOption(t *testing.T) {
	_, _, err := CompileReader(strings.NewReader("||example.com^$unknownopt"), CompileOptions{})
	if err == nil {
		t.Fatal("expected error for unsupported option, got nil")
	}
}
