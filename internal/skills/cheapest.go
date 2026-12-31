package skills

import "container/heap"

// cheapest gives back the entry with the lowest price first, and of equal ones the first that has come, so the same
// question has always the same answer.
type cheapest[T any] struct {
	entries priced[T]
	count   int
}

type pricedEntry[T any] struct {
	price float64
	order int
	what  T
}

type priced[T any] []pricedEntry[T]

func (p priced[T]) Len() int { return len(p) }
func (p priced[T]) Less(i, k int) bool {
	return p[i].price < p[k].price || p[i].price == p[k].price && p[i].order < p[k].order
}
func (p priced[T]) Swap(i, k int) { p[i], p[k] = p[k], p[i] }
func (p *priced[T]) Push(e any)   { *p = append(*p, e.(pricedEntry[T])) }
func (p *priced[T]) Pop() any {
	last := (*p)[len(*p)-1]
	*p = (*p)[:len(*p)-1]
	return last
}

func (c *cheapest[T]) push(price float64, what T) {
	c.count++
	heap.Push(&c.entries, pricedEntry[T]{price, c.count, what})
}

// pop is not ok when there is nothing left.
func (c *cheapest[T]) pop() (price float64, what T, ok bool) {
	if len(c.entries) == 0 {
		return 0, what, false
	}
	e := heap.Pop(&c.entries).(pricedEntry[T])
	return e.price, e.what, true
}
