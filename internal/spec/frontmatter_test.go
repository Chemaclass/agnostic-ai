package spec

import "testing"

func TestSplitRawFrontmatter_PreservesSourceBytes(t *testing.T) {
	tests := []struct {
		name, input, yaml, body, closing string
		ok                               bool
	}{
		{
			name:    "BOM and blank line before CRLF header",
			input:   "\U0000FEFF\r\n---\r\nname: review\r\n# comment\r\n---\r\n\r\nBody\r\n",
			yaml:    "\r\nname: review\r\n# comment",
			body:    "Body\r\n",
			closing: "---\r\n\r\nBody\r\n",
			ok:      true,
		},
		{
			name:    "closing delimiter with suffix",
			input:   "---\nname: review\n---suffix\nBody\n",
			yaml:    "\nname: review",
			body:    "suffix\nBody\n",
			closing: "---suffix\nBody\n",
			ok:      true,
		},
		{
			name:  "no closing delimiter",
			input: "\U0000FEFF\r\n---\r\nname: review\r\n",
			body:  "\U0000FEFF\r\n---\r\nname: review\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			yamlPart, body, closing, ok := SplitRawFrontmatter([]byte(tt.input))
			if string(yamlPart) != tt.yaml || string(body) != tt.body || string(closing) != tt.closing || ok != tt.ok {
				t.Errorf("split = (%q, %q, %q, %t), want (%q, %q, %q, %t)",
					yamlPart, body, closing, ok, tt.yaml, tt.body, tt.closing, tt.ok)
			}
		})
	}
}
