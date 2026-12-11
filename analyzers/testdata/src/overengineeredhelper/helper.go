package overengineeredhelper

func helper(x int) int { y := x + 1; return y * 2 } // want ".+"
func UseHelper(x int) int { return helper(x) + 10 }

func Target(x int) int { return x + 1 }
func forward(x int) int { return Target(x) }
func UseForward(x int) int { return forward(x) }

func reusable(x int) int { y := x + 2; return y * 3 }
func UseReusable(x int) int { return reusable(x) + reusable(x+1) }

func longHelper(x int) int {
	a := x + 1
	b := a * 2
	c := b - 3
	return c
}
func UseLong(x int) int { return longHelper(x) }
