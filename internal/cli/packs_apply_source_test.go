package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPacksApplySource_LoadsAnExplicitlyLinkedPackRoot(t *testing.T) {
	project := t.TempDir()
	pack := t.TempDir()
	writeFile(t, filepath.Join(pack, "mcps", "sample.yaml"), "name: sample\ncommand: fixture-command\n")
	writeFile(t, filepath.Join(pack, "skills", "sample", "SKILL.md"), "---\nname: sample\ndescription: A sample skill\n---\n\nRead the example.\n")
	writeFile(t, filepath.Join(pack, "skills", "sample", "example.txt"), "example\n")
	testutil.SymlinkOrSkip(t, pack, filepath.Join(project, "vendor", "sample-pack"))

	source, err := loadPackApplySource(context.Background(), "./vendor/sample-pack", project)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.close(); err != nil {
		t.Fatal(err)
	}
	if source.name != "sample-pack" || len(source.bundle.MCPs) != 1 || len(source.bundle.Skills) != 1 {
		t.Fatalf("expected the sample pack, server, and skill, got %q with %d servers and %d skills", source.name, len(source.bundle.MCPs), len(source.bundle.Skills))
	}
	asset := filepath.Join(source.bundle.Skills[0].SkillAssetDir(), "example.txt")
	data, err := os.ReadFile(asset)
	if err != nil || string(data) != "example\n" {
		t.Errorf("skill asset = %q, %v", data, err)
	}
}

func TestPacksApplySource_RefusesALinkLeavingTheSelectedPackRoot(t *testing.T) {
	project := t.TempDir()
	pack := t.TempDir()
	other := filepath.Join(t.TempDir(), "sample.yaml")
	writeFile(t, other, "name: sample\ncommand: fixture-command\n")
	testutil.SymlinkOrSkip(t, other, filepath.Join(pack, "mcps", "sample.yaml"))
	testutil.SymlinkOrSkip(t, pack, filepath.Join(project, "vendor", "sample-pack"))

	_, err := loadPackApplySource(context.Background(), "./vendor/sample-pack", project)
	if err == nil || !strings.Contains(err.Error(), "mcps/sample.yaml") || !strings.Contains(err.Error(), "outside the pack folder") {
		t.Errorf("expected the link to be refused, got %v", err)
	}
}

func TestPacksApplySourceIdentity_IdentifiesMissingLocalSources(t *testing.T) {
	project := t.TempDir()
	name, id, err := packApplySourceIdentity("./vendor/sample@pack", project)
	if err != nil || name != "sample@pack" || len(id) != 64 {
		t.Fatalf("name = %q, identity = %q, err = %v", name, id, err)
	}
	for _, variant := range []string{filepath.Join(project, "vendor", "sample@pack"), "file://" + filepath.Join(project, "vendor", "sample@pack")} {
		otherName, otherID, err := packApplySourceIdentity(variant, project)
		if err != nil || otherName != name || otherID != id {
			t.Errorf("name = %q, identity = %q, err = %v", otherName, otherID, err)
		}
	}
}

func TestPacksApplySourceIdentity_RecognizesGitSourceAndRef(t *testing.T) {
	project := t.TempDir()
	name, id, err := packApplySourceIdentity("example.invalid/library/pack.git@v1", project)
	if err != nil || name != "pack" || len(id) != 64 {
		t.Fatalf("name = %q, identity = %q, err = %v", name, id, err)
	}
	_, explicit, err := packApplySourceIdentity("https://example.invalid/library/pack.git@v1", project)
	if err != nil || explicit != id {
		t.Errorf("explicit HTTPS identity = %q, err = %v", explicit, err)
	}
	_, different, err := packApplySourceIdentity("https://example.invalid/library/pack.git@v2", project)
	if err != nil || different == id {
		t.Errorf("different ref identity = %q, err = %v", different, err)
	}
}

func TestPacksApplySourceIdentity_RejectsCredentialsWithoutEchoingThem(t *testing.T) {
	const marker = "fixture-secret"
	for _, source := range []string{
		"https://" + marker + "@example.invalid/library/pack",
		"ssh://git:" + marker + "@example.invalid/library/pack",
		"https://example.invalid/library/pack?token=" + marker,
	} {
		_, _, err := packApplySourceIdentity(source, t.TempDir())
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("expected a refusal without the source credential, got %v", err)
		}
	}
}

func TestPacksApplySource_CancelledLoadStopsBeforeReading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := loadPackApplySource(ctx, "./missing-pack", t.TempDir())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context cancellation, got %v", err)
	}
}

func TestPacksApply_RemoveRejectsForceAndTargets(t *testing.T) {
	for _, args := range [][]string{{"--force"}, {"--targets", "claude"}} {
		_, _, err := runSplit(t, append([]string{"packs", "apply", "./sample-pack", "--remove"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "remove") || !strings.Contains(err.Error(), strings.TrimPrefix(args[0], "--")) {
			t.Errorf("expected conflicting flags to be refused, got %v", err)
		}
	}
}
