package repeatedread

import (
	"actions"
	"context"
	"sync"
)

type Repository struct{}

func (*Repository) List(context.Context, int) ([]int, error)  { return nil, nil }
func (*Repository) Project(context.Context, int, int, string) {}
func (*Repository) Save(int)                                  {}

type Directory struct{}

func (*Directory) Contact(context.Context, int) (bool, error) { return true, nil }

type Handler struct {
	repo  *Repository
	other *Directory
}

type Order struct{ ID int }

func (h *Handler) process(ctx context.Context, obj *Order, mode int, remove bool) {
	rows, err := h.repo.List(ctx, obj.ID)
	if err != nil {
		return
	}
	for _, row := range rows {
		if row < 0 {
			return
		}
	}
	switch mode {
	case 1:
		if remove {
			h.drop(ctx, obj) // want "."
		} else {
			h.pick(ctx, obj) // want "."
		}
	}
}

func (h *Handler) drop(ctx context.Context, obj *Order) {
	res, err := h.other.Contact(ctx, obj.ID)
	if err != nil {
		return
	}
	_ = res
	h.repo.List(ctx, obj.ID)
}

func (h *Handler) pick(c context.Context, order *Order) {
	res, err := h.other.Contact(c, order.ID)
	if err != nil {
		return
	}
	_ = res
	h.repo.List(c, order.ID)
}

type Outer struct {
	*Handler
	repo *Repository
}

func (o *Outer) promotedHelper(ctx context.Context, obj, other *Order) {
	o.repo.List(ctx, obj.ID)
	o.pick(ctx, obj)
	o.Handler.repo.List(ctx, other.ID)
	o.pick(ctx, other) // want "."
}

func (h *Handler) rebind(ctx context.Context, obj, next *Order) {
	obj = next
	h.repo.List(ctx, obj.ID)
}

func (h *Handler) changeID(obj *Order) { obj.ID++ }

func (h *Handler) copiedParameter(ctx context.Context, obj, next *Order) {
	h.repo.List(ctx, obj.ID)
	h.rebind(ctx, obj, next)
	h.repo.List(ctx, obj.ID) // want "."
	h.changeID(obj)
	h.repo.List(ctx, obj.ID)
}

type Request struct{ order *Order }

func (h *Handler) modifyCopy(ctx context.Context, obj Order) {
	obj.ID++
	h.repo.List(ctx, obj.ID)
}

func (h *Handler) replaceCopy(obj Order) {
	obj = Order{}
	obj.ID++
}

func (h *Handler) modifyThroughPointer(req Request) { req.order.ID++ }

func (h *Handler) copiedFields(ctx context.Context, obj Order, req Request) {
	h.repo.List(ctx, obj.ID)
	h.modifyCopy(ctx, obj)
	h.repo.List(ctx, obj.ID) // want "."
	h.replaceCopy(obj)
	h.repo.List(ctx, obj.ID) // want "."
	h.repo.List(ctx, req.order.ID)
	h.modifyThroughPointer(req)
	h.repo.List(ctx, req.order.ID)
}

func (h *Handler) saveOnReturn(ctx context.Context, id int) {
	defer h.repo.Save(id)
	h.repo.List(ctx, id)
}

func (h *Handler) saveID(id int) int {
	h.repo.Save(id)
	return id
}

func (h *Handler) defaultBeforeBarrier(ctx context.Context, mode, id int) {
	h.repo.List(ctx, id)
	switch mode {
	default:
		h.repo.List(ctx, id)
	case 0:
		h.repo.List(ctx, id) // want "."
	case h.saveID(id):
		return
	}
}

func (h *Handler) deferredBarriers(ctx context.Context, id int) {
	h.repo.List(ctx, id)
	defer h.repo.Save(id)
	h.repo.List(ctx, id)    // want "."
	h.saveOnReturn(ctx, id) // want "."
	h.repo.List(ctx, id)
	defer h.repo.Save(h.saveID(id))
	h.repo.List(ctx, id)
}

func direct(repo, backup *Repository, ctx, other context.Context, tenant, id int) {
	repo.Project(ctx, tenant, id, "total")
	backup.Project(ctx, tenant, id, "total")
	repo.Project(other, tenant, id, "total")
	repo.Project(ctx, id, id, "total")
	repo.Project(ctx, tenant, tenant, "total")
	repo.Project(ctx, tenant, id, "items")
	repo.Project(ctx, tenant, id, "total") // want "."
}

func alternatives(repo *Repository, ctx context.Context, obj *Order, active bool) {
	if active {
		repo.List(ctx, obj.ID)
	} else {
		repo.List(ctx, obj.ID)
	}
}

func retry(repo *Repository, ctx context.Context, obj *Order) {
	_, err := repo.List(ctx, obj.ID)
	if err != nil {
		repo.List(ctx, obj.ID)
	}
}

func repeatedThenRetried(repo *Repository, ctx context.Context, id int) {
	repo.List(ctx, id)
	_, err := repo.List(ctx, id) // want "."
	if err != nil {
		repo.List(ctx, id)
	}
}

func reversedRetry(repo *Repository, ctx context.Context, id int) {
	_, err := repo.List(ctx, id)
	if nil != err {
		repo.List(ctx, id)
	}
}

func retryAfterSuccessReturn(repo *Repository, ctx context.Context, id int) {
	_, err := repo.List(ctx, id)
	if err == nil {
		return
	}
	repo.List(ctx, id)
}

func unrelatedError(repo *Repository, ctx context.Context, id int, v *struct {
	data           []int
	err, unrelated error
}) {
	v.data, v.err = repo.List(ctx, id)
	if v.unrelated != nil {
		repo.List(ctx, id) // want "."
	}
}

func replacedError(repo *Repository, ctx context.Context, id int, otherOperation func() error) {
	_, err := repo.List(ctx, id)
	err = otherOperation()
	if err != nil {
		repo.List(ctx, id) // want "."
	}
}

type Base struct{ ID int }

func replacedBase(repo *Repository, ctx context.Context, obj *struct{ Base }, next Base) {
	repo.List(ctx, obj.ID)
	obj.Base = next
	repo.List(ctx, obj.ID)
}

func changed(repo *Repository, ctx context.Context, obj, next *Order) {
	repo.List(ctx, obj.ID)
	obj.ID = 1
	repo.List(ctx, obj.ID)
	obj.ID++
	repo.List(ctx, obj.ID)
	obj = next
	repo.List(ctx, obj.ID)
	repo.Save(obj.ID)
	repo.List(ctx, obj.ID)
}

func loop(repo *Repository, ctx context.Context, obj *Order, ids []int) {
	repo.List(ctx, obj.ID)
	for _, id := range ids {
		obj.ID = id
	}
	repo.List(ctx, obj.ID)
	for _, id := range ids {
		repo.Save(id)
	}
	repo.List(ctx, obj.ID)
}

func withinIteration(repo *Repository, ctx context.Context, ids []int) {
	for i := 0; i < len(ids); i++ {
		repo.List(ctx, i)
		repo.List(ctx, i) // want "."
	}
	for _, id := range ids {
		repo.List(ctx, id)
		repo.List(ctx, id) // want "."
		repo.List(ctx, 42)
	}
	repo.List(ctx, 42)
}

func scopes(client *actions.Client, id int, mu *sync.Mutex) {
	client.Fetch(id)
	if id := 2; id > 0 {
		client.Fetch(id)
	}
	go func() { client.Fetch(id) }()
	mu.Lock()
	client.Fetch(id)
	mu.Unlock()
	client.Fetch(id)
	actions.Begin(client)
	client.Fetch(id)
	client.Fetch(id) // want "."
}
