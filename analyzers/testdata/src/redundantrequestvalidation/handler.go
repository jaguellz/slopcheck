package redundantrequestvalidation

type Request struct{}

func (*Request) Validate() {}

func Validate(*Request) {}

type Handler struct{}

func (Handler) HandleMethod(request *Request) {
	request.Validate() // want "."

	derived := &Request{}
	derived.Validate()
	func() { request.Validate() }()
}

func HandleFunction(request *Request, replace bool) {
	Validate(request) // want "."

	Validate(&Request{})
	if replace {
		request := &Request{}
		request.Validate()
		Validate(request)
	}
}

func HandleUnconfigured(request *Request) {
	request.Validate()
	Validate(request)
}
