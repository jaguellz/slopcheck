package repeatedfetch

import "actions"

func Duplicate(client *actions.Client, id int) {
	client.Fetch(id)
	client.Fetch(id) // want ".+"
}

func DifferentIDs(client *actions.Client) {
	client.Fetch(100)
	client.Fetch(200)
}
func DifferentType(client *actions.OtherClient) {
	client.Fetch(100)
	client.Fetch(100)
}
func DifferentBlocks(client *actions.Client, condition bool) {
	client.Fetch(100)
	if condition {
		client.Fetch(100)
	}
}

type Order struct{}
type Invoice struct{}

func SameGenericType(id int) {
	actions.Load[Order](id)
	actions.Load[Order](id) // want ".+"
}

func DifferentGenericTypes(id int) {
	actions.Load[Order](id)
	actions.Load[Invoice](id)
}
