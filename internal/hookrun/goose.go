package hookrun

import "time"

var gooseRules = targetRules{
	name:    "goose",
	payload: payloadRules{build: buildGoose, raw: gooseRawPayload},
	runtime: runtimeRules{timeout: 30 * time.Second, argv: shArgv, decideHandler: decideGoose, addsContext: noHookContext},
}
