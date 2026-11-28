package spec

import (
	"strings"
	"testing"
)

// A YAML spec file is one document. A second one used to be dropped
// without a word, so the spec in it never reached any tool.
func TestParseYAMLBytes_RefusesASecondDocument(t *testing.T) {
	t.Parallel()
	_, err := ParseYAMLBytes(KindHook, []byte("name: a\nevent: Stop\ncommand: echo a\n---\nname: b\nevent: Stop\ncommand: echo b\n"))
	if err == nil || !strings.Contains(err.Error(), "more than one YAML document") {
		t.Fatalf("err = %v, want a refusal that names the second document", err)
	}
	for _, data := range []string{
		"name: a\nevent: Stop\n",
		"---\nname: a\nevent: Stop\n",
		"name: a\nevent: Stop\n---\n",
		"name: a\nevent: Stop\n...\n",
		"name: a\n---\n# only a comment\n",
	} {
		entry, err := ParseYAMLBytes(KindHook, []byte(data))
		if err != nil || entry.Name != "a" {
			t.Errorf("ParseYAMLBytes(%q) = %q, %v", data, entry.Name, err)
		}
	}
}

// A list or a bare value at the top is not a spec, and used to load as
// an empty one named after its file.
func TestParseYAMLBytes_RefusesATopLevelThatIsNoMapping(t *testing.T) {
	t.Parallel()
	for _, data := range []string{"- name: a\n  event: Stop\n", "just some text\n"} {
		if _, err := ParseYAMLBytes(KindHook, []byte(data)); err == nil || !strings.Contains(err.Error(), "mapping") {
			t.Errorf("ParseYAMLBytes(%q) err = %v, want a refusal", data, err)
		}
	}
	for _, data := range []string{"", "# nothing yet\n", "~\n"} {
		if _, err := ParseYAMLBytes(KindHook, []byte(data)); err != nil {
			t.Errorf("ParseYAMLBytes(%q) err = %v, want an empty spec", data, err)
		}
	}
}
