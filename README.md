# xlsx2csv

Convert every sheet of an `.xlsx` file into its own CSV file.

    go install ./cmd/xlsx2csv       # or: mise run build  (writes bin/xlsx2csv)
    xlsx2csv [flags] <file.xlsx>
    xlsx2csv --version

Each sheet is written to `<input-basename>_<sheet-name>.csv`. Characters that are
invalid in filenames become `_`; if names then collide, later files get `_2`, `_3`, ...
One line per written file is printed to stdout.

| Flag | Default | Description |
| --- | --- | --- |
| `-o, --output-dir` | `.` | Output directory (created if missing) |
| `-d, --delimiter` | `,` | Single-character field delimiter |
| `-s, --sheet` | all | Only export this sheet; repeatable; unknown names are an error |
| `-p, --password` | none | Password for encrypted workbooks |
| `--scrub` | none | Replace a column with fake data, `<col>=<type>` (1-based column, e.g. `3=email`); repeatable |
| `--skip` | off | With `--scrub`, leave row 1 (the header) unscrubbed |
| `--only-filled` | off | With `--scrub`, only scrub cells that are filled in (blank, space- or tab-only cells are left as is) |
| `--seed` | random | Seed making scrubbed output reproducible across runs |

Every flag can also be set with an `XLSX2CSV_<FLAG>` environment variable, for
example `XLSX2CSV_DELIMITER=';'` or `XLSX2CSV_OUTPUT_DIR=out`. This is handy for
the password, which keeps it out of your shell history:

    XLSX2CSV_PASSWORD=secret xlsx2csv -o out report.xlsx

Rows are padded with empty fields to the sheet's width, so every row of a CSV has
the same number of fields.

## Development

    mise run setup    # install tools, dependencies and git hooks
    mise run build    # build bin/xlsx2csv
    mise run test     # go test ./...
    mise run check    # lint and format checks (hk)

## Scrubbing

`--scrub 1=name --scrub 3=email` replaces those columns with fake data from
[gofakeit](https://github.com/brianvoe/gofakeit). Types: `name`, `first_name`,
`last_name`, `email`, `phone`, `address`, `company`, `date`, `number`, `text`.
The same original value always becomes the same fake value across all sheets of
a run, so joins and duplicates survive. Empty cells stay empty. Use `--skip` to
keep the header row, `--only-filled` to also leave space- or tab-only cells
as they are, and `--seed N` for repeatable output.
