package cli

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"golang.org/x/text/unicode/norm"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kilo"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// userNameWinners records, per kind and target, which copy the tool
// loads when a project spec and a user-level one share a name: true
// when the user-level one wins. This is the current warning scope.
// Codex shows both skills, so it has no warning entry.
var userNameWinners = map[spec.Kind]map[string]bool{
	// code.claude.com/docs/en/skills: personal over project.
	// geminicli.com/docs/cli/skills: workspace over user.
	// ampcode.com/docs/customize/skills: ~/.agents/skills/ masks
	// .agents/skills/, the amp target's own paths. Amp reads project
	// .claude/skills/ before ~/.claude/skills/, so a clash from the
	// claude target alone loads the project copy there.
	// github.com/cline/cline discoverSkills (v4.1.26): disk-global
	// over project; docs.cline.bot/customization/skills agrees.
	// Kilo-Org/kilocode packages/opencode/src/skill/index.ts (v7.11.3):
	// ~/.kilo/skills is scanned after .agents/skills and .kilo/skills, and
	// the last one wins. kilo.ProjectSkillsWin covers the exception.
	spec.KindSkill: {"amp": true, "claude": true, "cline": true, "gemini": false, "kilo": true},
	// code.claude.com/docs/en/sub-agents: .claude/agents/ over
	// ~/.claude/agents/.
	spec.KindAgent: {"claude": false},
}

// userNameClash is a project spec whose name a user-level spec also uses,
// with the targets where each copy wins.
type userNameClash struct {
	project     spec.Entry
	userLevel   spec.Entry
	userWins    []string
	projectWins []string
	content     contentMatch
}

// contentMatch says how a clash's two copies compare.
type contentMatch int

const (
	// contentUnknown makes no claim: a file could not be read, or a
	// `models:` tier resolves through a different config on each side.
	contentUnknown contentMatch = iota
	contentDiffers
	contentIdentical
)

func (c userNameClash) String() string {
	return c.message() + c.projectSelectionLimit()
}

func (c userNameClash) projectSelectionLimit() string {
	if c.project.Kind != spec.KindSkill {
		return ""
	}
	// outputs.kilo.skills-dir can select the project copy on Kilo.
	stuck := slices.DeleteFunc(slices.Clone(c.userWins), func(t string) bool { return t == "kilo" })
	if len(stuck) == 0 {
		return ""
	}
	return "; project sync cannot select this skill instead on " + strings.Join(stuck, ", ")
}

func (c userNameClash) message() string {
	userLevel := homeRelative(c.userLevel.Path)
	if c.userLevel.Layer == layerNameBuiltin {
		userLevel = entrySourceText(c.userLevel)
		return fmt.Sprintf("%s also exists in %s; %s; rename the project spec to load both, or remove %s from the user source config's builtins list and run `agnostic-ai sync --scope user`", c.head(), userLevel, c.winners(), c.userLevel.Name)
	}
	if c.content == contentIdentical {
		if c.project.Layer == layerNameBuiltin {
			return fmt.Sprintf("%s is identical in %s, so every target loads the same content; delete the custom user-level copy and run `agnostic-ai sync --scope user`, or remove %s from the project's builtins list", c.head(), userLevel, c.project.Name)
		}
		return fmt.Sprintf("%s is identical in %s, so every target loads the same content; delete one copy to keep them from drifting apart, and run `agnostic-ai sync --scope user` after deleting the user-level one", c.head(), userLevel)
	}
	fix := "rename one to load both"
	if len(c.userWins) > 0 {
		fix = fmt.Sprintf("to load both, rename the user-level one (such as %s-personal), or delete it to drop it, then run `agnostic-ai sync --scope user`", c.userLevel.Name)
	}
	differs := ""
	if c.content == contentDiffers {
		differs = " with different content"
	}
	return fmt.Sprintf("%s also exists in %s%s; %s; %s",
		c.head(), userLevel, differs, c.winners(), fix)
}

// silencedBy names the setting that keeps sync quiet about the clash,
// or returns "" when sync warns.
func (c userNameClash) silencedBy(s config.SyncConfig) string {
	if slices.ContainsFunc(s.AllowUserNames, func(name string) bool {
		return claudeSkillName(name) == claudeSkillName(c.project.Name)
	}) {
		return "allowed by sync.allow-global-names"
	}
	if s.UserNameClash == "ignore" {
		return "ignored by sync.global-name-clash"
	}
	return ""
}

