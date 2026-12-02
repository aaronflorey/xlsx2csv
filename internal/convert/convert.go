// Package convert writes each sheet of an .xlsx workbook to its own CSV file.
package convert

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/aaronflorey/xlsx2csv/internal/scrub"

	"github.com/xuri/excelize/v2"
)

// Options controls a conversion.
type Options struct {
	Password  string
	OutputDir string
	Delimiter rune
	Sheets    []string        // empty means every sheet
	Select    []string        // like Sheets, but each is a sheet name or 1-based index
	Scrubber  *scrub.Scrubber // nil means no scrubbing
	SkipFirst bool            // leave row 1 unscrubbed

	// SheetNames are "[<sheetref>!]<filename>" output names; the ref may be
	// omitted only when exactly one sheet is exported.
	SheetNames []string

	// SheetEdits are per-sheet row and header edits keyed by raw sheet ref
	// (a name or 1-based index).
	SheetEdits map[string]SheetEdit
}

// SheetEdit removes rows and renames header cells. Row numbers are 1-based
// and refer to the sheet as stored.
type SheetEdit struct {
	SkipRows   int
	DeleteRows []int
	Headers    []HeaderText
}

// HeaderText replaces the header cell of Column with Text.
type HeaderText struct {
	Column scrub.Column
	Text   string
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

	wanted := opts.Sheets
	for _, ref := range opts.Select {
		sheet, rerr := resolveRef(f.GetSheetList(), ref)
		if rerr != nil {
			return nil, fmt.Errorf("select: %w", rerr)
		}
		wanted = append(wanted, sheet)
	}
	sheets, err := selectSheets(f.GetSheetList(), wanted)
	if err != nil {
		return nil, err
	}
	if err := bindScrubber(opts.Scrubber, f.GetSheetList(), sheets); err != nil {
		return nil, err
	}
	custom, err := customFileNames(f.GetSheetList(), sheets, opts.SheetNames)
	if err != nil {
		return nil, err
	}
	edits, err := resolveEdits(f.GetSheetList(), sheets, opts.SheetEdits)
	if err != nil {
		return nil, err
	}
	readStored := opts.Scrubber != nil && opts.Scrubber.NeedsStored()
	if readStored {
		props, err := f.GetWorkbookProps()
		if err != nil {
			return nil, fmt.Errorf("read workbook properties: %w", err)
		}
		opts.Scrubber.Date1904 = props.Date1904 != nil && *props.Date1904
	}
	if err := os.MkdirAll(opts.OutputDir, 0o750); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}

	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	used := map[string]bool{}
	for _, name := range custom {
		used[strings.ToLower(strings.TrimSuffix(name, csvExt(name)))] = true
	}
	for _, sheet := range sheets {
		name, isCustom := custom[sheet]
		if !isCustom {
			name = uniqueName(base+"_"+sanitize(sheet), used) + ".csv"
		}
		out := filepath.Join(opts.OutputDir, name)
		rows, err := f.GetRows(sheet)
		if err != nil {
			return written, fmt.Errorf("read sheet %q: %w", sheet, err)
		}
		edit := edits[sheet]
		rows = edit.dropRows(rows)
		fitRows(rows)
		var stored [][]string
		if readStored {
			if stored, err = f.GetRows(sheet, excelize.Options{RawCellValue: true}); err != nil {
				return written, fmt.Errorf("read sheet %q: %w", sheet, err)
			}
			stored = edit.dropRows(stored)
		}
		if opts.Scrubber != nil {
			if err := opts.Scrubber.Apply(sheet, rows, stored, opts.SkipFirst); err != nil {
				return written, fmt.Errorf("scrub sheet %q: %w", sheet, err)
			}
		}
		if err := edit.renameHeaders(rows); err != nil {
			return written, fmt.Errorf("headers of sheet %q: %w", sheet, err)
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

// resolveRef maps a sheet reference to a sheet name: an exact name wins, then
// a 1-based index in workbook order. A reference wrapped in single quotes
// ('Q1 Sales') is unquoted first.
func resolveRef(all []string, ref string) (string, error) {
	if contains(all, ref) {
		return ref, nil
	}
	if len(ref) >= 2 && strings.HasPrefix(ref, "'") && strings.HasSuffix(ref, "'") {
		ref = ref[1 : len(ref)-1]
		if contains(all, ref) {
			return ref, nil
		}
	}
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(all) && strconv.Itoa(n) == ref {
		return all[n-1], nil
	}
	return "", fmt.Errorf("unknown sheet %q (available: %s)", ref, strings.Join(all, ", "))
}

// resolveExported is resolveRef that also requires the sheet to be exported.
func resolveExported(all, exported []string, ref string) (string, error) {
	sheet, err := resolveRef(all, ref)
	if err != nil {
		return "", err
	}
	if !contains(exported, sheet) {
		return "", fmt.Errorf("sheet %q (from %q) is not being exported; check --sheet", sheet, ref)
	}
	return sheet, nil
}

// bindScrubber resolves the sheet refs of the scrubber's scoped rules.
func bindScrubber(sc *scrub.Scrubber, all, exported []string) error {
	if sc == nil {
		return nil
	}
	resolved := map[string]string{}
	for _, ref := range sc.Refs() {
		sheet, err := resolveExported(all, exported, ref)
		if err != nil {
			return fmt.Errorf("--scrub: %w", err)
		}
		resolved[ref] = sheet
	}
	if err := sc.Bind(resolved); err != nil {
		return fmt.Errorf("--scrub: %w", err)
	}
	return nil
}

// resolveEdits maps each exported sheet's edits by sheet name.
func resolveEdits(all, exported []string, edits map[string]SheetEdit) (map[string]SheetEdit, error) {
	out := map[string]SheetEdit{}
	for ref, edit := range edits {
		sheet, err := resolveExported(all, exported, ref)
		if err != nil {
			return nil, fmt.Errorf("sheets: %w", err)
		}
		if _, dup := out[sheet]; dup {
			return nil, fmt.Errorf("sheets: sheet %q is configured more than once", sheet)
		}
		out[sheet] = edit
	}
	return out, nil
}

// dropRows returns rows without the skipped and deleted ones.
func (e SheetEdit) dropRows(rows [][]string) [][]string {
	kept := rows[:0]
	for i, row := range rows {
		if n := i + 1; n > e.SkipRows && !slices.Contains(e.DeleteRows, n) {
			kept = append(kept, row)
		}
	}
	return kept
}

// renameHeaders overwrites header cells of the first row. Names are located
// before any cell changes, so they match the header text as it was.
func (e SheetEdit) renameHeaders(rows [][]string) error {
	if len(rows) == 0 || len(e.Headers) == 0 {
		return nil
	}
	cols := make([]int, len(e.Headers))
	for i, h := range e.Headers {
		col, err := h.Column.Locate(rows[0])
		if err != nil {
			return fmt.Errorf("locate header %d: %w", i+1, err)
		}
		cols[i] = col
	}
	for i, h := range e.Headers {
		rows[0][cols[i]] = h.Text
	}
	return nil
}

// customFileNames parses --sheet-name values into sheet -> CSV file name.
func customFileNames(all, exported, values []string) (map[string]string, error) {
	names := map[string]string{}
	owner := map[string]string{} // lower-cased file name -> sheet
	for _, value := range values {
		ref, name, hasRef := splitSheetName(value)
		if !hasRef {
			if len(exported) != 1 {
				return nil, fmt.Errorf("--sheet-name %q: %d sheets are exported, so use <sheet>!<filename>", value, len(exported))
			}
			ref = exported[0]
		}
		if ref == "" {
			return nil, fmt.Errorf("--sheet-name %q: empty sheet reference", value)
		}
		file, err := csvFileName(name)
		if err != nil {
			return nil, fmt.Errorf("--sheet-name %q: %w", value, err)
		}
		sheet, err := resolveExported(all, exported, ref)
		if err != nil {
			return nil, fmt.Errorf("--sheet-name: %w", err)
		}
		if _, dup := names[sheet]; dup {
			return nil, fmt.Errorf("--sheet-name: sheet %q is named more than once", sheet)
		}
		if other, dup := owner[strings.ToLower(file)]; dup {
			return nil, fmt.Errorf("--sheet-name: sheets %q and %q would both be written to %s", other, sheet, file)
		}
		names[sheet] = file
		owner[strings.ToLower(file)] = sheet
	}
	return names, nil
}

// splitSheetName splits "[<ref>!]<name>" at the last "!".
func splitSheetName(value string) (ref, name string, hasRef bool) {
	i := strings.LastIndex(value, "!")
	if i < 0 {
		return "", value, false
	}
	return value[:i], value[i+1:], true
}

// csvFileName validates a custom file name and appends ".csv" when missing.
func csvFileName(name string) (string, error) {
	if strings.ContainsAny(name, `/\`) {
		return "", errors.New("file name must not contain a path separator")
	}
	if strings.TrimSuffix(name, csvExt(name)) == "" {
		return "", errors.New("file name is empty")
	}
	if csvExt(name) == "" {
		name += ".csv"
	}
	return name, nil
}

// csvExt returns the trailing ".csv" of name in its original case, or "".
func csvExt(name string) string {
	if len(name) >= 4 && strings.EqualFold(name[len(name)-4:], ".csv") {
		return name[len(name)-4:]
	}
	return ""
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

// fitRows makes every row exactly as wide as the last column holding a
// non-empty cell in any row, in place. It runs on raw values, before scrubbing,
// so formatted-but-empty columns that widen the sheet's dimension are dropped
// while an empty column followed by data is kept. A cell is empty if it is ""
// or only whitespace (unicode.IsSpace, which includes tab and U+00A0); cells
// in the kept columns are left untouched. GetRows already trims trailing empty
// cells per row, so shorter rows are padded and longer ones cut back to the
// width.
func fitRows(rows [][]string) {
	width := 0
	for _, r := range rows {
		for i := len(r); i > width; i-- {
			if strings.TrimSpace(r[i-1]) != "" {
				width = i
				break
			}
		}
	}
	for i, r := range rows {
		if len(r) > width {
			rows[i] = r[:width]
		} else if len(r) < width {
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
	if err := w.WriteAll(rows); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := w.Error(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
