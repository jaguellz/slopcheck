package quiet

import (
	"actions"
	"testing"
)

func TestPotential(t *testing.T) {
	value := 1
	actions.Equal(t, value, value)
	actions.Begin(t)
	actions.External()
}
