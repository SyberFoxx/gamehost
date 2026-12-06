package minecraft

import (
	"strconv"
	"strings"
)

// satisfies reports whether a version matches a Fabric version predicate.
// The grammar is the subset the Fabric loader documents: a space separated list
// of terms that must all hold, each one of `*`, `=`, `>`, `>=`, `<`, `<=`, `~`,
// `^` or a bare version, where a bare version with fewer than three numbers or
// a trailing `x` is a prefix range (`1.21` means 1.21.x).
func satisfies(predicate, version string) bool {
	predicate = strings.TrimSpace(predicate)
	if predicate == "" || predicate == "*" {
		return true
	}
	have := parseVersion(version)
	// An array of ranges is joined with || by the decoder.
	if strings.Contains(predicate, "||") {
		for _, alternative := range strings.Split(predicate, "||") {
			if satisfies(strings.TrimSpace(alternative), version) {
				return true
			}
		}
		return false
	}
	for _, term := range strings.Fields(predicate) {
		if !matchTerm(term, have) {
			return false
		}
	}
	return true
}

// matchTerm applies one predicate term to a parsed version.
func matchTerm(term string, have []int) bool {
	switch {
	case term == "*" || term == "x" || term == "X":
		return true
	case strings.HasPrefix(term, ">="):
		return compare(have, parseVersion(term[2:])) >= 0
	case strings.HasPrefix(term, "<="):
		return compare(have, parseVersion(term[2:])) <= 0
	case strings.HasPrefix(term, ">"):
		return compare(have, parseVersion(term[1:])) > 0
	case strings.HasPrefix(term, "<"):
		return compare(have, parseVersion(term[1:])) < 0
	case strings.HasPrefix(term, "="):
		return matchRange(term[1:], have)
	case strings.HasPrefix(term, "~"):
		low := parseVersion(term[1:])
		return compare(have, low) >= 0 && compare(have, bump(low, 1)) < 0
	case strings.HasPrefix(term, "^"):
		low := parseVersion(term[1:])
		return compare(have, low) >= 0 && compare(have, bump(low, 0)) < 0
	default:
		return matchRange(term, have)
	}
}

// matchRange handles a bare version: exact when it names three numbers, a
// prefix range when it names fewer or ends in x.
func matchRange(raw string, have []int) bool {
	parts := strings.Split(raw, ".")
	if len(parts) == 0 {
		return true
	}
	exact := len(parts) >= 3
	wildcard := false
	low := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "x" || part == "X" || part == "*" {
			wildcard = true
			break
		}
		low = append(low, leadingNumber(part))
	}
	if wildcard {
		exact = false
	}
	if exact && len(low) == len(parts) {
		return compare(have, low) == 0
	}
	// A short version names a range: 1.21 means 1.21.x.
	return compare(have, low) >= 0 && compare(have, bump(low, len(low)-1)) < 0
}

// bump raises the given component and zeroes the ones after it.
func bump(version []int, index int) []int {
	if index < 0 || index >= len(version) {
		return append(append([]int{}, version...), 1)
	}
	out := append([]int{}, version...)
	out[index]++
	for i := index + 1; i < len(out); i++ {
		out[i] = 0
	}
	return out
}

// compare orders two parsed versions component by component.
func compare(left, right []int) int {
	size := len(left)
	if len(right) > size {
		size = len(right)
	}
	for i := 0; i < size; i++ {
		var a, b int
		if i < len(left) {
			a = left[i]
		}
		if i < len(right) {
			b = right[i]
		}
		if a != b {
			if a > b {
				return 1
			}
			return -1
		}
	}
	return 0
}

// parseVersion reads the numeric components of a version, ignoring suffixes.
func parseVersion(version string) []int {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	version = strings.SplitN(version, "-", 2)[0]
	version = strings.SplitN(version, "+", 2)[0]
	parts := strings.Split(version, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			break
		}
		out = append(out, leadingNumber(part))
	}
	return out
}

// leadingNumber reads the digits a component starts with.
func leadingNumber(part string) int {
	end := 0
	for end < len(part) && part[end] >= '0' && part[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	number, err := strconv.Atoi(part[:end])
	if err != nil {
		return 0
	}
	return number
}
