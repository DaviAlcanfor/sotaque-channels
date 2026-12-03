// Package dedup lembra os últimos ids de mensagem vistos, para ignorar reenvios do canal.
//
// ponytail: memória do processo, então vale para uma instância só. Com mais de uma, gravar o id
// no Postgres (ver roadmap do core-api, "Dedup do WhatsApp").
package dedup

import (
	"container/list"
	"sync"
)

const MaxRemembered = 1000

type Deduplicator struct {
	mu    sync.Mutex
	order *list.List
	seen  map[string]*list.Element
}

func New() *Deduplicator {
	return &Deduplicator{order: list.New(), seen: make(map[string]*list.Element)}
}

// FirstTime diz se o id é novo e passa a lembrar dele (esquece o mais antigo acima do limite).
func (d *Deduplicator) FirstTime(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if _, ok := d.seen[id]; ok {
		return false
	}
	d.seen[id] = d.order.PushBack(id)
	if d.order.Len() > MaxRemembered {
		oldest := d.order.Front()
		d.order.Remove(oldest)
		delete(d.seen, oldest.Value.(string))
	}
	return true
}
