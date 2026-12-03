package cli

import (
	"reflect"
	"testing"
)

var _ = reflect.DeepEqual
var _ = testing.Short

func TestSplitTags(t *testing.T) {
	cases := []struct {
		s    string
		want []string
	}{
		{"", nil},
		{"smoke", []string{"smoke"}},
		{" a , b ,, c ", []string{"a", "b", "c"}},
		{",", nil},
	}
	for _, c := range cases {
		got := splitTags(c.s)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitTags(%q) = %v, want %v", c.s, got, c.want)
		}
	}
}
