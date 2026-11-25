package convert

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestRowsPaddedToSheetWidth(t *testing.T) {
	tests := []struct {
		name  string
		build func(f *excelize.File, s string)
		want  string
	}{
		{"blank cell in the middle", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", nil, "c"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"x"}))
		}, "a,,c\nx,,\n"},
		{"styled empty trailing column", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "b"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"c", "d"}))
			style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
			if err != nil {
				t.Fatal(err)
			}
			must(t, f.SetCellStyle(s, "C1", "C2", style))
			// excelize does not maintain the dimension; declare it as Excel would.
			must(t, f.SetSheetDimension(s, "A1:C2"))
		}, "a,b,\nc,d,\n"},
		{"empty row in the middle", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a", "b", "c"}))
			must(t, f.SetSheetRow(s, "A3", &[]any{nil, nil, nil, "d"}))
		}, "a,b,c,\n,,,\n,,,d\n"},
		{"dimension unusable falls back to longest row", func(f *excelize.File, s string) {
			must(t, f.SetSheetRow(s, "A1", &[]any{"a"}))
			must(t, f.SetSheetRow(s, "A2", &[]any{"b", "c"}))
			must(t, f.SetSheetDimension(s, "A1"))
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

func TestDimensionWidth(t *testing.T) {
	for dim, want := range map[string]int{"A1:F20": 6, "B2:AA3": 27, "A1": 0, "": 0, "A1:??": 0} {
		if got := dimensionWidth(dim); got != want {
			t.Errorf("dimensionWidth(%q) = %d, want %d", dim, got, want)
		}
	}
}
