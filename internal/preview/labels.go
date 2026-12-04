package preview

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"
)

// Credential words as label text writes them. A multi-word label may be
// spaced, hyphenated, underscored, or joined: `API key`, `api-key`,
// `apikey`.
const (
	multiWordLabel = `(?:api|private|access|secret)[ _-]?keys?|client[ _-]?secrets?`
	strongLabel    = `pass(?:word|wd|phrase)s?|secrets?|credentials?|` + multiWordLabel
	weakLabel      = `tokens?|auth(?:orization)?|bearer|cookies?|sessions?(?:[ _-]?ids?)?`
	labelEmphasis  = "[*_~`]*"
	credentialKey  = `(?:` + multiWordLabel + `|pass(?:word|wd|phrase)?|secret|token|credentials?|auth(?:orization)?|bearer|cookie|session)[A-Za-z0-9_.-]*["'*_` + "`" + `]*\s*[:=]`
)

var (
	// credentialAssignment is a credential-named key with a value after
	// it, in any layout: `password:`, `API key =`, `**Password:**`,
	// `<config token="...">`, `{password: x}`.
	credentialAssignment = regexp.MustCompile(`(?i)(?:^|[^A-Za-z])` + credentialKey)
	// anyCredentialKey is credentialAssignment inside a longer word too,
	// as in `oauth:`, for the whole-text check.
	anyCredentialKey = regexp.MustCompile(`(?i)` + credentialKey)
	// credentialWord is a strong credential word anywhere, even one that is
	// only named, for the whole-text check.
	credentialWord = regexp.MustCompile(`(?i)\b(?:` + strongLabel + `)\b`)
	// credentialStatement is a strong credential word stated as having a
	// value, as in "the password is x". A word that is only named, as in
	// "never commit secrets", does not count.
	credentialStatement = regexp.MustCompile(`(?i)\b(?:` + strongLabel + `)\s+(?:is|are|was|were)\s+\S`)
	// credentialLabel is a credential word that labels a table cell or an
	// XML tag.
	credentialLabel = regexp.MustCompile(`(?im)(?:<\s*/?\s*` + labelEmphasis + `(?:` + strongLabel + `|` + weakLabel + `)[\s/>]|(?:\|\s*|^\s*)` + labelEmphasis + `(?:` + strongLabel + `|` + weakLabel + `)` + labelEmphasis + `(?:\s*\||[^A-Za-z|\n]*\|))`)
	privateKeyBlock = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY`)
	// plainAssignedValue is a value no credential takes: null, a boolean, a
	// number, or a pure reference, ending the field.
	plainAssignedValue = regexp.MustCompile(`(?i)^\s*["']?(?:null|~|true|false|-?[0-9]+(?:\.[0-9]+)?|\$\{?[A-Za-z_][A-Za-z0-9_]*\}?)["']?\s*(?:[,}\])]|$)`)
)

// passwordCommandInText is a MySQL client or sshpass named in prose,
// also inside a quoted `sh -c` command or glued to a shell separator.
var passwordCommandInText = regexp.MustCompile(`(?:^|[\s` + "`" + `("';&|])((?:mysql|mariadb|sshpass)[^\s` + "`" + `"';&|]*)`)

// sshpassCommands are the commands sshpass runs, after which a word
// following -p in prose reads as a password and not as a sentence.
var sshpassCommands = map[string]bool{"ssh": true, "scp": true, "sftp": true, "rsync": true, "ssh-copy-id": true}

// passesPasswordInText reports whether text runs a MySQL client with a
// literal password glued to -p, or sshpass with one after -p, outside a
// fenced shell block too. Each name is read with the rest of its line.
// In prose a word after a spaced sshpass -p counts only before the
// command sshpass runs, so "avoid sshpass -p in scripts" does not.
func passesPasswordInText(text string) bool {
	for _, m := range passwordCommandInText.FindAllStringSubmatchIndex(text, -1) {
		line := text[m[3]:]
		if end := strings.IndexAny(line, "\n`"); end >= 0 {
			line = line[:end]
		}
		args := strings.Fields(line)
		for i, arg := range args {
			args[i] = strings.Trim(arg, `"'.,;:)`)
		}
		name := strings.TrimSuffix(text[m[2]:m[3]], ".exe")
		if name != "sshpass" {
			if slices.ContainsFunc(args, mysqlPasswordArg) {
				return true
			}
			continue
		}
		args = append([]string{name}, args...)
		if at := sshpassPasswordAt(args); at > 0 && (args[at-1] != "-p" || at+1 < len(args) && sshpassCommands[programName(args[at+1])]) {
			return true
		}
	}
	return false
}

// curlInText is curl named in prose, also as a path or curl.exe.
var curlInText = regexp.MustCompile(`(?i)\bcurl(?:\.exe)?[ \t]`)

// lineContinuation is a backslash, or a PowerShell backtick after a
// space, that carries a command to the next line. A backtick glued to a
// word ends Markdown inline code instead.
var lineContinuation = regexp.MustCompile("(?:\\\\|[ \t]`)\r?\n")

// envReference is a PowerShell environment variable, such as $env:API_PASS.
var envReference = regexp.MustCompile(`(?i)^\$env:[A-Za-z_][A-Za-z0-9_]*$`)

// curlSwitches are curl's short options that take no value, so they may
// come before -u in a group such as -fsSu.
const curlSwitches = "sSfLkviIOJgGNnqRjlp0123456aBMVZ#"

// passesCurlCredential reports whether text runs curl with a literal
// user and password, as -u user:pass, --user user:pass or their proxy
// forms -U and --proxy-user. A user alone makes curl ask for the
// password, and a variable holds none. Each curl is read to the end of
// its line or command. Accepted gaps: a -u of another command later on
// that line still counts, a quoted user name with a space is not read,
// an apostrophe in prose upsets the quote count, and a PowerShell
// backtick glued to a word is not read as a line continuation.
func passesCurlCredential(text string) bool {
	text = lineContinuation.ReplaceAllString(text, " ")
	for _, at := range curlInText.FindAllStringIndex(text, -1) {
		line, _, _ := strings.Cut(text[at[1]:], "\n")
		args := strings.Fields(line)
		doubles, singles := 0, 0
		for i, arg := range args {
			if arg == ";" || arg == "|" || arg == "&&" || arg == "||" {
				break
			}
			if value, ok := curlUserValue(strings.Trim(arg, `"'`), args[i+1:]); ok {
				_, password, found := strings.Cut(strings.Trim(value, "\"'`;,)"), ":")
				password = strings.Trim(password, `"'`)
				// Single quotes keep $ literal, so '$ecret' is no variable.
				variable := !strings.Contains(value, "'") && (PureReference(password) || envReference.MatchString(password))
				if found && password != "" && !variable {
					return true
				}
			}
			// A ; inside a quoted header or cookie does not end the command.
			doubles += strings.Count(arg, `"`)
			singles += strings.Count(arg, "'")
			if strings.HasSuffix(arg, ";") && doubles%2 == 0 && singles%2 == 0 {
				break
			}
		}
	}
	return false
}

// curlUserValue returns the value of a curl user option, glued to it or
// as the next argument.
func curlUserValue(arg string, next []string) (string, bool) {
	at, glued, ok := curlUserAt(arg)
	switch {
	case !ok:
		return "", false
	case glued:
		return arg[at:], true
	}
	return firstArg(next)
}

// curlUserAt reports whether arg is a curl user option, and where its
// value starts: at that offset in arg when glued, else the next argument.
func curlUserAt(arg string) (at int, glued, ok bool) {
	for _, flag := range []string{"--user", "--proxy-user"} {
		if arg == flag {
			return 0, false, true
		}
		if strings.HasPrefix(arg, flag+"=") {
			return len(flag) + 1, true, true
		}
	}
	if strings.HasPrefix(arg, "--") || !strings.HasPrefix(arg, "-") {
		return 0, false, false
	}
	for i, c := range arg[1:] {
		if c == 'u' || c == 'U' {
			return i + 2, i+2 < len(arg), true
		}
		if !strings.ContainsRune(curlSwitches, c) {
			return 0, false, false
		}
	}
	return 0, false, false
}

func firstArg(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	return args[0], true
}

// assignsCredential reports whether a credential-named key is given a
// value other than a plain one, such as `"input_tokens":null`.
func assignsCredential(text string) bool {
	for _, at := range credentialAssignment.FindAllStringIndex(text, -1) {
		line, _, _ := strings.Cut(text[at[1]:], "\n")
		if !plainAssignedValue.MatchString(line) {
			return true
		}
	}
	return false
}

// labelsCredential reports whether prose text shows a sign of a
// credential: a credential-named key with a value, a strong credential
// word stated with a value, a weaker one labeling a table cell or a tag,
// a private key block, a recognizable token or credential, or one passed
// to mysql, sshpass or curl on its command line. A secret written as free prose
// with no label or shape is not detectable.
func labelsCredential(text string) bool {
	return assignsCredential(text) || credentialStatement.MatchString(text) ||
		credentialLabel.MatchString(text) || privateKeyBlock.MatchString(text) ||
		TokenIn(text) || CredentialDetected(text) || passesPasswordInText(text) ||
		passesCurlCredential(text)
}

// ProseSensitive is Sensitive for prose that is not a file, such as a
// chat title or prompt: the same signs of a credential, plus one in a
// URL, without reading the text as YAML, JSON or a shell script. A
// prompt that only looks structured, such as "[WIP] Fix: login crash",
// is then not withheld as content that could not be parsed.
func ProseSensitive(text string) bool {
	if labelsCredential(text) || credentialWord.MatchString(text) ||
		anyCredentialKey.MatchString(text) || URLCredentialIn(text) {
		return true
	}
	if shown := markdown(text); shown.Hidden || shown.Withheld {
		return true
	}
	return structuredProseRedacts(text)
}

// structuredProseRedacts reports whether prose that parses whole as
// JSON, TOML or a YAML mapping has a value Display would redact. Prose
// that does not parse stays shown, and so does a one-line title with no
// nested value, such as "Env: staging is broken".
func structuredProseRedacts(text string) bool {
	var parsed map[string]any
	for path, parses := range map[string]bool{
		"prose.json": json.Unmarshal([]byte(text), &parsed) == nil,
		"prose.toml": toml.Unmarshal([]byte(text), &map[string]any{}) == nil,
		"prose.yaml": strings.ContainsAny(text, "\n{[") && yaml.Unmarshal([]byte(text), &map[string]any{}) == nil && yamlMapping.MatchString(text),
	} {
		if parses {
			if shown := Display(path, text); shown.Hidden || shown.Withheld {
				return true
			}
		}
	}
	return false
}

// Sensitive reports whether text shows any sign of a credential: Display
// hides or withholds part of it, it labels a credential anywhere, a
// credential-named key has any value, or a strong credential word
// (password, secret, API key) appears at all. Layouts are endless, so a
// caller that withholds the whole text on this never shows a value
// sitting next to such a word; guidance that only names one is withheld
// too. Display stays narrower, so previews of guidance still show.
func Sensitive(path, text string) bool {
	shown := Display(path, text)
	return shown.Hidden || shown.Withheld || labelsCredential(text) ||
		credentialWord.MatchString(text) || anyCredentialKey.MatchString(text)
}
