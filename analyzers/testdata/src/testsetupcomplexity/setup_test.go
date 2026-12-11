package testsetupcomplexity

import "testing"

func TestComplex(t *testing.T) { if t != nil { if !t.Failed() { if !t.Skipped() { t.Log("deep") } } } } // want ".+"
func TestAtLimit(t *testing.T) { if t != nil { if !t.Failed() { t.Log("two") } } }
