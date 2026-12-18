package agent

var knownFixtureCases = map[string]bool{
	"crashloop": true,
	"imagepull": true,
	"oom":       true,
	"pending":   true,
	"authfail":  true,
}

func IsKnownFixture(caseID string) bool {
	return knownFixtureCases[caseID]
}
