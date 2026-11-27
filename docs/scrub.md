# Scrubbing columns with fake data

`--scrub` replaces the values in a column with realistic fake data as the workbook is converted. Use it to share or test against a spreadsheet without exposing real names, email addresses, or other personal details. The source `.xlsx` file is never modified; only the CSV output is scrubbed.

## Quick start

Given a workbook `scrub-demo.xlsx` whose `People` sheet converts to:

```csv
name,email,phone,salary,note
Ann Lee,ann@example.com,555-0100,1000,keep
Bob Ray,,555-0101,2000,
Ann Lee,ann@example.com,555-0100,3000,x
```

scrub every column, keep the header row, and use a fixed seed:

```sh
xlsx2csv \
  --scrub 1=name \
  --scrub 2=email \
  --scrub 3=phone \
  --scrub 4=number \
  --scrub 5=text \
  --skip --seed 42 -o out scrub-demo.xlsx
```

`out/scrub-demo_People.csv` now looks like this (exact values depend on the seed and the fake-data library version):

```csv
name,email,phone,salary,note
Jessica Hills,jonathon.marquardt@wilkinson.biz,9823060691,391337,Launch the week midweek for clarity.
Reginald Larson,,8353213380,386212,
Jessica Hills,jonathon.marquardt@wilkinson.biz,9823060691,512455,Scope the week to fit the moment.
```

Note that:

- the header row is unchanged because of `--skip`;
- `Ann Lee` becomes `Jessica Hills` both times, and the repeated email and phone are replaced consistently too, so rows that matched before still match;
- the empty email and note cells stay empty;
- the salaries `1000` and `3000` are different values, so they get different fakes.

Any column without a `--scrub` rule is copied through unchanged.

## Syntax

```
--scrub [<sheet>!]<col>=<type>[:<format>]
```

