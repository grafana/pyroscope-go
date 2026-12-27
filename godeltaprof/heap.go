package godeltaprof

import (
	"fmt"
	"io"
	"runtime"
	"slices"
	"sync"

	"github.com/grafana/pyroscope-go/godeltaprof/internal/pprof"
)

// HeapProfiler is a stateful profiler for heap allocations in Go programs.
// It is based on runtime.MemProfile and provides similar functionality to
// pprof.WriteHeapProfile, but with some key differences.
//
// The HeapProfiler tracks the delta of heap allocations since the last
// profile was written, effectively providing a snapshot of the changes
// in heap usage between two points in time. This is in contrast to the
// pprof.WriteHeapProfile function, which accumulates profiling data
// and results in profiles that represent the entire lifetime of the program.
//
// The HeapProfiler is safe for concurrent use, as it serializes access to
// its internal state using a sync.Mutex. This ensures that multiple goroutines
// can call the Profile method without causing any data race issues.
//
// Usage:
//
//	hp := godeltaprof.NewHeapProfiler()
//	...
//	err := hp.Profile(someWriter)
type HeapProfiler struct {
	columns []int
	impl    pprof.DeltaHeapProfiler
	mutex   sync.Mutex
	options pprof.ProfileBuilderOptions
	gz      gz
}

func NewHeapProfiler() *HeapProfiler {
	return &HeapProfiler{
		impl: pprof.DeltaHeapProfiler{},
		options: pprof.ProfileBuilderOptions{
			GenericsFrames: true,
			LazyMapping:    true,
		}}
}

// NewHeapProfilerWithSampleTypes selects heap columns in pprof order.
// With no names it includes all four columns, like NewHeapProfiler.
func NewHeapProfilerWithSampleTypes(names ...string) (*HeapProfiler, error) {
	d := NewHeapProfiler()
	types := pprof.HeapProfileConfig(0).SampleType
	for _, name := range names {
		if !slices.ContainsFunc(types, func(t pprof.ValueType) bool { return t.Typ == name }) {
			return nil, fmt.Errorf("unknown heap sample type %q", name)
		}
	}
	for i, t := range types {
		if slices.Contains(names, t.Typ) {
			d.columns = append(d.columns, i)
		}
	}
	if len(d.columns) == len(types) {
		d.columns = nil
	}
	return d, nil
}

func NewHeapProfilerWithOptions(options ProfileOptions) *HeapProfiler {
	return &HeapProfiler{
		impl: pprof.DeltaHeapProfiler{},
		options: pprof.ProfileBuilderOptions{
			GenericsFrames: options.GenericsFrames,
			LazyMapping:    options.LazyMappings,
		},
	}
}

func (d *HeapProfiler) Profile(w io.Writer) error {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	p := pprof.MemProfile(true)
	rate := int64(runtime.MemProfileRate)

	zw := d.gz.get(w)
	config := pprof.HeapProfileConfig(rate)
	if len(d.columns) > 0 {
		for i, col := range d.columns {
			config.SampleType[i] = config.SampleType[col]
		}
		config.SampleType = config.SampleType[:len(d.columns)]
	}
	var b pprof.ProfileBuilder = pprof.NewProfileBuilder(w, zw, &d.options, config)
	if len(d.columns) > 0 {
		b = &heapColumnBuilder{b, d.columns}
	}

	return d.impl.WriteHeapProto(b, p, rate)
}

type heapColumnBuilder struct {
	pprof.ProfileBuilder
	columns []int
}

func (b *heapColumnBuilder) Sample(values []int64, locs []uint64, blockSize int64) {
	// Columns are in ascending order, so the projection can reuse the sample buffer.
	for i, col := range b.columns {
		values[i] = values[col]
	}
	b.ProfileBuilder.Sample(values[:len(b.columns)], locs, blockSize)
}
