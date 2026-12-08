package adder

import (
	"context"
	"sync/atomic"
)

type LongAdder struct {
	striped64
}

func (l *LongAdder) Add(ctx context.Context, x int64) {
	_, cs := l.loadCells()
	if cs == nil {
		b := atomic.LoadInt64(&l.base)
		if l.casBase(b, b+x) {
			return
		}
	}
	var probePtr *int32
	if pc, ok := ctx.(*probeContext); ok {
		probePtr = pc.probe
	} else if ctx != nil && ctx != backgroundCtx {
		probePtr = getProbePtrSlow(ctx)
	}
	if probePtr == nil {
		l.addWithPooledProbe(cs, x)
		return
	}
	index := atomic.LoadInt32(probePtr)
	if cs == nil {
		l.longAccumulate(probePtr, x, nil, true, index)
		return
	}
	c := cs[index&int32(len(cs)-1)]
	v := atomic.LoadInt64(&c.value)
	if !c.cas(v, v+x) {
		l.longAccumulate(probePtr, x, nil, false, index)
	}
}

func (l *LongAdder) addWithPooledProbe(cs []*cell, x int64) {
	probePtr, ok := probePool.Get().(*int32)
	if !ok {
		probePtr = newPooledProbe()
	}
	index := *probePtr
	if cs == nil {
		l.longAccumulate(probePtr, x, nil, true, index)
		probePool.Put(probePtr)
		return
	}
	c := cs[index&int32(len(cs)-1)]
	v := atomic.LoadInt64(&c.value)
	if !c.cas(v, v+x) {
		l.longAccumulate(probePtr, x, nil, false, index)
	}
	probePool.Put(probePtr)
}

// Increment Equivalent to add(1)
func (l *LongAdder) Increment(ctx context.Context) {
	l.Add(ctx, 1)
}

// Decrement Equivalent to add(-1)
func (l *LongAdder) Decrement(ctx context.Context) {
	l.Add(ctx, -1)
}

func (l *LongAdder) Sum() int64 {
	_, cs := l.loadCells()
	sum := atomic.LoadInt64(&l.base)
	for _, c := range cs {
		sum += atomic.LoadInt64(&c.value)
	}
	return sum
}

func (l *LongAdder) Reset() {
	_, cs := l.loadCells()
	atomic.StoreInt64(&l.base, 0)
	for _, c := range cs {
		c.reset(0)
	}
}

func (l *LongAdder) SumThenRest() int64 {
	_, cs := l.loadCells()
	sum := atomic.SwapInt64(&l.base, 0)
	for _, c := range cs {
		sum += c.getAndSet(0)
	}
	return sum
}
