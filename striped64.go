package adder

import (
	"context"
	"runtime"
	"sync/atomic"
	"unsafe"
)

// cacheLinePadSize is 128 bytes to avoid false sharing on both 64-byte x86
// cache lines (including spatial prefetcher pairs) and 128-byte ARM64 lines.
const cacheLinePadSize = 128

type striped64 struct {
	cells     unsafe.Pointer // *[]*cell
	base      int64          // volatile
	cellsBusy int32          // volatile
}

func (s *striped64) loadCells() (unsafe.Pointer, []*cell) {
	p := atomic.LoadPointer(&s.cells)
	if p == nil {
		return nil, nil
	}
	return p, *(*[]*cell)(p)
}

func (s *striped64) storeCells(cs []*cell) {
	atomic.StorePointer(&s.cells, unsafe.Pointer(&cs))
}

func (s *striped64) casBase(cmp, val int64) bool {
	return atomic.CompareAndSwapInt64(&s.base, cmp, val)
}

func (s *striped64) casCellsBusy() bool {
	return atomic.CompareAndSwapInt32(&s.cellsBusy, 0, 1)
}

func (s *striped64) growCells(p unsafe.Pointer, cs []*cell) {
	if atomic.LoadPointer(&s.cells) == p {
		n := len(cs)
		rs := make([]*cell, n<<1)
		copy(rs, cs)
		batch := make([]cell, n)
		for i := 0; i < n; i++ {
			rs[n+i] = &batch[i]
		}
		s.storeCells(rs)
	}
	atomic.StoreInt32(&s.cellsBusy, 0)
}

func (s *striped64) longAccumulate(probePtr *int32, x int64, fn func(int64, int64) int64, wasUncontended bool, index int32) {
	if index == 0 {
		index = initProbe(probePtr)
		wasUncontended = true
	}
	collide := false
	for {
		p, cs := s.loadCells()
		n := len(cs)
		if n > 0 {
			c := cs[(n-1)&int(index)]
			if !wasUncontended { // CAS already known to fail
				wasUncontended = true // Continue after rehash
				if probePtr == nil && n < runtime.GOMAXPROCS(0)<<1 && atomic.LoadInt32(&s.cellsBusy) == 0 && s.casCellsBusy() {
					s.growCells(p, cs)
					collide = false
					continue
				}
				index = advanceProbe(probePtr, index)
				continue
			}
			v := atomic.LoadInt64(&c.value)
			var newVal int64
			if fn == nil {
				newVal = v + x
			} else {
				newVal = fn(v, x)
			}
			if c.cas(v, newVal) {
				break
			} else if n >= runtime.GOMAXPROCS(0)<<1 || atomic.LoadPointer(&s.cells) != p {
				collide = false // At max size or stale
			} else if !collide {
				collide = true
			} else if atomic.LoadInt32(&s.cellsBusy) == 0 && s.casCellsBusy() {
				s.growCells(p, cs)
				collide = false
				continue
			}
			index = advanceProbe(probePtr, index)
		} else if atomic.LoadInt32(&s.cellsBusy) == 0 && atomic.LoadPointer(&s.cells) == p && s.casCellsBusy() {
			if atomic.LoadPointer(&s.cells) == p {
				batch := make([]cell, 2)
				batch[index&1].value = x
				rs := []*cell{&batch[0], &batch[1]}
				s.storeCells(rs)
				atomic.StoreInt32(&s.cellsBusy, 0)
				break
			}
			atomic.StoreInt32(&s.cellsBusy, 0)
		} else {
			v := atomic.LoadInt64(&s.base)
			var newVal int64
			if fn == nil {
				newVal = v + x
			} else {
				newVal = fn(v, x)
			}
			if s.casBase(v, newVal) {
				break
			}
		}
	}
}

var (
	probeKey       = &probeKeyType{}
	probeGenerator uint32
)

type probeKeyType struct{}

type probeContext struct {
	context.Context
	probe *int32
}

func (p *probeContext) Value(key interface{}) interface{} {
	if key == probeKey {
		return p.probe
	}
	return p.Context.Value(key)
}

func ContextWithProbe(ctx context.Context, val *int32) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return &probeContext{
		Context: ctx,
		probe:   val,
	}
}

func getProbePtr(ctx context.Context) *int32 {
	if pc, ok := ctx.(*probeContext); ok {
		return pc.probe
	}
	return getProbePtrSlow(ctx)
}

//go:noinline
func getProbePtrSlow(ctx context.Context) *int32 {
	if ctx == nil {
		return nil
	}
	val, _ := ctx.Value(probeKey).(*int32)
	return val
}

func nextProbe() int32 {
	p := atomic.AddUint32(&probeGenerator, 0x9e3779b9)
	p ^= p >> 16
	p *= 0x85ebca6b
	p ^= p >> 13
	if p == 0 {
		return 1
	}
	return int32(p)
}

// stackProbe derives a cheap, lock-free per-goroutine hash from the current
// goroutine's stack address when no probe was bound to ctx.
// Shifting by 11 targets Go's 2KB minimum stack granularity, and XOR-folding
// with >>1 and >>3 spreads 2KB, 4KB, 8KB, and 16KB stack strides across stripes.
func stackProbe() int32 {
	var anchor uintptr
	addr := uint64(uintptr(unsafe.Pointer(&anchor)))
	u := uint32(addr>>11) ^ uint32(addr>>27)
	h := u ^ (u >> 1) ^ (u >> 3)
	if h == 0 {
		return 1
	}
	return int32(h)
}

func initProbe(val *int32) int32 {
	probe := nextProbe()
	if val != nil {
		atomic.StoreInt32(val, probe)
	}
	return probe
}

func advanceProbe(val *int32, probe int32) int32 {
	probe ^= probe << 13 // xorshift
	probe ^= int32(uint32(probe) >> 17)
	probe ^= probe << 5

	if val != nil {
		atomic.StoreInt32(val, probe)
	}
	return probe
}

type cell struct {
	value int64
	_     [cacheLinePadSize - 8]byte // padding for cpu cache-line align
}

func (c *cell) cas(cmp, val int64) bool {
	return atomic.CompareAndSwapInt64(&c.value, cmp, val)
}

func (c *cell) reset(identity int64) {
	atomic.StoreInt64(&c.value, identity)
}

func (c *cell) getAndSet(val int64) int64 {
	return atomic.SwapInt64(&c.value, val)
}
