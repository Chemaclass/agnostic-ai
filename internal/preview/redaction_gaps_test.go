package preview

import (
	"strings"
	"testing"
)

// A password passed as a plain argument is hidden whatever leads up to
// the client: a wrapper, an assignment, or a shell that runs the line.
func TestDisplay_HidesAPasswordArgumentBehindAWrapper(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"command: sudo mysql -phunter2 db\n",
		"command: env FOO=1 sshpass -p hunter2 ssh host\n",
		"command: curl -u admin:hunter2 https://example.com\n",
		"command: [\"sh\", \"-c\", \"mysql -phunter2 db\"]\n",
	} {
		got := Display("x.yaml", body)
		if strings.Contains(got.Text, "hunter2") {
			t.Errorf("Display(%q) shows the password: %q", body, got.Text)
		}
	}
	for _, body := range []string{
		"command: mysql -p db\n",
		"command: curl -u admin https://example.com\n",
		"command: curl -u \"$USER:$PASS\" https://example.com\n",
	} {
		if got := Display("x.yaml", body); got.Hidden || got.Withheld {
			t.Errorf("Display(%q) hides a command with no password", body)
		}
	}
}

func TestRedactText_HidesAPasswordArgument(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"mysql -phunter2 db", "sshpass -p hunter2 ssh host"} {
		if got := RedactText(text); strings.Contains(got, "hunter2") {
			t.Errorf("RedactText(%q) = %q", text, got)
		}
	}
}

// A byte order mark in front of the frontmatter does not stop it from
// being read as frontmatter.
func TestDisplay_ReadsFrontmatterBehindAByteOrderMark(t *testing.T) {
	t.Parallel()
	body := "\U0000FEFF---\nname: reviewer\nenv:\n  A: hunter2hunter2\n---\nBody.\n"
	if got := Display("agent.md", body); strings.Contains(got.Text, "hunter2") {
		t.Errorf("Display shows the value: %q", got.Text)
	}
}

// encoding/json keeps the last of two equal keys, so the first would be
// shown unchecked.
func TestDisplay_WithholdsJSONWithADuplicateKey(t *testing.T) {
	t.Parallel()
	body := `{"url":"https://u:p4ssw0rd@h/","url":"https://h/"}`
	if got := Display("x.json", body); strings.Contains(got.Text, "p4ssw0rd") {
		t.Errorf("Display shows the password: %q", got.Text)
	}
	nested := `{"a":{"k":1},"b":{"k":2},"c":[{"k":1},{"k":2}]}`
	if got := Display("x.json", nested); got.Withheld {
		t.Errorf("Display withholds JSON whose equal keys sit in different objects")
	}
}

func TestDisplay_RedactsAFenceWhateverItsTagLooksLike(t *testing.T) {
	t.Parallel()
	const block = "{\"env\":{\"A\":\"hunter2hunter2\"}}\n"
	for _, body := range []string{
		"```JSON\n" + block + "```\n",
		"```json5\n" + block + "```\n",
		"```json title=\"config\"\n" + block + "```\n",
		"> ```json\n> " + block + "> ```\n",
	} {
		if got := Display("notes.md", body); strings.Contains(got.Text, "hunter2") {
			t.Errorf("Display(%q) shows the value: %q", body, got.Text)
		}
	}
}
