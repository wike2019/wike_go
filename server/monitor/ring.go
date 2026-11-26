package monitor

import (
	"sync"
	"time"
)

// ring 保存最近的若干次快照，供概览、告警以及时序库不可用时的短时查询使用
type ring struct {
	mu    sync.RWMutex
	items []Snapshot
	next  int
	full  bool
}

func newRing(size int) *ring {
	return &ring{items: make([]Snapshot, max(size, 1))}
}

func (r *ring) push(s Snapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[r.next] = s
	r.next = (r.next + 1) % len(r.items)
	if r.next == 0 {
		r.full = true
	}
}

func (r *ring) latest() (Snapshot, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.full && r.next == 0 {
		return Snapshot{}, false
	}
	return r.items[(r.next-1+len(r.items))%len(r.items)], true
}

// between 按时间顺序返回 [from, to) 内的快照
func (r *ring) between(from, to time.Time) []Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n, start := r.next, 0
	if r.full {
		n, start = len(r.items), r.next
	}
	var out []Snapshot
	for i := 0; i < n; i++ {
		s := r.items[(start+i)%len(r.items)]
		if !s.Time.Before(from) && s.Time.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

// oldest 返回缓冲中最早一次快照的时间
func (r *ring) oldest() (time.Time, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.full && r.next == 0 {
		return time.Time{}, false
	}
	if r.full {
		return r.items[r.next].Time, true
	}
	return r.items[0].Time, true
}
