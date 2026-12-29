package main

import (
	"strings"
	"testing"
)

func TestChecksRefusesATokenInTheEnvironment(t *testing.T) {
	base := map[string]string{"go.mod": goMod}
	got := runCheck(t, base, nil, "CG_CPUS=4", "ALLOCWATCH_TOKEN=awt_secret", "ALLOCWATCH_SERVER_URL=http://127.0.0.1:1")
	got.want(t, 2, nil, "ALLOCWATCH_TOKEN is not allowed inside Chainguard Checks", "approval: required")
	if strings.Contains(got.log, "awt_secret") {
		t.Error("the log has the token in it")
	}
}
