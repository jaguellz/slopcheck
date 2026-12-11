package forbiddenapi

import "actions"

func Use(client *actions.Client, other *actions.OtherClient) {
	actions.External() // want ".+"
	client.Fetch(100) // want ".+"
	other.Fetch(100)
	actions.Local()
}
func External() {}
func Local() { External() }
