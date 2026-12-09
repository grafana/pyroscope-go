package pprof

import "errors"

// A minimal reader of the pprof protobuf: it extracts the stack of every
// sample as a list of location addresses and ignores everything else.

var errMalformedProfile = errors.New("malformed profile")

const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5

	// maxLocationID bounds the table of location addresses. runtime/pprof
	// numbers locations sequentially from 1.
	maxLocationID = 1 << 26
)

// stdHeapStacks holds the stacks of a pprof profile.
type stdHeapStacks struct {
	// samples are the encoded Sample messages, in profile order.
	samples [][]byte
	// addresses are the Location addresses, indexed by Location id.
	addresses []uint64
	locs      []uint64
}

func (p *stdHeapStacks) numSamples() int { return len(p.samples) }

// sampleLocations returns the addresses of the locations of the i-th sample,
// innermost frame first. The result is only valid until the next call.
func (p *stdHeapStacks) sampleLocations(i int) ([]uint64, error) {
	p.locs = p.locs[:0]
	msg := p.samples[i]
	for len(msg) > 0 {
		f, rest, err := readField(msg)
		if err != nil {
			return nil, err
		}
		msg = rest
		if f.num != tagSample_Location {
			continue
		}
		switch f.wire {
		case wireVarint:
			if err := p.addLocation(f.value); err != nil {
				return nil, err
			}
		case wireBytes:
			// packed
			for packed := f.data; len(packed) > 0; {
				id, rest, err := readVarint(packed)
				if err != nil {
					return nil, err
				}
				packed = rest
				if err := p.addLocation(id); err != nil {
					return nil, err
				}
			}
		default:
			return nil, errMalformedProfile
		}
	}

	return p.locs, nil
}

func (p *stdHeapStacks) addLocation(id uint64) error {
	if id >= uint64(len(p.addresses)) || p.addresses[id] == 0 {
		return errMalformedProfile
	}
	p.locs = append(p.locs, p.addresses[id])

	return nil
}

// parseStdHeapStacks reads the samples and the locations of an uncompressed
// pprof profile.
func parseStdHeapStacks(data []byte) (*stdHeapStacks, error) {
	p := &stdHeapStacks{}
	for len(data) > 0 {
		f, rest, err := readField(data)
		if err != nil {
			return nil, err
		}
		data = rest
		if f.wire != wireBytes {
			continue
		}
		switch f.num {
		case tagProfile_Sample:
			p.samples = append(p.samples, f.data)
		case tagProfile_Location:
			if err := p.readLocation(f.data); err != nil {
				return nil, err
			}
		}
	}

	return p, nil
}

func (p *stdHeapStacks) readLocation(msg []byte) error {
	var id, address uint64
	for len(msg) > 0 {
		f, rest, err := readField(msg)
		if err != nil {
			return err
		}
		msg = rest
		if f.wire != wireVarint {
			continue
		}
		switch f.num {
		case tagLocation_ID:
			id = f.value
		case tagLocation_Address:
			address = f.value
		}
	}
	if id == 0 || id > maxLocationID {
		return errMalformedProfile
	}
	if id >= uint64(len(p.addresses)) {
		p.addresses = append(p.addresses, make([]uint64, id+1-uint64(len(p.addresses)))...)
	}
	p.addresses[id] = address

	return nil
}

// protoField is a decoded protobuf field: value for varints, data for
// length-delimited fields.
type protoField struct {
	num   int
	wire  int
	value uint64
	data  []byte
}

func readField(b []byte) (f protoField, rest []byte, err error) {
	key, b, err := readVarint(b)
	if err != nil {
		return f, nil, err
	}
	if key>>3 > 1<<29-1 {
		return f, nil, errMalformedProfile
	}
	f.num, f.wire = int(key>>3), int(key&7) //nolint:gosec // both are in range, see the check above
	var skip uint64
	switch f.wire {
	case wireVarint:
		f.value, b, err = readVarint(b)

		return f, b, err
	case wireFixed64:
		skip = 8
	case wireFixed32:
		skip = 4
	case wireBytes:
		skip, b, err = readVarint(b)
		if err != nil {
			return f, nil, err
		}
	default:
		return f, nil, errMalformedProfile
	}
	if skip > uint64(len(b)) {
		return f, nil, errMalformedProfile
	}
	f.data = b[:skip]

	return f, b[skip:], nil
}

func readVarint(b []byte) (v uint64, rest []byte, err error) {
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i] < 0x80 {
			return v, b[i+1:], nil
		}
	}

	return 0, nil, errMalformedProfile
}
