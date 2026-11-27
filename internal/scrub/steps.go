package scrub

import (
	"fmt"
	"regexp"
	"strings"
)

// Step turns one cell value into another. A column's steps run in order.
type Step interface {
	apply(s *Scrubber, in string) string
}

// run feeds value through steps in order.
func (s *Scrubber) run(steps []Step, value string) string {
	for _, step := range steps {
		value = step.apply(s, value)
	}
	return value
}

// fakeStep replaces the value with fake data of one type.
type fakeStep struct {
	typ    string
	format []formatToken // date types only; nil means the default layout
}

func (f fakeStep) apply(s *Scrubber, in string) string { return s.fake(f.typ, f.format, in) }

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

func (r replaceStep) apply(_ *Scrubber, in string) string {
	return strings.ReplaceAll(in, r.find, r.replacement)
}

// Replace returns a step that replaces every literal occurrence of find.
func Replace(find, replacement string) Step { return replaceStep{find, replacement} }

type regexStep struct {
	re          *regexp.Regexp
	replacement string
}

func (r regexStep) apply(_ *Scrubber, in string) string {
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
