package depaudit

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// online reports whether live lookups (latest-version + OSV.dev) are enabled.
// Off by default so local `go test ./...` stays deterministic and offline; CI
// sets DEPAUDIT_ONLINE=1 so the gate is cross-checked against the live OSV.dev
// database.
func online() bool { return os.Getenv("DEPAUDIT_ONLINE") == "1" }

// loadFindings is the shared setup: locate the repo root, parse every manifest,
// load the registry, and evaluate under opts.
func loadFindings(t *testing.T, opts Options) []Finding {
	t.Helper()
	root, err := RepoRoot()
	if err != nil {
		t.Fatalf("locate repo root: %v", err)
	}
	deps, err := CollectDependencies(root)
	if err != nil {
		t.Fatalf("collect dependencies: %v", err)
	}
	if len(deps) == 0 {
		t.Fatal("no dependencies found — manifest parsing is broken")
	}
	reg, err := LoadRegistry()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	return EvaluateWithOptions(deps, reg, opts)
}

// TestDependencyAudit_Gate is the blocking check. It fails the build only when a
// dependency is on a version with a known security vulnerability or performance
// regression that an available upgrade would resolve. Safe-but-behind passes.
// When DEPAUDIT_ONLINE=1 (CI) the security dimension is verified live against
// OSV.dev; offline it falls back to the curated registry.
func TestDependencyAudit_Gate(t *testing.T) {
	findings := loadFindings(t, Options{CheckOSV: online()})

	unsafe := 0
	for _, f := range findings {
		if f.Safe {
			continue
		}
		unsafe++
		ref := ""
		if f.Reference != "" {
			ref = " (" + f.Reference + ")"
		}
		t.Errorf("UNSAFE %s dependency %q @ %s: %s%s",
			f.Ecosystem, f.Name, f.Current, f.Reason, ref)
	}
	t.Log(totals(findings))
	if unsafe > 0 {
		t.Errorf("%d dependency(ies) need a change; see advisories.md to confirm or update the registry", unsafe)
	}
}

// TestDependencyAudit_Report prints the full audit table (name, current,
// latest, verdict, reason) for every dependency. Informational: it always
// passes. Run with -v; set DEPAUDIT_ONLINE=1 to populate the "latest" column.
func TestDependencyAudit_Report(t *testing.T) {
	on := online()
	t.Log(renderReport(loadFindings(t, Options{FetchLatest: on, CheckOSV: on}), on))
}

// The verdicts a report can give. Only verified means that a vulnerability
// database was asked about the exact version and knows nothing against it.
const (
	verdictVerified  = "verified"  // exact version, checked against OSV.dev
	verdictRegistry  = "registry"  // checked against the curated registry only
	verdictUnchecked = "unchecked" // the version or part of the range could not be read
	verdictNoFix     = "no fix"    // known issue without a fixed release; does not gate
	verdictUnsafe    = "UNSAFE"    // fails the gate
)

var verdicts = []string{verdictVerified, verdictRegistry, verdictUnchecked, verdictNoFix, verdictUnsafe}

func verdict(f Finding) string {
	_, readable := parseVersion(f.Current)
	if f.Constraint {
		readable = len(parseConstraint(f.Current).unparsed) == 0
	}
	switch {
	case !f.Safe:
		return verdictUnsafe
	case f.note != "":
		return verdictNoFix
	case !readable:
		return verdictUnchecked
	case f.OSVChecked:
		return verdictVerified
	default:
		return verdictRegistry
	}
}

// totals counts the verdicts, so a summary line cannot disagree with the rows.
func totals(findings []Finding) string {
	n := map[string]int{}
	for _, f := range findings {
		n[verdict(f)]++
	}
	parts := make([]string, len(verdicts))
	for i, v := range verdicts {
		parts[i] = fmt.Sprintf("%d %s", n[v], v)
	}
	return fmt.Sprintf("%d dependencies: %s", len(findings), strings.Join(parts, ", "))
}

