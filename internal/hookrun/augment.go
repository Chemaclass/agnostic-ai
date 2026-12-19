package hookrun

import "time"

var augmentRules = targetRules{
	name:    "augment",
	payload: payloadRules{build: buildAugment, toolMatch: augmentToolMatches, trimMatcher: true},
	runtime: runtimeRules{timeout: 60 * time.Second, argv: augmentArgv, rawCmdLine: augmentRawCmdLine, decideHandler: decisionForResult(decideAugment), notes: augmentResultNotes},
	native:  nativeRules{timeoutUnit: time.Millisecond},
}
