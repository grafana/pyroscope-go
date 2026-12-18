package pprof

type mutexPrevValue struct {
	count    int64
	inanosec int64
}

type mutexAccValue struct {
	count  int64
	cycles int64
}

type DeltaMutexProfiler struct {
	m profMap[mutexPrevValue, mutexAccValue]
}

// PrintCountCycleProfile outputs block profile records (for block or mutex profiles)
// as the pprof-proto format output. Translations from cycle count to time duration
// are done because The proto expects count and time (nanoseconds) instead of count
// and the number of cycles for block, contention profiles.
func (d *DeltaMutexProfiler) PrintCountCycleProfile(b ProfileBuilder, records []BlockProfileRecord) error {
	cpuGHz := float64(runtime_cyclesPerSecond()) / 1e9

	values := []int64{0, 0}
	var locs []uint64
	// deduplicate: accumulate count and cycles in group.acc for equal stacks
	d.m.start(len(records))
	for i := range records {
		r := &records[i]
		group := d.m.group(blockRecordStack(r), 0, i)
		group.acc.count += r.Count
		group.acc.cycles += r.Cycles
	}

	// do the delta using the accumulated values and previous values
	for i := range d.m.groups {
		group := &d.m.groups[i]
		accCount := group.acc.count
		accCycles := group.acc.cycles
		if accCount == 0 && accCycles == 0 {
			continue
		}
		inanosec := int64(float64(accCycles) / cpuGHz)

		// do the delta
		prev := d.m.swapPrev(group, mutexPrevValue{count: accCount, inanosec: inanosec})
		values[0] = accCount - prev.count
		values[1] = inanosec - prev.inanosec

		if values[0] < 0 || values[1] < 0 {
			continue
		}
		if values[0] == 0 && values[1] == 0 {
			continue
		}

		// For count profiles, all stack addresses are
		// return PCs, which is what appendLocsForStack expects.
		locs = b.LocsForStack(blockRecordStack(&records[group.record]))
		b.Sample(values, locs, 0)
	}
	d.m.finish()
	b.Build()

	return nil
}

func MutexProfileConfig() ProfileConfig {
	return ProfileConfig{
		PeriodType: ValueType{"contentions", "count"},
		Period:     1,
		SampleType: []ValueType{
			{"contentions", "count"},
			{"delay", "nanoseconds"},
		},
	}
}
