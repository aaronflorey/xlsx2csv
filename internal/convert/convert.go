// Package convert writes each sheet of an .xlsx workbook to its own CSV file.
package convert

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"xlsx2csv/internal/scrub"

	"github.com/xuri/excelize/v2"
)

// Options controls a conversion.
type Options struct {
	Password  string
	OutputDir string
	Delimiter rune
	Sheets    []string        // empty means every sheet
	Scrubber  *scrub.Scrubber // nil means no scrubbing
	SkipFirst bool            // leave row 1 unscrubbed
}

// Convert writes one CSV per selected sheet and returns the paths written.
// On error, the paths written before the failure are still returned.
func Convert(path string, opts Options) (written []string, err error) {
	f, err := excelize.OpenFile(path, excelize.Options{Password: opts.Password})
	if err != nil {
		return nil, openError(path, opts.Password, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close %s: %w", path, cerr)
		}
	}()

	sheets, err := selectSheets(f.GetSheetList(), opts.Sheets)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(opts.OutputDir, 0o750); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}

	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	used := map[string]bool{}
	for _, sheet := range sheets {
		out := filepath.Join(opts.OutputDir, uniqueName(base+"_"+sanitize(sheet), used)+".csv")
		rows, err := f.GetRows(sheet)
		if err != nil {
			return written, fmt.Errorf("read sheet %q: %w", sheet, err)
		}
		dim, err := f.GetSheetDimension(sheet)
		if err != nil {
			return written, fmt.Errorf("read dimension of sheet %q: %w", sheet, err)
		}
		padRows(rows, dimensionWidth(dim))
		if opts.Scrubber != nil {
			opts.Scrubber.Apply(rows, opts.SkipFirst)
		}
		if err := writeCSV(out, rows, opts.Delimiter); err != nil {
			return written, fmt.Errorf("write sheet %q: %w", sheet, err)
		}
		written = append(written, out)
	}
	return written, nil
}

func openError(path, password string, err error) error {
	if errors.Is(err, excelize.ErrWorkbookPassword) {
		return fmt.Errorf("%s: incorrect password (use --password or XLSX2CSV_PASSWORD)", path)
	}
	if password == "" && isEncrypted(path) {
		return fmt.Errorf("%s: file is password-protected; supply the password with --password or XLSX2CSV_PASSWORD", path)
	}
	return fmt.Errorf("open %s: %w", path, err)
}

// isEncrypted reports whether the file starts with the OLE compound-file
// signature, which is how Office wraps encrypted .xlsx files (plain ones are zips).
func isEncrypted(path string) bool {
	f, err := os.Open(path) //nolint:gosec // opening the user-supplied input file is the purpose of the CLI
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	var magic [8]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && magic == [8]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
}

// selectSheets returns all sheets when wanted is empty, otherwise the wanted
// ones in workbook order, erroring on any name that does not exist.
func selectSheets(all, wanted []string) ([]string, error) {
	if len(wanted) == 0 {
		return all, nil
	}
	want := map[string]bool{}
	for _, w := range wanted {
		if !contains(all, w) {
			return nil, fmt.Errorf("unknown sheet %q (available: %s)", w, strings.Join(all, ", "))
		}
		want[w] = true
	}
	var out []string
	for _, s := range all {
		if want[s] {
			out = append(out, s)
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// sanitize replaces characters that are invalid in filenames on common platforms.
func sanitize(name string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	return strings.TrimRight(clean, ". ")
}

// uniqueName returns name, or name_2, name_3, ... if already used
// (compared case-insensitively, as common filesystems do).
func uniqueName(name string, used map[string]bool) string {
	candidate := name
	for i := 2; used[strings.ToLower(candidate)]; i++ {
		candidate = fmt.Sprintf("%s_%d", name, i)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// dimensionWidth returns the column count of a sheet dimension such as
// "A1:F20", or 0 when it is empty, a single cell, or unparsable.
func dimensionWidth(dim string) int {
	_, end, found := strings.Cut(dim, ":")
	if !found {
		return 0
	}
	col, _, err := excelize.CellNameToCoordinates(end)
	if err != nil {
		return 0
	}
	return col
}

// padRows extends every row in place with empty fields to the larger of
// minWidth and the longest row. GetRows trims trailing empty cells, so rows
// would otherwise have differing field counts.
func padRows(rows [][]string, minWidth int) {
	width := minWidth
	for _, r := range rows {
		width = max(width, len(r))
	}
	for i, r := range rows {
		if len(r) < width {
			rows[i] = append(r, make([]string, width-len(r))...)
		}
	}
}

func writeCSV(path string, rows [][]string, delim rune) (err error) {
	file, err := os.Create(path) //nolint:gosec // writing to the user-chosen output directory is the purpose of the CLI
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close %s: %w", path, cerr)
		}
	}()
	w := csv.NewWriter(file)
	w.Comma = delim
	w.UseCRLF = false
	// Rows may have different lengths: GetRows trims trailing empty cells.
	if err := w.WriteAll(rows); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := w.Error(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