- `<sheet>` is optional. Without it the rule applies to every exported sheet. See [Targeting a sheet](#targeting-a-sheet).
- `<col>` is a 1-based column number: `1` is column A, `2` is column B, and so on. It must be an integer of 1 or more.
- `<type>` is one of the [fake data types](#fake-data-types) below. Type names are case-sensitive: `name` works, `Name` does not.
- `<format>` is optional and only accepted by `date` and `datetime`. See [Date formats](#date-formats).
- Spaces around the column and type are ignored, so `" 1 = name "` is accepted.
- Repeat the flag once per column, or list several rules in one value separated by commas: `--scrub 1=name,2=email`. A comma only separates rules when a column number and `=` follow it.
- Each column may appear only once.

Columns are selected by position only. There is no matching by header name.

### Targeting a sheet

Put a sheet reference and `!` in front of a rule to apply it to one sheet only. A reference is either a sheet name or a 1-based sheet index in workbook order:

```sh
xlsx2csv --scrub 1=name --scrub People!3=email book.xlsx          # name everywhere, email on People only
xlsx2csv --scrub 2!1=name book.xlsx                               # column 1 of the second sheet
xlsx2csv --scrub "'Q1 Sales'!2=date:%Y" book.xlsx                 # quoted name with a space
```

- **Name or index.** An exact sheet name wins; otherwise an all-digit reference is an index (`1` to the number of sheets). A sheet literally named `2` is therefore reached by name, not as the second sheet.
- **Quoting.** A reference may be wrapped in single quotes, Excel style: `'Q1 Sales'!2=name`. The quotes are removed. Quote the whole argument for your shell as needed.
- **Where the reference ends.** The sheet name may contain `=`, `:`, `,`, `!` and digits. The reference ends at the last `!` that is directly followed by `<col>=`, so `'a!b'!2=name` targets the sheet `a!b`. In a comma-separated list, a rule is recognised after a comma when `[<sheet>!]<col>=` follows, but a sheet name that itself contains a comma is not supported in such a list; repeat `--scrub` instead.
- **Precedence.** On a sheet, a rule written for that sheet replaces the global rule for the same column (including its date format). Other global rules still apply.
- **Duplicates.** A column may appear only once per scope. Two references that resolve to the same sheet, such as `People!1=...` and `1!1=...` when `People` is the first sheet, count as the same scope and are rejected for a shared column.
- **Errors.** An unknown sheet is an error (`unknown sheet "Nope"`). So is a sheet that exists but is not exported because of `-s`/`--sheet`.
- **One fake pool.** Rules on different sheets share the same fake values, so an original value gets the same fake everywhere it is scrubbed with the same type.

### Related flags

| Flag | Default | Description |
| --- | --- | --- |
| `--scrub [<sheet>!]<col>=<type>` | none | Replace a column with fake data, on every sheet or only the named one. Repeatable. |
| `--skip` | `false` | Leave row 1 (the header) of each sheet unscrubbed. Without it, the header is scrubbed too. |
| `--only-filled` | `false` | Only scrub cells that are filled in. Cells that are empty or hold only spaces and tabs are left as is, whitespace included. Without it, only a completely empty cell is skipped. |
| `--seed <n>` | random | Seed for reproducible fake data. See [Reproducible output](#reproducible-output). |

Running many workbooks or many rules? Put them in one [Pkl config file](config.md) instead of repeated `--scrub` calls; [Moving from command-line flags](config.md#moving-from-command-line-flags) maps each flag.

## Fake data types

Every type is shown below as a complete command. Each example scrubs column 1 of a sheet whose first data cell is `Ann Lee`, keeps the header with `--skip`, and uses `--seed 42`. The "Result" column is the value that replaced `Ann Lee`.

### People

| Type | What it produces | Example command | Result |
| --- | --- | --- | --- |
| `name` | Full name | `xlsx2csv --scrub 1=name --skip --seed 42 book.xlsx` | `Jessica Hills` |
| `first_name` | Given name | `xlsx2csv --scrub 1=first_name --skip --seed 42 book.xlsx` | `Jessica` |
| `last_name` | Family name | `xlsx2csv --scrub 1=last_name --skip --seed 42 book.xlsx` | `Ortega` |
| `email` | Email address | `xlsx2csv --scrub 1=email --skip --seed 42 book.xlsx` | `jessicahills@patterson.name` |
| `phone` | 10-digit phone number, digits only | `xlsx2csv --scrub 1=phone --skip --seed 42 book.xlsx` | `4388519227` |
| `company` | Company name | `xlsx2csv --scrub 1=company --skip --seed 42 book.xlsx` | `Oliver Wyman` |
| `job_title` | Job title | `xlsx2csv --scrub 1=job_title --skip --seed 42 book.xlsx` | `Principal` |

### Addresses

| Type | What it produces | Example command | Result |
| --- | --- | --- | --- |
| `address` | Full address: street, city, state and ZIP code | `xlsx2csv --scrub 1=address --skip --seed 42 book.xlsx` | `6592 East Shoresfort, Wichita, Arkansas 69139` |
| `street` | Street line | `xlsx2csv --scrub 1=street --skip --seed 42 book.xlsx` | `6592 East Shoresfort` |
| `city` | City | `xlsx2csv --scrub 1=city --skip --seed 42 book.xlsx` | `Pittsburgh` |
| `state` | US state name | `xlsx2csv --scrub 1=state --skip --seed 42 book.xlsx` | `New Mexico` |
| `zip` | 5-digit ZIP code | `xlsx2csv --scrub 1=zip --skip --seed 42 book.xlsx` | `36592` |
| `country` | Country name | `xlsx2csv --scrub 1=country --skip --seed 42 book.xlsx` | `Maldives` |

An `address` value contains commas, so it is written as a quoted CSV field. Each address-part type is generated separately, so scrubbing `street`, `city` and `zip` in neighbouring columns does not produce a matching address.

### Internet

| Type | What it produces | Example command | Result |
| --- | --- | --- | --- |
| `username` | Username | `xlsx2csv --scrub 1=username --skip --seed 42 book.xlsx` | `HoneydewInnocent` |
| `url` | Web address | `xlsx2csv --scrub 1=url --skip --seed 42 book.xlsx` | `http://www.divisionreintermediate.org/b2c/scalable/granular` |
| `domain` | Domain name | `xlsx2csv --scrub 1=domain --skip --seed 42 book.xlsx` | `legacyb2c.net` |
| `ipv4` | IPv4 address | `xlsx2csv --scrub 1=ipv4 --skip --seed 42 book.xlsx` | `194.255.150.2` |

### Identifiers

| Type | What it produces | Example command | Result |
| --- | --- | --- | --- |
| `uuid` | Version 4 UUID | `xlsx2csv --scrub 1=uuid --skip --seed 42 book.xlsx` | `c2b4a6e4-adc2-499e-bf1f-9398305b4c60` |
| `ssn` | 9-digit US Social Security number, digits only | `xlsx2csv --scrub 1=ssn --skip --seed 42 book.xlsx` | `557386381` |
| `credit_card` | Card number only, digits only | `xlsx2csv --scrub 1=credit_card --skip --seed 42 book.xlsx` | `6277795922784010` |

These are random values, not real identifiers, but they can resemble valid ones. Do not use them anywhere a real identifier could be charged or looked up.

### Numbers, dates and text

| Type | What it produces | Example command | Result |
| --- | --- | --- | --- |
| `number` | Whole number from 1 to 1,000,000 | `xlsx2csv --scrub 1=number --skip --seed 42 book.xlsx` | `619290` |
| `bool` | `true` or `false` | `xlsx2csv --scrub 1=bool --skip --seed 42 book.xlsx` | `false` |
| `date` | Date, `YYYY-MM-DD` unless you [give a format](#date-formats) | `xlsx2csv --scrub 1=date --skip --seed 42 book.xlsx` | `1978-05-20` |
| `datetime` | Date and time in UTC, RFC 3339 unless you [give a format](#date-formats) | `xlsx2csv --scrub 1=datetime --skip --seed 42 book.xlsx` | `1978-05-20T12:57:15Z` |
| `word` | Single word | `xlsx2csv --scrub 1=word --skip --seed 42 book.xlsx` | `my` |
| `text` | Short sentence of about six words | `xlsx2csv --scrub 1=text --skip --seed 42 book.xlsx` | `Compare hand before and after you protect.` |
| `paragraph` | Several sentences on one line | `xlsx2csv --scrub 1=paragraph --skip --seed 42 book.xlsx` | `Hers eye could ready for hatred. Next, document the company and link the rest. Quietly harden the person lately. Review the day every 4 weeks.` |

### Date formats

`date` and `datetime` accept an output format after a colon, written with strftime-style codes. Write `_` wherever you want a space:

```sh
xlsx2csv --scrub 3=date:%d/%m/%Y book.xlsx             # 20/05/1978
xlsx2csv --scrub 3=datetime:%Y-%m-%d_%H:%M book.xlsx   # 1978-05-20 12:57
```

Using `_` instead of a space means the rule needs no shell quoting and still works in [`XLSX2CSV_SCRUB`](#using-environment-variables), which splits on spaces. Every `_` becomes a space, so a format cannot produce a literal underscore.

| Code | Meaning | Example |
| --- | --- | --- |
| `%Y` | Year, 4 digits | `1978` |
| `%y` | Year, 2 digits | `78` |
| `%m` | Month, 2 digits | `05` |
| `%b` | Month, short name | `May` |
| `%B` | Month, full name | `May` |
| `%d` | Day of the month, 2 digits | `20` |
| `%e` | Day of the month, padded with a space | ` 5` (for the 5th) |
| `%j` | Day of the year, 3 digits | `140` |
| `%a` | Weekday, short name | `Sat` |
| `%A` | Weekday, full name | `Saturday` |
| `%H` | Hour, 24-hour clock | `12` |
| `%I` | Hour, 12-hour clock | `12` |
| `%p` | `AM` or `PM` | `PM` |
| `%M` | Minute | `57` |
| `%S` | Second | `15` |
| `%z` | UTC offset | `+0000` |
| `%Z` | Time zone name | `UTC` |
| `%F` | Same as `%Y-%m-%d` | `1978-05-20` |
| `%T` | Same as `%H:%M:%S` | `12:57:15` |
| `%%` | A literal `%` | `%` |

Any other text in the format is copied as written. These are the values produced for the `Ann Lee` cell with `--skip --seed 42`, as they appear in the CSV:

| Rule | CSV field |
| --- | --- |
| `1=date:%d/%m/%Y` | `20/05/1978` |
| `1=date:%m/%d/%y` | `05/20/78` |
| `1=date:%B_%e,_%Y` | `"May 20, 1978"` |
| `1=date:%a_%d_%b_%Y` | `Sat 20 May 1978` |
| `1=date:%j` | `140` |
| `1=datetime:%F_%T` | `1978-05-20 12:57:15` |
| `1=datetime:%Y-%m-%d_%H:%M` | `1978-05-20 12:57` |
| `1=datetime:%I:%M_%p` | `12:57 PM` |
| `1=datetime:%Y-%m-%dT%H:%M:%S%z` | `1978-05-20T12:57:15+0000` |

A field that contains a comma, such as `May 20, 1978`, is quoted in the CSV.

The format only changes how the fake date is written, not which date is chosen. If the same original value appears in a column scrubbed with `date:%d/%m/%Y` and another scrubbed with `date:%Y`, both show the same fake date. `date` and `datetime` are separate types, so the same original gets unrelated values under each.

A format that ends in a comma loses that comma, because a trailing comma is treated as a rule separator. For example, `3=date:%b,` gives `May`.

### Cell types

Every value is written as text. A numeric or date cell scrubbed with `name` becomes a name; scrubbing never preserves the original cell's type or format.

### Combining types

Scrub several columns in one run by repeating `--scrub`, as in the [quick start](#quick-start). Each column can use a different type.

The quick-start email (`jonathon.marquardt@wilkinson.biz`) differs from the single-column `email` example in the table (`jessicahills@patterson.name`) even though both use `--seed 42`. All columns draw from one random sequence, so adding or removing a `--scrub` changes the values produced for the other columns.

## How values are replaced

- **Consistent within a run.** The same original value always gets the same fake value for a given type, across every row and every sheet in the run. In the quick-start workbook, a second sheet whose `name` column also contains `Ann Lee` gets `Jessica Hills` too. Matching is exact and case-sensitive, so `Ann Lee` and `ann lee` get different fakes.
- **Empty cells stay empty.** A cell with no value is left blank. By default a cell that contains only spaces or tabs is not empty and is scrubbed; pass `--only-filled` to leave such cells unchanged, with their whitespace kept.
- **Short rows are left alone.** If a row has fewer cells than the scrubbed column, nothing is added. `--scrub 9=name` on a five-column sheet changes nothing.
- **The header is scrubbed unless you pass `--skip`.** `--skip` applies to row 1 of each sheet.

## Reproducible output

Without `--seed`, each run produces different fake data. Pass the same seed, including `0`, to get byte-identical output from the same input and the same command:

```sh
xlsx2csv --scrub 1=name --seed 7 -o run1 book.xlsx
xlsx2csv --scrub 1=name --seed 7 -o run2 book.xlsx
diff run1 run2   # no output
```

Limits:

- The same seed only reproduces output with the same set of `--scrub` columns (see [Combining types](#combining-types)).
- Fake values come from the [gofakeit](https://github.com/brianvoe/gofakeit) library. A different xlsx2csv release may use a different gofakeit version and produce different values for the same seed.

## Using environment variables

Like other flags, `--scrub`, `--skip`, `--only-filled` and `--seed` can be set with `XLSX2CSV_`-prefixed environment variables. Separate multiple scrub rules with commas, spaces, or both:

```sh
XLSX2CSV_SCRUB="1=name,2=email" xlsx2csv -o out book.xlsx
XLSX2CSV_SCRUB="1=name, 2=email 3=phone" xlsx2csv -o out book.xlsx
XLSX2CSV_SCRUB="1=datetime:%Y-%m-%d_%H:%M 2=name" xlsx2csv -o out book.xlsx
XLSX2CSV_ONLY_FILLED=true XLSX2CSV_SCRUB="1=name" xlsx2csv -o out book.xlsx
XLSX2CSV_SCRUB="1=name 2!3=email" xlsx2csv -o out book.xlsx
```

Environment values are split on spaces, so a sheet name containing a space cannot be used there. Use the index form (`2!3=email`) in environment variables.

## Errors

An invalid rule stops the command with an error that names the rule:

| Input | Error |
| --- | --- |
| `--scrub 1name` | `invalid --scrub "1name": want [<sheet>!]<col>=<type>[:<format>]` |
| `--scrub x=name` | `invalid --scrub "x=name": column "x" is not an integer` |
| `--scrub 0=name` | `invalid --scrub "0=name": column must be >= 1` |
| `--scrub 1=bogus` | `invalid --scrub "1=bogus": unknown type "bogus" (available: address, bool, city, company, country, credit_card, date, datetime, domain, email, first_name, ipv4, job_title, last_name, name, number, paragraph, phone, ssn, state, street, text, url, username, uuid, word, zip)` |
| `--scrub 1=name:%Y` | `invalid --scrub "1=name:%Y": type "name" does not take a format` |
| `--scrub 1=date:` | `invalid --scrub "1=date:": empty format` |
| `--scrub 1=date:%Q` | `invalid --scrub "1=date:%Q": unknown format code %Q` |
| `--scrub 1=date:%Y%` | `invalid --scrub "1=date:%Y%": format ends with a lone %` |
| `--scrub 1=name,bogus` | `invalid --scrub "1=name,bogus": unknown type "name,bogus" (available: …)` |
| `--scrub 1=Name` | `invalid --scrub "1=Name": unknown type "Name" (available: …)` |
| `--scrub 1=name --scrub 1=email` | `invalid --scrub "1=email": column 1 given more than once` |
| `--scrub Nope!1=name` | `--scrub: unknown sheet "Nope" (available: …)` |
| `--scrub Orders!1=name -s People` | `--scrub: sheet "Orders" (from "Orders") is not being exported; check --sheet` |
| `--scrub People!1=name --scrub 1!1=email` | `invalid --scrub: column 1 of sheet "People" given more than once ("People" and "1")` |
| `--seed abc` | `invalid argument "abc" for "--seed" flag: strconv.ParseInt: parsing "abc": invalid syntax` |
