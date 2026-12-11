package analyzers_test

import (
	"testing"

	"github.com/jaguellz/slopcheck/analyzers"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

type ruleCase struct {
	name  string
	flags map[string]string
	quiet bool
}

var ruleCases = []ruleCase{
	{name: "trivialwrapper"},
	{name: "singleuseinterface"},
	{name: "overengineeredhelper"},
	{name: "structuralduplicate"},
	{name: "redundantcheck"},
	{name: "duplicatevalidation", flags: map[string]string{"symbols": "actions.Validate,actions.ValidateTyped"}, quiet: true},
	{name: "repeatedfetch", flags: map[string]string{"symbols": "actions.Client.Fetch,actions.Load"}, quiet: true},
	{name: "txexternalcall", flags: map[string]string{"transactions": "actions.InTransaction", "external": "actions.External"}, quiet: true},
	{name: "domainconstant", flags: map[string]string{"types": "domainconstant.State"}, quiet: true},
	{name: "forbiddenapi", flags: map[string]string{"symbols": "actions.External,actions.Client.Fetch"}, quiet: true},
	{name: "handlercomplexity", flags: map[string]string{"symbols": "handlercomplexity.TooComplex,handlercomplexity.AtLimit", "limit": "2"}, quiet: true},
	{name: "testassertself", flags: map[string]string{"symbols": "actions.Equal"}, quiet: true},
	{name: "testfixtureerror"},
	{name: "testsetupcomplexity", flags: map[string]string{"limit": "2"}},
	{name: "testduplicate"},
	{name: "testlifecycle", flags: map[string]string{"trigger": "actions.Begin", "required": "actions.End"}, quiet: true},
	{name: "testforbiddenapi", flags: map[string]string{"symbols": "actions.External"}, quiet: true},
}

func TestAnalyzerRegistry(t *testing.T) {
	first := byName(t, analyzers.All())
	second := byName(t, analyzers.All())
	if len(first) != len(ruleCases) {
		t.Errorf("All(): registered %d analyzers, want %d", len(first), len(ruleCases))
	}
	for _, rule := range ruleCases {
		if first[rule.name] == nil || second[rule.name] == nil {
			t.Errorf("All(): analyzer %q not registered", rule.name)
			continue
		}
		if first[rule.name] == second[rule.name] {
			t.Errorf("All(): analyzer %q reused between calls; want fresh instances", rule.name)
		}
	}
	if first["rtclimit"] != nil {
		t.Error("All(): rtclimit must not be registered")
	}
}

func TestAnalyzerDiagnostics(t *testing.T) {
	// No parallel flag mutations: each case owns its analyzer instance.
	for _, rule := range ruleCases {
		t.Run(rule.name, func(t *testing.T) {
			a := byName(t, analyzers.All())[rule.name]
			if a == nil {
				t.Fatalf("All(): missing analyzer %q", rule.name)
			}
			for flag, value := range rule.flags {
				if err := a.Flags.Set(flag, value); err != nil {
					t.Fatalf("%s.Flags.Set(%q, %q): %v", rule.name, flag, value, err)
				}
			}
			results := analysistest.Run(t, analysistest.TestData(), a, rule.name)
			for _, result := range results {
				for _, diagnostic := range result.Diagnostics {
					if len(diagnostic.SuggestedFixes) != 0 {
						t.Errorf("%s diagnostic %q includes an autofix; want diagnostics only", rule.name, diagnostic.Message)
					}
				}
			}
		})
	}
}

func TestConfigOnlyRulesQuiet(t *testing.T) {
	for _, rule := range ruleCases {
		if !rule.quiet {
			continue
		}
		t.Run(rule.name, func(t *testing.T) {
			a := byName(t, analyzers.All())[rule.name]
			if a == nil {
				t.Fatalf("All(): missing analyzer %q", rule.name)
			}
			// The same positive fixture without rule configuration would contain
			// no expected diagnostics, including when a rule has a default limit.
			analysistest.Run(t, analysistest.TestData(), a, "quiet")
		})
	}
}

func byName(t *testing.T, items []*analysis.Analyzer) map[string]*analysis.Analyzer {
	t.Helper()
	result := make(map[string]*analysis.Analyzer, len(items))
	for _, a := range items {
		if a == nil {
			t.Fatal("All(): nil analyzer")
		}
		if result[a.Name] != nil {
			t.Errorf("All(): duplicate analyzer name %q", a.Name)
		}
		result[a.Name] = a
	}
	return result
}
