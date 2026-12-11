package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// mcpFileImporters maps each whole MCP file an importer reads to that
// importer.
var mcpFileImporters = map[string]string{
	filepath.ToSlash(cursorMCPFile): "cursor",
	claudeMCPFile:                   "claude",
	kiroMCPFile:                     "kiro",
	".junie/mcp/mcp.json":           "junie",
	factoryMCPFile:                  "factory",
	traeMCPFile:                     "trae",
	windsurfMCPFile:                 "windsurf",
	warpMCPFile:                     "warp",
}

// importJSONMCPMap reads servers from the given JSON key and writes one YAML file per server.
func (im importer) importJSONMCPMap(target, srcPath, mapKey, dstDir string) (int, error) {
	servers, err := im.readJSONMapAt(srcPath, mapKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	return im.writeMCPYAMLs(target, servers, dstDir)
}

// readJSONMapAt reads the map at a literal JSON key, such as "amp.mcpServers".
func readJSONMapAt(srcPath, mapKey string) (map[string]any, error) {
	return importer{}.readJSONMapAt(srcPath, mapKey)
}

func (im importer) readJSONMapAt(srcPath, mapKey string) (map[string]any, error) {
	return im.readJSONMapAtWith(srcPath, mapKey, false)
}

// readJSONCMapAt is readJSONMapAt for a file the tool reads as JSONC.
func readJSONCMapAt(srcPath, mapKey string) (map[string]any, error) {
	return importer{}.readJSONCMapAt(srcPath, mapKey)
}

func (im importer) readJSONCMapAt(srcPath, mapKey string) (map[string]any, error) {
	return im.readJSONMapAtWith(srcPath, mapKey, true)
}

func (im importer) readJSONMapAtWith(srcPath, mapKey string, jsonc bool) (map[string]any, error) {
	data, found, err := im.readNativeJSONBytes(srcPath, false)
	if err != nil || !found {
		return nil, err
	}
	plain := data
	if jsonc {
		plain, _ = adapters.StripJSONC(data)
	}
	var doc map[string]any
	if err := json.Unmarshal(plain, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", srcPath, err)
	}
	v, ok := doc[mapKey]
	if !ok {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, nil
	}
	skipped, err := im.skipAppliedPackMCPs(srcPath, mapKey, data)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, val := range m {
		if skipped[k] {
			continue
		}
		sub, ok := val.(map[string]any)
		if !ok {
			continue
		}
		out[k] = sub
	}
	return out, nil
}

type mcpSpecOrderHints map[string][]string

// writeMCPYAMLs writes one project MCP spec per server, read from
// target's native file. target's own environment references become the
// spec's `${NAME}`, and every literal `env` or `headers` value becomes a
// reference too: import cannot tell a token from a setting, and a spec
// is a file meant to be committed (#1619). So does each credential in a
// `url` or `args` URL.
func (im importer) writeMCPYAMLs(target string, servers map[string]any, dstDir string, orders ...mcpSpecOrderHints) (int, error) {
	return im.writeMCPYAMLsReading(target, servers, dstDir, mcpRefReader(target), orders...)
}

// mcpRefReader turns target's own reference form in a server into the
// spec's `${NAME}`, keeping each literal as an escape.
func mcpRefReader(target string) func(map[string]any) {
	return func(server map[string]any) {
		// codexMCPDocs escapes Codex's literals itself, before it
		// spells forwarded variables as `${NAME}`.
		if target != "codex" {
			adapters.EscapeMCPLiterals(target, server)
		}
		adapters.ReadMCPEnvRefs(target, server)
	}
}

// writeMCPYAMLsReading is writeMCPYAMLs with the step that turns a
// server's own reference form into the spec's `${NAME}` given by the
// caller, for a file whose form differs from the target's other files.
func (im importer) writeMCPYAMLsReading(target string, servers map[string]any, dstDir string, readRefs func(map[string]any), orders ...mcpSpecOrderHints) (int, error) {
	for _, raw := range servers {
		if server, ok := raw.(map[string]any); ok {
			if target == "factory" {
				normalizeFactoryMCPEntry(server)
			}
			readRefs(server)
		}
	}
	refs := referenceMCPLiteralsFor(target, servers)
	count, err := im.writeMCPSpecs(servers, dstDir, orders...)
	if err != nil {
		return count, err
	}
	reportMCPLiteralRefs(refs, im.output())
	return count, nil
}

// writeMCPSpecs writes one yaml file per server into dstDir. Each
// destination doc has `name: <key>` prepended; server fields pass
// through verbatim so transport-specific keys (command/args/env or
// url/headers) survive a round-trip. An `env` or `headers` value that
// is still a literal, such as a plain setting `import --scope user` keeps,
// is written `!literal`. When the source JSON omits an
// explicit `type` field, the transport is inferred from the entry's
// shape (`url` present → `type: http`) so re-emit picks the same
// branch in adapter buildMCPEntry helpers and the round-trip
// converges.
func writeMCPSpecs(servers map[string]any, dstDir string, orders ...mcpSpecOrderHints) (int, error) {
	return importer{}.writeMCPSpecs(servers, dstDir, orders...)
}

func (im importer) writeMCPSpecs(servers map[string]any, dstDir string, orders ...mcpSpecOrderHints) (int, error) {
	names := slices.Sorted(maps.Keys(servers))
	if err := spec.ValidateMCPNames(names); err != nil {
		return 0, err
	}
	for _, name := range names {
		if err := refuseDataStreamMCP(name, filepath.Join(dstDir, spec.MCPFileName(name))); err != nil {
			return 0, err
		}
	}
	count := 0
	for _, name := range names {
		entry, _ := servers[name].(map[string]any)
		raw, err := encodeMCPSpec(name, entry, orders)
		if err != nil {
			return count, err
		}
		path := filepath.Join(dstDir, spec.MCPFileName(name))
		if err := im.importWriteFile(path, raw, 0o644); err != nil {
			return count, fmt.Errorf("write %s: %w", path, err)
		}
		count++
	}
	return count, nil
}

func encodeMCPSpec(name string, entry map[string]any, orders []mcpSpecOrderHints) ([]byte, error) {
	doc := map[string]any{"name": name}
	maps.Copy(doc, markMCPLiterals(entry))
	if _, hasType := doc["type"]; !hasType {
		if _, hasURL := doc["url"]; hasURL {
			doc["type"] = "http"
		}
	}
	raw, err := marshalMCPSpec(doc, name, orders)
	if err != nil {
		return nil, fmt.Errorf("marshal mcp %s: %w", name, err)
	}
	return raw, nil
}

func marshalMCPSpec(doc map[string]any, name string, orders []mcpSpecOrderHints) ([]byte, error) {
	if len(orders) == 0 || len(orders[0][name]) == 0 {
		return yaml.Marshal(doc)
	}
	var node yaml.Node
	if err := node.Encode(doc); err != nil {
		return nil, err
	}
	native := textedit.MappingValue(&node, "x-pi")
	tools := textedit.MappingValue(native, "toolExposure")
	if tools != nil && tools.Kind == yaml.MappingNode {
		reordered := []*yaml.Node{}
		used := map[string]bool{}
		for _, key := range orders[0][name] {
			if i := textedit.MappingIndex(tools, key); i >= 0 && !used[key] {
				reordered = append(reordered, tools.Content[i], tools.Content[i+1])
				used[key] = true
			}
		}
		for i := 0; i+1 < len(tools.Content); i += 2 {
			if !used[tools.Content[i].Value] {
				reordered = append(reordered, tools.Content[i], tools.Content[i+1])
			}
		}
		tools.Content = reordered
	}
	return yaml.Marshal(&node)
}

// mcpLiteralRef is one value import rewrote so the spec holds no
// secret: a literal replaced with a reference, or a reference whose
// default was removed.
type mcpLiteralRef struct {
	server, field, key string
	// value is the reference the spec now holds.
	value    string
	variable string
	// defaulted marks a `${NAME:-default}` that lost its default.
	defaulted bool
	// ran is the command a `$(...)` value ran, never its arguments.
	ran string
	// prompted is the id of a VS Code `${input:id}` prompt the value used.
	prompted string
	// leftOut marks a server import did not write, because field holds
	// URLs it cannot rewrite.
	leftOut bool
}

type mcpLiteral struct {
	server, field, key string
	prefix, secret     string
	// replace writes text in place of the secret.
	replace func(text string)
	// value is what the field holds now.
	value func() string
}

// mcpURLValue is a url or argument split around its credentials, so
// each one can become a reference while the rest stays as written.
type mcpURLValue struct {
	pieces []string
	write  func(string)
}

func (v *mcpURLValue) set(i int, text string) {
	v.pieces[i] = text
	v.write(v.String())
}

func (v *mcpURLValue) String() string { return strings.Join(v.pieces, "") }

func mcpCredentialValue(value string) bool {
	return value != "" && !spec.OnlyEscapedEnvRefs(value)
}

// settingSchemeWord is an auth scheme a value may name before its
// reference, as in `Bearer ${TOKEN}`. Under an authorization header any
// one word may, as in `SSWS ${OKTA_TOKEN}`; elsewhere any other word is
// literal text, so `hunter ${X}` holds a secret.
var (
	settingSchemeWord = regexp.MustCompile(`^(?i:bearer|basic|token)\s+`)
	settingHeaderWord = regexp.MustCompile(`^[A-Za-z]+\s+`)
	settingAuthHeader = regexp.MustCompile(`(?i)authorization$`)
	settingShellRef   = regexp.MustCompile(`\$[A-Za-z_][A-Za-z0-9_]*`)
)

// literalSettingValue reports whether value, under key, holds text that
// is not a `${NAME}` or `$NAME` reference: any literal, or a reference
// with a default. A scheme word before the references is not literal.
func literalSettingValue(key, value string) bool {
	stripped, defaulted := spec.StripEnvRefDefaults(value)
	if value == "" || len(defaulted) > 0 {
		return value != ""
	}
	scheme := settingSchemeWord
	if settingAuthHeader.MatchString(key) {
		scheme = settingHeaderWord
	}
	rest := settingShellRef.ReplaceAllString(scheme.ReplaceAllString(strings.TrimSpace(stripped), ""), "")
	return strings.TrimSpace(rest) != "" && !spec.OnlyEnvRefs(rest)
}

var (
	settingSwitch   = regexp.MustCompile(`^(?i:true|false|yes|no|on|off|0|1)$`)
	settingPath     = regexp.MustCompile(`^(?:~/|\.\.?/|[A-Za-z]:[\\/]|/[^/]+/)`)
	settingFileName = regexp.MustCompile(`(?i)^[^/\\\s]+\.(?:json|txt|pem|key|env|ya?ml|toml|crt|p12|db)$`)
	settingBase64   = regexp.MustCompile(`^[A-Za-z0-9+=]+$`)
)

// settingPathShaped reports whether v has the shape of a path, not of a
// base64 secret that starts with `/`, such as `/9j/4AAQSkZJRg...`. It is
// a heuristic: base64 has no `.`, `-`, `_`, or `~`, and real paths
// almost always do, or have short segments.
func settingPathShaped(v string) bool {
	if !settingPath.MatchString(v) {
		return false
	}
	if slices.ContainsFunc(strings.FieldsFunc(v, func(r rune) bool { return r == '/' || r == '\\' }), settingBase64Like) {
		return false
	}
	joined := strings.NewReplacer("/", "", "\\", "").Replace(v)
	return strings.ContainsAny(v, ".-_~ ") || len(joined) < 20 || !settingBase64.MatchString(joined) || !settingDigitsAndLetters(joined) || !settingMixedCase(joined)
}

// settingBase64Like reports whether segment reads as base64: at least
// 16 characters with a digit and letters, or at least 24 with both
// letter cases.
func settingBase64Like(segment string) bool {
	if !settingBase64.MatchString(segment) {
		return false
	}
	if len(segment) >= 16 && settingDigitsAndLetters(segment) {
		return true
	}
	return len(segment) >= 24 && settingMixedCase(segment)
}

func settingMixedCase(text string) bool {
	return strings.ToLower(text) != text && strings.ToUpper(text) != text
}

func settingDigitsAndLetters(text string) bool {
	return strings.ContainsAny(text, "0123456789") && strings.ToLower(text) != strings.ToUpper(text)
}

// settingNamesNoSecret reports whether value names no secret even under
// a credential name: a boolean such as `CLAUDE_CODE_SKIP_BEDROCK_AUTH=1`,
// or a path or file name such as `GOOGLE_APPLICATION_CREDENTIALS` holds
// that does not look like a token. A plain number still counts, since a
// PIN or numeric token is one.
func settingNamesNoSecret(value string) bool {
	v := strings.Trim(strings.TrimSpace(value), `'"`)
	if settingSwitch.MatchString(v) {
		return true
	}
	return (settingPathShaped(v) || settingFileName.MatchString(v)) && !preview.TokenIn(v) && !preview.CredentialDetected(v)
}

// credentialSettingValue reports whether an imported setting, such as an
// `env` or header value, holds a literal credential: a literal under a
// credential name that settingNamesNoSecret does not clear, or a literal
// that holds one by its shape. A value of only references holds no
// secret. Every tool import uses this rule, since the spec it writes is
// committed (#2716).
func credentialSettingValue(key, value string) bool {
	if !literalSettingValue(key, value) {
		return false
	}
	return preview.CredentialKey(key) && !settingNamesNoSecret(value) || mcpCredentialSetting(key, value)
}

type mcpCredentialSpan struct {
	name       string
	start, end int
}

var mcpSchemePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*://`)

// mcpSingleURL reports whether value is one URL import can rewrite: no
// whitespace, quotes, or escaped `$${`, and a scheme or a reference at
// the start. Any other value, such as a `sh -c` command, is never
// rewritten.
func mcpSingleURL(value string) bool {
	if strings.ContainsAny(value, " \t\r\n'\"`") || strings.Contains(value, "$${") {
		return false
	}
	return mcpSchemePattern.MatchString(value) || strings.HasPrefix(value, "${")
}

// splitMCPURLCredentials finds the `user:password@` password and each
// credential query parameter in value, one URL. It returns the value
// split into pieces and, for each credential, its piece index and name.
// ok is false when the user part has more than one `@`.
func splitMCPURLCredentials(value string) (pieces []string, creds map[int]string, ok bool) {
	spans, ok := mcpURLCredentialSpans(value, maskMCPRefs(value))
	if !ok || len(spans) == 0 {
		return nil, nil, ok
	}
	creds = map[int]string{}
	written := 0
	for _, s := range spans {
		pieces = append(pieces, value[written:s.start], value[s.start:s.end])
		creds[len(pieces)-1] = s.name
		written = s.end
	}
	return append(pieces, value[written:]), creds, true
}

// mcpURLCredentialSpans finds the credentials in the URL that word is.
// A URL whose base is a reference (`${API_BASE}/mcp?token=x`) has no
// parseable password, but its query still counts. It reads the text by
// hand because a URL may hold `${NAME}` references that net/url rejects.
func mcpURLCredentialSpans(word, mask string) ([]mcpCredentialSpan, bool) {
	var spans []mcpCredentialSpan
	pos := 0
	if scheme := strings.Index(mask, "://"); scheme >= 0 {
		pos = scheme + 3
		end := pos + indexAnyOrLen(mask[pos:], "/?#")
		authority := mask[pos:end]
		if strings.Count(authority, "@") > 1 {
			return nil, false
		}
		if at := strings.LastIndex(authority, "@"); at >= 0 {
			user := authority[:at]
			colon := strings.Index(user, ":")
			if colon >= 0 {
				user = user[:colon]
			}
			if preview.Token(word[pos : pos+len(user)]) {
				spans = append(spans, mcpCredentialSpan{"token", pos, pos + len(user)})
			}
			if colon >= 0 {
				if start, stop := pos+colon+1, pos+at; mcpCredentialValue(word[start:stop]) {
					spans = append(spans, mcpCredentialSpan{"password", start, stop})
				}
			}
		}
		pos = end
	} else if q := strings.Index(mask, "?"); q < 0 || !strings.Contains(word[:q], "${") {
		return nil, true
	}
	end := pos + indexAnyOrLen(mask[pos:], "#")
	if q := strings.Index(mask[pos:end], "?"); q >= 0 {
		spans = append(spans, mcpParamSpans(word, mask, pos+q+1, end)...)
	}
	// A fragment such as `#access_token=...` carries parameters too.
	if end < len(mask) {
		start := end + 1
		if q := strings.Index(mask[start:], "?"); q >= 0 {
			start += q + 1
		}
		spans = append(spans, mcpParamSpans(word, mask, start, len(mask))...)
	}
	return spans, true
}

func mcpParamSpans(word, mask string, start, end int) []mcpCredentialSpan {
	var spans []mcpCredentialSpan
	for start <= end {
		stop := start + indexAnyOrLen(mask[start:end], "&;")
		if eq := strings.Index(mask[start:stop], "="); eq >= 0 {
			if name := word[start : start+eq]; preview.CredentialParam(name) && mcpCredentialValue(word[start+eq+1:stop]) {
				spans = append(spans, mcpCredentialSpan{name, start + eq + 1, stop})
			}
		}
		start = stop + 1
	}
	return spans
}

// maskMCPRefs returns value with every `${...}` token, nested ones
// included, written over with `_`, so a search for a URL delimiter never
// lands inside a reference such as `${DB_USER:-admin}`. Indexes in the
// result match value.
func maskMCPRefs(value string) string {
	masked := []byte(value)
	for i := 0; i+1 < len(value); i++ {
		if value[i] != '$' || value[i+1] != '{' {
			continue
		}
		end, depth := len(value)-1, 0
		for j := i + 1; j < len(value); j++ {
			if value[j] == '{' {
				depth++
			} else if value[j] == '}' {
				if depth--; depth == 0 {
					end = j
					break
				}
			}
		}
		for k := i; k <= end; k++ {
			masked[k] = '_'
		}
		i = end
	}
	return string(masked)
}

func indexAnyOrLen(s, chars string) int {
	if i := strings.IndexAny(s, chars); i >= 0 {
		return i
	}
	return len(s)
}

var (
	mcpCommandPattern = regexp.MustCompile(`\$\(\s*([^\s)]+)`)
	mcpInputPattern   = regexp.MustCompile(`\$\{input:([^}]+)\}`)
)

// referenceMCPLiterals replaces every literal `env` and `headers` value
// with a reference, and strips the default from a `${NAME:-default}`,
// since a default is a value too. A value with any text around its
// references counts as a literal and is replaced whole, since that text
// may be the secret (`postgres://u:pw@${HOST}/db`); so does one with a
// `${...}` sync cannot write, such as `${input:id}`, which would
// otherwise reach the spec and drop from every target. A `Bearer ` prefix
// stays outside the reference. A URL credential in `url` or `args`
// becomes a reference too (see mcpURLLiterals). See mcpLiteralNames for
// the variable names.
func referenceMCPLiterals(servers map[string]any) []mcpLiteralRef {
	return referenceMCPLiteralsFor("", servers)
}

// grokTemplateValue is a whole value Grok fills in itself, such as the
// `{{session_id}}` header in docs.x.ai/build/features/mcp-servers.
var grokTemplateValue = regexp.MustCompile(`^\{\{\s*[A-Za-z_][A-Za-z0-9_]*\s*\}\}$`)

func referenceMCPLiteralsFor(target string, servers map[string]any) []mcpLiteralRef {
	var refs []mcpLiteralRef
	var literals []mcpLiteral
	referenced := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		server, _ := servers[name].(map[string]any)
		for _, field := range []string{"env", "headers"} {
			values, _ := server[field].(map[string]any)
			for _, key := range slices.Sorted(maps.Keys(values)) {
				value, _ := values[key].(string)
				if value == "" {
					continue
				}
				// An escaped placeholder is text a server expands itself,
				// not a secret.
				if spec.OnlyEscapedEnvRefs(value) ||
					target == "grok" && grokTemplateValue.MatchString(value) ||
					target == "goose" && field == "env" && gooseMCPPathValue(key, value) {
					continue
				}
				if spec.OnlyEnvRefs(value) {
					stripped, defaulted := spec.StripEnvRefDefaults(value)
					for _, t := range spec.EnvRefTokens(stripped) {
						if t.Known() {
							referenced[t.Name] = true
						}
					}
					values[key] = stripped
					for _, variable := range defaulted {
						refs = append(refs, mcpLiteralRef{server: name, field: field, key: key, value: stripped, variable: variable, defaulted: true})
					}
					continue
				}
				l := mcpLiteral{server: name, field: field, key: key, secret: value,
					replace: func(text string) { values[key] = text },
					value:   func() string { return values[key].(string) }}
				if token, ok := strings.CutPrefix(value, "Bearer "); ok && field == "headers" && token != "" {
					l.prefix, l.secret = "Bearer ", token
				}
				literals = append(literals, l)
			}
		}
		urlLiterals, urlRefs, unreadable := mcpURLLiterals(target, name, server, referenced)
		if unreadable != "" {
			delete(servers, name)
			literals = slices.DeleteFunc(literals, func(l mcpLiteral) bool { return l.server == name })
			refs = slices.DeleteFunc(refs, func(r mcpLiteralRef) bool { return r.server == name })
			refs = append(refs, mcpLiteralRef{server: name, field: unreadable, leftOut: true})
			continue
		}
		literals = append(literals, urlLiterals...)
		refs = append(refs, urlRefs...)
	}
	names := mcpLiteralNames(literals, referenced)
	for i, variable := range names {
		literals[i].replace(literals[i].prefix + spec.EnvRef(variable))
	}
	for i, variable := range names {
		l := literals[i]
		ref := mcpLiteralRef{server: l.server, field: l.field, key: l.key, value: l.value(), variable: variable}
		// A URL credential reports only its reference: a command or prompt
		// id inside it is part of the secret.
		if l.field != "env" && l.field != "headers" {
			refs = append(refs, ref)
			continue
		}
		if m := mcpCommandPattern.FindStringSubmatch(l.secret); m != nil {
			ref.ran = m[1]
		}
		if m := mcpInputPattern.FindStringSubmatch(l.secret); m != nil {
			ref.prompted = m[1]
		}
		refs = append(refs, ref)
	}
	return refs
}

