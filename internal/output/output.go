// Package output defines the machine-readable result shared by all commands.
package output

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

type Result struct {
	OK        bool   `json:"ok"`
	Data      any    `json:"data,omitempty"`
	Code      string `json:"code,omitempty"`
	Message   string `json:"error,omitempty"`
	Hint      string `json:"hint,omitempty"`
	Retryable *bool  `json:"retryable,omitempty"`
	Exit      int    `json:"-"`
}

func (r *Result) Error() string { return r.Message }
func Fail(code, message, hint string) *Result {
	exit := 1
	switch code {
	case "usage", "ambiguous", "not_found", "confirmation_required", "cancelled", "configuration":
		exit = 2
	case "authentication":
		exit = 3
	case "forbidden":
		exit = 4
	case "conflict", "creation_unconfirmed", "write_unconfirmed":
		exit = 5
	case "partial_failure":
		exit = 6
	}
	return &Result{Code: code, Message: message, Hint: hint, Exit: exit, Retryable: new(bool)}
}
func AsError(err error) *Result {
	var r *Result
	if errors.As(err, &r) {
		return r
	}
	return Fail("usage", err.Error(), "Consultez --help pour vérifier les arguments.")
}

// Control characters from project names or server errors must not reach a terminal.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}
func Duration(seconds int) string {
	sign := ""
	if seconds < 0 {
		seconds = -seconds
		sign = "-"
	}
	return fmt.Sprintf("%s%dh%02d", sign, seconds/3600, seconds%3600/60)
}
