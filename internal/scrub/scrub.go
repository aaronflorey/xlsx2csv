// Package scrub replaces spreadsheet column values with consistent fake data.
package scrub

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/brianvoe/gofakeit/v7"
)

// generators maps a scrub type to the function producing its fake value.
// Add an entry here to support a new type.
var generators = map[string]func(*gofakeit.Faker) string{
	"name":       func(f *gofakeit.Faker) string { return f.Name() },
	"first_name": func(f *gofakeit.Faker) string { return f.FirstName() },
	"last_name":  func(f *gofakeit.Faker) string { return f.LastName() },
	"email":      func(f *gofakeit.Faker) string { return f.Email() },
	"phone":      func(f *gofakeit.Faker) string { return f.Phone() },
	"address":    func(f *gofakeit.Faker) string { return f.Address().Address },
	"company":    func(f *gofakeit.Faker) string { return f.Company() },
	"number":     func(f *gofakeit.Faker) string { return strconv.Itoa(f.Number(1, 1_000_000)) },
	"text":       func(f *gofakeit.Faker) string { return f.Sentence(6) },

	"street":      func(f *gofakeit.Faker) string { return f.Street() },
	"city":        func(f *gofakeit.Faker) string { return f.City() },
	"state":       func(f *gofakeit.Faker) string { return f.State() },
	"zip":         func(f *gofakeit.Faker) string { return f.Zip() },
	"country":     func(f *gofakeit.Faker) string { return f.Country() },
	"username":    func(f *gofakeit.Faker) string { return f.Username() },
	"url":         func(f *gofakeit.Faker) string { return f.URL() },
	"domain":      func(f *gofakeit.Faker) string { return f.DomainName() },
	"ipv4":        func(f *gofakeit.Faker) string { return f.IPv4Address() },
	"uuid":        func(f *gofakeit.Faker) string { return f.UUID() },
	"ssn":         func(f *gofakeit.Faker) string { return f.SSN() },
	"credit_card": func(f *gofakeit.Faker) string { return f.CreditCardNumber(nil) },
	"job_title":   func(f *gofakeit.Faker) string { return f.JobTitle() },
	"word":        func(f *gofakeit.Faker) string { return f.Word() },
	"paragraph":   func(f *gofakeit.Faker) string { return f.Paragraph() },
	"bool":        func(f *gofakeit.Faker) string { return strconv.FormatBool(f.Bool()) },
}

// dateLayouts lists the time-valued scrub types and their default output
// layout. They share one generated time per original value, so a format
// never changes which fake is chosen.
var dateLayouts = map[string]string{
	"date":     time.DateOnly,
	"datetime": time.RFC3339,
}

// specBoundary matches a comma that separates a type from a following
// "<int>=" column spec; group 1 is the start of that next spec.
var specBoundary = regexp.MustCompile(`\s*,\s*(\d+\s*=)`)

// splitSpecs splits each value at commas that precede a "<int>=" spec, so
// "1=name,2=email" (e.g. from XLSX2CSV_SCRUB) yields two specs. Stray commas
// left at the ends of a piece by whitespace splitting are dropped; any other
// comma stays part of the spec and is rejected later as an unknown type.
func splitSpecs(values []string) []string {
	var specs []string
	for _, value := range values {
		start := 0
		for _, m := range specBoundary.FindAllStringSubmatchIndex(value, -1) {
			specs = append(specs, value[start:m[0]])
			start = m[2]
		}
		specs = append(specs, value[start:])
	}
	out := specs[:0]
	for _, spec := range specs {
		if spec = strings.Trim(spec, ", \t"); spec != "" {
			out = append(out, spec)
		}
	}
	return out
}

// Scrubber replaces values in chosen columns with consistent fake data.
type Scrubber struct {
	// OnlyFilled leaves cells that are empty or hold only spaces and tabs
	// unchanged. When false, only a literal "" is skipped.
	OnlyFilled bool

	faker *gofakeit.Faker
	order []int                           // scrub columns ascending, for deterministic generation
	cols  map[int]string                  // 0-based column -> scrub type
	fmts  map[int][]formatToken           // 0-based column -> output format (date types only)
	cache map[string]map[string]string    // scrub type -> original -> fake
	times map[string]map[string]time.Time // date type -> original -> fake time
}

