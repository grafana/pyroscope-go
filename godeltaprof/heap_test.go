package godeltaprof

import (
	"bytes"
	"slices"
	"testing"

	"github.com/grafana/pyroscope-go/godeltaprof/internal/pprof"
)

func BenchmarkHeap(b *testing.B) {
	p := NewHeapProfiler()
	buf := bytes.NewBuffer(nil)
	for range b.N {
		err := p.Profile(buf)
		if err != nil {
			b.Fatal(err)
		}
	}
}

type recordedHeapSample struct {
	pprof.ProfileBuilder
	values []int64
}

func (r *recordedHeapSample) Sample(values []int64, _ []uint64, _ int64) { r.values = values }

func TestHeapColumns(t *testing.T) {
	d, err := NewHeapProfilerWithSampleTypes("inuse_space", "alloc_space", "alloc_space")
	if err != nil {
		t.Fatal(err)
	}
	r := new(recordedHeapSample)
	b := heapColumnBuilder{r, d.columns}
	b.Sample([]int64{11, 110, 7, 70}, nil, 0)
	if !slices.Equal(r.values, []int64{110, 70}) {
		t.Fatalf("got %v", r.values)
	}
	if _, err := NewHeapProfilerWithSampleTypes("unknown"); err == nil {
		t.Fatal("accepted unknown sample type")
	}
}
