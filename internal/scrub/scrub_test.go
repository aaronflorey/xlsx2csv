package scrub

import (
	"reflect"
	"strings"
	"testing"
)

func seedPtr(n int64) *int64 { return &n }

func mustScrubber(t *testing.T, seed int64, specs ...string) *Scrubber {
	t.Helper()
	s, err := New(specs, seedPtr(seed))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewScrubberSpecs(t *testing.T) {
	s, err := New([]string{"1=name", "3=email"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int]string{0: "name", 2: "email"}; !reflect.DeepEqual(fakeTypes(s), want) {
		t.Errorf("types = %v, want %v", fakeTypes(s), want)
	}
	noop, err := New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := [][]string{{"Ann"}}
	mustApply(t, noop, "", rows, false)
	if rows[0][0] != "Ann" {
		t.Errorf("no specs should leave rows unchanged, got %v", rows)
	}
}

func TestTypeNames(t *testing.T) {
	want := []string{
		"address", "bool", "city", "company", "country", "credit_card", "date", "datetime",
		"domain", "email", "first_name", "ipv4", "job_title", "last_name", "name", "number",
		"paragraph", "phone", "ssn", "state", "street", "text", "url", "username", "uuid",
		"word", "zip",
	}
	if got := TypeNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("TypeNames() = %v, want %v", got, want)
	}
	for _, typ := range want {
		s := mustScrubber(t, 1, "1="+typ)
		rows := [][]string{{"orig"}}
		mustApply(t, s, "", rows, false)
		if rows[0][0] == "" || rows[0][0] == "orig" {
			t.Errorf("type %s produced %q", typ, rows[0][0])
		}
	}
}

func TestSplitSpecs(t *testing.T) {
	cases := map[string]struct {
		in   []string
		want []string
	}{
		"comma":             {[]string{"1=name,2=email"}, []string{"1=name", "2=email"}},
		"comma with spaces": {[]string{"1=name , 2=email"}, []string{"1=name", "2=email"}},
		"three":             {[]string{"1=name,2=email,3=phone"}, []string{"1=name", "2=email", "3=phone"}},
		"mixed env":         {[]string{"1=name,", "2=email", "3=phone"}, []string{"1=name", "2=email", "3=phone"}},
		"leading comma":     {[]string{"1=name", ",2=email"}, []string{"1=name", "2=email"}},
		"no split":          {[]string{"1=name,bogus"}, []string{"1=name,bogus"}},
		"plain":             {[]string{"1=name", "2=email"}, []string{"1=name", "2=email"}},
	}
	for name, c := range cases {
		if got := splitSpecs(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: splitSpecs(%q) = %q, want %q", name, c.in, got, c.want)
		}
	}
}

func TestNewScrubberCommaSpecs(t *testing.T) {
	s, err := New([]string{"1=name, 2=email", "3=phone"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int]string{0: "name", 1: "email", 2: "phone"}; !reflect.DeepEqual(fakeTypes(s), want) {
		t.Errorf("types = %v, want %v", fakeTypes(s), want)
	}
	_, err = New([]string{"1=name,bogus"}, nil)
	if err == nil || !strings.Contains(err.Error(), `unknown type "name,bogus"`) {
		t.Errorf("err = %v, want unknown type \"name,bogus\"", err)
	}
	_, err = New([]string{"1=name,2=bogus"}, nil)
	if err == nil || !strings.Contains(err.Error(), `invalid --scrub "2=bogus"`) {
		t.Errorf("err = %v, want it to quote the failing spec 2=bogus", err)
	}
}

func TestNewScrubberErrors(t *testing.T) {
	cases := map[string][]string{
		"0=name":            {"0=name"},
		"negative":          {"-1=name"},
		"non-integer":       {"b=name"},
		"missing =":         {"1name"},
		"unknown type":      {"1=bogus"},
		"duplicate columns": {"1=name", "1=email"},
	}
	for name, specs := range cases {
		if _, err := New(specs, nil); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestApplyConsistentAndDistinct(t *testing.T) {
	s := mustScrubber(t, 1, "1=name")
	rows := [][]string{{"Ann"}, {"Bob"}, {"Ann"}, {"Cy"}}
	mustApply(t, s, "", rows, false)
	if rows[0][0] != rows[2][0] {
		t.Errorf("same input gave %q and %q", rows[0][0], rows[2][0])
	}
	if rows[0][0] == "Ann" || rows[0][0] == rows[1][0] || rows[1][0] == rows[3][0] {
		t.Errorf("unexpected output %v", rows)
	}
	// Cache is shared across later calls (e.g. other sheets).
	more := [][]string{{"Bob"}}
	mustApply(t, s, "", more, false)
	if more[0][0] != rows[1][0] {
		t.Errorf("cache not shared across Apply calls")
	}
}

func TestApplySeedReproducible(t *testing.T) {
	run := func(seed int64) [][]string {
		rows := [][]string{{"a", "x@y.z"}, {"b", "p@q.r"}}
		mustApply(t, mustScrubber(t, seed, "1=name", "2=email"), "", rows, false)
		return rows
	}
	if a, b := run(42), run(42); !reflect.DeepEqual(a, b) {
		t.Errorf("same seed differs: %v vs %v", a, b)
	}
	if a, b := run(42), run(43); reflect.DeepEqual(a, b) {
		t.Errorf("different seeds equal: %v", a)
	}
}

func TestApplySeedZeroReproducible(t *testing.T) {
	run := func(seed int64) string {
		rows := [][]string{{"a"}}
		mustApply(t, mustScrubber(t, seed, "1=name"), "", rows, false)
		return rows[0][0]
	}
	if a, b := run(0), run(0); a != b {
		t.Errorf("seed 0 not reproducible: %q vs %q", a, b)
	}
	if run(0) == run(1) {
		t.Error("seed 0 and 1 produced the same value")
	}
	// Non-zero seeds must keep yielding the same values across releases.
	if got, want := run(42), "Jessica Hills"; got != want {
		t.Errorf("seed 42 = %q, want %q", got, want)
	}
}

func TestApplyOnlyFilled(t *testing.T) {
	cells := []string{"", " ", "\t", " \t ", "a", " a "}
	newRows := func() [][]string {
		rows := make([][]string, len(cells))
		for i, c := range cells {
			rows[i] = []string{c}
		}
		return rows
	}

	rows := newRows()
	s := mustScrubber(t, 7, "1=word")
	s.OnlyFilled = true
	mustApply(t, s, "", rows, false)
	for i, c := range cells {
		changed := rows[i][0] != c
		if want := i >= 4; changed != want {
			t.Errorf("OnlyFilled cell %q: got %q, changed=%v want %v", c, rows[i][0], changed, want)
		}
	}

	rows = newRows()
	mustApply(t, mustScrubber(t, 7, "1=word"), "", rows, false)
	for i, c := range cells[1:] {
		if rows[i+1][0] == c {
			t.Errorf("default: cell %q was not scrubbed", c)
		}
	}
	if rows[0][0] != "" {
		t.Errorf("default: empty cell = %q", rows[0][0])
	}
}

func TestApplyRowRules(t *testing.T) {
	rows := [][]string{
		{"Name", "Keep", "Email"},
		{"Ann", "k1", ""},
		{"", "k2", "a@b.c"},
	}
	s := mustScrubber(t, 7, "1=name", "3=email", "9=text") // column 9 is out of range
	mustApply(t, s, "", rows, true)
	if !reflect.DeepEqual(rows[0], []string{"Name", "Keep", "Email"}) {
		t.Errorf("header changed: %v", rows[0])
	}
	if rows[1][0] == "Ann" || rows[1][0] == "" || rows[1][2] != "" {
		t.Errorf("row 1 = %v", rows[1])
	}
	if rows[2][0] != "" || rows[2][2] == "a@b.c" || rows[2][2] == "" {
		t.Errorf("row 2 = %v", rows[2])
	}
	if rows[1][1] != "k1" || rows[2][1] != "k2" || len(rows[1]) != 3 {
		t.Errorf("unlisted column or width changed: %v", rows)
	}

	// Without skip the header is scrubbed too.
	hdr := [][]string{{"Name", "Keep", "Email"}}
	mustApply(t, mustScrubber(t, 7, "1=name"), "", hdr, false)
	if hdr[0][0] == "Name" {
		t.Errorf("header not scrubbed without skip")
	}
}

func TestParseSpecSheetRefs(t *testing.T) {
	cases := map[string]struct {
		spec string
		ref  string
		col  int
		typ  string
	}{
		"global":           {"1=name", "", 0, "name"},
		"name":             {"People!3=email", "People", 2, "email"},
		"index":            {"2!1=name", "2", 0, "name"},
		"quoted":           {"'Q1 Sales'!2=date:%Y", "'Q1 Sales'", 1, "date"},
		"last bang":        {"'a!b'!2=name", "'a!b'", 1, "name"},
		"bang then digits": {"a!1=b!2=name", "a!1=b", 1, "name"},
		"name with = and:": {"x=1:y!4=word", "x=1:y", 3, "word"},
		"global format":    {"1=date:%d!%m", "", 0, "date"},
	}
	for name, c := range cases {
		ref, col, typ, _, err := parseSpec(c.spec)
		if err != nil || ref != c.ref || col != c.col || typ != c.typ {
			t.Errorf("%s: parseSpec(%q) = %q, %d, %q, %v; want %q, %d, %q", name, c.spec, ref, col, typ, err, c.ref, c.col, c.typ)
		}
	}
	for _, bad := range []string{"!1=name", "People!x=name", "People!0=name", "People!1=bogus"} {
		if _, _, _, _, err := parseSpec(bad); err == nil {
			t.Errorf("parseSpec(%q): expected error", bad)
		}
	}
}

func TestSplitSpecsSheetRefs(t *testing.T) {
	// Refs containing commas are not supported; everything else splits.
	got := splitSpecs([]string{"1=name,People!3=email, 2!1=date:%b_%e,_%Y,Other!2=word", "'Q1 Sales'!2=text"})
	want := []string{"1=name", "People!3=email", "2!1=date:%b_%e,_%Y", "Other!2=word", "'Q1 Sales'!2=text"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("splitSpecs = %q, want %q", got, want)
	}
}

func TestNewScopedDuplicates(t *testing.T) {
	if _, err := New([]string{"People!1=name", "People!1=email"}, nil); err == nil {
		t.Error("same ref and column twice: expected error")
	}
	// The same column in different scopes is fine.
	if _, err := New([]string{"1=name", "People!1=email", "2!1=word"}, nil); err != nil {
		t.Errorf("different scopes: %v", err)
	}
	s := mustScrubber(t, 1, "People!1=name", "1!1=email")
	err := s.Bind(map[string]string{"People": "People", "1": "People"})
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("refs resolving to one sheet: err = %v", err)
	}
}

func TestApplySheetScopedRules(t *testing.T) {
	s := mustScrubber(t, 5, "1=name", "2=date:%Y", "B!1=word", "B!2=date")
	if got := s.Refs(); !reflect.DeepEqual(got, []string{"B"}) {
		t.Fatalf("Refs = %v", got)
	}
	if err := s.Bind(map[string]string{"B": "Sheet B"}); err != nil {
		t.Fatal(err)
	}
	a := [][]string{{"Ann", "x"}}
	b := [][]string{{"Ann", "x"}}
	mustApply(t, s, "Sheet A", a, false)
	mustApply(t, s, "Sheet B", b, false)
	if a[0][0] == "Ann" || len(a[0][1]) != 4 {
		t.Errorf("global rules on A: %q", a[0])
	}
	if strings.Contains(b[0][0], " ") || len(b[0][1]) != len("2006-01-02") {
		t.Errorf("scoped rules on B should override global type and drop its format: %q", b[0])
	}
	// The cache is shared: the same original gets the same fake in both scopes' types.
	c := [][]string{{"x", "x"}}
	d := [][]string{{"x", "x"}}
	mustApply(t, s, "Sheet A", c, false)
	mustApply(t, s, "Sheet A", d, false)
	if c[0][0] != d[0][0] {
		t.Errorf("same value got different fakes: %q vs %q", c[0][0], d[0][0])
	}
}

func mustApply(t *testing.T, s *Scrubber, sheet string, rows [][]string, skipFirst bool) {
	t.Helper()
	if err := s.Apply(sheet, rows, nil, skipFirst); err != nil {
		t.Fatal(err)
	}
}

// fakeTypes lists the fake type of each global column rule.
func fakeTypes(s *Scrubber) map[int]string {
	types := map[int]string{}
	for col, steps := range s.cols {
		types[col] = steps[0].(fakeStep).typ //nolint:forcetypeassert // test helper for flag-built rules
	}
	return types
}

func TestStepsRunInOrderPerColumn(t *testing.T) {
	re, err := RegexReplace(`^(\d+)-(\d+)$`, "$2/$1")
	if err != nil {
		t.Fatal(err)
	}
	s := mustScrubber(t, 1)
	for _, rule := range []struct {
		col   Column
		steps []Step
	}{
		{Column{Index: 1}, []Step{Replace("a", "1-2"), re}},
		{Column{Header: "Note"}, []Step{Replace("x", "y")}},
	} {
		if err := s.AddRule("", rule.col, rule.steps); err != nil {
			t.Fatal(err)
		}
	}
	rows := [][]string{{"id", "Note"}, {"a", "xx"}, {"", "x"}}
	mustApply(t, s, "S", rows, true)
	if want := [][]string{{"id", "Note"}, {"2/1", "yy"}, {"", "y"}}; !reflect.DeepEqual(rows, want) {
		t.Errorf("rows = %v, want %v", rows, want)
	}
}

func TestHeaderRuleErrorsAndSheetOverride(t *testing.T) {
	rows := func() [][]string { return [][]string{{"A", "B", "B"}, {"x", "x", "x"}} }
	add := func(s *Scrubber, ref string, col Column, steps ...Step) {
		t.Helper()
		if err := s.AddRule(ref, col, steps); err != nil {
			t.Fatal(err)
		}
	}
	for name, col := range map[string]Column{"missing": {Header: "Nope"}, "ambiguous": {Header: "B"}} {
		s := mustScrubber(t, 1)
		add(s, "", col, Replace("x", "y"))
		if err := s.Apply("S", rows(), nil, false); err == nil {
			t.Errorf("%s header: expected error", name)
		}
	}
	s := mustScrubber(t, 1)
	add(s, "", Column{Header: "A"}, Replace("x", "y"))
	add(s, "", Column{Index: 1}, Replace("x", "z"))
	if err := s.Apply("S", rows(), nil, false); err == nil || !strings.Contains(err.Error(), "same column") {
		t.Errorf("name and index on one column: err = %v", err)
	}
	// A sheet rule by index replaces the file-level rule given by header name.
	s = mustScrubber(t, 1)
	add(s, "", Column{Header: "A"}, Replace("x", "y"))
	add(s, "S", Column{Index: 1}) // empty steps disable it
	if err := s.Bind(map[string]string{"S": "S"}); err != nil {
		t.Fatal(err)
	}
	got := rows()
	mustApply(t, s, "S", got, false)
	if got[1][0] != "x" {
		t.Errorf("sheet rule should disable the global one, got %v", got[1])
	}
}

func TestBoundsStep(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	tests := []struct {
		name string
		step Step
		in   map[string]string
	}{
		{"min 100", Bounds(f(100), nil, false), map[string]string{"150": "150", "99": "", "abc": "", " 100 ": " 100 "}}, //nolint:gocritic // whitespace key is intentional: tests trimming
		{"max 10", Bounds(nil, f(10), false), map[string]string{"10": "10", "10.5": "", "x": ""}},
		{"clamp 0-9.5", Bounds(f(0), f(9.5), true), map[string]string{"-3": "0", "12": "9.5", "4": "4", "x": ""}},
	}
	s := mustScrubber(t, 1)
	for _, tc := range tests {
		for in, want := range tc.in {
			if got := tc.step.apply(s, in, in); got != want {
				t.Errorf("%s: %q -> %q, want %q", tc.name, in, got, want)
			}
		}
	}
}

func TestDateStep(t *testing.T) {
	s := mustScrubber(t, 1)
	step, err := Date("%d/%m/%Y", []string{"%Y-%m-%d", "%b %e, %Y"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ in, stored, want string }{
		{"2024-1-5", "2024-1-5", "05/01/2024"}, // text, unpadded
		{"Jan  5, 2024", "Jan  5, 2024", "05/01/2024"},
		{"01-05-24", "45296", "05/01/2024"}, // date cell: serial wins over the displayed text
		{"45296", "45296", "05/01/2024"},    // General-format number
		{"2024-13-01", "2024-13-01", ""},    // not a date
		{"-1", "-1", ""},
	} {
		if got := step.apply(s, c.in, c.stored); got != c.want {
			t.Errorf("%q (stored %q) -> %q, want %q", c.in, c.stored, got, c.want)
		}
	}
	for _, from := range []string{"%d Jan", "%Y 2024", ""} {
		if _, err := Date("%F", []string{from}); err == nil {
			t.Errorf("from %q should be rejected", from)
		}
	}
}
