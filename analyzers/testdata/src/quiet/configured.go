package quiet

type Store struct{}

func (*Store) Read() {}

func ReadThrough(store *Store) { store.Read() }

func ReadRows(store *Store) {
	ReadThrough(store)
	for range 2 {
		store.Read()
	}
}

type Request struct{}

func (*Request) Validate() {}

func Handle(req *Request) { req.Validate() }
