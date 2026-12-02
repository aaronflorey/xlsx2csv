// Package config loads a Pkl config file (see docs/config.md) into one
// convert job per workbook.
package config

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/aaronflorey/xlsx2csv/internal/convert"
	"github.com/aaronflorey/xlsx2csv/internal/scrub"

	"github.com/apple/pkl-go/pkl"
)

// schema is served to configs under the xlsx2csv: scheme, so they can write
// `amends "xlsx2csv:/Config.pkl"` and `import "xlsx2csv:/steps.pkl"`.
//
//go:embed Config.pkl steps.pkl
var schema embed.FS

// Overrides replace the config's top-level values; nil means keep the config's.
// Files that set their own value are unaffected, since they never inherit it.
type Overrides struct {
	Password  *string
	OutputDir *string // relative to the working directory
	Delimiter *string
	Seed      *int64
}

// Job is one workbook to convert.
type Job struct {
	Input   string
	Options convert.Options
}

type fileSpec struct {
	Input      string            `pkl:"input"`
	Password   *string           `pkl:"password"`
	OutputDir  string            `pkl:"outputDir"`
	Delimiter  string            `pkl:"delimiter"`
	SkipHeader bool              `pkl:"skipHeader"`
	OnlyFilled bool              `pkl:"onlyFilled"`
	Select     []any             `pkl:"select"`
	Columns    map[any][]any     `pkl:"columns"`
	Sheets     map[any]sheetSpec `pkl:"sheets"`
}

type sheetSpec struct {
	FileName   *string        `pkl:"fileName"`
	Columns    map[any][]any  `pkl:"columns"`
	SkipRows   int            `pkl:"skipRows"`
	DeleteRows any            `pkl:"deleteRows"`
	Headers    map[any]string `pkl:"headers"`
}

type configSpec struct {
	seed  *int64
	files []fileSpec
}

type replaceSpec struct {
	Find        string `pkl:"find"`
	Replacement string `pkl:"replacement"`
}

type regexSpec struct {
	Pattern     string `pkl:"pattern"`
	Replacement string `pkl:"replacement"`
}

type fakeSpec struct {
	Kind   string  `pkl:"kind"`
	Format *string `pkl:"format"`
}

type dateSpec struct {
	Format string   `pkl:"format"`
	From   []string `pkl:"from"`
}

type boundsSpec struct {
	Min   *float64 `pkl:"min"`
	Max   *float64 `pkl:"max"`
	Clamp bool     `pkl:"clamp"`
}

var registerOnce sync.Once

// Load evaluates the Pkl config at path with the pkl binary and returns its
// jobs, all sharing one fake-data source. Relative input and output paths
// resolve against the config file's directory.
func Load(ctx context.Context, path string, over Overrides) ([]Job, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	spec, err := evaluate(ctx, abs, over)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	base, err := scrub.New(nil, spec.seed)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	jobs := make([]Job, len(spec.files))
	for i, f := range spec.files {
		if jobs[i], err = buildJob(filepath.Dir(abs), f, base.Fork()); err != nil {
			return nil, fmt.Errorf("config %s: files[%d] (%s): %w", path, i, f.Input, err)
		}
	}
	return jobs, nil
}

