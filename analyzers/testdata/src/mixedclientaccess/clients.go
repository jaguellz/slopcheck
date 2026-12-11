package mixedclientaccess

type Orders struct{}

func (*Orders) Fetch(id int) int { return id }

type Items struct{}

func (*Items) Fetch(id int) int { return id }

func LoadOrder(id int) int { return id }
func LoadItem(id int) int  { return id }

func readBoth(orders *Orders, items *Items, id int) {
	LoadOrder(id)
	LoadOrder(id)
	items.Fetch(id)
	orders.Fetch(id) // want "."
	LoadItem(id)     // want "."
	orders.Fetch(id)
	items.Fetch(id)
}

func readOrderAndItem(items *Items, id int) {
	LoadOrder(id)
	items.Fetch(id)
}

func readItemAndOrder(orders *Orders, id int) {
	LoadItem(id)
	orders.Fetch(id)
}

func readOrderRaw(orders *Orders, id int) {
	orders.Fetch(id)
}

func readOrderWrapped(orders *Orders, id int) {
	LoadOrder(id)
	func() { orders.Fetch(id) }()
}
