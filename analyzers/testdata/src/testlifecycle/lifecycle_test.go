package testlifecycle

import (
	"actions"
	"testing"
)

func TestMissing(t *testing.T) { actions.Begin(t) } // want ".+"
func TestComplete(t *testing.T) { actions.Begin(t); defer actions.End(t) }
func TestUnrelated(t *testing.T) { actions.Local() }
