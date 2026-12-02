package convert

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aaronflorey/xlsx2csv/internal/scrub"

	"github.com/xuri/excelize/v2"
)

const testPassword = "s3cret"

func makeWorkbooks(t *testing.T) (plain, encrypted string) {
	t.Helper()
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetName("Sheet1", "People"))
	must(t, f.SetSheetRow("People", "A1", &[]any{"name", "note"}))
	must(t, f.SetSheetRow("People", "A2", &[]any{"Ann", "says \"hi\", ok"}))
	must(t, f.SetSheetRow("People", "A3", &[]any{"Bob"}))
	// "a<b" and "a>b" are valid sheet names that both sanitize to "a_b".
	for _, s := range [][2]string{{"a<b", "one"}, {"a>b", "two"}} {
		if _, err := f.NewSheet(s[0]); err != nil {
			t.Fatal(err)
		}
		must(t, f.SetCellValue(s[0], "A1", s[1]))
	}
	plain = filepath.Join(dir, "book.xlsx")
	encrypted = filepath.Join(dir, "secret.xlsx")
	if err := f.SaveAs(plain); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveAs(encrypted, excelize.Options{Password: testPassword}); err != nil {
		t.Fatal(err)
	}
	return plain, encrypted
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // test reads a file it created
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConvertAllSheets(t *testing.T) {
	plain, _ := makeWorkbooks(t)
	out := filepath.Join(t.TempDir(), "nested", "out")
	written, err := Convert(plain, Options{OutputDir: out, Delimiter: ','})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 3 {
		t.Fatalf("want 3 files, got %v", written)
	}
	want := "name,note\nAnn,\"says \"\"hi\"\", ok\"\nBob,\n"
	if got := readFile(t, filepath.Join(out, "book_People.csv")); got != want {
		t.Errorf("People.csv = %q, want %q", got, want)
	}
	// Collision: both files exist with distinct content.
	if got := readFile(t, filepath.Join(out, "book_a_b.csv")); got != "one\n" {
		t.Errorf("book_a_b.csv = %q", got)
	}
	if got := readFile(t, filepath.Join(out, "book_a_b_2.csv")); got != "two\n" {
		t.Errorf("book_a_b_2.csv = %q", got)
	}
}

func TestConvertEncrypted(t *testing.T) {
	_, enc := makeWorkbooks(t)
	out := t.TempDir()
	if _, err := Convert(enc, Options{OutputDir: out, Delimiter: ';', Password: testPassword, Sheets: []string{"People"}}); err != nil {
		t.Fatal(err)
	}
	want := "name;note\nAnn;\"says \"\"hi\"\", ok\"\nBob;\n"
	if got := readFile(t, filepath.Join(out, "secret_People.csv")); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, pw := range []string{"", "wrong"} {
		_, err := Convert(enc, Options{OutputDir: out, Delimiter: ',', Password: pw})
		if err == nil {
			t.Fatalf("password %q: expected error", pw)
		}
		t.Logf("password %q: %v", pw, err)
		if !strings.Contains(err.Error(), "password") {
			t.Errorf("password %q: error should mention password: %v", pw, err)
		}
	}
}

func TestUnknownSheet(t *testing.T) {
	plain, _ := makeWorkbooks(t)
	_, err := Convert(plain, Options{OutputDir: t.TempDir(), Delimiter: ',', Sheets: []string{"Nope"}})
	if err == nil || !strings.Contains(err.Error(), "unknown sheet") {
		t.Fatalf("want unknown sheet error, got %v", err)
	}
}

// convertSheet builds a one-sheet workbook with build, converts it and returns the CSV.
func convertSheet(t *testing.T, build func(f *excelize.File, sheet string)) string {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	build(f, "Sheet1")
	dir := t.TempDir()
	path := filepath.Join(dir, "w.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Convert(path, Options{OutputDir: dir, Delimiter: ','}); err != nil {
		t.Fatal(err)
	}
	return readFile(t, filepath.Join(dir, "w_Sheet1.csv"))
}

