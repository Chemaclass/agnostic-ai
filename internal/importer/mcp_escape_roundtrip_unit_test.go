package importer

import (
	"testing"
)

func TestKeepSyncedMCPEscapes(t *testing.T) {
	const before = "name: app\ncommand: srv\nargs:\n  - --token=$${ARG}\nenv:\n  LIT: $${LIT}\n"
	cases := []struct {
		name, now, want string
		sources         []string
	}{
		{
			name:    "a tool that expands the reference gets the escape back",
			now:     "args:\n    - --token=${ARG}\ncommand: srv\nenv:\n    LIT: ${LIT}\nname: app\n",
			want:    "args:\n  - --token=$${ARG}\ncommand: srv\nenv:\n  LIT: $${LIT}\nname: app\n",
			sources: []string{"claude"},
		},
		{
			name:    "an argument added before the escaped one",
			now:     "args:\n    - --verbose\n    - --token=${ARG}\ncommand: srv\nenv:\n    LIT: ${LIT}\nname: app\n",
			want:    "args:\n  - --verbose\n  - --token=$${ARG}\ncommand: srv\nenv:\n  LIT: $${LIT}\nname: app\n",
			sources: []string{"claude"},
		},
		{
			name:    "a tool whose own form tells a reference from text",
			now:     "args:\n    - --token=${ARG}\ncommand: srv\nenv:\n    LIT: ${LIT}\nname: app\n",
			sources: []string{"opencode"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, changed := keepSyncedMCPEscapes([]byte(before), []byte(c.now), c.sources)
			want := c.want
			if want == "" {
				want = c.now
			}
			if changed != (c.want != "") || string(got) != want {
				t.Errorf("keepSyncedMCPEscapes = %v\n%s\nwant\n%s", changed, got, want)
			}
		})
	}
}
