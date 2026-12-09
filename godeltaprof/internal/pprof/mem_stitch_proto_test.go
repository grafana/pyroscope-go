package pprof

import (
	"errors"
	"slices"
	"testing"
)

func testProfile(build func(pb *protobuf)) []byte {
	var pb protobuf
	build(&pb)

	return pb.data
}

func testLocation(pb *protobuf, id, address uint64) {
	start := pb.startMessage()
	pb.uint64Opt(tagLocation_ID, id)
	pb.uint64Opt(tagLocation_MappingID, 1)
	pb.uint64Opt(tagLocation_Address, address)
	pb.endMessage(tagProfile_Location, start)
}

func testSample(pb *protobuf, locs ...uint64) {
	start := pb.startMessage()
	pb.uint64s(tagSample_Location, locs)
	pb.int64s(tagSample_Value, []int64{1, 2, 3, 4})
	pb.endMessage(tagProfile_Sample, start)
}

func TestParseStdHeapStacks(t *testing.T) {
	data := testProfile(func(pb *protobuf) {
		pb.int64Opt(tagProfile_Period, 512*1024)
		pb.strings(tagProfile_StringTable, []string{"", "alloc_objects"})
		testLocation(pb, 1, 0x1000)
		testLocation(pb, 2, 0x2000)
		// more than two locations are packed
		testSample(pb, 1, 2, 3, 3)
		testLocation(pb, 3, 0x3000)
		testSample(pb, 2)
		testSample(pb)
		testSample(pb, 3, 1)
	})
	p, err := parseStdHeapStacks(data)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]uint64{{0x1000, 0x2000, 0x3000, 0x3000}, {0x2000}, {}, {0x3000, 0x1000}}
	if p.numSamples() != len(want) {
		t.Fatalf("got %d samples, want %d", p.numSamples(), len(want))
	}
	for i := range want {
		got, err := p.sampleLocations(i)
		if err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		if !slices.Equal(got, want[i]) {
			t.Errorf("sample %d: got %#x, want %#x", i, got, want[i])
		}
	}
}

func TestParseStdHeapStacksMalformed(t *testing.T) {
	valid := testProfile(func(pb *protobuf) {
		testLocation(pb, 1, 0x1000)
		testSample(pb, 1, 1, 1)
	})
	for name, data := range map[string][]byte{
		"truncated message":   valid[:len(valid)-1],
		"truncated varint":    {0x08, 0x80},
		"overlong varint":     {0x08, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01},
		"unknown wire type":   {0x0b},
		"length out of range": {0x12, 0x7f, 0x00},
		"location without id": testProfile(func(pb *protobuf) { testLocation(pb, 0, 0x1000) }),
		"huge location id":    testProfile(func(pb *protobuf) { testLocation(pb, 1<<40, 0x1000) }),
		"truncated location":  {0x22, 0x02, 0x08, 0x80},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseStdHeapStacks(data); !errors.Is(err, errMalformedProfile) {
				t.Errorf("got error %v, want %v", err, errMalformedProfile)
			}
		})
	}

	for name, data := range map[string][]byte{
		"unknown location": testProfile(func(pb *protobuf) { testSample(pb, 7) }),
		"location without address": testProfile(func(pb *protobuf) {
			testLocation(pb, 1, 0)
			testSample(pb, 1)
		}),
		"truncated packed locations": {0x12, 0x03, 0x0a, 0x01, 0x80},
		"fixed64 location":           {0x12, 0x09, 0x09, 1, 0, 0, 0, 0, 0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := parseStdHeapStacks(data)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.sampleLocations(0); !errors.Is(err, errMalformedProfile) {
				t.Errorf("got error %v, want %v", err, errMalformedProfile)
			}
		})
	}
}

// TestReadStdHeapStacks verifies that the runtime/pprof heap profile has one
// sample per record of runtime.MemProfile, which is what stitching relies on.
func TestReadStdHeapStacks(t *testing.T) {
	runStitchWorkload(t)
	before := len(runtimeMemProfile())
	p, err := readStdHeapStacks()
	if err != nil {
		t.Fatal(err)
	}
	after := len(runtimeMemProfile())
	if p.numSamples() < before || p.numSamples() > after {
		t.Fatalf("got %d samples, want between %d and %d", p.numSamples(), before, after)
	}
	for i := range p.numSamples() {
		locs, err := p.sampleLocations(i)
		if err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		if len(locs) == 0 {
			t.Fatalf("sample %d has no locations", i)
		}
	}
}
