package adapters

import (
	"errors"
	"testing"
)

func TestTargetError_AddsThePrefixOnce(t *testing.T) {
	inner := errors.New("MCP w requires command")
	plain := TargetError("kimi", inner)
	if plain.Error() != "kimi: MCP w requires command" || !errors.Is(plain, inner) {
		t.Errorf("got %q, or the cause is lost", plain)
	}
	named := errors.New("kimi: MCP w requires command")
	if got := TargetError("kimi", named); got.Error() != named.Error() || !errors.Is(got, named) {
		t.Errorf("an error that names its target must pass through, got %q", got)
	}
	if got := TargetError("kimi", errors.New("kimi-cli: bad")); got.Error() != "kimi: kimi-cli: bad" {
		t.Errorf("a longer name is not the same target, got %q", got)
	}
	if TargetError("kimi", nil) != nil {
		t.Error("nil must stay nil")
	}
}
