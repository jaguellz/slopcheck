package testmanualparallelism

import (
	"sync"
	"testing"
)

func TestProductionFunction(t *testing.T) {
	var workers sync.WaitGroup
	for i := range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			t.Log(i)
		}()
	}
	workers.Wait()
}
