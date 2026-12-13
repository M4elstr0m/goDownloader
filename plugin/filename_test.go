package plugin

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeCutsLongNamesOnRuneBoundaries(t *testing.T) {
	name := strings.Repeat("é", 150) + ".jpg"
	got := Sanitize(name)
	if len(got) > 200 || !utf8.ValidString(got) || !strings.HasSuffix(got, ".jpg") {
		t.Fatalf("%d %q", len(got), got)
	}
}
