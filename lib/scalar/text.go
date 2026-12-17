// Package scalar defines canonical text shared by MDB and attribute records.
package scalar

import (
	"cmp"
	"errors"
	"strings"
	"time"
)

var errInvalid = errors.New("invalid scalar value")

// Decimal accepts plain decimal notation. No floating point or exponent
// expansion is involved, even for values larger than a machine word.
func Decimal(s string) (string, error) {
	negative := strings.HasPrefix(s, "-")
	if negative || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	whole, frac, dot := strings.Cut(s, ".")
	if whole == "" || dot && frac == "" {
		return "", errInvalid
	}
	for i := range s {
		if (s[i] < '0' || s[i] > '9') && i != len(whole) {
			return "", errInvalid
		}
	}
	whole = strings.TrimLeft(whole, "0")
	frac = strings.TrimRight(frac, "0")
	if whole == "" {
		whole = "0"
	}
	if frac != "" {
		whole += "." + frac
	}
	if negative && whole != "0" {
		whole = "-" + whole
	}
	return whole, nil
}

// CompareDecimal compares canonical decimals by sign, integer width, then digits.
func CompareDecimal(a, b string) int {
	an, bn := a[0] == '-', b[0] == '-'
	if an != bn {
		if an {
			return -1
		}
		return 1
	}
	aw, _, _ := strings.Cut(a, ".")
	bw, _, _ := strings.Cut(b, ".")
	order := cmp.Compare(len(aw), len(bw))
	if order == 0 {
		order = cmp.Compare(a, b)
	}
	if an {
		return -order
	}
	return order
}

func Date(s string) (string, error) {
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return "", errInvalid
	}
	return s, nil
}

func DateTime(s string) (string, error) {
	// Reject truncation beyond nanoseconds and out-of-range UTC offsets.
	if len(s) < 20 || s[13] != ':' {
		return "", errInvalid
	}
	if z := strings.LastIndexAny(s, "+-Z"); z > 19 {
		if z-20 > 9 || s[19] != '.' {
			return "", errInvalid
		}
	}
	if !strings.HasSuffix(s, "Z") && (s[len(s)-5:len(s)-3] > "23" || s[len(s)-2:] > "59") {
		return "", errInvalid
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.UTC().Year() < 0 || t.UTC().Year() > 9999 {
		return "", errInvalid
	}
	return t.UTC().Format(time.RFC3339Nano), nil
}
