package bazeldebug

import (
	"math"
	"unicode/utf8"
)

// Bazel keeps a Starlark string as its raw UTF-8 bytes, one byte per
// character, and the debug protocol carries it in that form: "é" arrives as
// "Ã©", and Bazel compares the paths we send against that spelling. These two
// functions convert where messages are written and read.
//
// Bazel's development branch converts on its side instead. Reading such a server
// still works, and breakpoints are sent in both spellings. Non-ASCII text in
// evaluate statements, and in conditions of breakpoints on ASCII paths, still
// reaches it encoded twice.

// toBazelString spells each byte of s as one character.
func toBazelString(s string) string {
	if isASCII(s) {
		return s
	}
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return string(r)
}

// fromBazelString turns characters up to U+00FF back into bytes. Text with
// other characters, or whose bytes are not valid UTF-8, did not come from
// Bazel's byte form and is returned unchanged.
func fromBazelString(s string) string {
	if isASCII(s) {
		return s
	}
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > math.MaxUint8 {
			return s
		}
		b = append(b, byte(r))
	}
	if !utf8.Valid(b) {
		return s
	}
	return string(b)
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