func renderReport(findings []Finding, on bool) string {
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Ecosystem != findings[j].Ecosystem {
			return findings[i].Ecosystem < findings[j].Ecosystem
		}
		return findings[i].Name < findings[j].Name
	})

	var b strings.Builder
	b.WriteString("\nVanzik dependency audit\n")
	if !on {
		b.WriteString("(offline — set DEPAUDIT_ONLINE=1 for latest-version + live OSV.dev security checks)\n")
	}
	fmt.Fprintf(&b, "%-6s %-32s %-24s %-14s %-9s %s\n", "ECO", "NAME", "CURRENT", "LATEST", "VERDICT", "REASON")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 124))
	for _, f := range findings {
		latest := f.Latest
		if latest == "" {
			latest = "-"
		}
		fmt.Fprintf(&b, "%-6s %-32s %-24s %-14s %-9s %s\n",
			f.Ecosystem, truncate(f.Name, 32), truncate(f.Current, 24), truncate(latest, 14), verdict(f), f.Reason)
	}
	fmt.Fprintf(&b, "%s\n%s\n", strings.Repeat("-", 124), totals(findings))
	b.WriteString("verified: exact version checked live against OSV.dev. registry: curated registry only " +
		"(Python ranges, Go pseudo-versions, or no answer from OSV.dev). performance: registry only for all (no DB exists).\n")
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

// ---- unit tests: prove the matcher fires on real fail conditions ------------

func TestExactAffected(t *testing.T) {
	adv := &Advisory{
		Ecosystem: "go", Package: "example.com/x", Kind: KindSecurity,
		Affected: []VersionRange{{Introduced: "1.0.0", Fixed: "1.2.7"}},
	}
	cases := []struct {
		ver     string
		wantHit bool
		wantFix string
		desc    string
	}{
		{"v1.0.0", true, "1.2.7", "at introduced ⇒ affected"},
		{"v1.2.6", true, "1.2.7", "below fix ⇒ affected"},
		{"v1.2.7", false, "", "at fix ⇒ safe"},
		{"v2.0.0", false, "", "above fix ⇒ safe"},
		{"v0.9.0", false, "", "below introduced ⇒ safe"},
	}
	for _, c := range cases {
		hit, fix := exactAffected(c.ver, adv)
		if hit != c.wantHit || fix != c.wantFix {
			t.Errorf("%s: exactAffected(%q) = (%v,%q), want (%v,%q)",
				c.desc, c.ver, hit, fix, c.wantHit, c.wantFix)
		}
	}
}

func TestExactAffected_NoFixDoesNotGate(t *testing.T) {
	adv := &Advisory{
		Ecosystem: "go", Package: "example.com/x", Kind: KindSecurity,
		Affected: []VersionRange{{Introduced: "0", Fixed: ""}},
	}
	hit, fix := exactAffected("v1.5.0", adv)
	if !hit || fix != "" {
		t.Fatalf("want affected-but-no-fix (true,\"\"), got (%v,%q)", hit, fix)
	}
	// Through Evaluate, a no-fix advisory must NOT mark the dependency unsafe.
	reg := &Registry{Advisories: []Advisory{*adv}}
	dep := Dependency{Ecosystem: "go", Name: "example.com/x", Current: "v1.5.0"}
	got := Evaluate([]Dependency{dep}, reg, false)
	if !got[0].Safe {
		t.Errorf("no-fix advisory must not fail the gate; reason=%q", got[0].Reason)
	}
}

func TestConstraintAffected(t *testing.T) {
	adv := func(fixed string) *Advisory {
		return &Advisory{
			Ecosystem: "python", Package: "demo", Kind: KindSecurity,
			Affected: []VersionRange{{Introduced: "0", Fixed: fixed}},
		}
	}
	cases := []struct {
		spec    string
		fixed   string
		wantHit bool
		desc    string
	}{
		{">=1.0,<2.0", "2.1.0", true, "ceiling locks below the fix ⇒ unsafe"},
		{">=1.0,<2.0", "1.5.0", false, "fix reachable within range ⇒ safe"},
		{">=1.0", "1.5.0", false, "open ceiling can reach the fix ⇒ safe"},
		{">=3.0,<4.0", "2.1.0", false, "range entirely above affected ⇒ safe"},
	}
	for _, c := range cases {
		hit, _ := constraintAffected(c.spec, adv(c.fixed))
		if hit != c.wantHit {
			t.Errorf("%s: constraintAffected(%q, fixed=%s) = %v, want %v",
				c.desc, c.spec, c.fixed, hit, c.wantHit)
		}
	}
}

