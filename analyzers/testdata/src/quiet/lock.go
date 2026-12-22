package quiet

import (
	"actions"
	"sync"
)

func Unconfigured(mu *sync.Mutex) {
	mu.Lock()
	defer mu.Unlock()
	actions.External()
}
