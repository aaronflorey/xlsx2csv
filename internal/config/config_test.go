package config

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aaronflorey/xlsx2csv/internal/convert"

	"github.com/xuri/excelize/v2"
)

func writeWorkbook(t *testing.T, path string, sheets map[string][][]any) {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	first := true
	for _, name := range []string{"Customers", "Orders", "Legacy"} {
		rows, ok := sheets[name]
		if !ok {
			continue
		}
		if first {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				t.Fatal(err)
			}
			first = false
		} else if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
		for i, row := range rows {
			cell, _ := excelize.CoordinatesToCellName(1, i+1)
			if err := f.SetSheetRow(name, cell, &row); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// run loads a config in a temp dir holding two workbooks and converts every
// job, returning the dir and the CSV contents by relative path.
func run(t *testing.T, cfg string, over Overrides) (map[string]string, error) {
	t.Helper()
	if _, err := exec.LookPath("pkl"); err != nil {
		t.Skip("pkl not installed")
	}
	dir := t.TempDir()
	writeWorkbook(t, filepath.Join(dir, "a.xlsx"), map[string][][]any{
		"Customers": {{"Name", "Email", "Phone"}, {"Ann", "ann@x.com", "(555) 010-1234"}, {"Bob", "", "555-0199"}},
		"Orders":    {{"Name", "Status", "Placed"}, {"Ann", "Cancelled", "2024-05-06"}},
	})
	writeWorkbook(t, filepath.Join(dir, "b.xlsx"), map[string][][]any{
		"Legacy": {{"Name", "Note"}, {"Ann", "N/A"}},
	})
	writeFile(t, filepath.Join(dir, "c.pkl"), `amends "xlsx2csv:/Config.pkl"
import "xlsx2csv:/steps.pkl"
`+cfg)
	jobs, err := Load(context.Background(), filepath.Join(dir, "c.pkl"), over)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, job := range jobs {
		written, err := convert.Convert(job.Input, job.Options)
		if err != nil {
			return out, fmt.Errorf("convert: %w", err)
		}
		for _, p := range written {
			b, _ := os.ReadFile(p) //nolint:gosec // test reads files it produced
			rel, _ := filepath.Rel(dir, p)
			out[rel] = string(b)
		}
	}
	return out, nil
}

const exampleConfig = `
outputDir = "out"
seed = 42
skipHeader = true
files {
  new {
    input = "a.xlsx"
    columns { [1] { steps.fake("name") } }
    sheets {
      ["Customers"] {
        fileName = "customers"
        columns {
          ["Email"] { steps.fake("email") }
          ["Phone"] {
            steps.regex(#"[\s().-]"#, "")
            steps.regex(#"^\d+(\d{4})$"#, "******$1")
          }
        }
      }
      [2] {
        columns {
          [1] {}
          ["Status"] { steps.regex(#"(?i)^cancel+ed$"#, "cancelled") }
          [3] { (steps.fake("date")) { format = "%d/%m/%Y" } }
        }
      }
    }
  }
  new {
    input = "b.xlsx"
    outputDir = "out/legacy"
    skipHeader = false
    columns { [2] { steps.replace("N/A", "") } ["Name"] { steps.fake("name") } }
  }
}
`

func TestLoadExampleLikeConfig(t *testing.T) {
	out, err := run(t, exampleConfig, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	cust := strings.Split(strings.TrimSpace(out["out/customers.csv"]), "\n")
	if cust[0] != "Name,Email,Phone" {
		t.Errorf("header should be kept: %q", cust[0])
	}
	if strings.Contains(out["out/customers.csv"], "Ann") || strings.Contains(out["out/customers.csv"], "ann@x.com") {
		t.Errorf("name and email should be faked: %q", out["out/customers.csv"])
	}
	if !strings.HasSuffix(cust[1], ",******1234") || !strings.HasSuffix(cust[2], ",555-0199") && !strings.HasSuffix(cust[2], ",******0199") {
		t.Errorf("phone steps should run in order: %q", cust[1:])
	}
	orders := strings.Split(strings.TrimSpace(out["out/a_Orders.csv"]), "\n")
	if !strings.HasPrefix(orders[1], "Ann,cancelled,") || strings.Contains(orders[1], "2024-05-06") {
		t.Errorf("sheet override keeps column 1, regex status, fake date: %q", orders[1])
	}
	if strings.Count(orders[1], "/") != 2 {
		t.Errorf("date should use the d/m/Y format: %q", orders[1])
	}
	// Same original value, same fake across workbooks; this file faked its header too.
	legacy := strings.Split(strings.TrimSpace(out["out/legacy/b_Legacy.csv"]), "\n")
	if legacy[0] == "Name,Note" || strings.HasSuffix(legacy[1], ",N/A") {
		t.Errorf("legacy: skipHeader=false and Replace: %q", legacy)
	}
	name := strings.SplitN(cust[1], ",", 2)[0]
	if !strings.HasPrefix(strings.SplitN(orders[1], ",", 2)[0], "Ann") || strings.SplitN(legacy[1], ",", 2)[0] != name {
		t.Errorf("Ann should get one fake across files: %q vs %q", name, legacy[1])
	}
}

func TestSkipDeleteRowsAndHeaders(t *testing.T) {
	out, err := run(t, `
outputDir = "out"
skipHeader = true
files {
  new {
    input = "a.xlsx"
    sheets {
      // The first remaining row (Ann) is the header: renamed by name and
      // index, and the rule named after its text still finds its column.
      ["Customers"] {
        skipRows = 1
        headers { ["Ann"] = "first"; [2] = "mail" }
        columns { ["Ann"] { steps.replace("Bob", "Rob") } }
      }
      ["Orders"] { deleteRows = 1 }
    }
  }
  new {
    input = "b.xlsx"
    sheets { ["Legacy"] { deleteRows = new Listing { 2; 1; 40 } } }
  }
}
`, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"out/a_Customers.csv": "first,mail,(555) 010-1234\nRob,,555-0199\n",
		"out/a_Orders.csv":    "Ann,Cancelled,2024-05-06\n",
		"out/b_Legacy.csv":    "",
	}
	for path, content := range want {
		if out[path] != content {
			t.Errorf("%s = %q, want %q", path, out[path], content)
		}
	}
}

func TestEmptyNullExtractHelpers(t *testing.T) {
	out, err := run(t, `
outputDir = "out"
skipHeader = true
files {
  new {
    input = "a.xlsx"
    select { "Customers" }
    columns {
      [1] { steps.extract(#"(\d{4})"#) }
      [2] { steps.empty() }
      [3] { steps.extract(#"(\d{4})"#) }
    }
  }
  new {
    input = "b.xlsx"
    columns { [2] { steps.`+"`null`"+`() } }
  }
}
`, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	// Non-matching "Ann" is unchanged, the email is emptied, the phone becomes its first 4-digit run.
	if want := "Name,Email,Phone\nAnn,,1234\nBob,,0199\n"; out["out/a_Customers.csv"] != want {
		t.Errorf("customers = %q, want %q", out["out/a_Customers.csv"], want)
	}
	if want := "Name,Note\nAnn,\n"; out["out/b_Legacy.csv"] != want {
		t.Errorf("legacy = %q, want %q", out["out/b_Legacy.csv"], want)
	}
}

func TestMinMaxClampHelpers(t *testing.T) {
	out, err := run(t, `
outputDir = "out"
skipHeader = true
files { new {
  input = "a.xlsx"
  select { "Customers" }
  columns {
    [1] { steps.min(100) }
    [2] { steps.max(9.5) }
    [3] { steps.clamp(0, 9.5) }
  }
} }
`, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	// Every Customers value is non-numeric, so each column empties.
	if want := "Name,Email,Phone\n,,\n,,\n"; out["out/a_Customers.csv"] != want {
		t.Errorf("customers = %q, want %q", out["out/a_Customers.csv"], want)
	}
}

func TestDateStep(t *testing.T) {
	out, err := run(t, `
outputDir = "out"
skipHeader = true
files { new {
  input = "a.xlsx"
  select { "Orders" }
  columns { ["Placed"] { (steps.date("%d/%m/%Y")) { from { "%Y-%m-%d" } } } }
} }
`, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Name,Status,Placed\nAnn,Cancelled,06/05/2024\n"; out["out/a_Orders.csv"] != want {
		t.Errorf("orders = %q, want %q", out["out/a_Orders.csv"], want)
	}
}

func TestOverridesReplaceTopLevelValues(t *testing.T) {
	dir := t.TempDir()
	seed := int64(7)
	out, err := run(t, exampleConfig, Overrides{OutputDir: &dir, Seed: &seed})
	if err != nil {
		t.Fatal(err)
	}
	// File 1 inherits the override; file 2 set its own outputDir.
	if _, ok := out["out/legacy/b_Legacy.csv"]; !ok {
		t.Errorf("file that sets outputDir keeps it: %v", keys(out))
	}
	if _, err := os.Stat(filepath.Join(dir, "customers.csv")); err != nil {
		t.Errorf("inherited outputDir should be overridden: %v", err)
	}
}

func keys(m map[string]string) []string {
	return slices.Collect(maps.Keys(m))
}

func TestInvalidConfigs(t *testing.T) {
	file := func(columns string) string {
		return `files { new { input = "a.xlsx"
select { "Customers" }
` + columns + ` } }`
	}
	tests := map[string]struct{ cfg, want string }{
		"bad regex":      {file(`columns { [1] { steps.regex("(", "") } }`), "column 1"},
		"column zero":    {file(`columns { [0] { steps.replace("a", "b") } }`), "column index must be >= 1"},
		"sheet zero":     {file(`sheets { [0] { fileName = "x" } }`), "sheet index must be >= 1"},
		"unknown header": {file(`columns { ["Nope"] { steps.replace("a", "b") } }`), `no column has the header "Nope"`},
		"name and index": {file(`columns { ["Name"] { steps.replace("a", "b") } [1] { steps.replace("a", "c") } }`), "same column"},
		"clamp reversed": {file(`columns { [1] { steps.clamp(5, 1) } }`), "min"},
		"bad date from":  {file(`columns { [1] { (steps.date("%F")) { from { "%Q" } } } }`), "column 1"},
		"unknown sheet":  {file(`sheets { ["Nope"] { fileName = "x" } }`), `unknown sheet "Nope"`},
		"delete zero":    {file(`sheets { ["Customers"] { deleteRows = 0 } }`), "this > 0"},
		"delete in list": {file(`sheets { ["Customers"] { deleteRows = new Listing { 1; 0 } } }`), "this > 0"},
		"negative skip":  {file(`sheets { ["Customers"] { skipRows = -1 } }`), "skipRows"},
		"header unknown": {file(`sheets { ["Customers"] { headers { ["Nope"] = "x" } } }`), `no column has the header "Nope"`},
		"header index":   {file(`sheets { ["Customers"] { headers { [9] = "x" } } }`), "beyond"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, tc.cfg, Overrides{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestDocsExampleLoads(t *testing.T) {
	if _, err := exec.LookPath("pkl"); err != nil {
		t.Skip("pkl not installed")
	}
	// The examples import the schema from GitHub; check them against this
	// checkout's schema, served by the binary, instead.
	examples, err := os.OpenRoot(filepath.Join("..", "..", "docs", "examples"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = examples.Close() }()
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	for _, name := range []string{"xlsx2csv.pkl", "pii.pkl"} {
		src, err := examples.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src = []byte(strings.ReplaceAll(string(src), "https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/", "xlsx2csv:/"))
		if err := dir.WriteFile(name, src, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := Load(context.Background(), filepath.Join(dir.Name(), "xlsx2csv.pkl"), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || !strings.HasSuffix(jobs[1].Input, filepath.Join("data", "legacy.xlsx")) {
		t.Errorf("jobs = %+v", jobs)
	}
}
