# xlsx2csv

Convert every sheet of an `.xlsx` file into its own CSV file.

## Install

Install a release binary with [bin](https://github.com/aaronflorey/bin), or
download one for Linux, macOS or Windows from
[GitHub Releases](https://github.com/aaronflorey/xlsx2csv/releases):

    bin install github.com/aaronflorey/xlsx2csv

Or build it from source with Go:

    go install github.com/aaronflorey/xlsx2csv/cmd/xlsx2csv@latest

## Usage

    xlsx2csv [flags] <file.xlsx>
    xlsx2csv [flags] --config <file.pkl>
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
| `--sheet-name` | none | Output file name for a sheet, `[<sheet>!]<filename>`; repeatable (see below) |
| `--scrub` | none | Replace a column with fake data, `[<sheet>!]<col>=<type>` (1-based column, e.g. `3=email`, or `People!3=email` for one sheet); repeatable |
| `--skip` | off | With `--scrub`, leave row 1 (the header) unscrubbed |
| `--only-filled` | off | With `--scrub`, only scrub cells that are filled in (blank, space- or tab-only cells are left as is) |
| `--seed` | random | Seed making scrubbed output reproducible across runs |
| `--config` | none | Convert the workbooks described by a [Pkl config file](docs/config.md) instead of `<file.xlsx>` (needs [pkl](https://pkl-lang.org)) |

Every flag can also be set with an `XLSX2CSV_<FLAG>` environment variable, for
example `XLSX2CSV_DELIMITER=';'` or `XLSX2CSV_OUTPUT_DIR=out`. This is handy for
the password, which keeps it out of your shell history:

    XLSX2CSV_PASSWORD=secret xlsx2csv -o out report.xlsx

Trailing columns that are empty in every row (header included) are dropped, so
formatting-only columns Excel adds past your data do not reach the CSV. An empty
column followed by a column with data is kept. Rows are then padded with empty
fields to the last column that holds data, so every row of a CSV has the same
number of fields. A cell with no value, or only whitespace (spaces, tabs,
non-breaking spaces), counts as empty when deciding which columns to drop; cells
in the columns that are kept are written exactly as they are.

## Naming output files

`--sheet-name 'People!people.csv'` writes the `People` sheet to `people.csv` in
the output directory instead of `<input-basename>_People.csv`. The sheet is a
name or a 1-based index (`--sheet-name '2!orders'`), optionally in single quotes
(`'Q1 Sales'!q1`). `.csv` is added when missing. The prefix may be dropped only
when exactly one sheet is exported (`-s People --sheet-name people`). Names
must not contain path separators, and each sheet and file may be named once.
Sheets without a custom name keep their automatic name, with `_2`, `_3`, ... if
it would clash with a custom one. In an environment variable
(`XLSX2CSV_SHEET_NAME`), prefer the index form since values are split on spaces.

## Inspecting a row

`xlsx2csv inspect [-s <sheet>] [-p <password>] <file.xlsx> <row>` prints each
cell of a 1-based row as it is read from the workbook: its type, the value
written to the CSV, the stored value, its number format and any formula. Use it
to see why a cell converts the way it does, for example whether a date is a real
Excel date (a number such as `45306` with a date format) or text. `-s` takes a
sheet name or 1-based index and defaults to the first sheet.

    $ xlsx2csv inspect report.xlsx 2
    CELL  TYPE               VALUE         RAW           FORMAT        FORMULA
    A2    s (shared string)  "2024-01-15"  "2024-01-15"  0
    B2    n (number)         "01-15-24"    "45306"       14

`FORMAT` is a built-in number format id (`0` is General; `14`-`22` and
`45`-`47` are dates) or a quoted custom format code such as `"dd/mm/yyyy"`.
Values are quoted so leading, trailing and non-breaking spaces show.

## Scrubbing

`--scrub 1=name --scrub 3=email` replaces those columns with fake data from
[gofakeit](https://github.com/brianvoe/gofakeit). Types: `name`, `first_name`,
`last_name`, `email`, `phone`, `address`, `company`, `date`, `number`, `text`.
The same original value always becomes the same fake value across all sheets of
a run, so joins and duplicates survive. Empty cells stay empty. Use `--skip` to
keep the header row, `--only-filled` to also leave space- or tab-only cells
as they are, and `--seed N` for repeatable output.

Prefix a rule with a sheet name or 1-based index to scrub only that sheet:
`--scrub People!3=email` or `--scrub 2!1=name`. A sheet rule overrides the
global rule for the same column on that sheet. See [docs/scrub.md](docs/scrub.md).
To replace a series of `xlsx2csv` calls with one file, see [docs/config.md](docs/config.md).

## Development

    mise run setup    # install tools, dependencies and git hooks
    mise run build    # build bin/xlsx2csv
    mise run test     # go test ./...
    mise run check    # lint and format checks (hk)

Commits follow [Conventional Commits](https://www.conventionalcommits.org).
[release-please](https://github.com/googleapis/release-please) opens a release
pull request from them; merging it publishes the release binaries.

## License

[MIT](LICENSE)
