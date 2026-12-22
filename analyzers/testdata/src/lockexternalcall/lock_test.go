package lockexternalcall

import (
	"actions"
	"sync"
)

func testOnly(mu *sync.Mutex) {
	mu.Lock()
	actions.External()
	mu.Unlock()
}
