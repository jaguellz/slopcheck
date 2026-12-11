package duplicatevalidation

import "actions"

func Duplicate(name string) {
	actions.Validate(name)
	actions.Validate(name) // want ".+"
}

func DifferentArgs(name, other string) {
	actions.Validate(name)
	actions.Validate(other)
}
func DifferentBlocks(name string, condition bool) {
	actions.Validate(name)
	if condition {
		actions.Validate(name)
	}
}
func Validate(name string) bool { return name != "" }
func DifferentSymbol(name string) {
	Validate(name)
	Validate(name)
}

type Order struct{}
type Invoice struct{}

func SameGenericType(id int) {
	actions.ValidateTyped[Order](id)
	actions.ValidateTyped[Order](id) // want ".+"
}

func DifferentGenericTypes(id int) {
	actions.ValidateTyped[Order](id)
	actions.ValidateTyped[Invoice](id)
}
