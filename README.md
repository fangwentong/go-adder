go-adder
---

This is a port of
the [Java's LongAdder](https://docs.oracle.com/en/java/javase/17/docs/api/java.base/java/util/concurrent/atomic/LongAdder.html)
into the Go programming language.

## Usage

```go
package test

import "github.com/fangwentong/go-adder"
import "context"

var counter = &adder.LongAdder{}

func ExampleFunc(ctx context.Context)  {
    // inject goroutine probe
    var probe int32
    ctx = adder.ContextWithProbe(ctx, &probe)

    counter.Add(ctx, 2)
    counter.Add(ctx, -2)

    // counter +1
    counter.Increment(ctx)
    // counter -1
    counter.Decrement(ctx)

    // get current count
    counter.Sum()

    // reset current count
    counter.Reset()

    // get current count then reset
    counter.SumThenRest()
}
```

> Note:
> - For peak throughput (on par with Java's `LongAdder`), bind a separate `int32` probe per goroutine via `ContextWithProbe`.
> - Passing an empty/`nil` `context.Context` falls back to a lock-free per-P `sync.Pool` probe (`0 allocs/op`, linear multi-core scaling).
> - Sharing a `ctx` across goroutines is race-safe (probe reads/writes are atomic) but reduces striping efficiency.

## Benchmark

Running on macOS with Apple M5 Max (`darwin/arm64`, Go 1.26):

```
$ go test -run=^$ -bench=. -benchmem -cpu=1,2,4,8,16 -benchtime=500ms ./...
goos: darwin
goarch: arm64
pkg: github.com/fangwentong/go-adder
cpu: Apple M5 Max
BenchmarkLongAdder               	146007678	         3.949 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdder-2             	281635156	         2.124 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdder-4             	567505782	         2.849 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdder-8             	1000000000	         0.5383 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdder-16            	1000000000	         0.2734 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdderEmptyCtx       	145773124	         4.020 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdderEmptyCtx-2     	145889576	         4.140 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdderEmptyCtx-4     	100000000	         5.923 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdderEmptyCtx-8     	491743825	         1.251 ns/op	       0 B/op	       0 allocs/op
BenchmarkLongAdderEmptyCtx-16    	945884244	         0.6582 ns/op	       0 B/op	       0 allocs/op
BenchmarkAtomicLong              	368475204	         1.594 ns/op	       0 B/op	       0 allocs/op
BenchmarkAtomicLong-2            	100000000	         5.538 ns/op	       0 B/op	       0 allocs/op
BenchmarkAtomicLong-4            	100000000	         5.845 ns/op	       0 B/op	       0 allocs/op
BenchmarkAtomicLong-8            	95194033	         6.325 ns/op	       0 B/op	       0 allocs/op
BenchmarkAtomicLong-16           	100000000	         5.553 ns/op	       0 B/op	       0 allocs/op
PASS
ok  	github.com/fangwentong/go-adder	13.965s
```

## License

This project is licensed under the MIT License. See the [LICENSE](LICENSE) file for details.

