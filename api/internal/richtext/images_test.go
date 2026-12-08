package richtext

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestImageRefs(t *testing.T) {
	a := uuid.MustParse("01a1cedf-0000-7000-8000-00000000aa01")
	b := uuid.MustParse("01a1cedf-0000-7000-8000-00000000aa02")
	tests := []struct {
		name string
		md   string
		want []uuid.UUID
		ok   bool
	}{
		{"no images", "Login fails after **update**.", nil, true},
		{"one inline image", "See:\n\n![error.png](attachment:" + a.String() + ")", []uuid.UUID{a}, true},
		{"order kept, repeats dropped", "![b](attachment:" + b.String() + ") ![a](attachment:" + a.String() + ") ![b again](attachment:" + b.String() + ")",
			[]uuid.UUID{b, a}, true},
		{"inside a list", "- step one\n- ![shot](attachment:" + a.String() + ")", []uuid.UUID{a}, true},
		{"web images are not attachments", "![logo](https://example.test/logo.png)", nil, true},
		{"code is not an image", "`![x](attachment:" + a.String() + ")`", nil, true},
		{"bad id", "![x](attachment:not-an-id)", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ImageRefs(tt.md)
			if ok != tt.ok || !slices.Equal(got, tt.want) {
				t.Fatalf("ImageRefs = %v %v, want %v %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
