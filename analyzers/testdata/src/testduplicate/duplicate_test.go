package testduplicate

import "testing"

func TestFirst(t *testing.T) { a := 1; b := a + 2; t.Log(b) }
func TestSecond(t *testing.T) { a := 1; b := a + 2; t.Log(b) } // want ".+"
func TestDifferent(t *testing.T) { a := 1; b := a + 2; if b > 2 { t.Log(b) } }
func TestShortA(t *testing.T) { t.Log("short") }
func TestShortB(t *testing.T) { t.Log("short") }