func TestRowsFitToLastDataColumn(t *testing.T) {
	tests := []struct {
		name  string
		build func(f *excelize.File, s string)
		want  string
	}{
		{"blank cell in the middle", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", nil, "c"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"x"}))
		}, "a,,c\nx,,\n"},
		{"styled empty trailing columns dropped", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "b"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"c", "d"}))
			style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
			if err != nil {
				t.Fatal(err)
			}
			must(t, f.SetCellStyle(s, "C1", "D2", style))
			// excelize does not maintain the dimension; declare it as Excel would.
			must(t, f.SetSheetDimension(s, "A1:D2"))
		}, "a,b\nc,d\n"},
		{"empty header but data below in last column kept", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "b", nil}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"c", "d", "e"}))
			must(t, f.SetSheetDimension(s, "A1:E2"))
		}, "a,b,\nc,d,e\n"},
		{"empty middle column kept", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", nil, "c", nil}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"d", nil, "f", nil}))
		}, "a,,c\nd,,f\n"},
		{"whitespace-only trailing column dropped", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", " "}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b"}))
		}, "a\nb\n"},
		{"tab-only trailing column dropped", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "\t"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b", "\t"}))
		}, "a\nb\n"},
		{"non-breaking-space-only trailing column dropped", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "\u00a0"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b", "\u00a0"}))
		}, "a\nb\n"},
		{"whitespace header with data below kept", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", " "}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b", "x"}))
		}, "a,\" \"\nb,x\n"},
		{"whitespace values in kept column preserved", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", " x ", " "}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b", " ", "\t"}))
		}, "a,\" x \"\nb,\" \"\n"},
		{"fully empty sheet", func(f *excelize.File, s string) {
			must(t, f.SetSheetDimension(s, "A1:C3"))
		}, ""},
		{"empty row in the middle", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "b", "c"}))
			must(t, f.SetSheetRow(s, "A3", &[]any{nil, nil, nil, "d"}))
		}, "a,b,c,\n,,,\n,,,d\n"},
		{"ragged rows padded to the longest row", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b", "c"}))
		}, "a,\nb,c\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := convertSheet(t, tc.build); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// makeNameBook builds People, Orders and "Q1 Sales" sheets, each with the
// rows "name,email" / "Ann,ann@x.com".
func makeNameBook(t *testing.T) string {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetName("Sheet1", "People"))
	for _, s := range []string{"Orders", "Q1 Sales"} {
		if _, err := f.NewSheet(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"People", "Orders", "Q1 Sales"} {
		must(t, f.SetSheetRow(s, "A1", &[]any{"name", "email"}))
		must(t, f.SetSheetRow(s, "A2", &[]any{"Ann", "ann@x.com"}))
	}
	path := filepath.Join(t.TempDir(), "book.xlsx")
	must(t, f.SaveAs(path))
	return path
}

func scrubber(t *testing.T, specs ...string) *scrub.Scrubber {
	t.Helper()
	seed := int64(9)
	s, err := scrub.New(specs, &seed)
	must(t, err)
	return s
}

func csvRow(t *testing.T, dir, file string) []string {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(dir, file))), "\n")
	return strings.Split(lines[1], ",")
}

func TestScopedScrubRules(t *testing.T) {
	path := makeNameBook(t)
	dir := t.TempDir()
	// Global name on col 1; Orders overrides col 1 with word and adds col 2;
	// the quoted ref and an index ref target the other sheets.
	_, err := Convert(path, Options{OutputDir: dir, Delimiter: ',', Scrubber: scrubber(t,
		"1=name", "Orders!1=word", "Orders!2=email", "'Q1 Sales'!2=email", "1!2=phone")})
	must(t, err)
	people := csvRow(t, dir, "book_People.csv")
	orders := csvRow(t, dir, "book_Orders.csv")
	q1 := csvRow(t, dir, "book_Q1 Sales.csv")
	if people[0] == "Ann" || strings.Contains(people[1], "@") {
		t.Errorf("People = %q: want col 1 scrubbed, col 2 a phone", people)
	}
	if orders[0] == "Ann" || strings.Contains(orders[0], " ") || !strings.Contains(orders[1], "@") || orders[1] == "ann@x.com" {
		t.Errorf("Orders = %q: want a word override and a fake email", orders)
	}
	if q1[0] == "Ann" {
		t.Errorf("Q1 Sales = %q: global rule should still apply", q1)
	}
	if q1[1] != orders[1] {
		t.Errorf("same original email got different fakes across sheets: %q vs %q", q1[1], orders[1])
	}
	if people[0] != q1[0] {
		t.Errorf("same original name got different fakes: %q vs %q", people[0], q1[0])
	}
}

