package testmanualparallelism

import (
	"sync"
	"testing"
)

func TestManualSubtests(t *testing.T) {
	t.Parallel()

	var workers sync.WaitGroup
	for _, name := range []string{"east", "west"} {
		workers.Add(1)
		go func() { // want "."
			defer workers.Done()
			t.Run(name, func(t *testing.T) { t.Log(name) })
		}()
	}
	workers.Wait()
}

func TestManualWorkersInNestedSubtest(t *testing.T) {
	t.Parallel()

	t.Run("outer", func(t *testing.T) {
		t.Parallel()
		t.Run("inner", func(t *testing.T) {
			t.Parallel()
			var workers sync.WaitGroup
			for i := 0; i < 2; i++ {
				workers.Add(1)
				go func() { // want "."
					defer workers.Done()
					t.Log(i)
				}()
			}
			workers.Wait()
		})
	})
}

func TestOrdinaryParallelSubtests(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"east", "west"} {
		t.Run(name, func(t *testing.T) { t.Parallel() })
	}
}

type otherGroup struct{}

func (otherGroup) Done() {}

func TestUnrelatedWorkers(t *testing.T) {
	t.Parallel()

	var workers sync.WaitGroup
	var other otherGroup
	for i := range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
		}()
		go func() {
			defer other.Done()
			t.Log(i)
		}()
		if i == 0 {
			workers.Add(1)
			go func() {
				defer workers.Done()
				t.Log(i)
			}()
		}
	}
	workers.Wait()
}

func TestOrdinaryClosure(t *testing.T) {
	t.Parallel()

	func() {
		var workers sync.WaitGroup
		for i := range 2 {
			workers.Add(1)
			go func() {
				defer workers.Done()
				t.Log(i)
			}()
		}
		workers.Wait()
	}()
}