// mcpURLLiterals returns the credentials in server's `url` and `args`:
// a URL password, a URL username that is a token, each query or fragment
// parameter preview.CredentialParam names, the value of a `--name` or
// `--name=value` flag whose name ends in a credential word, and an
// argument that is a whole token. The rest of the value stays as
// written. A credential that is already a reference stays one but loses
// its default, and so does a reference whose default holds a URL
// credential. Any other value with a credential, a value that still
// shows one after the rewrite, or one in `command`, `cwd`,
// `requestOptions`, or an `x-<target>` block sets unreadable to its
// field, and then the server must be left out. It records the references
// a value already holds in referenced. A literal reports only its own
// reference, never the value around it.
func mcpURLLiterals(target, name string, server map[string]any, referenced map[string]bool) (literals []mcpLiteral, refs []mcpLiteralRef, unreadable string) {
	record := func(value string) {
		for _, t := range spec.EnvRefTokens(value) {
			if t.Known() {
				referenced[t.Name] = true
			}
		}
	}
	// split writes pieces back, with each credential piece creds names
	// as a reference.
	split := func(field string, pieces []string, creds map[int]string, write func(string)) {
		scrubbed := slices.Clone(pieces)
		for i := range creds {
			scrubbed[i] = spec.EnvRef("X")
		}
		if preview.CredentialDetected(strings.Join(scrubbed, "")) {
			unreadable = field
			return
		}
		v := &mcpURLValue{pieces: pieces, write: write}
		for _, i := range slices.Sorted(maps.Keys(creds)) {
			if !mcpCredentialValue(pieces[i]) {
				continue
			}
			if spec.OnlyEnvRefs(pieces[i]) {
				stripped, defaulted := spec.StripEnvRefDefaults(pieces[i])
				v.set(i, stripped)
				for _, variable := range defaulted {
					refs = append(refs, mcpLiteralRef{server: name, field: field, key: creds[i], value: stripped, variable: variable, defaulted: true})
				}
				continue
			}
			literals = append(literals, mcpLiteral{server: name, field: field, key: creds[i], secret: pieces[i],
				replace: func(text string) { v.set(i, text) },
				value:   func() string { return v.pieces[i] }})
		}
	}
	add := func(field, value string, write func(string)) {
		if unreadable != "" {
			return
		}
		record(value)
		if !mcpSingleURL(value) {
			if preview.CredentialDetected(value) {
				unreadable = field
			}
			return
		}
		var stripped []mcpLiteralRef
		for _, t := range spec.EnvRefTokens(value) {
			if t.Known() && t.HasDefault && preview.CredentialDetected(t.Default) {
				value = strings.Replace(value, t.Text, spec.EnvRef(t.Name), 1)
				stripped = append(stripped, mcpLiteralRef{server: name, field: field, key: "reference", value: spec.EnvRef(t.Name), variable: t.Name, defaulted: true})
			}
		}
		pieces, creds, ok := splitMCPURLCredentials(value)
		if !ok || creds == nil && preview.CredentialDetected(value) {
			unreadable = field
			return
		}
		write(value)
		if creds == nil {
			refs = append(refs, stripped...)
			return
		}
		split(field, pieces, creds, write)
		if unreadable == "" {
			refs = append(refs, stripped...)
		}
	}
	// addCredential reads value as one credential named key.
	addCredential := func(field, key, prefix, value string, write func(string)) {
		if unreadable != "" {
			return
		}
		record(value)
		split(field, []string{prefix, value}, map[int]string{1: key}, write)
	}
	// flagValue reports whether value is a credential flag's value: a
	// reference, whose default import strips, or a literal secret.
	flagValue := func(value string, separate bool, strength preview.CredentialStrength) bool {
		return spec.OnlyEnvRefs(value) && (!separate || !strings.HasPrefix(value, "-")) || preview.SecretValue(preview.DetectorText(value), separate, strength)
	}
	if value, ok := server["url"].(string); ok {
		add("url", value, func(s string) { server["url"] = s })
	}
	// Codex, OpenCode, and Zed import args as []string, the others as []any.
	var args []string
	var setArg func(i int, s string)
	switch raw := server["args"].(type) {
	case []any:
		args = make([]string, len(raw))
		for i, arg := range raw {
			args[i], _ = arg.(string)
		}
		setArg = func(i int, s string) { raw[i] = s }
	case []string:
		args, setArg = raw, func(i int, s string) { raw[i] = s }
	}
	for i := 0; i < len(args); i++ {
		at := i
		field := "args[" + strconv.Itoa(at) + "]"
		write := func(s string) { setArg(at, s) }
		if header, ok := strings.CutPrefix(args[at], "--header="); ok && preview.CredentialHeader(header) && unreadable == "" {
			unreadable = field
		}
		if (args[at] == "--header" || args[at] == "-H") && at+1 < len(args) && preview.CredentialHeader(args[at+1]) && unreadable == "" {
			unreadable = "args[" + strconv.Itoa(at+1) + "]"
		}
		flag, value, hasValue := preview.CredentialFlag(args[at])
		switch {
		case flag != "" && hasValue && flagValue(value, false, preview.WeakCredential):
			addCredential(field, flag, args[at][:len(args[at])-len(value)], value, write)
		// A short flag such as `-p` may be a port or profile, so only a
		// long flag reads the next argument as its value.
		case flag != "" && !hasValue && at+1 < len(args) && flagValue(args[at+1], true, preview.NameStrength(flag, false)):
			next := at + 1
			i = next
			addCredential("args["+strconv.Itoa(next)+"]", flag, "", args[next], func(s string) { setArg(next, s) })
		case preview.Token(args[at]):
			addCredential(field, "token", "", args[at], write)
		case args[at] != "":
			add(field, args[at], write)
		}
	}
	for _, field := range slices.Sorted(maps.Keys(server)) {
		if field == "command" || field == "cwd" || field == "requestOptions" || strings.HasPrefix(field, "x-") {
			jsonvalue.WalkStrings(field, field, server[field], func(path, key, value string) {
				if unreadable != "" || opencodeMCPEnvReference(target, path, value) {
					return
				}
				named := preview.CredentialKey(key) && !preview.RefOnly(value) && preview.SecretValue(preview.DetectorText(value), false, preview.WeakCredential)
				if named || preview.CredentialDetected(value) {
					unreadable = path
				}
			})
		}
	}
	return literals, refs, unreadable
}

