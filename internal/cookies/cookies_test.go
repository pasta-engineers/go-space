package cookies

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	input := "# Netscape\n#HttpOnly_.x.com\tTRUE\t/\tTRUE\t0\tauth_token\tauth\n.twitter.com\tTRUE\t/\tTRUE\t0\tct0\tcsrf\n.evil.com\tTRUE\t/\tTRUE\t0\tct0\tbad\n"
	got, err := Parse(strings.NewReader(input))
	if err != nil || got["auth_token"] != "auth" || got["ct0"] != "csrf" {
		t.Fatalf("Parse = %v, %v", got, err)
	}
}
func TestMissingCookie(t *testing.T) {
	if _, err := Parse(strings.NewReader("")); err == nil {
		t.Fatal("expected error")
	}
}
