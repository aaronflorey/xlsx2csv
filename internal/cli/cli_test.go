package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

const testPassword = "s3cret"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // test reads a file it created
	must(t, err)
	return string(b)
}

func TestCommandEnvPasswordAndDelimiter(t *testing.T) {
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetName("Sheet1", "People"))
	must(t, f.SetSheetRow("People", "A1", &[]any{"name", "note"}))
	enc := filepath.Join(dir, "secret.xlsx")
	must(t, f.SaveAs(enc, excelize.Options{Password: testPassword}))

	out := t.TempDir()
	t.Setenv("XLSX2CSV_PASSWORD", testPassword)
	cmd := NewRootCmd("test")
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetArgs([]string{"-o", out, "-s", "People", enc})
	must(t, cmd.Execute())
	if want := filepath.Join(out, "secret_People.csv") + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}

	cmd = NewRootCmd("test")
	cmd.SetArgs([]string{"-d", "ab", "-o", out, enc})
	if err := cmd.Execute(); err == nil {
		t.Error("multi-char delimiter should error")
	}
}

func TestEnvDelimiter(t *testing.T) {
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetRow("Sheet1", "A1", &[]any{"a", "b"}))
	path := filepath.Join(dir, "w.xlsx")
	must(t, f.SaveAs(path))

	t.Setenv("XLSX2CSV_DELIMITER", ";")
	cmd := NewRootCmd("test")
	cmd.SetOut(&strings.Builder{})
	cmd.SetArgs([]string{"-o", dir, path})
	must(t, cmd.Execute())
	if got := readFile(t, filepath.Join(dir, "w_Sheet1.csv")); got != "a;b\n" {
		t.Errorf("got %q", got)
	}
}

func TestVersionFlag(t *testing.T) {
	cmd := NewRootCmd("1.2.3")
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetArgs([]string{"--version"})
	must(t, cmd.Execute())
	if !strings.Contains(stdout.String(), "1.2.3") {
		t.Errorf("version output = %q", stdout.String())
	}
}

func TestConvertScrubEndToEnd(t *testing.T) {
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetName("Sheet1", "People"))
	must(t, f.SetSheetRow("People", "A1", &[]any{"name", "email", "id"}))
	must(t, f.SetSheetRow("People", "A2", &[]any{"Ann", "ann@x.com", "1"}))
	must(t, f.SetSheetRow("People", "A3", &[]any{"Ann", "", "2"}))
	path := filepath.Join(dir, "book.xlsx")
	must(t, f.SaveAs(path))

	cmd := NewRootCmd("test")
	out := t.TempDir()
	cmd.SetArgs([]string{"--scrub", "1=name", "--scrub", "2=email", "--skip", "--seed", "42", "-o", out, path})
	cmd.SetOut(&strings.Builder{})
	must(t, cmd.Execute())
	lines := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(out, "book_People.csv"))), "\n")
	if len(lines) != 3 || lines[0] != "name,email,id" {
		t.Fatalf("lines = %q", lines)
	}
	r2, r3 := strings.Split(lines[1], ","), strings.Split(lines[2], ",")
	if r2[0] == "Ann" || r2[0] != r3[0] || !strings.Contains(r2[1], "@") || r3[1] != "" || r2[2] != "1" || r3[2] != "2" {
		t.Errorf("rows = %q", lines[1:])
	}

	bad := NewRootCmd("test")
	bad.SetArgs([]string{"--scrub", "1=bogus", "-o", t.TempDir(), path})
	if err := bad.Execute(); err == nil {
		t.Error("expected error for unknown type")
	}
}

