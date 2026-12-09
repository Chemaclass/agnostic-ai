package hookrun

import "time"

var traeRules = targetRules{
	name: "trae",
	payload: payloadRules{build: buildTrae,
		toolMatch:   geminiToolMatches,
		trimMatcher: true,
		rawFields:   map[string]rawMatchField{"Notification": {name: "notification_type", match: unanchoredMatches}}},
	runtime: runtimeRules{timeout: 30 * time.Second, argv: traeArgv, addsContext: traeAddsContext},
}
