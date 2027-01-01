package assistant

import (
	"regexp"
	"unicode"
	"unicode/utf8"
)

var emailPattern = regexp.MustCompile(`[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}.\-]+\.\p{L}{2,}`)

// phonePattern wants a leading 0, +, or 84, so that prices and most order numbers stay.
var phonePattern = regexp.MustCompile(`(?:\(\+?84\)|\(0\d{1,3}\)|\+\d{1,3}|84|0)(?:[ .\-]{0,2}\(?\d\)?){7,13}`)

// minPhoneDigits is what separates a phone number from a date.
const minPhoneDigits = 9

// redact hides email addresses and phone numbers before text goes to the model.
func redact(s string) string {
	s = emailPattern.ReplaceAllLiteralString(s, "[email]")
	out, done := []byte(nil), 0
	for _, m := range phonePattern.FindAllStringIndex(s, -1) {
		before, _ := utf8.DecodeLastRuneInString(s[:m[0]])
		after, _ := utf8.DecodeRuneInString(s[m[1]:])
		// Part of a longer word or number: an order code, not a phone number.
		if unicode.IsLetter(before) || unicode.IsDigit(before) || unicode.IsDigit(after) || digits(s[m[0]:m[1]]) < minPhoneDigits {
			continue
		}
		out = append(append(out, s[done:m[0]]...), "[số điện thoại]"...)
		done = m[1]
	}
	return string(append(out, s[done:]...))
}

func digits(s string) (n int) {
	for _, r := range s {
		if unicode.IsDigit(r) {
			n++
		}
	}
	return n
}
