package cli

import (
	"fmt"
	"strconv"
	"text/tabwriter"

	"github.com/aaronflorey/xlsx2csv/internal/convert"

	"github.com/spf13/cobra"
	"github.com/xuri/excelize/v2"
)

// cellTypeNames name excelize cell types by their OOXML t attribute.
var cellTypeNames = map[excelize.CellType]string{
	excelize.CellTypeBool:         "b (bool)",
	excelize.CellTypeDate:         "d (date)",
	excelize.CellTypeError:        "e (error)",
	excelize.CellTypeFormula:      "str (formula string)",
	excelize.CellTypeInlineString: "inlineStr",
	excelize.CellTypeNumber:       "n (number)",
	excelize.CellTypeSharedString: "s (shared string)",
}

func newInspectCmd() *cobra.Command {
	v := newViper()
	cmd := &cobra.Command{
		Use:   "inspect [flags] <file.xlsx> <row>",
		Short: "Show each cell of one row as excelize reads it",
		Long: "Show each cell of a 1-based row: its type, the value written to CSV, the stored value\n" +
			"(dates are stored as serial numbers), its number format and any formula.\n" +
			"FORMAT is a built-in number format id (0 is General, 14-22 and 45-47 are dates)\n" +
			"or a quoted custom format code. Values are quoted so stray whitespace shows.",
		Args:          cobra.ExactArgs(2),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			row, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("row must be a number, got %q", args[1])
			}
			cells, err := convert.InspectRow(args[0], v.GetString("password"), v.GetString("sheet"), row)
			if err != nil {
				return err //nolint:wrapcheck // convert errors already carry context
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(w, "CELL\tTYPE\tVALUE\tRAW\tFORMAT\tFORMULA")
			for _, c := range cells {
				typ := cellTypeNames[c.Type]
				if typ == "" && c.Raw != "" { // a stored value without a t attribute is a number
					typ = "n (number)"
				}
				format := strconv.Itoa(c.NumFmt)
				if c.CustomNumFmt != "" {
					format = strconv.Quote(c.CustomNumFmt)
				}
				_, _ = fmt.Fprintf(w, "%s\t%s\t%q\t%q\t%s\t%s\n", c.Ref, typ, c.Value, c.Raw, format, c.Formula)
			}
			if err := w.Flush(); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringP("password", "p", "", "password for an encrypted workbook (env: XLSX2CSV_PASSWORD)")
	f.StringP("sheet", "s", "", "sheet name or 1-based index (default: the first sheet)")
	cobra.CheckErr(v.BindPFlags(f))
	return cmd
}