func TestScrubRefErrors(t *testing.T) {
	path := makeNameBook(t)
	cases := map[string]struct {
		spec   string
		sheets []string
		want   string
	}{
		"unknown name":     {"Nope!1=name", nil, `unknown sheet "Nope"`},
		"index too big":    {"4!1=name", nil, `unknown sheet "4"`},
		"index zero":       {"0!1=name", nil, `unknown sheet "0"`},
		"not exported":     {"Orders!1=name", []string{"People"}, "not being exported"},
		"duplicate by idx": {"People!1=name", nil, ""},
	}
	for name, c := range cases {
		specs := []string{c.spec}
		if name == "duplicate by idx" {
			specs = append(specs, "1!1=email")
			c.want = "more than once"
		}
		_, err := Convert(path, Options{OutputDir: t.TempDir(), Delimiter: ',', Sheets: c.sheets, Scrubber: scrubber(t, specs...)})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestSheetNames(t *testing.T) {
	path := makeNameBook(t)
	run := func(sheets, names []string) (string, []string, error) {
		dir := t.TempDir()
		written, err := Convert(path, Options{OutputDir: dir, Delimiter: ',', Sheets: sheets, SheetNames: names})
		files := make([]string, 0, len(written))
		for _, w := range written {
			files = append(files, filepath.Base(w))
		}
		return dir, files, err
	}
	ok := map[string]struct {
		sheets, names []string
		want          []string
	}{
		"by name, csv appended": {nil, []string{"People!people"}, []string{"people.csv", "book_Orders.csv", "book_Q1 Sales.csv"}},
		"by index, csv kept":    {nil, []string{"2!o.CSV"}, []string{"book_People.csv", "o.CSV", "book_Q1 Sales.csv"}},
		"quoted ref":            {nil, []string{"'Q1 Sales'!q"}, []string{"book_People.csv", "book_Orders.csv", "q.csv"}},
		"bare, one sheet":       {[]string{"Orders"}, []string{"mine"}, []string{"mine.csv"}},
		"auto name suffixed":    {nil, []string{"People!book_Orders"}, []string{"book_Orders.csv", "book_Orders_2.csv", "book_Q1 Sales.csv"}},
	}
	for name, c := range ok {
		dir, files, err := run(c.sheets, c.names)
		if err != nil || !reflect.DeepEqual(files, c.want) {
			t.Errorf("%s: files = %v, err = %v; want %v", name, files, err, c.want)
			continue
		}
		for _, f := range files {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	bad := map[string]struct {
		sheets, names []string
		want          string
	}{
		"bare, many sheets": {nil, []string{"mine"}, "use <sheet>!<filename>"},
		"unknown ref":       {nil, []string{"Nope!x"}, `unknown sheet "Nope"`},
		"not exported":      {[]string{"People"}, []string{"Orders!x"}, "not being exported"},
		"same sheet twice":  {nil, []string{"People!a", "1!b"}, "named more than once"},
		"same file":         {nil, []string{"People!a", "Orders!A.csv"}, "both be written"},
		"slash":             {nil, []string{"People!d/x"}, "path separator"},
		"backslash":         {nil, []string{"People!d\\x"}, "path separator"},
		"empty name":        {nil, []string{"People!"}, "empty"},
		"only extension":    {nil, []string{"People!.csv"}, "empty"},
		"empty ref":         {nil, []string{"!x"}, "empty sheet reference"},
	}
	for name, c := range bad {
		if _, _, err := run(c.sheets, c.names); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestResolveRef(t *testing.T) {
	all := []string{"2", "a!b", "Q1 Sales"}
	cases := map[string]string{
		"2":          "2", // an exact name beats the index
		"1":          "2",
		"3":          "Q1 Sales",
		"'a!b'":      "a!b",
		"'Q1 Sales'": "Q1 Sales",
		"Q1 Sales":   "Q1 Sales",
	}
	for ref, want := range cases {
		if got, err := resolveRef(all, ref); err != nil || got != want {
			t.Errorf("resolveRef(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
	for _, ref := range []string{"0", "4", "01", "x", "''"} {
		if _, err := resolveRef(all, ref); err == nil {
			t.Errorf("resolveRef(%q): expected error", ref)
		}
	}
}

func TestSheetEdits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.xlsx")
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetName("Sheet1", "S"))
	must(t, f.SetSheetRow("S", "A1", &[]any{"junk", "junk", "wide"}))
	must(t, f.SetSheetRow("S", "A2", &[]any{"id", "name"}))
	must(t, f.SetSheetRow("S", "A3", &[]any{"1", "Ann"}))
	must(t, f.SetSheetRow("S", "A4", &[]any{"2", "Bob"}))
	must(t, f.SaveAs(path))

	tests := []struct {
		name string
		edit SheetEdit
		want string
	}{
		// Row 1 is the only wide one, so dropping it narrows the output;
		// indices are original rows, so rows 1 and 4 go and "name" is renamed
		// by its pre-rename text.
		{
			"skip and delete union",
			SheetEdit{SkipRows: 1, DeleteRows: []int{1, 4}, Headers: []HeaderText{
				{Column: scrub.Column{Header: "name"}, Text: "who"}, {Column: scrub.Column{Index: 1}, Text: "key"},
			}},
			"key,who\n1,Ann\n",
		},
		{"everything removed", SheetEdit{SkipRows: 9}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			_, err := Convert(path, Options{OutputDir: out, Delimiter: ',', SheetEdits: map[string]SheetEdit{"1": tc.edit}})
			must(t, err)
			got, _ := os.ReadFile(filepath.Join(out, "book_S.csv")) //nolint:gosec // test file
			if string(got) != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("rename runs after scrub", func(t *testing.T) {
		out := t.TempDir()
		sc := scrubber(t, "2=word")
		_, err := Convert(path, Options{OutputDir: out, Delimiter: ',', Scrubber: sc, SheetEdits: map[string]SheetEdit{
			"S": {SkipRows: 1, Headers: []HeaderText{{Column: scrub.Column{Index: 2}, Text: "who"}}},
		}})
		must(t, err)
		header := strings.SplitN(readFile(t, filepath.Join(out, "book_S.csv")), "\n", 2)[0]
		if header != "id,who" {
			t.Errorf("header = %q, want renamed after scrubbing", header)
		}
	})

	t.Run("unknown header errors", func(t *testing.T) {
		_, err := Convert(path, Options{OutputDir: t.TempDir(), Delimiter: ',', SheetEdits: map[string]SheetEdit{
			"S": {Headers: []HeaderText{{Column: scrub.Column{Header: "name"}, Text: "x"}}},
		}})
		if err == nil || !strings.Contains(err.Error(), `no column has the header "name"`) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestDateStepReadsStoredDates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.xlsx")
	f := excelize.NewFile()
	when := time.Date(1915, 1, 15, 13, 30, 0, 0, time.UTC)
	custom := "dd/mm/yyyy"
	short, _ := f.NewStyle(&excelize.Style{NumFmt: 14}) // shown by excelize as 01-15-15
	own, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &custom})
	for _, c := range []struct {
		cell  string
		value any
		style int
	}{
		{"A1", "Junk", 0},
		{"A2", "When", 0},
		{"A3", when, short},
		{"A4", when, own},
		{"A5", "15/01/1915", 0},
		{"A6", "soon", 0},
	} {
		must(t, f.SetCellValue("Sheet1", c.cell, c.value))
		if c.style != 0 {
			must(t, f.SetCellStyle("Sheet1", c.cell, c.cell, c.style))
		}
	}
	must(t, f.SaveAs(path))
	must(t, f.Close())

	sc, err := scrub.New(nil, nil)
	must(t, err)
	step, err := scrub.Date("%Y-%m-%d %H:%M", []string{"%d/%m/%Y"})
	must(t, err)
	must(t, sc.AddRule("", scrub.Column{Header: "When"}, []scrub.Step{step}))
	_, err = Convert(path, Options{
		OutputDir: dir, Delimiter: ',', Scrubber: sc, SkipFirst: true,
		SheetEdits: map[string]SheetEdit{"Sheet1": {SkipRows: 1}},
	})
	must(t, err)
	want := "When\n1915-01-15 13:30\n1915-01-15 13:30\n1915-01-15 00:00\n\n"
	if got := readFile(t, filepath.Join(dir, "d_Sheet1.csv")); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