// withoutMCPOAuthCredentials returns servers without each one whose
// `oauth` holds a credential, which has no reference form, with a
// left-out note for each. A server that is not an object is dropped.
func withoutMCPOAuthCredentials(servers map[string]any) (map[string]any, []mcpLiteralRef) {
	clean := make(map[string]any, len(servers))
	var skipped []mcpLiteralRef
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		server, ok := servers[name].(map[string]any)
		if !ok {
			continue
		}
		if field := mcpOAuthCredential(server["oauth"]); field != "" {
			skipped = append(skipped, mcpLiteralRef{server: name, field: field, leftOut: true})
			continue
		}
		clean[name] = server
	}
	return clean, skipped
}

func mcpOAuthCredential(oauth any) string {
	field := ""
	jsonvalue.WalkStrings("oauth", "oauth", oauth, func(path, key, value string) {
		if field != "" {
			return
		}
		named := preview.CredentialKey(key) && !spec.OnlyEscapedEnvRefs(value) && preview.LiteralCredential(preview.DetectorText(value))
		if named || preview.CredentialDetected(value) {
			field = path
		}
	})
	return field
}

// mcpLiteralNames picks one variable per literal. An `env` value reads
// the variable its key names, and a header reads `<SERVER>_<HEADER>` in
// upper case. A name that two different values would share, or that the
// import already references, becomes `<SERVER>_<KEY>`; one still shared
// gets a `_2`, `_3` suffix in source order. Equal values share a name.
func mcpLiteralNames(literals []mcpLiteral, referenced map[string]bool) []string {
	qualified := func(l mcpLiteral) string { return strings.ToUpper(spec.EnvVarName(l.server + "_" + l.key)) }
	base := func(l mcpLiteral) string {
		if l.field == "env" {
			return spec.EnvVarName(l.key)
		}
		return qualified(l)
	}
	secrets := map[string]map[string]bool{}
	for _, l := range literals {
		n := base(l)
		if secrets[n] == nil {
			secrets[n] = map[string]bool{}
		}
		secrets[n][l.secret] = true
	}
	owner := map[string]string{}
	names := make([]string, len(literals))
	for i, l := range literals {
		n := base(l)
		if referenced[n] || len(secrets[n]) > 1 {
			n = qualified(l)
		}
		candidate := n
		for k := 2; ; k++ {
			if secret, taken := owner[candidate]; taken && secret == l.secret {
				break
			} else if !taken && !referenced[candidate] {
				owner[candidate] = l.secret
				break
			}
			candidate = n + "_" + strconv.Itoa(k)
		}
		names[i] = candidate
	}
	return names
}

