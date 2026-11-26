// Package cli defines the xlsx2csv command line: flags, environment and wiring.
package cli

import (
	"fmt"
	"strings"
	"xlsx2csv/internal/convert"
	"xlsx2csv/internal/scrub"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// NewRootCmd builds the xlsx2csv command; version is shown by --version.
func NewRootCmd(version string) *cobra.Command {
	v := viper.New()
	v.SetEnvPrefix("XLSX2CSV")
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()

	cmd := &cobra.Command{
		Use:   "xlsx2csv [flags] <file.xlsx>",
		Short: "Convert every sheet of an .xlsx file to its own CSV file",
		Long: "Convert every sheet of an .xlsx file to <input-basename>_<sheet-name>.csv.\n" +
			"The password may also be supplied via the XLSX2CSV_PASSWORD environment variable.",
		Version:       version,
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			delim := []rune(v.GetString("delimiter"))
			if len(delim) != 1 {
				return fmt.Errorf("--delimiter must be a single character, got %q", v.GetString("delimiter"))
			}
			scrubber, err := scrub.New(v.GetStringSlice("scrub"), seedFromConfig(v))
			if err != nil {
				return err //nolint:wrapcheck // message is already user-facing
			}
			scrubber.OnlyFilled = v.GetBool("only-filled")
			written, err := convert.Convert(args[0], convert.Options{
				Password:  v.GetString("password"),
				OutputDir: v.GetString("output-dir"),
				Delimiter: delim[0],
				Sheets:    v.GetStringSlice("sheet"),
				Scrubber:  scrubber,
				SkipFirst: v.GetBool("skip"),

				SheetNames: v.GetStringSlice("sheet-name"),
			})
			for _, path := range written {
				if _, werr := fmt.Fprintln(cmd.OutOrStdout(), path); werr != nil {
					return fmt.Errorf("write output: %w", werr)
				}
			}
			return err //nolint:wrapcheck // convert errors already carry context
		},
	}

	f := cmd.Flags()
	f.StringP("password", "p", "", "password for an encrypted workbook (env: XLSX2CSV_PASSWORD)")
	f.StringP("output-dir", "o", ".", "directory for the CSV files (created if missing)")
	f.StringP("delimiter", "d", ",", "single-character field delimiter")
	f.StringArrayP("sheet", "s", nil, "only export this sheet (repeatable)")
	f.StringArray("sheet-name", nil, "output file name for a sheet: [<sheet>!]<filename>, sheet is a name or 1-based index; .csv is optional; the sheet may be omitted only when one sheet is exported (repeatable)")
	f.StringArray("scrub", nil, "replace a column with fake data: [<sheet>!]<col>=<type>[:<format>], 1-based column, optional sheet name or 1-based index (repeatable); date and datetime take a strftime format with _ as space, e.g. 3=date:%d/%m/%Y; types: "+strings.Join(scrub.TypeNames(), ", "))
	f.Bool("skip", false, "with --scrub, leave row 1 (the header) unscrubbed")
	f.Bool("only-filled", false, "with --scrub, only scrub cells that are filled in (blank, space- or tab-only cells are left as is)")
	f.Int64("seed", 0, "seed for reproducible fake data (default: random)")
	cobra.CheckErr(v.BindPFlags(f))
	return cmd
}

// seedFromConfig returns the seed only when the user set it, so that an
// explicit 0 is distinguishable from "not given".
func seedFromConfig(v *viper.Viper) *int64 {
	if !v.IsSet("seed") {
		return nil
	}
	seed := v.GetInt64("seed")
	return &seed
}
