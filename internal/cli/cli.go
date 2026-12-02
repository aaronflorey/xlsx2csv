// Package cli defines the xlsx2csv command line: flags, environment and wiring.
package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aaronflorey/xlsx2csv/internal/config"
	"github.com/aaronflorey/xlsx2csv/internal/convert"
	"github.com/aaronflorey/xlsx2csv/internal/scrub"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// NewRootCmd builds the xlsx2csv command; version is shown by --version.
func NewRootCmd(version string) *cobra.Command {
	v := newViper()
	cmd := &cobra.Command{
		Use:   "xlsx2csv [flags] <file.xlsx> | --config <file.pkl>",
		Short: "Convert every sheet of an .xlsx file to its own CSV file",
		Long: "Convert every sheet of an .xlsx file to <input-basename>_<sheet-name>.csv.\n" +
			"The password may also be supplied via the XLSX2CSV_PASSWORD environment variable.",
		Version: version,
		Args: func(cmd *cobra.Command, args []string) error {
			if v.GetString("config") == "" {
				return cobra.ExactArgs(1)(cmd, args)
			}
			if len(args) > 0 {
				return errors.New("--config replaces the <file.xlsx> argument; give one or the other")
			}
			return nil
		},
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if path := v.GetString("config"); path != "" {
				return runConfig(cmd, v, path)
			}
			return runFile(cmd, v, args[0])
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
	f.String("config", "", "convert the workbooks described by a Pkl config file instead of <file.xlsx> (see docs/config.md; needs the pkl binary); -o, -d, -p and --seed override its top-level values")
	f.Int64("seed", 0, "seed for reproducible fake data (default: random)")
	cobra.CheckErr(v.BindPFlags(f))
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.AddCommand(newInspectCmd())
	return cmd
}

// newViper reads flags and their XLSX2CSV_<FLAG> environment variables.
func newViper() *viper.Viper {
	v := viper.New()
	v.SetEnvPrefix("XLSX2CSV")
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()
	return v
}

// runFile converts one workbook as described by the flags.
func runFile(cmd *cobra.Command, v *viper.Viper, input string) error {
	delim := []rune(v.GetString("delimiter"))
	if len(delim) != 1 {
		return fmt.Errorf("--delimiter must be a single character, got %q", v.GetString("delimiter"))
	}
	scrubber, err := scrub.New(v.GetStringSlice("scrub"), seedFromConfig(v))
	if err != nil {
		return err //nolint:wrapcheck // message is already user-facing
	}
	scrubber.OnlyFilled = v.GetBool("only-filled")
	written, err := convert.Convert(input, convert.Options{
		Password:  v.GetString("password"),
		OutputDir: v.GetString("output-dir"),
		Delimiter: delim[0],
		Sheets:    v.GetStringSlice("sheet"),
		Scrubber:  scrubber,
		SkipFirst: v.GetBool("skip"),

		SheetNames: v.GetStringSlice("sheet-name"),
	})
	if perr := printPaths(cmd, written); perr != nil {
		return perr
	}
	return err //nolint:wrapcheck // convert errors already carry context
}

// configIncompatible are the flags that only make sense without --config.
var configIncompatible = []string{"scrub", "sheet", "sheet-name", "skip", "only-filled"}

// runConfig converts every workbook of a Pkl config. Explicitly set -o, -d, -p
// and --seed replace the config's top-level values.
func runConfig(cmd *cobra.Command, v *viper.Viper, path string) error {
	for _, name := range configIncompatible {
		if v.IsSet(name) {
			return fmt.Errorf("--%s cannot be combined with --config; set it in the config file", name)
		}
	}
	var over config.Overrides
	if v.IsSet("password") {
		over.Password = ptr(v.GetString("password"))
	}
	if v.IsSet("output-dir") {
		dir, err := filepath.Abs(v.GetString("output-dir"))
		if err != nil {
			return fmt.Errorf("--output-dir: %w", err)
		}
		over.OutputDir = &dir
	}
	if v.IsSet("delimiter") {
		over.Delimiter = ptr(v.GetString("delimiter"))
	}
	over.Seed = seedFromConfig(v)
	jobs, err := config.Load(cmd.Context(), path, over)
	if err != nil {
		return err //nolint:wrapcheck // message is already user-facing
	}
	for _, job := range jobs {
		written, err := convert.Convert(job.Input, job.Options)
		if perr := printPaths(cmd, written); perr != nil {
			return perr
		}
		if err != nil {
			return err //nolint:wrapcheck // convert errors already carry context
		}
	}
	return nil
}

func printPaths(cmd *cobra.Command, written []string) error {
	for _, path := range written {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), path); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	}
	return nil
}

func ptr[T any](x T) *T { return &x }

// seedFromConfig returns the seed only when the user set it, so that an
// explicit 0 is distinguishable from "not given".
func seedFromConfig(v *viper.Viper) *int64 {
	if !v.IsSet("seed") {
		return nil
	}
	seed := v.GetInt64("seed")
	return &seed
}
