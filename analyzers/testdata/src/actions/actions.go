package actions

func Validate(name string) bool { return name != "" }
func External() {}
func Local() {}
func InTransaction(fn func()) { fn() }
func OutsideTransaction(fn func()) { fn() }
func Equal(_ any, left, right any) {}
func OtherEqual(_ any, left, right any) {}
func Build() (int, error) { return 1, nil }
func Pair() (int, bool) { return 1, true }
func BuildError() error { return nil }
func Begin(_ any) {}
func End(_ any) {}

type Client struct{}
func (*Client) Fetch(id int) int { return id }
type OtherClient struct{}
func (*OtherClient) Fetch(id int) int { return id }

func Load[T any](id int) int { return id }
func ValidateTyped[T any](id int) bool { return id > 0 }
