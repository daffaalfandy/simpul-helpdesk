package mcpserver

import "testing"

func TestWithImageNotes(t *testing.T) {
	const id = "01a1cedf-0000-7000-8000-00000000aa01"
	tests := []struct{ name, in, want string }{
		{"inline image", "Login fails:\n\n![error.png](attachment:" + id + ")",
			"Login fails:\n\n[image error.png: read_attachment id " + id + "]"},
		{"two images on a line", "![a](attachment:" + id + ") and ![b](attachment:" + id + ")",
			"[image a: read_attachment id " + id + "] and [image b: read_attachment id " + id + "]"},
		{"web image stays", "![logo](https://example.test/logo.png)", "![logo](https://example.test/logo.png)"},
		{"plain text stays", "No images here.", "No images here."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := withImageNotes(tt.in); got != tt.want {
				t.Fatalf("withImageNotes = %q, want %q", got, tt.want)
			}
		})
	}
}