// TestConstraintExclusions covers != clauses with the SDK's actual MCP
// requirement: 2.0 and 2.1 are holes in the range, not part of it.
func TestConstraintExclusions(t *testing.T) {
	root, err := RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	deps, err := parsePyproject(filepath.Join(root, "plugins", "python", "pyproject.toml"))
	if err != nil {
		t.Fatal(err)
	}
	mcp := ""
	for _, d := range deps {
		if d.Name == "mcp" && d.Scope == "optional:mcp" {
			mcp = d.Current
		}
	}
	if !strings.Contains(mcp, "!=") {
		t.Fatalf("mcp requirement %q has no exclusions; update this test's cases", mcp)
	}

	for v, want := range map[string]bool{
		"1.29.1": false, "1.30.0": true, "1.99": true,
		"2.0.0": false, "2.0.1": false, "2.1.0": false, "2.1.1": false,
		"2.2.0": true, "2.10.0": true, "3.0.0": false,
	} {
		pv, _ := parseVersion(v)
		if got := parseConstraint(mcp).allows(pv); got != want {
			t.Errorf("%q allows %s = %v, want %v", mcp, v, got, want)
		}
	}

	for _, c := range []struct {
		desc, spec, introduced, fixed string
		wantHit                       bool
	}{
		{"affected versions are all excluded", mcp, "2.0.0", "2.2.0", false},
		{"2.2 up to the ceiling is affected, fix above it", mcp, "2.1.0", "3.1.0", true},
		{"only allowed version is affected, its fix is excluded", ">=2.0,!=2.1.*,<2.2", "2.0.0", "2.1.1", true},
		{"fix excluded, later release allowed", ">=2.0,!=2.1.1,<3.0", "2.0.0", "2.1.1", false},
		{"adjacent exclusions listed out of order", ">=2.0,!=2.1.*,!=2.0.*,<2.2", "2.0.0", "2.3.0", false},
	} {
		adv := &Advisory{Affected: []VersionRange{{Introduced: c.introduced, Fixed: c.fixed}}}
		if hit, _ := constraintAffected(c.spec, adv); hit != c.wantHit {
			t.Errorf("%s: constraintAffected(%q, [%s, %s)) = %v, want %v",
				c.desc, c.spec, c.introduced, c.fixed, hit, c.wantHit)
		}
	}
}

// permutations returns the comma-separated clauses of spec in every order.
func permutations(spec string) []string {
	clauses := strings.Split(spec, ",")
	if len(clauses) == 1 {
		return clauses
	}
	var out []string
	for i, first := range clauses {
		rest := append(append([]string(nil), clauses[:i]...), clauses[i+1:]...)
		for _, p := range permutations(strings.Join(rest, ",")) {
			out = append(out, first+","+p)
		}
	}
	return out
}