func reportMCPLiteralRefs(refs []mcpLiteralRef, out importRunOutput) {
	reportMCPLiteralRefsWithHint(refs, "import does not copy env or header values or URL credentials into specs; export each variable above in the shell that starts your tool", out)
}

func reportMCPLiteralRefsWithHint(refs []mcpLiteralRef, hint string, out importRunOutput) {
	if len(refs) == 0 {
		return
	}
	for _, r := range refs {
		if r.leftOut {
			out.Keptf("%s MCP server %s: left out; %s holds a credential import cannot rewrite\n", out.Bang(), r.server, r.field)
			continue
		}
		if r.defaulted {
			out.Keptf("%s MCP server %s: %s %s now reads %s without its default; set %s\n", out.Bang(), r.server, r.field, r.key, r.value, r.variable)
			continue
		}
		was := ""
		switch {
		case r.ran != "":
			was = fmt.Sprintf(" (the value ran %s)", r.ran)
		case r.prompted != "":
			was = fmt.Sprintf(" (the value prompted for input %s)", r.prompted)
		}
		out.Keptf("%s MCP server %s: %s %s now reads %s; set %s%s\n", out.Bang(), r.server, r.field, r.key, r.value, r.variable, was)
	}
	out.Keptf("  hint: %s\n", hint)
}

