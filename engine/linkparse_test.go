package engine

import (
	"reflect"
	"testing"
)

func TestExtractLinks(t *testing.T) {
	in := "see http://a.example/x.zip, and (https://b.example/p?q=1). dup http://a.example/x.zip\nftp://c.example/f\n<a href=\"https://d.example/h\">x</a> notaurl example.com"
	want := []string{"http://a.example/x.zip", "https://b.example/p?q=1", "ftp://c.example/f", "https://d.example/h"}
	if got := ExtractLinks(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := ExtractLinks("nothing here"); len(got) != 0 {
		t.Fatal(got)
	}
}