// evaluate runs pkl on a wrapper module that amends the config and pins any
// overridden top-level values, which the files inherit lazily.
func evaluate(ctx context.Context, abs string, over Overrides) (*configSpec, error) {
	registerOnce.Do(func() {
		pkl.RegisterMappingFor[replaceSpec]("xlsx2csv.Config#Replace")
		pkl.RegisterMappingFor[regexSpec]("xlsx2csv.Config#RegexReplace")
		pkl.RegisterMappingFor[fakeSpec]("xlsx2csv.Config#Fake")
		pkl.RegisterMappingFor[boundsSpec]("xlsx2csv.Config#Bounds")
		pkl.RegisterMappingFor[dateSpec]("xlsx2csv.Config#Date")
	})
	props := map[string]string{}
	var src strings.Builder
	fmt.Fprintf(&src, "amends %q\n", (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String())
	for name, val := range map[string]*string{"password": over.Password, "outputDir": over.OutputDir, "delimiter": over.Delimiter} {
		if val != nil {
			props[name] = *val
			fmt.Fprintf(&src, "%s = read(\"prop:%s\")\n", name, name)
		}
	}
	if over.Seed != nil {
		props["seed"] = strconv.FormatInt(*over.Seed, 10)
		src.WriteString("seed = read(\"prop:seed\").toInt()\n")
	}
	ev, err := pkl.NewEvaluator(ctx, pkl.PreconfiguredOptions, pkl.WithFs(schema, "xlsx2csv"), func(o *pkl.EvaluatorOptions) { o.Properties = props })
	if err != nil {
		return nil, fmt.Errorf("start pkl (install it from https://pkl-lang.org or set PKL_EXEC): %w", err)
	}
	defer func() { _ = ev.Close() }()
	var spec configSpec
	source := pkl.TextSource(src.String())
	// Two expressions rather than one module decode: the module has more
	// properties than the Go side needs, and pkl-go logs each unmatched one.
	if err := ev.EvaluateExpression(ctx, source, "files", &spec.files); err != nil {
		return nil, err //nolint:wrapcheck // pkl errors already name the offending file and line
	}
	if err := ev.EvaluateExpression(ctx, source, "seed", &spec.seed); err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	return &spec, nil
}

func buildJob(dir string, f fileSpec, sc *scrub.Scrubber) (Job, error) {
	delim := []rune(f.Delimiter)
	if len(delim) != 1 {
		return Job{}, fmt.Errorf("delimiter must be a single character, got %q", f.Delimiter)
	}
	sc.OnlyFilled = f.OnlyFilled
	opts := convert.Options{
		OutputDir: inDir(dir, f.OutputDir),
		Delimiter: delim[0],
		Scrubber:  sc,
		SkipFirst: f.SkipHeader,
	}
	if f.Password != nil {
		opts.Password = *f.Password
	}
	for _, ref := range f.Select {
		text, err := sheetRef(ref)
		if err != nil {
			return Job{}, fmt.Errorf("select: %w", err)
		}
		opts.Select = append(opts.Select, text)
	}
	if err := addColumns(sc, "", "", f.Columns); err != nil {
		return Job{}, err
	}
	for key, sheet := range f.Sheets {
		ref, err := sheetRef(key)
		if err != nil {
			return Job{}, fmt.Errorf("sheets: %w", err)
		}
		if sheet.FileName != nil {
			// Names are handed to convert as "<ref>!<name>", split at the last "!".
			if strings.Contains(*sheet.FileName, "!") {
				return Job{}, fmt.Errorf("sheet %q: fileName must not contain \"!\"", ref)
			}
			opts.SheetNames = append(opts.SheetNames, ref+"!"+*sheet.FileName)
		}
		edit, err := sheetEdit(sheet)
		if err != nil {
			return Job{}, fmt.Errorf("sheet %q: %w", ref, err)
		}
		if opts.SheetEdits == nil {
			opts.SheetEdits = map[string]convert.SheetEdit{}
		}
		opts.SheetEdits[ref] = edit
		if err := addColumns(sc, ref, fmt.Sprintf("sheet %q: ", ref), sheet.Columns); err != nil {
			return Job{}, err
		}
	}
	return Job{Input: inDir(dir, f.Input), Options: opts}, nil
}

func sheetEdit(sheet sheetSpec) (convert.SheetEdit, error) {
	edit := convert.SheetEdit{SkipRows: sheet.SkipRows}
	switch d := sheet.DeleteRows.(type) {
	case nil:
	case int:
		edit.DeleteRows = []int{d}
	case []any:
		for _, item := range d {
			n, ok := item.(int)
			if !ok {
				return edit, fmt.Errorf("deleteRows: unsupported row %v", item)
			}
			edit.DeleteRows = append(edit.DeleteRows, n)
		}
	default:
		return edit, fmt.Errorf("deleteRows: unsupported value %v", d)
	}
	for key, text := range sheet.Headers {
		col, err := columnRef(key)
		if err != nil {
			return edit, fmt.Errorf("headers: %w", err)
		}
		edit.Headers = append(edit.Headers, convert.HeaderText{Column: col, Text: text})
	}
	return edit, nil
}

// addColumns registers each column's steps on the sheet ref ("" for every
// sheet). where prefixes errors.
func addColumns(sc *scrub.Scrubber, ref, where string, columns map[any][]any) error {
	for key, list := range columns {
		col, err := columnRef(key)
		if err != nil {
			return fmt.Errorf("%scolumns: %w", where, err)
		}
		steps, err := buildSteps(list)
		if err != nil {
			return fmt.Errorf("%scolumn %v: %w", where, key, err)
		}
		if err := sc.AddRule(ref, col, steps); err != nil {
			return fmt.Errorf("%s%w", where, err)
		}
	}
	return nil
}

func buildSteps(list []any) ([]scrub.Step, error) {
	steps := make([]scrub.Step, len(list))
	for i, item := range list {
		var err error
		switch s := item.(type) {
		case replaceSpec:
			steps[i] = scrub.Replace(s.Find, s.Replacement)
		case regexSpec:
			steps[i], err = scrub.RegexReplace(s.Pattern, s.Replacement)
		case fakeSpec:
			steps[i], err = scrub.Fake(s.Kind, s.Format)
		case boundsSpec:
			steps[i] = scrub.Bounds(s.Min, s.Max, s.Clamp)
		case dateSpec:
			steps[i], err = scrub.Date(s.Format, s.From)
		default:
			err = fmt.Errorf("unsupported step %T", item)
		}
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return steps, nil
}

// sheetRef renders a sheet name or 1-based index as convert expects it.
func sheetRef(ref any) (string, error) {
	switch r := ref.(type) {
	case string:
		if r == "" {
			return "", errors.New("empty sheet name")
		}
		return r, nil
	case int:
		if r < 1 {
			return "", fmt.Errorf("sheet index must be >= 1, got %d", r)
		}
		return strconv.Itoa(r), nil
	}
	return "", fmt.Errorf("unsupported sheet reference %v", ref)
}

func columnRef(ref any) (scrub.Column, error) {
	switch r := ref.(type) {
	case string:
		if r == "" {
			return scrub.Column{}, errors.New("empty header name")
		}
		return scrub.Column{Header: r}, nil
	case int:
		if r < 1 {
			return scrub.Column{}, fmt.Errorf("column index must be >= 1, got %d", r)
		}
		return scrub.Column{Index: r}, nil
	}
	return scrub.Column{}, fmt.Errorf("unsupported column reference %v", ref)
}

func inDir(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}
