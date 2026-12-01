package scrub

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// Step turns one cell value into another. A column's steps run in order.
// stored is the cell's value as saved in the workbook (a date cell holds its
// serial number) until a step changes the cell; from then on it equals in.
type Step interface {
	apply(s *Scrubber, in, stored string) string
}

// run feeds value through steps in order.
func (s *Scrubber) run(steps []Step, value, stored string) string {
	for _, step := range steps {
		if next := step.apply(s, value, stored); next != value {
			value, stored = next, next
		}
	}
	return value
}

// fakeStep replaces the value with fake data of one type.
type fakeStep struct {
	typ    string
	format []formatToken // date types only; nil means the default layout
}

func (f fakeStep) apply(s *Scrubber, in, _ string) string { return s.fake(f.typ, f.format, in) }

// Fake returns a step that replaces the value with fake data of the given
// type. Only date types take a format (see parseFormat).
func Fake(typ string, format *string) (Step, error) {
	if !isKnownType(typ) {
		return nil, fmt.Errorf("unknown type %q (available: %s)", typ, strings.Join(TypeNames(), ", "))
	}
	step := fakeStep{typ: typ}
	if format != nil {
		var err error
		if step.format, err = parseTypeFormat(typ, *format); err != nil {
			return nil, err
		}
	}
	return step, nil
}

type replaceStep struct{ find, replacement string }

func (r replaceStep) apply(_ *Scrubber, in, _ string) string {
	return strings.ReplaceAll(in, r.find, r.replacement)
}

// Replace returns a step that replaces every literal occurrence of find.
func Replace(find, replacement string) Step { return replaceStep{find, replacement} }

type regexStep struct {
	re          *regexp.Regexp
	replacement string
}

func (r regexStep) apply(_ *Scrubber, in, _ string) string {
	return r.re.ReplaceAllString(in, r.replacement)
}

// RegexReplace returns a step that replaces every match of the RE2 pattern;
// replacement may refer to groups as $1 or ${name}.
func RegexReplace(pattern, replacement string) (Step, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid pattern: %w", err)
	}
	return regexStep{re, replacement}, nil
}

type boundsStep struct {
	min, max *float64
	clamp    bool
}

func (b boundsStep) apply(_ *Scrubber, in, _ string) string {
	v, err := strconv.ParseFloat(strings.TrimSpace(in), 64)
	if err != nil {
		return ""
	}
	switch {
	case b.min != nil && v < *b.min:
		v = *b.min
	case b.max != nil && v > *b.max:
		v = *b.max
	default:
		return in
	}
	if !b.clamp {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// Bounds returns a step that checks a numeric cell against inclusive bounds
// (nil means unbounded). Non-numbers become empty; out-of-range numbers become
// empty, or the nearest bound when clamp is set.
func Bounds(lo, hi *float64, clamp bool) Step { return boundsStep{lo, hi, clamp} }

// maxSerial is the day after 9999-12-31, Excel's last date.
const maxSerial = 2958466

type dateStep struct {
	format []formatToken
	from   []string // Go layouts for text cells, tried in order
}

// Date cells are read from their stored serial, not the displayed text:
// excelize shows Excel's default short date as mm-dd-yy, losing the century.
func (d dateStep) apply(s *Scrubber, in, stored string) string {
	if in == stored { // text, a General-format number, or changed by an earlier step
		for _, layout := range d.from {
			if t, err := time.Parse(layout, strings.TrimSpace(in)); err == nil {
				return renderFormat(d.format, t)
			}
		}
	}
	serial, err := strconv.ParseFloat(strings.TrimSpace(stored), 64)
	if err != nil || !(serial >= 0 && serial < maxSerial) {
		return ""
	}
	t, err := excelize.ExcelDateToTime(serial, s.Date1904)
	if err != nil {
		return ""
	}
	return renderFormat(d.format, t)
}

// Date returns a step that writes dates in format (strftime codes, see
// parseFormat). Cells stored as numbers, which includes Excel date cells, are
// read as Excel dates; text is parsed with the from formats, first match
// wins. Anything else becomes empty.
func Date(format string, from []string) (Step, error) {
	if format == "" {
		return nil, errors.New("empty format")
	}
	tokens, err := parseFormat(format)
	if err != nil {
		return nil, err
	}
	step := dateStep{format: tokens}
	for _, f := range from {
		layout, err := parseLayout(f)
		if err != nil {
			return nil, fmt.Errorf("from %q: %w", f, err)
		}
		step.from = append(step.from, layout)
	}
	return step, nil
}
