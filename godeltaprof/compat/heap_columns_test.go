package compat

import (
	"bytes"
	"testing"

	gprofile "github.com/google/pprof/profile"
	"github.com/stretchr/testify/require"

	"github.com/grafana/pyroscope-go/godeltaprof"
)

func TestHeapProfileSampleTypes(t *testing.T) {
	for _, tt := range []struct {
		name        string
		names, want []string
	}{
		{"default", nil, []string{"alloc_objects", "alloc_space", "inuse_objects", "inuse_space"}},
		{"one", []string{"inuse_objects"}, []string{"inuse_objects"}},
		{"nonadjacent", []string{"inuse_space", "alloc_space", "alloc_space"}, []string{"alloc_space", "inuse_space"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			profiler, err := godeltaprof.NewHeapProfilerWithSampleTypes(tt.names...)
			require.NoError(t, err)
			var buf bytes.Buffer
			require.NoError(t, profiler.Profile(&buf))
			profile, err := gprofile.Parse(&buf)
			require.NoError(t, err)
			require.NoError(t, profile.CheckValid())
			var got []string
			for _, typ := range profile.SampleType {
				got = append(got, typ.Type)
			}
			require.Equal(t, tt.want, got)
		})
	}
}
