package convert

import (
	"fmt"

	"github.com/xuri/excelize/v2"
)

// CellInfo is one cell as excelize reads it.
type CellInfo struct {
	Ref          string
	Type         excelize.CellType
	Value        string // formatted, as written to CSV
	Raw          string // as stored, e.g. a date's serial number
	NumFmt       int    // built-in number format id; 0 when CustomNumFmt is set
	CustomNumFmt string
	Formula      string
}

// InspectRow returns the cells of a 1-based row of the sheet ref (a name or
// 1-based index; "" means the first sheet), up to its last stored cell.
func InspectRow(path, password, ref string, row int) (cells []CellInfo, err error) {
	if row < 1 {
		return nil, fmt.Errorf("row must be 1 or more, got %d", row)
	}
	f, err := excelize.OpenFile(path, excelize.Options{Password: password})
	if err != nil {
		return nil, openError(path, password, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close %s: %w", path, cerr)
		}
	}()
	sheet := f.GetSheetList()[0]
	if ref != "" {
		if sheet, err = resolveRef(f.GetSheetList(), ref); err != nil {
			return nil, err
		}
	}
	shown, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("read sheet %q: %w", sheet, err)
	}
	raw, err := f.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, fmt.Errorf("read sheet %q: %w", sheet, err)
	}
	if row > len(raw) {
		return nil, fmt.Errorf("sheet %q has %d rows, asked for row %d", sheet, len(raw), row)
	}
	width := max(len(shown[row-1]), len(raw[row-1]))
	for col := 1; col <= width; col++ {
		c := CellInfo{}
		if c.Ref, err = excelize.CoordinatesToCellName(col, row); err != nil {
			return nil, err //nolint:wrapcheck // col and row are in range
		}
		if col <= len(shown[row-1]) {
			c.Value = shown[row-1][col-1]
		}
		if col <= len(raw[row-1]) {
			c.Raw = raw[row-1][col-1]
		}
		if c.Type, err = f.GetCellType(sheet, c.Ref); err != nil {
			return nil, fmt.Errorf("type of %s: %w", c.Ref, err)
		}
		if c.Formula, err = f.GetCellFormula(sheet, c.Ref); err != nil {
			return nil, fmt.Errorf("formula of %s: %w", c.Ref, err)
		}
		styleID, err := f.GetCellStyle(sheet, c.Ref)
		if err != nil {
			return nil, fmt.Errorf("style of %s: %w", c.Ref, err)
		}
		// Workbooks written without styles.xml report style 0, which then does not exist.
		style, err := f.GetStyle(styleID)
		if err != nil && styleID != 0 {
			return nil, fmt.Errorf("style of %s: %w", c.Ref, err)
		}
		if style != nil {
			c.NumFmt = style.NumFmt
			if style.CustomNumFmt != nil {
				c.CustomNumFmt = *style.CustomNumFmt
			}
		}
		cells = append(cells, c)
	}
	return cells, nil
}
