package repeatedread

import "actions"

func testOnly(client *actions.Client, id int) {
	client.Fetch(id)
	client.Fetch(id)
}