// TestConstraintBounds: a constraint is the intersection of its clauses, in
// whatever order they are written.
func TestConstraintBounds(t *testing.T) {
	for _, c := range []struct {
		spec    string
		in, out []string
	}{
		{">1.0", []string{"1.0.1", "1.1", "2.0"}, []string{"1.0", "1.0.0", "0.9"}},
		{">=1.0", []string{"1.0", "1.0.0", "1.0.1"}, []string{"0.9.9"}},
		{"<2.0", []string{"1.9.9"}, []string{"2.0", "2.0.0", "2.0.1"}},
		{"<=2.0", []string{"1.9.9", "2.0", "2.0.0"}, []string{"2.0.1"}},
		{"<2,<3", []string{"1.9"}, []string{"2.0", "2.5", "3.0"}},
		{"<=2,<=3", []string{"2.0"}, []string{"2.5", "3.0"}},
		{"<=2,<2", []string{"1.9"}, []string{"2.0"}},
		{">=1,>=2,<9", []string{"2.0", "3.0"}, []string{"1.0", "1.5"}},
		{">1,>=1", []string{"1.1"}, []string{"1.0"}},
		{">1,>=2", []string{"2.0"}, []string{"1.5"}},
		{">=1,>2,<=4,<5", []string{"2.1", "4.0"}, []string{"1.0", "2.0", "4.5", "5.0"}},
		{"==1.5,>=1,<2", []string{"1.5", "1.5.0"}, []string{"1.0", "1.4", "1.6"}},
		{"==1.5,>=2", nil, []string{"1.5", "2.0"}},
		{"==1.5,<1.2", nil, []string{"1.1", "1.5"}},
		{">=2,<1", nil, []string{"0.5", "1.0", "1.5", "2.0"}},
		{">=1.0,<=1.0", []string{"1.0"}, []string{"0.9", "1.1"}},
		{">1.0,<=1.0", nil, []string{"1.0", "1.0.1"}},
		{">=1.0,<1.0", nil, []string{"1.0"}},
		{">=1,!=1.5.*,!=1.6.0,<2", []string{"1.4", "1.6.1", "1.9"}, []string{"1.5", "1.5.3", "1.6", "1.6.0", "2.0"}},
		{">1.0,!=1.0.*,<2", []string{"1.1"}, []string{"1.0", "1.0.5"}},
	} {
		for _, spec := range permutations(c.spec) {
			iv := parseConstraint(spec)
			for want, versions := range map[bool][]string{true: c.in, false: c.out} {
				for _, v := range versions {
					pv, _ := parseVersion(v)
					if got := iv.allows(pv); got != want {
						t.Errorf("%q allows %s = %v, want %v", spec, v, got, want)
					}
				}
			}
		}
	}
}

// TestConstraintAffected_Bounds: the gate's verdict depends on whether the
// constraint reaches the fix, so a misread bound hides a vulnerable range.
func TestConstraintAffected_Bounds(t *testing.T) {
	for _, c := range []struct {
		desc, spec, introduced, fixed string
		wantHit                       bool
	}{
		{"tighter ceiling is below the fix", ">=1,<2,<3", "0", "2.5", true},
		{"both ceilings are above the fix", ">=1,<3,<4", "0", "2.5", false},
		{"fix is the inclusive ceiling", ">=1,<=2.5", "0", "2.5", false},
		{"fix is the exclusive ceiling", ">=1,<2.5", "0", "2.5", true},
		{"exact pin below the fix, with a wider ceiling", "==1.5,<3", "0", "2.0", true},
		{"only affected version is the excluded lower bound", ">1.0,<=1.0.5", "1.0", "1.0.0.1", false},
		{"nothing satisfies the constraint", ">=2,<1", "0", "3.0", false},
		{"unsupported clause may rule the fix out", "~=1.4", "0", "2.0", true},
		{"unsupported clause, range above the affected versions", "~=3.4,>=3", "0", "2.0", false},
	} {
		adv := &Advisory{Affected: []VersionRange{{Introduced: c.introduced, Fixed: c.fixed}}}
		for _, spec := range permutations(c.spec) {
			if hit, _ := constraintAffected(spec, adv); hit != c.wantHit {
				t.Errorf("%s: constraintAffected(%q, [%s, %s)) = %v, want %v",
					c.desc, spec, c.introduced, c.fixed, hit, c.wantHit)
			}
		}
	}
}

// TestEvaluate_UnsupportedConstraintSaysSo: a range that could not be fully
// evaluated fails the gate next to a known advisory, and the reason does not
// claim that an upgrade is known to resolve it.
func TestEvaluate_UnsupportedConstraintSaysSo(t *testing.T) {
	reg := &Registry{Advisories: []Advisory{{
		ID: "TEST-0002", Ecosystem: "python", Package: "demo", Kind: KindSecurity, Summary: "bad.",
		Affected: []VersionRange{{Introduced: "0", Fixed: "2.0"}},
	}}}
	got := Evaluate([]Dependency{{Ecosystem: "python", Name: "demo", Current: "~=1.4", Constraint: true}}, reg, false)[0]
	if got.Safe || !strings.Contains(got.Reason, "unsupported: ~=1.4") || strings.Contains(got.Reason, "upgrade resolves it") {
		t.Errorf("Safe = %v, Reason = %q", got.Safe, got.Reason)
	}
}

