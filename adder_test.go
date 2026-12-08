package adder_test

import (
	"context"
	"sync"
	"testing"

	"github.com/fangwentong/go-adder"
)

func TestAddConcurrent(t *testing.T) {
	counter := &adder.LongAdder{}

	nInc := 100_000
	if testing.Short() {
		nInc = 20_000
	}
	nRoutine := 16

	var wg sync.WaitGroup
	for i := 0; i < nRoutine; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var probe int32
			ctx := adder.ContextWithProbe(context.Background(), &probe)
			for j := 0; j < nInc; j++ {
				counter.Increment(ctx)
			}
		}()
	}
	wg.Wait()

	want := int64(nInc) * int64(nRoutine)
	if got := counter.Sum(); got != want {
		t.Fatalf("Sum() = %d, want %d", got, want)
	}
}

func TestResetAndSumThenRest(t *testing.T) {
	counter := &adder.LongAdder{}
	var probe int32
	ctx := adder.ContextWithProbe(context.Background(), &probe)

	counter.Add(ctx, 10)
	counter.Decrement(ctx)
	if got := counter.Sum(); got != 9 {
		t.Fatalf("Sum() = %d, want 9", got)
	}

	if got := counter.SumThenRest(); got != 9 {
		t.Fatalf("SumThenRest() = %d, want 9", got)
	}
	if got := counter.Sum(); got != 0 {
		t.Fatalf("Sum() after SumThenRest() = %d, want 0", got)
	}

	counter.Add(ctx, 42)
	counter.Reset()
	if got := counter.Sum(); got != 0 {
		t.Fatalf("Sum() after Reset() = %d, want 0", got)
	}
}

func TestSharedContextConcurrentRaceFree(t *testing.T) {
	counter := &adder.LongAdder{}
	var sharedProbe int32
	sharedCtx := adder.ContextWithProbe(context.Background(), &sharedProbe)

	const goroutines = 8
	const perG = 5000
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perG; j++ {
				counter.Increment(sharedCtx)
			}
		}()
	}
	wg.Wait()

	const want = int64(goroutines * perG)
	if got := counter.Sum(); got != want {
		t.Fatalf("Sum() with shared ctx = %d, want %d", got, want)
	}
}

func TestContextVariantsConcurrent(t *testing.T) {
	type customKey struct{}

	cases := []struct {
		name    string
		makeCtx func() context.Context
	}{
		{
			name:    "empty_ctx",
			makeCtx: func() context.Context { return context.Background() },
		},
		{
			name:    "nil_ctx",
			makeCtx: func() context.Context { return nil },
		},
		{
			name: "wrapped_probe_ctx",
			makeCtx: func() context.Context {
				var probe int32
				base := adder.ContextWithProbe(context.Background(), &probe)
				return context.WithValue(base, customKey{}, "v")
			},
		},
		{
			name: "nil_probe_ptr",
			makeCtx: func() context.Context {
				return adder.ContextWithProbe(context.Background(), nil)
			},
		},
		{
			name: "nil_parent_ctx",
			makeCtx: func() context.Context {
				var probe int32
				return adder.ContextWithProbe(nil, &probe) //nolint:staticcheck // verify nil-parent defensive handling
			},
		},
	}

	const goroutines = 8
	const perG = 10_000

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			counter := &adder.LongAdder{}
			var wg sync.WaitGroup
			for i := 0; i < goroutines; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					ctx := tc.makeCtx()
					for j := 0; j < perG; j++ {
						counter.Increment(ctx)
					}
				}()
			}
			wg.Wait()

			const want = int64(goroutines * perG)
			if got := counter.Sum(); got != want {
				t.Fatalf("Sum() = %d, want %d", got, want)
			}
		})
	}
}

func TestSumThenRestConservesCountUnderConcurrency(t *testing.T) {
	counter := &adder.LongAdder{}
	const writers = 8
	const perWriter = 20_000

	done := make(chan struct{})
	var drained int64
	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		for {
			select {
			case <-done:
				drained += counter.SumThenRest()
				return
			default:
				drained += counter.SumThenRest()
			}
		}
	}()

	var writerWG sync.WaitGroup
	for i := 0; i < writers; i++ {
		writerWG.Add(1)
		go func() {
			defer writerWG.Done()
			var probe int32
			ctx := adder.ContextWithProbe(context.Background(), &probe)
			for j := 0; j < perWriter; j++ {
				counter.Increment(ctx)
			}
		}()
	}
	writerWG.Wait()
	close(done)
	readerWG.Wait()

	const want = int64(writers * perWriter)
	if drained != want {
		t.Fatalf("total drained via SumThenRest() = %d, want %d", drained, want)
	}
	if rem := counter.Sum(); rem != 0 {
		t.Fatalf("remaining Sum() = %d, want 0", rem)
	}
}
