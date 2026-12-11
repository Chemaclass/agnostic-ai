package cli

import (
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
)

type piExposureComparison struct {
	Exact        map[string]any
	Patterns     [][2]string
	UnknownOrder bool
}

func canonicalPiToolExposure(value any) any {
	if value == nil {
		return nil
	}
	comparison := piExposureComparison{Exact: map[string]any{}}
	var keys []string
	var tools map[string]any
	switch object := value.(type) {
	case *adapters.OrderedJSON:
		keys = object.Keys()
		tools, _ = jsonvalue.JSONRoundTrip(object).(map[string]any)
	case map[string]any:
		tools = object
		keys = slices.Sorted(maps.Keys(object))
	default:
		return struct{ Invalid any }{value}
	}
	if len(tools) == 0 {
		return nil
	}
	for _, key := range keys {
		if strings.Contains(key, "*") {
			exposure, _ := tools[key].(string)
			if exposure == "codemode-deferred" {
				exposure = "codemode"
			}
			comparison.Patterns = append(comparison.Patterns, [2]string{key, exposure})
		} else {
			value := tools[key]
			if value == "codemode-deferred" {
				value = "codemode"
			}
			comparison.Exact[key] = value
		}
	}
	if _, ordered := value.(*adapters.OrderedJSON); !ordered && len(comparison.Patterns) > 1 {
		comparison.UnknownOrder = true
	}
	return comparison
}