// TestConstraintReason: the report must not claim more about a range than was
// checked.
func TestConstraintReason(t *testing.T) {
	for _, c := range []struct{ spec, latest, want string }{
		{">=1.0,<2.0", "1.5.0", "constraint permits the latest (1.5.0)"},
		{">=0.4,<0.12", "1.0.12", "constraint excludes the latest (1.0.12)"},
		{">=1.0,!=1.5.*", "1.5.0", "constraint excludes the latest (1.5.0)"},
		{"~=1.4,!=1.5.*", "1.6.0", "constraint not fully evaluated (unsupported: ~=1.4)"},
		{">=1.0,!=1.5rc1", "1.6.0", "constraint not fully evaluated (unsupported: !=1.5rc1)"},
		{"<2,<3", "2.5", "constraint excludes the latest (2.5)"},
		{">1.0", "1.0", "constraint excludes the latest (1.0)"},
		{">=1.0,<", "1.5", "constraint not fully evaluated (unsupported: <)"},
		{"==1.5.*", "1.5.1", "constraint not fully evaluated (unsupported: ==1.5.*)"},
		{"^1.2.3", "1.5.0", "constraint not fully evaluated (unsupported: ^1.2.3)"},
		{">=1.0.0-rc.1", "1.5.0", "constraint not fully evaluated (unsupported: >=1.0.0-rc.1)"},
	} {
		got := safeReason(Dependency{Ecosystem: "python", Current: c.spec, Constraint: true}, c.latest, false)
		if !strings.HasPrefix(got, c.want+"; ") {
			t.Errorf("safeReason(%q, latest %s) = %q, want prefix %q", c.spec, c.latest, got, c.want)
		}
		if !strings.Contains(got, "not checked against OSV.dev") {
			t.Errorf("safeReason(%q) does not say the range was not checked: %q", c.spec, got)
		}
	}
}

// TestEvaluate_VerdictsAndTotals runs each kind of requirement through the
// evaluation and the report: only what was checked may read as checked, and
// the totals must add up to the rows.
func TestEvaluate_VerdictsAndTotals(t *testing.T) {
	reg := &Registry{Advisories: []Advisory{
		{ID: "TEST-FIXED", Ecosystem: "python", Package: "affected", Kind: KindSecurity, Summary: "bad.",
			Affected: []VersionRange{{Introduced: "0", Fixed: "2.0"}}},
		{ID: "TEST-NOFIX", Ecosystem: "python", Package: "unfixed", Kind: KindSecurity, Summary: "bad.",
			Affected: []VersionRange{{Introduced: "0"}}},
	}}
	for _, c := range []struct {
		name, current string
		constraint    bool
		verdict       string
		reason        string
	}{
		{"range", ">=1.0,<2.0", true, verdictRegistry, "ranges are not checked against OSV.dev"},
		{"pin", "1.4.0", false, verdictRegistry, "in the registry"},
		{"contradictory", ">=2,<1", true, verdictUnsafe, "contradictory"},
		{"contradictory", "==1.5,>=2", true, verdictUnsafe, "contradictory"},
		{"contradictory", ">1.0,<=1.0", true, verdictUnsafe, "contradictory"},
		{"contradictory", ">=2.1,!=2.1.*,<2.2", true, verdictUnsafe, "contradictory"},
		{"contradictory", ">=2,<1,~=3.0", true, verdictUnsafe, "contradictory"},
		{"affected", ">=2,<1", true, verdictUnsafe, "contradictory"},
		{"unsupported", "~=1.4", true, verdictUnchecked, "not fully evaluated (unsupported: ~=1.4)"},
		{"unreadable", "git+https://example.com/x", false, verdictUnchecked, "nothing was checked"},
		{"affected", ">=1.0,<1.5", true, verdictUnsafe, "TEST-FIXED"},
		{"affected", "1.4.0", false, verdictUnsafe, "TEST-FIXED"},
		{"affected", ">=1.0,<3.0", true, verdictRegistry, "in the registry"},
		{"unfixed", "1.4.0", false, verdictNoFix, "TEST-NOFIX"},
	} {
		got := Evaluate([]Dependency{{Ecosystem: "python", Name: c.name, Current: c.current, Constraint: c.constraint}}, reg, false)
		f := got[0]
		if v := verdict(f); v != c.verdict || !strings.Contains(f.Reason, c.reason) {
			t.Errorf("%s %q: verdict %q, reason %q; want %q, %q", c.name, c.current, v, f.Reason, c.verdict, c.reason)
		}
		if f.Safe != (c.verdict != verdictUnsafe) {
			t.Errorf("%s %q: Safe = %v with verdict %q", c.name, c.current, f.Safe, c.verdict)
		}
		if c.verdict != verdictRegistry && strings.Contains(f.Reason, "no known") {
			t.Errorf("%s %q: %q reason claims a clean check: %q", c.name, c.current, c.verdict, f.Reason)
		}
		report := renderReport(got, false)
		if !strings.Contains(report, "1 dependencies: ") || !strings.Contains(report, "1 "+c.verdict) {
			t.Errorf("%s %q: totals do not match the row:\n%s", c.name, c.current, report)
		}
	}

	// An exact version that OSV.dev answered for is the only verified one.
	f := Finding{Dependency: Dependency{Ecosystem: "go", Name: "m", Current: "v1.0.0"}, Safe: true, OSVChecked: true}
	if v := verdict(f); v != verdictVerified {
		t.Errorf("verdict = %q, want %q", v, verdictVerified)
	}
}