func TestScrubFromEnvironment(t *testing.T) {
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetRow("Sheet1", "A1", &[]any{"Ann", "ann@x.com", "555"}))
	path := filepath.Join(dir, "book.xlsx")
	must(t, f.SaveAs(path))

	for _, env := range []string{"1=name,2=email", "1=name, 2=email 3=phone"} {
		t.Setenv("XLSX2CSV_SCRUB", env)
		cmd := NewRootCmd("test")
		out := t.TempDir()
		cmd.SetArgs([]string{"--seed", "0", "-o", out, path})
		cmd.SetOut(&strings.Builder{})
		must(t, cmd.Execute())
		fields := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(out, "book_Sheet1.csv"))), ",")
		if len(fields) != 3 || fields[0] == "Ann" || !strings.Contains(fields[1], "@") || fields[1] == "ann@x.com" {
			t.Errorf("XLSX2CSV_SCRUB=%q: fields = %q", env, fields)
		}
		if (fields[2] == "555") != !strings.Contains(env, "3=phone") {
			t.Errorf("XLSX2CSV_SCRUB=%q: column 3 = %q", env, fields[2])
		}
	}
}

func TestScrubFormatFromEnvironment(t *testing.T) {
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetRow("Sheet1", "A1", &[]any{"Ann Lee", "Ann Lee"}))
	path := filepath.Join(dir, "book.xlsx")
	must(t, f.SaveAs(path))

	t.Setenv("XLSX2CSV_SCRUB", "1=datetime:%Y-%m-%d_%H:%M 2=name")
	cmd := NewRootCmd("test")
	out := t.TempDir()
	cmd.SetArgs([]string{"--seed", "42", "-o", out, path})
	cmd.SetOut(&strings.Builder{})
	must(t, cmd.Execute())
	if got, want := strings.TrimSpace(readFile(t, filepath.Join(out, "book_Sheet1.csv"))), `1978-05-20 12:57,Lizzie Stephens`; got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
}

func TestOnlyFilledEndToEnd(t *testing.T) {
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetRow("Sheet1", "A1", &[]any{"Ann", "1"}))
	must(t, f.SetSheetRow("Sheet1", "A2", &[]any{" \t", "2"}))
	path := filepath.Join(dir, "book.xlsx")
	must(t, f.SaveAs(path))

	run := func(args ...string) []string {
		out := t.TempDir()
		cmd := NewRootCmd("test")
		cmd.SetArgs(append(args, "--scrub", "1=word", "--seed", "1", "-o", out, path))
		cmd.SetOut(&strings.Builder{})
		must(t, cmd.Execute())
		return strings.Split(strings.TrimRight(readFile(t, filepath.Join(out, "book_Sheet1.csv")), "\n"), "\n")
	}

	if lines := run("--only-filled"); lines[0] == "Ann,1" || lines[1] != "\" \t\",2" {
		t.Errorf("--only-filled: lines = %q", lines)
	}
	if lines := run(); lines[1] == "\" \t\",2" {
		t.Errorf("default: whitespace cell not scrubbed: %q", lines)
	}

	t.Setenv("XLSX2CSV_ONLY_FILLED", "true")
	if lines := run(); lines[1] != "\" \t\",2" {
		t.Errorf("env: lines = %q", lines)
	}
}

func TestSheetScopedScrubAndSheetNameEndToEnd(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetName("Sheet1", "People"))
	_, err := f.NewSheet("Orders")
	must(t, err)
	for _, s := range []string{"People", "Orders"} {
		must(t, f.SetSheetRow(s, "A1", &[]any{"Ann", "ann@x.com"}))
	}
	path := filepath.Join(t.TempDir(), "book.xlsx")
	must(t, f.SaveAs(path))

	out := t.TempDir()
	var stdout strings.Builder
	cmd := NewRootCmd("test")
	cmd.SetArgs([]string{"--scrub", "Orders!1=name", "--scrub", "2!2=email", "--sheet-name", "People!ppl", "--sheet-name", "2!orders.csv", "--seed", "1", "-o", out, path})
	cmd.SetOut(&stdout)
	must(t, cmd.Execute())
	if want := filepath.Join(out, "ppl.csv") + "\n" + filepath.Join(out, "orders.csv") + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(out, "ppl.csv"))); got != "Ann,ann@x.com" {
		t.Errorf("People should be untouched, got %q", got)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(out, "orders.csv"))); strings.HasPrefix(got, "Ann,") || strings.Contains(got, "ann@x.com") {
		t.Errorf("Orders should be scrubbed, got %q", got)
	}
}

