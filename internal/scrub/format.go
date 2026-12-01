package scrub

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// formatToken is either literal text or a time layout for one format code.
// Rendering codes one at a time keeps literal text out of Go's layout
// parser, which would misread words like "Jan" or digits like "2006".
type formatToken struct {
	literal string
	layout  string
}

// formatCodes maps each supported strftime code to its Go layout. %F and %T
// are handled as expansions in parseFormat.
var formatCodes = map[byte]string{
	'Y': "2006", 'y': "06", 'm': "01", 'd': "02", 'e': "_2",
	'H': "15", 'I': "03", 'M': "04", 'S': "05", 'p': "PM",
	'b': "Jan", 'B': "January", 'a': "Mon", 'A': "Monday",
	'j': "002", 'z': "-0700", 'Z': "MST",
}

// parseTypeFormat validates that typ accepts a format and parses it.
func parseTypeFormat(typ, format string) ([]formatToken, error) {
	if _, isDate := dateLayouts[typ]; !isDate {
		return nil, fmt.Errorf("type %q does not take a format", typ)
	}
	if format == "" {
		return nil, errors.New("empty format")
	}
	return parseFormat(format)
}

// parseFormat splits a strftime-style format into tokens. Every "_" is a
// literal space (so formats survive whitespace-separated env values); "%%" is
// a literal percent sign.
func parseFormat(format string) ([]formatToken, error) {
	format = strings.ReplaceAll(format, "_", " ")
	var tokens []formatToken
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			tokens = append(tokens, formatToken{literal: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			lit.WriteByte(c)
			continue
		}
		i++
		if i == len(format) {
			return nil, errors.New("format ends with a lone %")
		}
		code := format[i]
		switch code {
		case '%':
			lit.WriteByte('%')
		case 'F':
			flush()
			tokens = append(tokens, formatToken{layout: "2006"}, formatToken{literal: "-"},
				formatToken{layout: "01"}, formatToken{literal: "-"}, formatToken{layout: "02"})
		case 'T':
			flush()
			tokens = append(tokens, formatToken{layout: "15"}, formatToken{literal: ":"},
				formatToken{layout: "04"}, formatToken{literal: ":"}, formatToken{layout: "05"})
		default:
			layout, ok := formatCodes[code]
			if !ok {
				return nil, fmt.Errorf("unknown format code %%%c", code)
			}
			flush()
			tokens = append(tokens, formatToken{layout: layout})
		}
	}
	flush()
	return tokens, nil
}

func renderFormat(tokens []formatToken, t time.Time) string {
	var b strings.Builder
	for _, tok := range tokens {
		if tok.layout == "" {
			b.WriteString(tok.literal)
		} else {
			b.WriteString(t.Format(tok.layout))
		}
	}
	return b.String()
}

var literalProbe = time.Date(2002, 12, 31, 23, 59, 59, 0, time.FixedZone("", 3600))

// parseLayout turns a strftime-style format into a Go layout for time.Parse.
// Months, days and 12-hour hours accept one or two digits.
func parseLayout(format string) (string, error) {
	if format == "" {
		return "", errors.New("empty format")
	}
	tokens, err := parseFormat(format)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, tok := range tokens {
		switch tok.layout {
		case "":
			// Go would read digits or words like "Jan" in a literal as layout
			// elements; formatting two unlike times exposes any such element.
			if (time.Time{}).Format(tok.literal) != tok.literal || literalProbe.Format(tok.literal) != tok.literal {
				return "", fmt.Errorf("literal text %q cannot be parsed", tok.literal)
			}
			b.WriteString(tok.literal)
		case "01", "02", "03":
			b.WriteString(tok.layout[1:])
		default:
			b.WriteString(tok.layout)
		}
	}
	return b.String(), nil
}
