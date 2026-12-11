package txexternalcall

import "actions"

func Inside() {
	actions.InTransaction(func() {
		actions.External() // want ".+"
		actions.Local()
	})
}
func Outside() {
	actions.External()
	actions.OutsideTransaction(func() { actions.External() })
}
