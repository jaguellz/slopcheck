package mixedclientaccess

type Orders struct{}

func (*Orders) Fetch(id int) int { return id }

type Items struct{}

func (*Items) Fetch(id int) int { return id }

func LoadOrder(id int) int { return id }
func LoadItem(id int) int  { return id }

func readOrderFromAssembly(id int) int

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

var readOrderWrapperFirst = func(orders *Orders, id int) {
	LoadOrder(id)
	orders.Fetch(id) // want "mixed client access: mixedclientaccess[.]LoadOrder and mixedclientaccess[.]Orders[.]Fetch"
	orders.Fetch(id)
}

var readOrderRawFirst = func(orders *Orders, id int) {
	orders.Fetch(id)
	LoadOrder(id) // want "mixed client access: mixedclientaccess[.]LoadOrder and mixedclientaccess[.]Orders[.]Fetch"
	LoadOrder(id)
}

var readOrderFromWrapper, readOrderFromClient = func(id int) {
	LoadOrder(id)
}, func(orders *Orders, id int) {
	orders.Fetch(id)
}

var readOrderWithNestedClosure = func(orders *Orders, id int) {
	LoadOrder(id)
	func() {
		orders.Fetch(id)
		LoadOrder(id)
	}()
}
