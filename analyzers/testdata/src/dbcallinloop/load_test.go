package dbcallinloop

import (
	"actions"
	"testing"
)

func TestLoadRows(t *testing.T) {
	t.Parallel()

	for id := range 3 {
		actions.Load[int](id)
	}
}
