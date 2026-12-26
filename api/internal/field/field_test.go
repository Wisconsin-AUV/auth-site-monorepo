package field

import (
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	units := Spec{Type: Choice, Choices: []string{"metric", "imperial"}}
	for _, tt := range []struct {
		spec Spec
		in   string
		// want is empty for a value that is refused.
		want string
	}{
		{Spec{Type: Text}, `" Mechanical "`, `"Mechanical"`},
		{Spec{Type: Text}, `"  "`, ""},
		{Spec{Type: Text}, `"` + strings.Repeat("a", maxText+1) + `"`, ""},
		{Spec{Type: Text}, `"a\u0000b"`, ""},
		{Spec{Type: Text}, `5`, ""},
		{Spec{Type: Text}, `null`, ""},
		{Spec{Type: Number}, `2027`, `2027`},
		{Spec{Type: Number}, `2.027e3`, `2027`},
		{Spec{Type: Number}, `"2027"`, ""},
		{Spec{Type: Number}, `null`, ""},
		{Spec{Type: Number}, `1e999`, ""},
		{Spec{Type: Boolean}, `false`, `false`},
		{Spec{Type: Boolean}, `null`, ""},
		{Spec{Type: Boolean}, `"true"`, ""},
		{Spec{Type: Date}, `"2027-05-10"`, `"2027-05-10"`},
		{Spec{Type: Date}, `"2027-02-30"`, ""},
		{Spec{Type: Date}, `"05/10/2027"`, ""},
		{units, `"metric"`, `"metric"`},
		{units, `"Metric"`, ""},
		{units, `["metric"]`, ""},
		{Spec{Type: "list"}, `"a"`, ""},
	} {
		got, err := tt.spec.Clean([]byte(tt.in))
		if string(got) != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("%s %s = %s, %v; want %q", tt.spec.Type, tt.in, got, err, tt.want)
		}
	}
}

func TestFormReadsBackWhatItWrote(t *testing.T) {
	for typ, typed := range map[Type]string{
		Text: `Ko"n, 7`, Number: "2027", Boolean: "false", Date: "2027-05-10",
	} {
		value, err := Spec{Type: typ}.Parse(" " + typed + " ")
		if err != nil {
			t.Errorf("%s: %v", typ, err)
		}
		if got := Format(value); got != typed {
			t.Errorf("%s: read back %q, want %q", typ, got, typed)
		}
	}
	for _, typed := range []string{"", "0x10", "inf", "20 27", "null"} {
		if v, err := (Spec{Type: Number}).Parse(typed); err == nil {
			t.Errorf("%q is the number %s", typed, v)
		}
	}
}
