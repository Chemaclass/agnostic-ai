package hookrun

import "time"

var openHandsRules = targetRules{
	name:    "openhands",
	payload: payloadRules{build: buildOpenHands, toolMatch: openHandsToolMatches},
	runtime: runtimeRules{timeout: 60 * time.Second, argv: openHandsArgv, rawCmdLine: windowsShellForm, decideHandler: decisionForResult(decideOpenHands), addsContext: openHandsAddsContext},
}