func TestSheetNameFromEnvironment(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetCellValue("Sheet1", "A1", "x"))
	path := filepath.Join(t.TempDir(), "book.xlsx")
	must(t, f.SaveAs(path))
	t.Setenv("XLSX2CSV_SHEET_NAME", "renamed")
	out := t.TempDir()
	cmd := NewRootCmd("test")
	cmd.SetArgs([]string{"-o", out, path})
	cmd.SetOut(&strings.Builder{})
	must(t, cmd.Execute())
	if got := readFile(t, filepath.Join(out, "renamed.csv")); got != "x\n" {
		t.Errorf("renamed.csv = %q", got)
	}
}

func TestConfigFlagConflicts(t *testing.T) {
	for name, args := range map[string][]string{
		"positional input": {"--config", "c.pkl", "book.xlsx"},
		"scrub":            {"--config", "c.pkl", "--scrub", "1=name"},
		"sheet":            {"--config", "c.pkl", "-s", "People"},
		"skip":             {"--config", "c.pkl", "--skip"},
	} {
		cmd := NewRootCmd("test")
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestConfigRequiresPkl(t *testing.T) {
	t.Setenv("PKL_EXEC", filepath.Join(t.TempDir(), "no-such-pkl"))
	cmd := NewRootCmd("test")
	cmd.SetArgs([]string{"--config", "c.pkl"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "https://pkl-lang.org") {
		t.Errorf("err = %v, want install hint", err)
	}
}

func TestConfigOutputDirFlagOverridesTopLevel(t *testing.T) {
	if _, err := exec.LookPath("pkl"); err != nil {
		t.Skip("pkl not installed")
	}
	dir := t.TempDir()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	must(t, f.SetSheetRow("Sheet1", "A1", &[]any{"a", "b"}))
	must(t, f.SaveAs(filepath.Join(dir, "book.xlsx")))
	cfg := filepath.Join(dir, "c.pkl")
	must(t, os.WriteFile(cfg, []byte("amends \"xlsx2csv:/Config.pkl\"\noutputDir = \"fromconfig\"\nfiles { new { input = \"book.xlsx\" } }\n"), 0o600))

	run := func(args ...string) string {
		var stdout bytes.Buffer
		cmd := NewRootCmd("test")
		cmd.SetOut(&stdout)
		cmd.SetArgs(append([]string{"--config", cfg}, args...))
		must(t, cmd.Execute())
		return strings.TrimSpace(stdout.String())
	}
	if got, want := run(), filepath.Join(dir, "fromconfig", "book_Sheet1.csv"); got != want {
		t.Errorf("config outputDir: got %q, want %q", got, want)
	}
	t.Chdir(dir)
	if got := run("-o", "flagdir", "-d", ";"); got != filepath.Join(dir, "flagdir", "book_Sheet1.csv") {
		t.Errorf("-o should win and resolve against the working directory: got %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "flagdir", "book_Sheet1.csv")); got != "a;b\n" {
		t.Errorf("-d should win: got %q", got)
	}
}

func TestInspectRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.xlsx")
	f := excelize.NewFile()
	must(t, f.SetSheetName("Sheet1", "People"))
	_, err := f.NewSheet("Other")
	must(t, err)
	short, err := f.NewStyle(&excelize.Style{NumFmt: 14})
	must(t, err)
	must(t, f.SetSheetRow("People", "A2", &[]any{"2024-01-15 ", time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)}))
	must(t, f.SetCellStyle("People", "B2", "B2", short))
	must(t, f.SaveAs(path))
	must(t, f.Close())

	var out strings.Builder
	cmd := NewRootCmd("test")
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"inspect", "-s", "1", path, "2"})
	must(t, cmd.Execute())
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 ||
		strings.Join(strings.Fields(lines[1]), " ") != `A2 s (shared string) "2024-01-15 " "2024-01-15 " 0` ||
		strings.Join(strings.Fields(lines[2]), " ") != `B2 n (number) "01-15-24" "45306" 14` {
		t.Errorf("output:\n%s", out.String())
	}

	bad := NewRootCmd("test")
	bad.SetArgs([]string{"inspect", path, "9"})
	if err := bad.Execute(); err == nil || !strings.Contains(err.Error(), `sheet "People" has 2 rows`) {
		t.Errorf("err = %v", err)
	}
}
