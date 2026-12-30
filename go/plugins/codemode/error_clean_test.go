package codemode

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestSyntaxErrorCaretAligns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, code string }{
		{"wide and combining characters", "let x = 1;\n/* 中😀e\u0301 */ @"},
		{"long line", "/* " + strings.Repeat("😀", 200) + " */ @"},
		{"CRLF", "let x = 1;\r\n\t@"},
		{"Unicode separator", "let x = 1;\u2028@"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cm := New(time.Second)
			_, err := cm.Run(tc.code)
			if err == nil {
				t.Fatal("want syntax error")
			}
			lines := strings.Split(err.Error(), "\n")
			if len(lines) != 3 || !utf8.ValidString(lines[1]) {
				t.Fatalf("want diagnostic, valid UTF-8 source and caret: %q", err)
			}
			before, _, found := strings.Cut(lines[1], "@")
			if !found || lines[2] != strings.Repeat(" ", ansi.StringWidth(before))+"^" {
				t.Errorf("caret not aligned:\n%s", err)
			}
		})
	}
}

func TestThrownSyntaxErrorDoesNotClaimSource(t *testing.T) {
	t.Parallel()
	cm := New(time.Second)
	if _, err := cm.Run("throw new SyntaxError('custom (line 1, column 5)')"); err == nil || err.Error() != "SyntaxError: custom (line 1, column 5)" {
		t.Fatalf("error = %v", err)
	}
}
