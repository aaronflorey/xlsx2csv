package scrub

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRenderFormat(t *testing.T) {
	// Saturday 2 Jan 2021 15:04:05 -0700; day of year 2; 24h hour 15 -> 03 PM.
	ts := time.Date(2021, time.January, 2, 15, 4, 5, 0, time.FixedZone("MST", -7*3600))
	cases := map[string]string{
		"%Y": "2021", "%y": "21", "%m": "01", "%d": "02", "%e": " 2",
		"%H": "15", "%I": "03", "%M": "04", "%S": "05", "%p": "PM",
		"%b": "Jan", "%B": "January", "%a": "Sat", "%A": "Saturday",
		"%j": "002", "%z": "-0700", "%Z": "MST",
		"%F": "2021-01-02", "%T": "15:04:05", "%%": "%", "100%%": "100%",
		"%Y-%m-%d_%H:%M":     "2021-01-02 15:04",
		"%B_%e,_%Y":          "January  2, 2021",
		"Year_2006:_%Y":      "Year 2006: 2021",
		"Jan_PM_1_15_Mon_%d": "Jan PM 1 15 Mon 02",
	}
	for format, want := range cases {
		tokens, err := parseFormat(format)
		if err != nil {
			t.Errorf("parseFormat(%q): %v", format, err)
			continue
		}
		if got := renderFormat(tokens, ts); got != want {
			t.Errorf("format %q = %q, want %q", format, got, want)
		}
	}
}

func TestFormatErrors(t *testing.T) {
	cases := map[string]string{
		"1=name:x":   `invalid --scrub "1=name:x": type "name" does not take a format`,
		"3=date:":    `invalid --scrub "3=date:": empty format`,
		"3=date:%Q":  `invalid --scrub "3=date:%Q": unknown format code %Q`,
		"3=date:%Y%": `invalid --scrub "3=date:%Y%": format ends with a lone %`,
	}
	for spec, want := range cases {
		if _, err := New([]string{spec}, nil); err == nil || err.Error() != want {
			t.Errorf("New(%q) err = %v, want %q", spec, err, want)
		}
	}
}

func TestFormatAppliedWithoutChangingFake(t *testing.T) {
	apply := func(spec ...string) []string {
		row := []string{"Ann Lee", "Ann Lee"}
		mustApply(t, mustScrubber(t, 42, spec...), "", [][]string{row}, false)
		return row
	}
	// No format: unchanged from before formats existed (one spec per run so
	// each draws the first value from the seeded faker).
	for spec, want := range map[string]string{
		"1=name": "Jessica Hills", "1=date": "1978-05-20", "1=datetime": "1978-05-20T12:57:15Z",
		"1=datetime:%Y-%m-%d_%H:%M": "1978-05-20 12:57",
	} {
		if got := apply(spec)[0]; got != want {
			t.Errorf("%s = %q, want %q", spec, got, want)
		}
	}
	// Same original, different formats, same underlying fake.
	got := apply("1=date:%d/%m/%Y", "2=date:%Y")
	if want := []string{"20/05/1978", "1978"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormatCommaSplitting(t *testing.T) {
	got := splitSpecs([]string{"3=date:%b_%e,_%Y,4=name"})
	if want := []string{"3=date:%b_%e,_%Y", "4=name"}; !reflect.DeepEqual(got, want) {
		t.Errorf("splitSpecs = %q, want %q", got, want)
	}
	s := mustScrubber(t, 42, "1=date:%b_%e,_%Y,2=name")
	if want := map[int]string{0: "date", 1: "name"}; !reflect.DeepEqual(fakeTypes(s), want) {
		t.Errorf("types = %v, want %v", fakeTypes(s), want)
	}
	rows := [][]string{{"x", "y"}}
	mustApply(t, s, "", rows, false)
	if rows[0][0] != "May 20, 1978" {
		t.Errorf("date = %q", rows[0][0])
	}
	if _, err := New([]string{"1=date:%Y", "1=date:%d"}, nil); err == nil || !strings.Contains(err.Error(), `"1=date:%d"`) {
		t.Errorf("duplicate err = %v", err)
	}
}
