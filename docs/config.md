# Config files

`--config <file.pkl>` converts several workbooks in one run, with per-column steps
(literal replace, regex replace, fake data) written in [Pkl](https://pkl-lang.org).

```sh
xlsx2csv --config xlsx2csv.pkl
```

Pkl is needed only for `--config`. Install it from <https://pkl-lang.org> (or `mise use pkl`); xlsx2csv runs the `pkl` found on `PATH`, or the command in `PKL_EXEC`.

A complete example is in [examples/xlsx2csv.pkl](examples/xlsx2csv.pkl), with reusable step lists in [examples/pii.pkl](examples/pii.pkl).

## Writing a config

Start from the schema in this repository; Pkl fetches it when the config loads, so the config must import `Config.pkl` and `steps.pkl` from the same URL. Relative imports (`import "pii.pkl"`) work from the config's directory.

```pkl
amends "https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/Config.pkl"

import "https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/steps.pkl"

outputDir = "out"
skipHeader = true

files {
  new {
    input = "data/customers.xlsx"
    columns {
      [1] { steps.fake("name") }
      ["Phone"] {
        steps.regex(#"[\s().+-]"#, "")
        steps.regex(#"^\d+(\d{4})$"#, "******$1")
      }
    }
  }
}
```

Use `steps.replace(find, replacement)`, `steps.regex(pattern, replacement)`, `steps.fake(kind)` and `steps.date(format)` inside a column's block; they must be imported from `https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/steps.pkl`. A date format goes on the step: `(steps.fake("date")) { format = "%d/%m/%Y" }`.

Shortcuts built on `regex`:

- `steps.empty()` blanks the cell. ``steps.`null`()`` is the same (backticks needed: `null` is a pkl keyword); CSV has no null, so it writes an empty field.
- `steps.extract(pattern)` keeps the first capture group of `pattern` (which must contain one) and leaves cells that don't match unchanged: `steps.extract(#"(\d{4})"#)` turns `abc 2024 x` into `2024`.

Numeric helpers (bounds are inclusive; cells are parsed as plain numbers, so `1,200` or `$5` count as not numbers):

- `steps.min(x)` empties cells that are not numbers or are below `x`; other cells stay as written: `steps.min(100)`.
- `steps.max(x)` empties cells that are not numbers or are above `x`: `steps.max(10)`.
- `steps.clamp(lo, hi)` empties non-numbers and moves out-of-range numbers to the nearest bound (`lo` must not exceed `hi`): `steps.clamp(0, 9.5)` turns `12` into `9.5`.

Dates:

- `steps.date(format)` rewrites every date in the column in one format, using the same `%` codes as `fake` (`%Y-%m-%d`, `%d/%m/%Y %H:%M`, `%F`, ...). Excel date cells are read from the date Excel stores, whatever their display format, so day/month order and the century are never guessed. Plain numbers are read as Excel date serials (`45296` is 2024-01-05).
- Dates typed as text need `from` formats, tried in order: `(steps.date("%Y-%m-%d")) { from { "%d/%m/%Y"; "%b %e, %Y" } }`. Day, month and 12-hour fields accept one or two digits, so `%d/%m/%Y` reads `5/1/2024`. Literal text in a `from` format must not contain digits or words like `Jan`.
- Cells that are neither a date nor match a `from` format become empty.

## Settings

Top-level settings are defaults that every entry in `files` inherits unless it sets its own.

| Setting | Default | Meaning |
| --- | --- | --- |
| `password` | none | Password for encrypted workbooks; prefer `read?("env:XLSX2CSV_PASSWORD")` to a literal |
| `outputDir` | `.` | Directory for the CSV files (created if missing) |
| `delimiter` | `,` | Single-character field delimiter |
| `seed` | random | Seed for reproducible fake data (top level only) |
| `skipHeader` | `false` | Leave row 1 untouched by the steps |
| `onlyFilled` | `false` | Also skip whitespace-only cells (empty cells are always skipped) |

Each `File` also takes:

| Field | Meaning |
| --- | --- |
| `input` | Workbook path (required) |
| `select` | Sheets to export, each a name or 1-based index; empty means all |
| `columns` | Steps for every exported sheet, keyed by 1-based column index or header name |
| `sheets` | Per-sheet settings keyed by sheet name or 1-based index: `fileName` (`.csv` is added when missing; no `/`, `\` or `!`), `columns`, `skipRows`, `deleteRows` and `headers` (see [Header rows](#header-rows) and [Removing rows](#removing-rows)) |

Relative `input` and `outputDir` paths resolve against the config file's directory, so the config works from any working directory. This also holds for paths read from the environment: with `BIRTHS_INPUT=../data/births.xlsx`, `input = read("env:BIRTHS_INPUT")` is taken relative to the config file, not to where you run xlsx2csv. `read("env:NAME")` fails if the variable is unset; `read?("env:NAME")` gives `null` instead.

### Output file names

A sheet without a `fileName` is written to `<input-basename>_<sheet-name>.csv` in `outputDir`, the same as without `--config`. Characters that are invalid in file names become `_`, and a clash gets `_2`, `_3`, ... The file names are not configurable per workbook in any other way.

### Removing rows

Per-sheet settings, with no file-level default. Row numbers are 1-based and count the sheet's original rows, as Excel shows them.

- `skipRows = 2` drops the first two rows.
- `deleteRows = 5` deletes row 5; `deleteRows = new Listing { 1; 3; 7 }` deletes rows 1, 3 and 7. Rows past the end of the sheet are ignored.

The two combine: a row is dropped if either removes it. The first row that remains is the header row for everything below, and a sheet with no rows left writes an empty file.

### Header rows

The header row is the first row left after `skipRows` and `deleteRows`. `skipHeader = true` stops column steps from changing it, and header names in `columns` match its text.

`headers` replaces header cells per sheet, keyed by 1-based column index or by header name. A name matches the header text before any renaming, and must match exactly one column; an unknown or repeated name, or an index past the last column, is an error.

```pkl
sheets {
  ["Customers"] {
    skipRows = 2
    deleteRows = new Listing { 5; 9 }
    headers {
      [1] = "id"
      ["E-mail"] = "email"
    }
  }
}
```

## How steps run

- Rows are removed first (`skipRows`, `deleteRows`), then trailing empty columns are dropped, then steps run, then `headers` are applied to the first remaining row.
- Steps run per cell, in listing order, on columns of the converted sheet (after trailing empty columns are dropped).
- `replace` replaces every literal occurrence. `regex` uses Go's [RE2 syntax](https://github.com/google/re2/wiki/Syntax); the replacement may use `$1` or `${name}`. A bad pattern is reported when the config loads, naming the file and column.
- `fake` uses the same generators and kinds as [`--scrub`](scrub.md). One seed and one fake-data pool are shared by every file in the run, so the same original value gets the same fake across workbooks.
- Header names match the header row's original text, before any step runs. A name must match exactly one column of every sheet it applies to, and a name and an index must not point at the same column in one scope; both are errors.
- A sheet's entry for a column replaces the file-level entry for that column; an empty block (`[1] {}`) switches it off for that sheet. Other file-level columns still apply.
- A sheet given by index is matched like `--sheet-name`: an exact sheet name wins, then the 1-based position.

## Moving from command-line flags

Each `xlsx2csv ... <file.xlsx>` call becomes one entry in `files`. Settings repeated on every call go at the top level.

| Flag | Config |
| --- | --- |
| `<file.xlsx>` | `files { new { input = "..." } }` |
| `-o, --output-dir` | `outputDir` |
| `-d, --delimiter` | `delimiter` |
| `-p, --password` | `password` |
| `--seed` | `seed` (top level only) |
| `--skip` | `skipHeader = true` |
| `--only-filled` | `onlyFilled = true` |
| `-s, --sheet` | `select { "Sheet" }` |
| `--scrub '3=email'` | `columns { [3] { steps.fake("email") } }` |
| `--scrub 'S!3=email'` | `sheets { [S] { columns { [3] { steps.fake("email") } } } }` |
| `--sheet-name 'S!name'` | `sheets { [S] { fileName = "name" } }` |

`S` is a sheet name (`["People"]`) or a 1-based index (`[1]`). This command:

```sh
xlsx2csv --skip --only-filled --scrub '1!2=date:%d-%b-%y' --sheet-name '1!people' -o out births.xlsx
```

is, as a config:

```pkl
amends "https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/Config.pkl"

import "https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/steps.pkl"

outputDir = "out"
skipHeader = true
onlyFilled = true

files {
  new {
    input = "births.xlsx"
    sheets {
      [1] {
        fileName = "people"
        columns { [2] { (steps.fake("date")) { format = "%d-%b-%y" } } }
      }
    }
  }
}
```

For several workbooks, add one `new { ... }` per workbook; they share one fake-data pool, so the same original value gets the same fake in all of them.

## Reusing steps

Pkl `local` values and functions are not part of the output, so they are a good place for repeated steps. Define them above `files`:

```pkl
local shortDate = (steps.fake("date")) { format = "%d-%b-%y" }
local function fakeDate(fmt: String) = (steps.fake("date")) { format = fmt }

files {
  new {
    input = "births.xlsx"
    columns {
      [2] { shortDate }
      [3] { fakeDate("%Y") }
    }
  }
}
```

A whole list of steps is a `Steps` value. In a config that amends `https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/Config.pkl`, write `Steps` directly; in another module (such as [examples/pii.pkl](examples/pii.pkl)), `import "https://raw.githubusercontent.com/aaronflorey/xlsx2csv/main/internal/config/Config.pkl"` and write `Config.Steps`. Assign it with `=`:

```pkl
local birthDate: Steps = new { (steps.fake("date")) { format = "%d/%m/%Y" } }

files { new { input = "births.xlsx"; columns { [2] = birthDate } } }
```

`Step` (singular) is the abstract base class of the step types, so `local x: Step = new { ... }` fails with `Cannot tell which parent to amend`. Leave a single step untyped, as in `shortDate` above, or type it `Config.Fake`, `Config.Replace`, `Config.RegexReplace` or `Config.Date`.

## Overriding from the command line

Explicit `-o/--output-dir`, `-d/--delimiter`, `-p/--password` and `--seed` replace the config's top-level `outputDir`, `delimiter`, `password` and `seed`. Files that set their own value for a setting keep it. A relative `-o` is relative to the working directory, not the config.

The matching `XLSX2CSV_OUTPUT_DIR`, `XLSX2CSV_DELIMITER`, `XLSX2CSV_PASSWORD` and `XLSX2CSV_SEED` environment variables count as explicit too. In particular, `XLSX2CSV_PASSWORD` overrides a `password` in the config, including one the config reads from that same variable.

`--scrub`, `--sheet`, `--sheet-name`, `--skip` and `--only-filled` cannot be combined with `--config` (use the config's `columns`, `select`, `fileName`, `skipHeader` and `onlyFilled`), and no `<file.xlsx>` argument is allowed.

The written paths are printed one per line, as without `--config`.
