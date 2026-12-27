package ttlmap

import (
	"container/heap"
	"time"
)

type ttlEntry struct {
	key      string
	expireAt time.Time
}

// 小顶堆实现
type heapList []ttlEntry

func (h heapList) Len() int           { return len(h) }
func (h heapList) Less(i, j int) bool { return h[i].expireAt.Before(h[j].expireAt) }
func (h heapList) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *heapList) Push(x any)        { *h = append(*h, x.(ttlEntry)) }
func (h *heapList) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	old[n-1] = ttlEntry{}
	*h = old[0 : n-1]
	return x
}

// 调用方持有 mu。只为当前堆顶计时，插入更早的期限时重新调度。
func (m *Map) scheduleLocked() {
	delay := time.Until(m.heap[0].expireAt)
	if m.timer == nil {
		m.timer = time.AfterFunc(delay, m.expire)
	} else {
		m.timer.Reset(delay)
	}
}

func (m *Map) expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 计时器触发后，堆顶可能已经变化。每次都重新检查当前期限。
	for m.heap.Len() > 0 {
		entry := m.heap[0]
		if time.Now().Before(entry.expireAt) {
			m.scheduleLocked()
			return
		}
		heap.Pop(&m.heap)
		// 旧的过期记录不能删除后一次 Set 写入的新值。
		v, _ := m.Load(entry.key)
		if it, ok := v.(item); ok && it.expireAt.Equal(entry.expireAt) {
			m.Delete(entry.key)
		}
	}
	m.timer = nil
}