// silenced is doctor's line for a clash sync does not warn about.
func (c userNameClash) silenced(by string) string {
	userLevel := homeRelative(c.userLevel.Path)
	if c.userLevel.Layer == layerNameBuiltin {
		userLevel = entrySourceText(c.userLevel)
	}
	return fmt.Sprintf("%s also exists in %s; %s; %s", c.head(), userLevel, c.winners(), by) + c.projectSelectionLimit()
}

func (c userNameClash) head() string {
	return fmt.Sprintf("%s: %s %q", entrySourceText(c.project), c.project.Kind, c.project.Name)
}

func (c userNameClash) winners() string {
	var winners []string
	if len(c.userWins) > 0 {
		winners = append(winners, loaders(c.userWins)+" the user-level one, which exists only on this machine")
	}
	if len(c.projectWins) > 0 {
		loads := loaders(c.projectWins) + " this one"
		if len(c.userWins) == 0 {
			loads += ", so the user-level one is unused here"
		}
		winners = append(winners, loads)
	}
	return strings.Join(winners, ", ")
}

// compareContent compares the frontmatter two specs load (the name
// aside, since a target matched them by it), their body, and skill assets.
func compareContent(p, g spec.Entry) contentMatch {
	if strings.TrimSpace(p.Body) != strings.TrimSpace(g.Body) {
		return contentDiffers
	}
	pm, gm := maps.Clone(p.Meta), maps.Clone(g.Meta)
	delete(pm, "name")
	delete(gm, "name")
	// Each side resolves a tier through its own `models:` config, so
	// neither the tier name nor the resolved model proves a match.
	tiered := p.ModelTier != "" || g.ModelTier != ""
	if tiered {
		delete(pm, "model")
		delete(gm, "model")
	}
	if len(pm) != len(gm) || (len(pm) > 0 && !reflect.DeepEqual(pm, gm)) {
		return contentDiffers
	}
	assets := compareSkillAssets(p, g)
	if assets == contentIdentical && tiered {
		return contentUnknown
	}
	return assets
}

// compareSkillAssets compares the files two skills ship beside their
// SKILL.md: names and sizes first, then bytes one pair at a time.
func compareSkillAssets(p, g spec.Entry) contentMatch {
	pa, err := skillAssets(p)
	if err != nil {
		return contentUnknown
	}
	ga, err := skillAssets(g)
	if err != nil {
		return contentUnknown
	}
	if len(pa) != len(ga) {
		return contentDiffers
	}
	for rel, pf := range pa {
		if gf, ok := ga[rel]; !ok || gf.size != pf.size {
			return contentDiffers
		}
	}
	for rel, pf := range pa {
		pb, err := projectfs.ReadWhole(pf.path)
		if err != nil {
			return contentUnknown
		}
		gb, err := projectfs.ReadWhole(ga[rel].path)
		if err != nil {
			return contentUnknown
		}
		if !bytes.Equal(pb, gb) {
			return contentDiffers
		}
	}
	return contentIdentical
}

type skillAsset struct {
	path string
	size int64
}

// skillAssets maps each file a skill ships beside its SKILL.md, by slash
// path. A flat-file skill or an agent ships none. Like the emitter, it
// skips anything but regular files.
func skillAssets(e spec.Entry) (map[string]skillAsset, error) {
	out := map[string]skillAsset{}
	dir := e.SkillAssetDir()
	if e.Kind != spec.KindSkill || dir == "" {
		return out, nil
	}
	err := spec.WalkSourceRoot(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "SKILL.md" {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = skillAsset{path: path, size: info.Size()}
		return nil
	})
	return out, err
}

func loaders(targets []string) string {
	if len(targets) == 1 {
		return targets[0] + " loads"
	}
	return strings.Join(targets[:len(targets)-1], ", ") + " and " + targets[len(targets)-1] + " load"
}

