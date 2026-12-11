package redundantcheck

func SameBool(a bool) { if a { if a {} } } // want ".+"
func SameNil(p *int) { if p != nil { if p != nil {} } } // want ".+"

func DifferentBool(a, b bool) { if a { if b {} } }
func OppositeBool(a bool) { if a { if !a {} } }
func DifferentPointer(p, q *int) { if p != nil { if q != nil {} } }
func Changed(a bool) { if a { a = !a; if a {} } }
