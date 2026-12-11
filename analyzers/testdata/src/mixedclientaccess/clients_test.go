package mixedclientaccess

import "testing"

func TestReadOrder(t *testing.T) {
	t.Parallel()

	orders := &Orders{}
	LoadOrder(1)
	orders.Fetch(1)
}