// secondsTimeoutToMilliseconds scales a native MCP timeout in seconds
// (Crush, Pi) to the spec's milliseconds. A result of 0 ms or less is
// dropped: Crush reads 0 as its default, Pi rejects it, and Junie would
// read it as no time at all.
func secondsTimeoutToMilliseconds(server map[string]any) {
	seconds, ok := server["timeout"].(float64)
	if !ok {
		return
	}
	ms := int(math.Round(seconds * 1000))
	if ms <= 0 {
		delete(server, "timeout")
		return
	}
	server["timeout"] = ms
}

// withoutMCPCredentials leaves out each server with a literal
// credential, since the home is meant to be committed and a reference
// would not write the user's file back unchanged. That is every
// credential project import finds in a URL, argument, or other field,
// and an `env` or header value whose key preview.CredentialKey names or
// that holds one by its shape. A plain setting such as `NODE_ENV:
// production`, a path, a number, and `Bearer ${TOKEN}` stay. The warning names the field, never the
// value.
func withoutMCPCredentials(target string, servers map[string]any, skip func(target, name, reason string) error) error {
	probe, _ := jsonvalue.JSONRoundTrip(servers).(map[string]any)
	held := map[string]string{}
	for _, r := range referenceMCPLiterals(probe) {
		if _, seen := held[r.server]; seen {
			continue
		}
		if r.field != "env" && r.field != "headers" {
			held[r.server] = r.field
			continue
		}
		server, _ := servers[r.server].(map[string]any)
		values, _ := server[r.field].(map[string]any)
		value, _ := values[r.key].(string)
		if preview.RefOnly(value) {
			continue
		}
		if mcpCredentialSetting(r.key, value) {
			held[r.server] = r.field + "." + r.key
		}
	}
	for _, name := range slices.Sorted(maps.Keys(held)) {
		delete(servers, name)
		if err := skip(target, name, "left out; "+held[name]+" holds a credential import cannot rewrite; add it under local/mcps or write a ${NAME} reference by hand"); err != nil {
			return fmt.Errorf("write import warning: %w", err)
		}
	}
	return nil
}

