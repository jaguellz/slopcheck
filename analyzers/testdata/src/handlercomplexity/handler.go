package handlercomplexity

func TooComplex(a, b, c bool) int { if a { return 1 }; if b { return 2 }; if c { return 3 }; return 0 } // want ".+"
func AtLimit(a, b bool) int { if a { return 1 }; if b { return 2 }; return 0 }
func NotConfigured(a, b, c bool) int { if a { return 1 }; if b { return 2 }; if c { return 3 }; return 0 }
