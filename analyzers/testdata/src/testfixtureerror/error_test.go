package testfixtureerror

import (
	"actions"
	"testing"
)

func TestDiscard(t *testing.T) {
	_, _ = actions.Build() // want ".+"
	_ = actions.BuildError() // want ".+"

	_, err := actions.Build()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = actions.Pair()
}
