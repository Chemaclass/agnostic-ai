package spec

import "github.com/chemaclass/agnostic-ai/internal/envref"

type (
	EnvRefSyntax  = envref.Syntax
	EnvRefToken   = envref.Token
	EnvRefReading = envref.Reading
)

const (
	EnvRefNone      = envref.None
	EnvRefDollar    = envref.Dollar
	EnvRefDollarEnv = envref.DollarEnv
	EnvRefBraceEnv  = envref.BraceEnv
	EnvRefSecrets   = envref.Secrets
)

func WholeEnvRef(value string) (string, bool)             { return envref.Whole(value) }
func HasEnvRef(value string) bool                         { return envref.Has(value) }
func OnlyEnvRefs(value string) bool                       { return envref.Only(value) }
func StripEnvRefDefaults(value string) (string, []string) { return envref.StripDefaults(value) }
func EnvRef(name string) string                           { return envref.Reference(name) }
func DecodeEnvRefEscapes(value string) string             { return envref.DecodeEscapes(value) }
func EscapeEnvRefEscapes(value string) string             { return envref.EscapeEscapes(value) }
func OnlyEscapedEnvRefs(value string) bool                { return envref.OnlyEscaped(value) }
func EnvVarName(s string) string                          { return envref.VarName(s) }

// Keep these wrappers out of callers to avoid repeating inlining metadata.
//
//go:noinline
func EnvRefTokens(value string) []EnvRefToken { return envref.Tokens(value) }

//go:noinline
func EscapeEnvRefs(value string) string { return envref.EscapeReferences(value) }
