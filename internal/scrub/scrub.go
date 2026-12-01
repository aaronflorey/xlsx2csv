// Package scrub replaces spreadsheet column values with consistent fake data.
package scrub

import (
	"fmt"
	"maps"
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
// "[<sheetref>!]<int>=" spec; group 1 is the start of that next spec. A sheet
// ref containing a comma is not recognised here.
var specBoundary = regexp.MustCompile(`\s*,\s*((?:[^,]*!)?\d+\s*=)`)

// scopeBoundary matches the "!" that ends a sheet ref: one immediately
// followed by "<int>=". The last such "!" in a spec wins, since sheet names
// may themselves contain "!".
var scopeBoundary = regexp.MustCompile(`!(\d+\s*=)`)

// globalSpec matches a spec with no sheet ref.
var globalSpec = regexp.MustCompile(`^\s*\d+\s*=`)

// splitSpecs splits each value at commas that precede a "[<sheetref>!]<int>="
// spec, so "1=name,2=email" (e.g. from XLSX2CSV_SCRUB) yields two specs. Stray commas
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

// ruleSet holds the column rules that apply to one scope.
type ruleSet struct {
	cols  map[int][]Step    // 0-based column -> steps
	names map[string][]Step // header text (row 1) -> steps
}

func newRuleSet() ruleSet {
	return ruleSet{cols: map[int][]Step{}, names: map[string][]Step{}}
}

// resolve returns the steps by 0-based column, locating each header-named
// rule in header (the original row 1). A name that is missing, appears in
// several columns, or names a column that also has an index rule is an error.
func (r ruleSet) resolve(header []string) (map[int][]Step, error) {
	cols := maps.Clone(r.cols)
	for _, name := range slices.Sorted(maps.Keys(r.names)) {
		col, err := Column{Header: name}.Locate(header)
		if err != nil {
			return nil, err
		}
		if _, dup := cols[col]; dup {
			return nil, fmt.Errorf("header %q and column %d are the same column", name, col+1)
		}
		cols[col] = r.names[name]
	}
	return cols, nil
}

// scopedRules are the rules written with one raw sheet ref.
type scopedRules struct {
	ref   string
	rules ruleSet
}

// Scrubber replaces values in chosen columns with consistent fake data.
// Rules without a sheet ref apply to every sheet; a sheet-scoped rule
// overrides the global rule for the same column on that sheet.
type Scrubber struct {
	// OnlyFilled leaves cells that are empty or hold only spaces and tabs
	// unchanged. When false, only a literal "" is skipped.
	OnlyFilled bool

	// Date1904 reads date serials with the 1904 epoch of some Mac workbooks.
	Date1904 bool

	ruleSet                     // global rules
	scoped  []scopedRules       // rules by raw sheet ref, in first-seen order
	sheets  map[string]*ruleSet // sheet name -> its scoped rules, which override the global ones (see Bind)
	faker   *gofakeit.Faker
	cache   map[string]map[string]string    // scrub type -> original -> fake
	times   map[string]map[string]time.Time // date type -> original -> fake time
}

// New parses "[<sheetref>!]<col>=<type>[:<format>]" specs (1-based columns); a
// value may hold several specs separated by commas. A sheet ref is a sheet name
// or 1-based index; it is stored as written and resolved later by Bind. Only
// date types take a format (see parseFormat). A nil seed picks a random one.
// With no specs the result leaves every row unchanged.
func New(specs []string, seed *int64) (*Scrubber, error) {
	s := &Scrubber{
		ruleSet: newRuleSet(), sheets: map[string]*ruleSet{},
		cache: map[string]map[string]string{}, times: map[string]map[string]time.Time{},
	}
	for _, spec := range splitSpecs(specs) {
		ref, col, typ, format, err := parseSpec(spec)
		if err != nil {
			return nil, err
		}
		rules := &s.ruleSet
		if ref != "" {
			rules = s.scopedFor(ref)
		}
		if _, dup := rules.cols[col]; dup {
			return nil, fmt.Errorf("invalid --scrub %q: column %d given more than once", spec, col+1)
		}
		rules.cols[col] = []Step{fakeStep{typ: typ, format: format}}
	}
	var seedBits uint64
	if seed != nil {
		seedBits = uint64(*seed) //nolint:gosec // reinterpreting the int64 seed bits is intended
	} else {
		seedBits = uint64(time.Now().UnixNano())
	}
	s.faker = newFaker(seedBits)
	return s, nil
}

func (s *Scrubber) scopedFor(ref string) *ruleSet {
	for i := range s.scoped {
		if s.scoped[i].ref == ref {
			return &s.scoped[i].rules
		}
	}
	s.scoped = append(s.scoped, scopedRules{ref: ref, rules: newRuleSet()})
	return &s.scoped[len(s.scoped)-1].rules
}

// parseSpec parses one "[<sheetref>!]<col>=<type>[:<format>]" spec into its
// raw sheet ref ("" when global), 0-based column, type and optional format.
func parseSpec(spec string) (ref string, col int, typ string, format []formatToken, err error) {
	body := spec
	if !globalSpec.MatchString(spec) {
		if all := scopeBoundary.FindAllStringSubmatchIndex(spec, -1); len(all) > 0 {
			last := all[len(all)-1]
			ref, body = strings.TrimSpace(spec[:last[0]]), spec[last[0]+1:]
			if ref == "" {
				return "", 0, "", nil, fmt.Errorf("invalid --scrub %q: empty sheet reference", spec)
			}
		}
	}
	colText, typeText, ok := strings.Cut(body, "=")
	if !ok {
		return "", 0, "", nil, fmt.Errorf("invalid --scrub %q: want [<sheet>!]<col>=<type>[:<format>]", spec)
	}
	n, err := strconv.Atoi(strings.TrimSpace(colText))
	if err != nil {
		return "", 0, "", nil, fmt.Errorf("invalid --scrub %q: column %q is not an integer", spec, colText)
	}
	if n < 1 {
		return "", 0, "", nil, fmt.Errorf("invalid --scrub %q: column must be >= 1", spec)
	}
	typeText, formatText, hasFormat := strings.Cut(typeText, ":")
	typ = strings.TrimSpace(typeText)
	if !isKnownType(typ) {
		return "", 0, "", nil, fmt.Errorf("invalid --scrub %q: unknown type %q (available: %s)", spec, typ, strings.Join(TypeNames(), ", "))
	}
	if hasFormat {
		if format, err = parseTypeFormat(typ, formatText); err != nil {
			return "", 0, "", nil, fmt.Errorf("invalid --scrub %q: %w", spec, err)
		}
	}
	return ref, n - 1, typ, format, nil
}

// Refs returns the distinct raw sheet refs used by scoped rules.
func (s *Scrubber) Refs() []string {
	refs := make([]string, len(s.scoped))
	for i, sc := range s.scoped {
		refs[i] = sc.ref
	}
	return refs
}

// Bind records which sheet each raw ref (see Refs) names and groups the
// scoped rules by sheet; Apply lets them override the global ones. It fails
// when two refs resolve to the same sheet and both set one column.
func (s *Scrubber) Bind(resolved map[string]string) error {
	owner := map[string]map[string]string{} // sheet -> column -> raw ref that set it
	for _, sc := range s.scoped {
		sheet, ok := resolved[sc.ref]
		if !ok {
			return fmt.Errorf("sheet reference %q was not resolved", sc.ref)
		}
		merged := s.sheets[sheet]
		if merged == nil {
			rules := newRuleSet()
			merged = &rules
			s.sheets[sheet] = merged
			owner[sheet] = map[string]string{}
		}
		claim := func(column string) error {
			if prev, dup := owner[sheet][column]; dup {
				return fmt.Errorf("invalid --scrub: %s of sheet %q given more than once (%q and %q)", column, sheet, prev, sc.ref)
			}
			owner[sheet][column] = sc.ref
			return nil
		}
		for _, col := range slices.Sorted(maps.Keys(sc.rules.cols)) {
			if err := claim(fmt.Sprintf("column %d", col+1)); err != nil {
				return err
			}
			merged.cols[col] = sc.rules.cols[col]
		}
		for _, name := range slices.Sorted(maps.Keys(sc.rules.names)) {
			if err := claim(fmt.Sprintf("column %q", name)); err != nil {
				return err
			}
			merged.names[name] = sc.rules.names[name]
		}
	}
	return nil
}

// Fork returns a Scrubber with no rules that shares this one's fake-data
// source and caches, so an original value gets the same fake across forks.
func (s *Scrubber) Fork() *Scrubber {
	c := *s
	c.ruleSet = newRuleSet()
	c.scoped = nil
	c.sheets = map[string]*ruleSet{}
	return &c
}

// Column names a column by 1-based Index, or by Header text matched against
// the original row 1 when Index is 0.
type Column struct {
	Index  int
	Header string
}

// Locate returns the 0-based position of c in header. A header name that is
// missing or appears in several columns is an error, as is an index past the
// end of header.
func (c Column) Locate(header []string) (int, error) {
	if c.Index > 0 {
		if c.Index > len(header) {
			return 0, fmt.Errorf("column %d is beyond the %d columns of the sheet", c.Index, len(header))
		}
		return c.Index - 1, nil
	}
	col := slices.Index(header, c.Header)
	if col < 0 {
		return 0, fmt.Errorf("no column has the header %q", c.Header)
	}
	if last := slices.Index(header[col+1:], c.Header); last >= 0 {
		return 0, fmt.Errorf("header %q matches columns %d and %d", c.Header, col+1, col+last+2)
	}
	return col, nil
}

// AddRule sets the steps for col on the sheet written as sheetRef (resolved
// later by Bind), or on every sheet when sheetRef is "". Empty steps keep the
// column as is, which lets a sheet rule switch off a global one.
func (s *Scrubber) AddRule(sheetRef string, col Column, steps []Step) error {
	rules := &s.ruleSet
	if sheetRef != "" {
		rules = s.scopedFor(sheetRef)
	}
	if col.Index > 0 {
		if _, dup := rules.cols[col.Index-1]; dup {
			return fmt.Errorf("column %d given more than once", col.Index)
		}
		rules.cols[col.Index-1] = steps
		return nil
	}
	if _, dup := rules.names[col.Header]; dup {
		return fmt.Errorf("column %q given more than once", col.Header)
	}
	rules.names[col.Header] = steps
	return nil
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

// Apply runs the configured steps over their columns on sheet in rows, in
// place. Sheets with scoped rules must have been set up with Bind. When
// skipFirst is true the first row (the header) is left untouched. Empty cells
// and columns beyond a row's width are left alone, as are space- or tab-only
// cells when OnlyFilled is set. Header-named columns are located in the
// original first row. stored holds the same rows as saved in the workbook
// (see NeedsStored); it may be nil.
func (s *Scrubber) Apply(sheet string, rows, stored [][]string, skipFirst bool) error {
	if len(rows) == 0 {
		return nil
	}
	rules, err := s.resolve(rows[0])
	if err != nil {
		return err
	}
	if own, ok := s.sheets[sheet]; ok {
		over, err := own.resolve(rows[0])
		if err != nil {
			return err
		}
		maps.Copy(rules, over)
	}
	order := slices.Sorted(maps.Keys(rules)) // ascending, for deterministic generation
	for i, row := range rows {
		if skipFirst && i == 0 {
			continue
		}
		for _, col := range order {
			if col < len(row) && s.shouldScrub(row[col]) {
				orig := row[col]
				if i < len(stored) && col < len(stored[i]) {
					orig = stored[i][col]
				}
				row[col] = s.run(rules[col], row[col], orig)
			}
		}
	}
	return nil
}

// NeedsStored reports whether any step reads stored cell values, so Apply
// should be given them.
func (s *Scrubber) NeedsStored() bool {
	sets := make([]ruleSet, 1, 1+len(s.scoped))
	sets[0] = s.ruleSet
	for _, sc := range s.scoped {
		sets = append(sets, sc.rules)
	}
	isDate := func(st Step) bool { _, ok := st.(dateStep); return ok }
	for _, rs := range sets {
		for steps := range maps.Values(rs.cols) {
			if slices.ContainsFunc(steps, isDate) {
				return true
			}
		}
		for steps := range maps.Values(rs.names) {
			if slices.ContainsFunc(steps, isDate) {
				return true
			}
		}
	}
	return false
}

func (s *Scrubber) shouldScrub(cell string) bool {
	if s.OnlyFilled {
		return strings.Trim(cell, " \t") != ""
	}
	return cell != ""
}

func (s *Scrubber) fake(typ string, format []formatToken, original string) string {
	if layout, isDate := dateLayouts[typ]; isDate {
		t := s.fakeTime(typ, original)
		if format != nil {
			return renderFormat(format, t)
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
