package trivialwrapper

func Sum(x, y int) int { return x + y }

func forward(x, y int) int { return Sum(x, y) } // want ".+"
func swapped(x, y int) int { return Sum(y, x) }
func modified(x, y int) int { return Sum(x+1, y) }
func Exported(x, y int) int { return Sum(x, y) }

func Sink(x int) {}
func forwardCall(x int) { Sink(x) } // want ".+"
func dropped(x, y int) { Sink(x) }

type Receiver struct{}
func (Receiver) method(x int) { Sink(x) }

type Client struct{}
var acquisitions int
func acquireClient() *Client { acquisitions++; return &Client{} }
func (*Client) Save(x int) {}

// Receiver acquisition is an observable additional operation, not pure forwarding.
func save(x int) { acquireClient().Save(x) }