func homeRelative(path string) string {
	if home, err := userHomeDir(os.Getenv); err == nil {
		if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

// claudeSkillName folds a skill name the way Claude Code matches it:
// compatibility forms, case, spacing, and invisible characters do not
// tell two names apart.
func claudeSkillName(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(name))
}

// sameNameIn reports whether target loads p and g under one name.
func sameNameIn(kind spec.Kind, target string, p, g spec.Entry) bool {
	if kind == spec.KindSkill && target == "claude" {
		return claudeSkillName(p.Name) == claudeSkillName(g.Name)
	}
	return p.Name == g.Name
}

// leftOutOf reports whether sync leaves either agent out of target, so
// the other one loads there with no clash.
func leftOutOf(kind spec.Kind, target string, p, g spec.Entry) bool {
	return kind == spec.KindAgent && target == "claude" && (claude.LeavesOutAgent(p) || claude.LeavesOutAgent(g))
}

func hasUserLevelSurface(kind spec.Kind, target string) bool {
	if kind == spec.KindAgent {
		return userTargets[target].agents != ""
	}
	return userTargets[target].skills != ""
}

// sharedHomeSkills is the user-level skills folder that Cline scans
// after ~/.cline/skills (cline v4.1.26 skill-directories.ts), so a home
// skill that another target writes there reaches Cline too.
const sharedHomeSkills = userPathHome + ".agents/skills"

// homeLoads reports whether the home copy g lands where target reads it:
// in target's own user-level folder, or for cline in the shared one.
func homeLoads(kind spec.Kind, target string, g spec.Entry, written []string) bool {
	if g.EmitsTo(target) && slices.Contains(written, target) {
		return true
	}
	if kind != spec.KindSkill || target != "cline" {
		return false
	}
	return slices.ContainsFunc(written, func(w string) bool {
		return userTargets[w].skills == sharedHomeSkills && g.EmitsTo(w)
	})
}

// sameFile is true when both paths name one file, as they do when the
// project is the user source or the home links to the project's specs.
func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// userNameClashes compares the project's skills and agents with the
// user source's, for the targets both write. A missing or broken user
// home reports nothing: project sync never depends on it.
func userNameClashes(b spec.Bundle, cfg *config.Config) []userNameClash {
	return userNameClashesWithBuiltins(b, cfg, cfg.Targets, nil)
}

func userNameClashesWithBuiltins(b spec.Bundle, cfg *config.Config, targets []string, builtins *builtinLayerResolver) []userNameClash {
	source, err := userSourceRoot(os.Getenv)
	if err != nil {
		return nil
	}
	if info, err := os.Stat(source); err != nil || !info.IsDir() {
		return nil
	}
	names, err := loadUserBuiltins(source, nil)
	if err != nil {
		return nil
	}
	layers, err := userLayersWithBuiltins(source, names, builtins)
	if err != nil {
		return nil
	}
	userLevel, err := spec.LoadLayered(layers)
	if err != nil {
		return nil
	}
	written, err := loadUserTargets(source, io.Discard)
	if err != nil {
		return nil
	}
	if written == nil {
		written = userTargetNames()
	}
	projectTargets := slices.Sorted(slices.Values(targets))
	var out []userNameClash
	for _, kind := range []struct {
		kind               spec.Kind
		project, userLevel []spec.Entry
	}{
		{spec.KindAgent, b.Agents, userLevel.Agents},
		{spec.KindSkill, b.Skills, userLevel.Skills},
	} {
		for _, p := range kind.project {
			for _, g := range kind.userLevel {
				if claudeSkillName(p.Name) != claudeSkillName(g.Name) || sameFile(p.Path, g.Path) {
					continue
				}
				clash := userNameClash{project: p, userLevel: g}
				for _, t := range projectTargets {
					userWins, documented := userNameWinners[kind.kind][t]
					if !documented || !hasUserLevelSurface(kind.kind, t) || !sameNameIn(kind.kind, t, p, g) || !p.EmitsTo(t) || !homeLoads(kind.kind, t, g, written) || leftOutOf(kind.kind, t, p, g) {
						continue
					}
					if userWins && (t != "kilo" || !kilo.ProjectSkillsWin(cfg)) {
						clash.userWins = append(clash.userWins, t)
					} else {
						clash.projectWins = append(clash.projectWins, t)
					}
				}
				if len(clash.userWins)+len(clash.projectWins) > 0 {
					clash.content = compareContent(p, g)
					out = append(out, clash)
				}
			}
		}
	}
	return out
}

// reportUserNameClashes lists them for doctor, including the ones
// sync is configured to stay quiet about. A shared name can be on
// purpose, so it never fails the run.
func reportUserNameClashes(cmd *cobra.Command, b spec.Bundle, cfg *config.Config) {
	clashes := userNameClashes(b, cfg)
	if len(clashes) == 0 {
		return
	}
	cmd.Println()
	cmd.Println("Names shared with the user level:")
	for _, c := range clashes {
		if by := c.silencedBy(cfg.Sync); by != "" {
			cmd.Printf("  ~ %s\n", c.silenced(by))
			continue
		}
		cmd.Printf("  ! %s\n", c)
	}
}
