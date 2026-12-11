package testassertself

import "actions"

func Normal(t any, value int) { actions.Equal(t, value, value) }
