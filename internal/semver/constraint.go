package semver

import (
	"strconv"
	"strings"
)

type triple [3]int

func (a triple) cmp(b triple) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// next bumps the last given part: the exclusive upper bound of "8.2" is 8.3.0.
func next(t triple, n int) triple {
	if n == 0 {
		return triple{1 << 30}
	}
	out := triple{}
	copy(out[:n], t[:n])
	out[n-1]++
	return out
}

// Satisfies reports whether version matches a Composer (composer true) or
// npm constraint, such as "^8.2", ">=20.9.0" or "^7.4 || ^8.0". ok is false
// when the constraint or version cannot be parsed, so callers skip the check
// instead of reporting a false mismatch. Pre-release and stability suffixes
// are ignored: this answers "is this runtime line supported".
func Satisfies(version, constraint string, composer bool) (match, ok bool) {
	v, n, ok := parse(version)
	if !ok || n == 0 {
		return false, false
	}
	constraint = strings.ReplaceAll(constraint, "||", "|")
	for _, alt := range strings.Split(constraint, "|") {
		m, ok := satisfiesAll(v, alt, composer)
		if !ok {
			return false, false
		}
		if m {
			return true, true
		}
	}
	return false, true
}

func satisfiesAll(v triple, alt string, composer bool) (match, ok bool) {
	alt = strings.TrimSpace(alt)
	if lo, hi, found := strings.Cut(alt, " - "); found {
		l, _, okL := parse(lo)
		h, nh, okH := parse(hi)
		if !okL || !okH {
			return false, false
		}
		upper := v.cmp(h) <= 0
		if nh < 3 {
			upper = v.cmp(next(h, nh)) < 0
		}
		return v.cmp(l) >= 0 && upper, true
	}

	// NOTE: "8.2 <9" and "8.2,<9" are both ANDs; an operator may also be
	// separated from its version (">= 8.2").
	fields := strings.Fields(strings.ReplaceAll(alt, ",", " "))
	match = true
	for i := 0; i < len(fields); i++ {
		c := fields[i]
		if strings.Trim(c, "<>=!^~") == "" && i+1 < len(fields) {
			i++
			c += fields[i]
		}
		m, ok := satisfiesOne(v, c, composer)
		if !ok {
			return false, false
		}
		match = match && m
	}
	return match, true
}

func satisfiesOne(v triple, c string, composer bool) (match, ok bool) {
	op := ""
	for _, prefix := range []string{">=", "<=", "!=", ">", "<", "=", "^", "~"} {
		if strings.HasPrefix(c, prefix) {
			op, c = prefix, c[len(prefix):]
			break
		}
	}
	p, n, ok := parse(c)
	if !ok {
		return false, false
	}
	between := func(lo, hi triple) bool { return v.cmp(lo) >= 0 && v.cmp(hi) < 0 }
	switch op {
	case "", "=":
		if n < 3 {
			return between(p, next(p, n)), true
		}
		return v.cmp(p) == 0, true
	case ">=":
		return v.cmp(p) >= 0, true
	case ">":
		return v.cmp(p) > 0, true
	case "<":
		return v.cmp(p) < 0, true
	case "<=":
		if n < 3 {
			return v.cmp(next(p, n)) < 0, true
		}
		return v.cmp(p) <= 0, true
	case "!=":
		return v.cmp(p) != 0, true
	case "^":
		// The first non-zero part is the one that may not change.
		bump := 1
		for bump < n && p[bump-1] == 0 {
			bump++
		}
		return between(p, next(p, bump)), true
	case "~":
		bump := min(n, 2)
		if composer && n == 2 {
			// NOTE: Composer's ~8.2 means >=8.2 <9.0, npm's means <8.3.
			bump = 1
		}
		return between(p, next(p, bump)), true
	}
	return false, false
}

// parse reads "8.2.1", "v20", "8.2.*", "7.4.x-dev" or "*" into its numeric
// parts and how many were given before any wildcard.
func parse(s string) (triple, int, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "@")
	s = strings.TrimSuffix(s, "-dev")
	s, _, _ = strings.Cut(s, "-")
	s, _, _ = strings.Cut(s, "+")
	var t triple
	if s == "" {
		return t, 0, false
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		parts = parts[:3]
	}
	for i, part := range parts {
		if part == "*" || part == "x" || part == "X" {
			return t, i, true
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return t, 0, false
		}
		t[i] = n
	}
	return t, len(parts), true
}
