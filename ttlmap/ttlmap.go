package ttlmap

import (
	"container/heap"
	"sync"
	"time"
)

type item struct {
	value    any
	expireAt time.Time
}

// Map 带 TTL 和精细 GC 调度
type Map struct {
	sync.Map
	mu    sync.Mutex // 串行化写入、过期删除和堆顶计时器的调整
	heap  heapList
	timer *time.Timer
}

// 设置键值和 TTL
func (m *Map) Set(key string, value any, ttl time.Duration) {
	if ttl <= 0 {
		ttl = time.Hour * 24
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	expireAt := time.Now().Add(ttl)
	m.Store(key, item{value, expireAt})
	earliest := m.heap.Len() == 0 || expireAt.Before(m.heap[0].expireAt)
	heap.Push(&m.heap, ttlEntry{key, expireAt})
	if earliest {
		m.scheduleLocked()
	}
}

func (m *Map) Get(key string) (any, bool) {
	v, ok := m.Load(key)
	if !ok {
		return nil, false
	}
	it := v.(item)
	if !time.Now().Before(it.expireAt) {
		// 读到过期值后，另一个 Set 可能已经刷新了这个键。
		m.mu.Lock()
		defer m.mu.Unlock()
		v, ok = m.Load(key)
		if !ok {
			return nil, false
		}
		it = v.(item)
		if !time.Now().Before(it.expireAt) {
			m.Delete(key)
			return nil, false
		}
	}
	return it.value, true
}

// 构造器
func New() *Map {
	return &Map{}
}
