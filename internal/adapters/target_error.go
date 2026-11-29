package adapters

import (
	"fmt"
	"strings"
)

// TargetError prefixes err with the target it came from, unless the
// adapter already did. Some adapters name themselves in their errors and
// others leave that to the caller, so a caller that always added the
// name printed "kimi: kimi: MCP w requires command".
func TargetError(target string, err error) error {
	if err == nil {
		return nil
	}
	if strings.HasPrefix(err.Error(), target+": ") {
		return err
	}
	return fmt.Errorf("%s: %w", target, err)
}
