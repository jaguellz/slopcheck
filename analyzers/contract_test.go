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
	{name: "repeatedread", flags: map[string]string{
		"reads":    "repeatedread.Repository.List,repeatedread.Repository.Project,actions.Client.Fetch",
		"barriers": "repeatedread.Repository.Save,actions.Begin,sync.Mutex.Lock,sync.Mutex.Unlock",
	}, quiet: true},
	{name: "lockexternalcall", flags: map[string]string{"symbols": "actions.External,actions.Client.Fetch,lockexternalcall.Client.Set"}, quiet: true},
	{name: "txexternalcall", flags: map[string]string{"transactions": "actions.InTransaction", "external": "actions.External"}, quiet: true},
	{name: "domainconstant", flags: map[string]string{"types": "domainconstant.State"}, quiet: true},
	{name: "forbiddenapi", flags: map[string]string{"symbols": "actions.External,actions.Client.Fetch"}, quiet: true},
	{name: "handlercomplexity", flags: map[string]string{"symbols": "handlercomplexity.TooComplex,handlercomplexity.AtLimit", "limit": "2"}, quiet: true},
	{name: "dbcallinloop", flags: map[string]string{"symbols": "actions.Client.Fetch,actions.Load"}, quiet: true},
	{name: "mixedclientaccess", flags: map[string]string{
		"wrappers": "mixedclientaccess.LoadOrder,mixedclientaccess.LoadItem",
		"raw":      "mixedclientaccess.Orders.Fetch,mixedclientaccess.Items.Fetch",
	}, quiet: true},
	{name: "redundantrequestvalidation", flags: map[string]string{
		"handlers":   "redundantrequestvalidation.Handler.HandleMethod,redundantrequestvalidation.HandleFunction,redundantrequestvalidation.HandleTestFile",
		"validators": "redundantrequestvalidation.Request.Validate,redundantrequestvalidation.Validate",
	}, quiet: true},
	{name: "testassertself", flags: map[string]string{"symbols": "actions.Equal"}, quiet: true},
	{name: "testfixtureerror"},
	{name: "testsetupcomplexity", flags: map[string]string{"limit": "2"}},
	{name: "testduplicate"},
	{name: "testlifecycle", flags: map[string]string{"trigger": "actions.Begin", "required": "actions.End"}, quiet: true},
	{name: "testforbiddenapi", flags: map[string]string{"symbols": "actions.External"}, quiet: true},
	{name: "testmanualparallelism"},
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

func TestMixedClientAccessConfig(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		wrappers string
		raw      string
		wantErr  bool
	}{
		{name: "both unset"},
		{name: "wrappers only", wrappers: "fixture.LoadOrder", wantErr: true},
		{name: "raw only", raw: "fixture.Orders.Fetch", wantErr: true},
		{name: "unequal lists", wrappers: "fixture.LoadOrder", raw: "fixture.Orders.Fetch,fixture.Items.Fetch", wantErr: true},
		{name: "empty wrapper", wrappers: "fixture.LoadOrder, ", raw: "fixture.Orders.Fetch,fixture.Items.Fetch", wantErr: true},
		{name: "empty raw", wrappers: "fixture.LoadOrder,fixture.LoadItem", raw: ",fixture.Items.Fetch", wantErr: true},
		{name: "duplicate pair", wrappers: "fixture.LoadOrder,fixture.LoadOrder", raw: "fixture.Orders.Fetch,fixture.Orders.Fetch", wantErr: true},
		{name: "identical symbols after trimming", wrappers: " fixture.LoadOrder", raw: "fixture.LoadOrder ", wantErr: true},
		{name: "shared members of distinct pairs", wrappers: "fixture.LoadOrder,fixture.LoadOrder,fixture.LoadItem", raw: "fixture.Orders.Fetch,fixture.Items.Fetch,fixture.Items.Fetch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			a := byName(t, analyzers.All())["mixedclientaccess"]
			if a == nil {
				t.Fatal("All(): missing analyzer mixedclientaccess")
			}
			for flag, value := range map[string]string{"wrappers": tc.wrappers, "raw": tc.raw} {
				if err := a.Flags.Set(flag, value); err != nil {
					t.Fatalf("mixedclientaccess.Flags.Set(%q, %q): %v", flag, value, err)
				}
			}
			if _, err := a.Run(&analysis.Pass{}); (err != nil) != tc.wantErr {
				t.Errorf("mixedclientaccess.Run() error = %v, want error: %t", err, tc.wantErr)
			}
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
