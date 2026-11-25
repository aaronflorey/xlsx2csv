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
	if want := map[int]string{0: "name", 2: "email"}; !reflect.DeepEqual(s.cols, want) {
		t.Errorf("cols = %v, want %v", s.cols, want)
	}
	noop, err := New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := [][]string{{"Ann"}}
	noop.Apply(rows, false)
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
		s.Apply(rows, false)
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
	if want := map[int]string{0: "name", 1: "email", 2: "phone"}; !reflect.DeepEqual(s.cols, want) {
		t.Errorf("cols = %v, want %v", s.cols, want)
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
	s.Apply(rows, false)
	if rows[0][0] != rows[2][0] {
		t.Errorf("same input gave %q and %q", rows[0][0], rows[2][0])
	}
	if rows[0][0] == "Ann" || rows[0][0] == rows[1][0] || rows[1][0] == rows[3][0] {
		t.Errorf("unexpected output %v", rows)
	}
	// Cache is shared across later calls (e.g. other sheets).
	more := [][]string{{"Bob"}}
	s.Apply(more, false)
	if more[0][0] != rows[1][0] {
		t.Errorf("cache not shared across Apply calls")
	}
}

func TestApplySeedReproducible(t *testing.T) {
	run := func(seed int64) [][]string {
		rows := [][]string{{"a", "x@y.z"}, {"b", "p@q.r"}}
		mustScrubber(t, seed, "1=name", "2=email").Apply(rows, false)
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
		mustScrubber(t, seed, "1=name").Apply(rows, false)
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
	s.Apply(rows, false)
	for i, c := range cells {
		changed := rows[i][0] != c
		if want := i >= 4; changed != want {
			t.Errorf("OnlyFilled cell %q: got %q, changed=%v want %v", c, rows[i][0], changed, want)
		}
	}

	rows = newRows()
	mustScrubber(t, 7, "1=word").Apply(rows, false)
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
	s.Apply(rows, true)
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
	mustScrubber(t, 7, "1=name").Apply(hdr, false)
	if hdr[0][0] == "Name" {
		t.Errorf("header not scrubbed without skip")
	}
}
