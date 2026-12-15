package redundantrequestvalidation

func HandleTestFile(request *Request) {
	request.Validate()
	Validate(request)
}