// normalizeImportedMCP spells each server's transport the portable
// way, so the spec renders back to the same entry: Gemini's `httpUrl`
// is streamable HTTP and a bare `url` is SSE, Copilot's `local` is the
// stdio default, and OpenHands' `transport` becomes `type` once its
// saved defaults are dropped. target's own environment references read
// back as `${NAME}`.
func normalizeImportedMCP(target string, servers map[string]any) {
	if target == "codebuddy" {
		normalizeCodebuddyMCP(servers)
	}
	for name, raw := range servers {
		server, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if target == "antigravity" {
			server = normalizeAntigravityMCPEntry(server)
			servers[name] = server
		}
		if target == "pi" {
			normalizePiMCPEntry(server)
		}
		if target == "kimi" {
			normalizeKimiMCP(server)
		}
		if target == "warp" {
			server = normalizeWarpMCPEntry(server)
			servers[name] = server
		}
		// Gemini's httpUrl becomes url first, so the literal escaping
		// below sees it.
		switch target {
		case "gemini":
			normalizeGeminiMCP(server)
		case "qwen":
			normalizeGeminiTransport(server)
		case "qoder":
			normalizeQoderMCP(server)
		case "cline":
			normalizeClineMCPEntry(server)
			if seconds, ok := server["timeout"].(float64); ok {
				secondsTimeoutToMilliseconds(server)
				if ms, ok := server["timeout"].(int); ok && float64(ms)/1000 != seconds {
					server["x-cline"] = map[string]any{"timeout": seconds}
				}
			}
		case "windsurf":
			normalizeWindsurfMCPEntry(server)
		}
		adapters.EscapeMCPLiterals(target, server)
		adapters.ReadMCPEnvRefs(target, server)
		if target == "copilot" {
			if server["type"] == "local" || server["type"] == "stdio" {
				delete(server, "type")
			}
			// "*" is the default Copilot gets back when a spec sets none.
			if tools, ok := server["tools"].([]any); ok && len(tools) == 1 && tools[0] == "*" {
				delete(server, "tools")
			}
			continue
		}
		if target == "openhands" {
			canonicalOpenHandsServer(server)
			if transport, _ := server["transport"].(string); transport != "" {
				server["type"] = transport
			}
			delete(server, "transport")
			continue
		}
	}
}

