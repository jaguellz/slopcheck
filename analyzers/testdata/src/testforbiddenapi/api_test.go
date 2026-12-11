package testforbiddenapi

import (
	"actions"
	"testing"
)

func TestAPI(t *testing.T) {
	actions.External() // want ".+"
	actions.Local()
	External()
}
func External() {}
