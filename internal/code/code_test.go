package code

import (
	"reflect"
	"testing"
)

func TestFingerprint(t *testing.T) {
	const pour = "func pour(cups int) int {\n\treturn cups * 2\n}\n"
	tests := []struct {
		name, file, before, after string
		same                      bool
	}{
		{"formatting", "tea.go", pour, "func pour(cups int) int { return cups*2 }", true},
		{"arguments on their own lines", "tea.go", "func a() { b(1, 2) }", "func a() {\n\tb(\n\t\t1,\n\t\t2,\n\t)\n}", true},
		{"statement split", "tea.go", "func a() { b\n(c) }", "func a() { b(c) }", false},
		{"comment", "tea.go", pour, "func pour(cups int) int {\n\t// two each\n\treturn cups * 2\n}\n", true},
		{"behaviour", "tea.go", pour, "func pour(cups int) int {\n\treturn cups * 3\n}\n", false},
		{"rename", "tea.go", pour, "func pour(mugs int) int {\n\treturn mugs * 2\n}\n", false},
		{"space inside a string", "tea.go", `func a() { b("x y") }`, `func a() { b("x  y") }`, false},
		{"other language", "tea.py", "pour()\n", "pour() # hot\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if same := Fingerprint(tt.file, tt.before) == Fingerprint(tt.file, tt.after); same != tt.same {
				t.Errorf("got same %v, want %v", same, tt.same)
			}
		})
	}
}

func TestFunctions(t *testing.T) {
	source := `package tea

// Brew boils.
func (p *Pot[T]) Brew() { p.boil(); pour(len("é")); other.boil() }

func init() { one() }
func init() { two() }
`
	want := map[string]Function{
		"Pot.Brew": {"func (p *Pot[T]) Brew() { p.boil(); pour(len(\"é\")); other.boil() }\n", []string{"Pot.boil", "pour", "len"}},
		"init":     {"func init() { one() }\nfunc init() { two() }\n", []string{"one", "two"}},
	}
	if got := Functions("tea.go", source); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := Functions("tea.go", "package tea\nfunc {"); len(got) != 0 {
		t.Errorf("got %+v from a broken file", got)
	}
}