func TestEvaluate_FlagsRealMatch(t *testing.T) {
	// A synthetic advisory whose fixed boundary sits above the pinned version
	// must drive Safe=false — proves the end-to-end gate path actually fails.
	reg := &Registry{Advisories: []Advisory{{
		ID: "TEST-0001", Ecosystem: "go", Package: "example.com/lib",
		Kind: KindPerformance, Summary: "O(n^2) parse regression.",
		Affected: []VersionRange{{Introduced: "1.0.0", Fixed: "1.4.0"}},
	}}}
	deps := []Dependency{{Ecosystem: "go", Name: "example.com/lib", Current: "v1.3.9"}}
	got := Evaluate(deps, reg, false)
	if got[0].Safe {
		t.Fatal("expected unsafe verdict for affected version")
	}
	if got[0].Advisory == nil || got[0].Advisory.Kind != KindPerformance {
		t.Fatalf("expected performance advisory attached, got %+v", got[0].Advisory)
	}
	if !strings.Contains(got[0].Reason, "1.4.0") {
		t.Errorf("reason should name the fix version, got %q", got[0].Reason)
	}
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.2.3", "v1.2.3", 0},
		{"v1.2.3", "v1.2.4", -1},
		{"v1.3.0", "v1.2.9", 1},
		{"v1.2", "v1.2.0", 0},
		{"v2.0.0", "v1.9.9", 1},
		{"v1.0.0-rc1", "v1.0.0", -1}, // pre-release sorts below release
		{"v0.0.0-20250101000000-abc", "v0.0.0-20250620000000-def", -1},
	}
	for _, c := range cases {
		av, _ := parseVersion(c.a)
		bv, _ := parseVersion(c.b)
		if got := cmpVersion(av, bv); got != c.want {
			t.Errorf("cmpVersion(%s,%s)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

// TestDependencyAudit_OSVCanary is the live-integration canary. It exists so a
// green gate can never be confused with a silently-broken OSV integration
// (wrong endpoint, API change, parser regression, network misroute) — the
// failure mode where the gate "checks" nothing and passes everything.
//
// It queries OSV.dev for stable, permanent historical advisories that MUST flag
// a vulnerability-with-fix. It fails ONLY when OSV answers but our code misses a
// known vuln (a real break); it skips — never flakes red — when OSV is simply
// unreachable. Online-only (CI sets DEPAUDIT_ONLINE=1); offline it skips, so the
// broad `go test ./...` stays deterministic.
func TestDependencyAudit_OSVCanary(t *testing.T) {
	if !online() {
		t.Skip("set DEPAUDIT_ONLINE=1 (CI does) to verify the live OSV.dev integration")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	fixtures := []Dependency{
		{Ecosystem: "go", Name: "github.com/dgrijalva/jwt-go", Current: "v3.2.0"}, // GHSA-w73w-5m7g-f7qc
		{Ecosystem: "npm", Name: "lodash", Current: "4.17.11"},                    // GHSA-29mw-wpgm-hmr9
	}

	reachable := 0
	for _, d := range fixtures {
		vulns, queried, err := queryOSV(client, d)
		if err != nil || !queried {
			t.Logf("OSV unreachable for %s %s (%v) — skipping this fixture", d.Ecosystem, d.Name, err)
			continue
		}
		reachable++
		hasFix := false
		for _, v := range vulns {
			if v.Fixed != "" {
				hasFix = true
				break
			}
		}
		if !hasFix {
			t.Errorf("OSV INTEGRATION BROKEN: %s %s@%s returned %d vulns, none with a fix — "+
				"the gate would silently pass known-vulnerable deps", d.Ecosystem, d.Name, d.Current, len(vulns))
			continue
		}
		t.Logf("canary OK: %s %s@%s correctly flagged by live OSV.dev", d.Ecosystem, d.Name, d.Current)
	}
	if reachable == 0 {
		t.Skip("OSV.dev unreachable for all fixtures — integration not verifiable this run (gate degraded to registry-only)")
	}
}

// ---- OSV.dev response parsing (no network) ----------------------------------

func TestParseOSVResponse(t *testing.T) {
	// One fixable vuln, one with no fix, one withdrawn — exercises every branch.
	body := `{"vulns":[
	  {"id":"GO-2024-0001","summary":"bad thing",
	   "affected":[{"ranges":[{"events":[{"introduced":"0"},{"fixed":"1.9.0"},{"fixed":"1.2.0"}]}]}],
	   "references":[{"url":"https://example.com/adv"}]},
	  {"id":"GO-2024-0002","summary":"no fix yet",
	   "affected":[{"ranges":[{"events":[{"introduced":"0"}]}]}]},
	  {"id":"GO-2024-0003","summary":"withdrawn","withdrawn":"2024-01-01T00:00:00Z",
	   "affected":[{"ranges":[{"events":[{"introduced":"0"},{"fixed":"2.0.0"}]}]}]}
	]}`
	got, err := parseOSVResponse(strings.NewReader(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 findings (withdrawn dropped), got %d: %+v", len(got), got)
	}
	if got[0].ID != "GO-2024-0001" || got[0].Fixed != "1.2.0" {
		t.Errorf("want lowest fix 1.2.0 for GO-2024-0001, got %q", got[0].Fixed)
	}
	if got[0].Reference != "https://example.com/adv" {
		t.Errorf("want explicit reference URL, got %q", got[0].Reference)
	}
	if got[1].Fixed != "" {
		t.Errorf("GO-2024-0002 should have no fix, got %q", got[1].Fixed)
	}
	if got[1].Reference != "https://osv.dev/vulnerability/GO-2024-0002" {
		t.Errorf("want synthesized osv.dev ref, got %q", got[1].Reference)
	}
}

func TestOSVEcosystemMapping(t *testing.T) {
	for in, want := range map[string]string{"go": "Go", "python": "PyPI", "npm": "npm", "ruby": ""} {
		if got := osvEcosystem(in); got != want {
			t.Errorf("osvEcosystem(%q)=%q want %q", in, got, want)
		}
	}
}

// ---- manifest parser sanity against the real repo files ---------------------

func TestParsersFindKnownDeps(t *testing.T) {
	root, err := RepoRoot()
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	deps, err := CollectDependencies(root)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	want := map[string]string{ // name -> ecosystem we expect to have parsed
		"modernc.org/sqlite":           "go",
		"gopkg.in/yaml.v3":             "go",
		"github.com/fsnotify/fsnotify": "go",
		"langchain":                    "python",
		"typescript":                   "npm",
	}
	have := map[string]string{}
	for _, d := range deps {
		have[d.Name] = d.Ecosystem
	}
	for name, eco := range want {
		if have[name] != eco {
			t.Errorf("expected %s dependency %q to be parsed, got ecosystem %q", eco, name, have[name])
		}
	}
}
