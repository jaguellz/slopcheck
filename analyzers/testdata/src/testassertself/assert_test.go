package testassertself

import (
	"actions"
	"testing"
)

func TestSelf(t *testing.T) {
	value := 1
	actions.Equal(t, value, value) // want ".+"
	actions.Equal(t, value, 2)
	actions.OtherEqual(t, value, value)
}
