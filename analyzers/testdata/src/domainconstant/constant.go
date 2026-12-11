package domainconstant

type State string

const Ready State = "ready"

var raw State = "ready" // want ".+"
var named State = Ready
var unrelated string = "ready"
var unknown State = "unknown"

type Other string
var otherType Other = "ready"
