package dbcallinloop

import "actions"

func loadRows(client *actions.Client, other *actions.OtherClient, ids []int) {
	actions.Load[int](0)
	for id := actions.Load[int](0); id < 0; id++ {
		actions.Local()
	}
	for _, id := range ids {
		client.Fetch(id) // want "."
		other.Fetch(id)
		for attempt := 0; attempt < 2; attempt++ {
			actions.Load[int](id) // want "."
		}
		func() { client.Fetch(id) }()
	}
}
