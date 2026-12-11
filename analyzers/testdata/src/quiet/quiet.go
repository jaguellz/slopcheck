package quiet

import "actions"

type State string

const Ready State = "ready"

var raw State = "ready"

func Potential(name string, client *actions.Client, id int) {
	actions.Validate(name)
	actions.Validate(name)
	client.Fetch(id)
	client.Fetch(id)
	actions.External()
	actions.InTransaction(func() { actions.External() })
}

func Complex(a, b, c, d, e, f bool) int {
	if a { return 1 }
	if b { return 2 }
	if c { return 3 }
	if d { return 4 }
	if e { return 5 }
	if f { return 6 }
	return 0
}
