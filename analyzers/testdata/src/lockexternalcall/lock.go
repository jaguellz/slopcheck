package lockexternalcall

import (
	"actions"
	"sync"
)

func direct(mu *sync.Mutex, client *actions.Client, other *actions.OtherClient) {
	actions.External()
	mu.Lock()
	actions.External() // want "."
	client.Fetch(1)    // want "."
	other.Fetch(1)
	go actions.External()
	defer actions.External()
	go func() { actions.External() }()
	mu.Unlock()
	actions.External()
}

func deferred(state *struct{ mu sync.RWMutex }) {
	state.mu.Lock()
	defer state.mu.Unlock()
	actions.External() // want "."
}

func independent(mu *sync.Mutex) {
	go func() {
		mu.Lock()
		defer mu.Unlock()
		actions.External() // want "."
	}()
}

type Client struct{}

func (*Client) Set(string, int) error { return nil }

func update(l *sync.Mutex, cache map[string]int, client *Client, key string, value int) {
	go func() {
		var err error
		l.Lock()
		defer l.Unlock()
		cache[key] = value
		if err = client.Set(key, value); err != nil { // want "."
			delete(cache, key)
		}
	}()
}

func conditional(mu *sync.Mutex, release bool) {
	mu.Lock()
	if release {
		mu.Unlock()
	}
	actions.External()
}

func sibling(mu *sync.Mutex, enabled bool) {
	if enabled {
		mu.Lock()
		defer mu.Unlock()
	} else {
		actions.External()
	}
}

func custom(mu sync.Locker) {
	mu.Lock()
	actions.External()
	mu.Unlock()
}

func promoted(state *struct{ sync.Mutex }) {
	state.Lock()
	actions.External() // want "."
	state.Mutex.Unlock()
	actions.External()
	state.Mutex.Lock()
	actions.External() // want "."
	state.Unlock()
	actions.External()
}

func clauses(mu *sync.Mutex, mode int, ready <-chan bool) {
	switch mode {
	case 1:
		mu.Lock()
		actions.External() // want "."
		mu.Unlock()
		actions.External()
	}
	select {
	case <-ready:
		mu.Lock()
		defer mu.Unlock()
		actions.External() // want "."
	default:
		actions.External()
	}
}
