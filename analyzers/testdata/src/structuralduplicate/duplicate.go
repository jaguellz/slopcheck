package structuralduplicate

func First(x int) int { a := x + 1; b := a * 2; return b - 1 }
func Second(x int) int { a := x + 1; b := a * 2; return b - 1 } // want ".+"
func Different(x int) int { a := x + 1; b := a * 2; return b / 3 }

func ShortA(x int) int { return x + 1 }
func ShortB(x int) int { return x + 1 }