func normalizeClineMCPEntry(server map[string]any) {
	if transport, _ := server["transport"].(map[string]any); transport != nil {
		for _, field := range []string{"type", "command", "args", "cwd", "env", "url", "headers"} {
			delete(server, field)
			if value, ok := transport[field]; ok {
				server[field] = value
			}
		}
	}
	delete(server, "transport")
	if server["type"] == nil {
		server["type"] = server["transportType"]
	}
	delete(server, "transportType")
	switch server["type"] {
	case "streamableHttp":
		server["type"] = "http"
	case nil:
		delete(server, "type")
		if _, ok := server["url"]; ok {
			server["type"] = "sse"
		}
	}
}

// normalizeGeminiTransport spells a Gemini server's transport the
// portable way: `httpUrl` is streamable HTTP and a bare `url` is SSE.
func normalizeGeminiTransport(server map[string]any) {
	// Gemini ignores an empty httpUrl and connects through url.
	if url, _ := server["httpUrl"].(string); url != "" {
		delete(server, "httpUrl")
		server["url"] = url
		server["type"] = "http"
		return
	}
	delete(server, "httpUrl")
	if _, ok := server["url"]; ok && server["type"] == nil {
		server["type"] = "sse"
	}
}

// canonicalOpenHandsServer spells an ~/.openhands/mcp.json entry the way
// fastmcp reads it. OpenHands saves the whole file with every model field,
// nulls included, plus `enabled`, whenever `openhands mcp add` or its
// siblings run, so those defaults must not count as a different server.
func canonicalOpenHandsServer(server map[string]any) map[string]any {
	for key, value := range server {
		if value == nil {
			delete(server, key)
		}
	}
	if server["enabled"] == true {
		delete(server, "enabled")
	}
	transport, _ := server["transport"].(string)
	url, hasURL := server["url"].(string)
	switch {
	case !hasURL && transport == "stdio":
		delete(server, "transport")
	case hasURL && transport == "streamable-http":
		server["transport"] = "http"
	case hasURL && transport == "":
		server["transport"] = openHandsURLTransport(url)
	}
	return server
}

// openHandsURLTransport is the transport fastmcp infers for a remote
// server that names none: SSE for a path ending in /sse, else HTTP.
func openHandsURLTransport(url string) string {
	path, _, _ := strings.Cut(url, "?")
	if strings.HasSuffix(strings.TrimRight(path, "/"), "/sse") {
		return "sse"
	}
	return "http"
}