// New parses "<col>=<type>[:<format>]" specs (1-based columns); a value may
// hold several specs separated by commas. Only date types take a format (see
// parseFormat). A nil seed picks a random one. With no specs the result leaves
// every row unchanged.
func New(specs []string, seed *int64) (*Scrubber, error) {
	cols := map[int]string{}
	fmts := map[int][]formatToken{}
	for _, spec := range splitSpecs(specs) {
		colText, typ, ok := strings.Cut(spec, "=")
		if !ok {
			return nil, fmt.Errorf("invalid --scrub %q: want <col>=<type>[:<format>]", spec)
		}
		col, err := strconv.Atoi(strings.TrimSpace(colText))
		if err != nil {
			return nil, fmt.Errorf("invalid --scrub %q: column %q is not an integer", spec, colText)
		}
		if col < 1 {
			return nil, fmt.Errorf("invalid --scrub %q: column must be >= 1", spec)
		}
		typ, format, hasFormat := strings.Cut(typ, ":")
		typ = strings.TrimSpace(typ)
		if !isKnownType(typ) {
			return nil, fmt.Errorf("invalid --scrub %q: unknown type %q (available: %s)", spec, typ, strings.Join(TypeNames(), ", "))
		}
		if _, dup := cols[col-1]; dup {
			return nil, fmt.Errorf("invalid --scrub %q: column %d given more than once", spec, col)
		}
		if hasFormat {
			tokens, err := parseTypeFormat(typ, format)
			if err != nil {
				return nil, fmt.Errorf("invalid --scrub %q: %w", spec, err)
			}
			fmts[col-1] = tokens
		}
		cols[col-1] = typ
	}
	order := make([]int, 0, len(cols))
	for c := range cols {
		order = append(order, c)
	}
	slices.Sort(order)
	var s uint64
	if seed != nil {
		s = uint64(*seed) //nolint:gosec // reinterpreting the int64 seed bits is intended
	} else {
		s = uint64(time.Now().UnixNano())
	}
	return &Scrubber{
		faker: newFaker(s), order: order, cols: cols, fmts: fmts,
		cache: map[string]map[string]string{}, times: map[string]map[string]time.Time{},
	}, nil
}

// newFaker builds the same PCG-backed faker as gofakeit.New, but without its
// special case that turns seed 0 into a random seed, so 0 stays deterministic.
func newFaker(seed uint64) *gofakeit.Faker {
	return gofakeit.NewFaker(rand.NewPCG(seed, seed), true)
}

// TypeNames returns the supported scrub types in sorted order.
func TypeNames() []string {
	names := make([]string, 0, len(generators)+len(dateLayouts))
	for n := range generators {
		names = append(names, n)
	}
	for n := range dateLayouts {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Apply scrubs the configured columns of rows in place. When skipFirst is
// true the first row (the header) is left untouched. Empty cells and columns
// beyond a row's width are left alone, as are space- or tab-only cells when
// OnlyFilled is set.
func (s *Scrubber) Apply(rows [][]string, skipFirst bool) {
	for i, row := range rows {
		if skipFirst && i == 0 {
			continue
		}
		for _, col := range s.order {
			if col < len(row) && s.shouldScrub(row[col]) {
				row[col] = s.fake(col, row[col])
			}
		}
	}
}

func (s *Scrubber) shouldScrub(cell string) bool {
	if s.OnlyFilled {
		return strings.Trim(cell, " \t") != ""
	}
	return cell != ""
}

func (s *Scrubber) fake(col int, original string) string {
	typ := s.cols[col]
	if layout, isDate := dateLayouts[typ]; isDate {
		t := s.fakeTime(typ, original)
		if tokens := s.fmts[col]; tokens != nil {
			return renderFormat(tokens, t)
		}
		return t.Format(layout)
	}
	byValue := s.cache[typ]
	if byValue == nil {
		byValue = map[string]string{}
		s.cache[typ] = byValue
	}
	if v, ok := byValue[original]; ok {
		return v
	}
	v := generators[typ](s.faker)
	byValue[original] = v
	return v
}

func (s *Scrubber) fakeTime(typ, original string) time.Time {
	byValue := s.times[typ]
	if byValue == nil {
		byValue = map[string]time.Time{}
		s.times[typ] = byValue
	}
	if t, ok := byValue[original]; ok {
		return t
	}
	t := s.faker.Date()
	byValue[original] = t
	return t
}

func isKnownType(typ string) bool {
	_, gen := generators[typ]
	_, date := dateLayouts[typ]
	return gen || date
}
