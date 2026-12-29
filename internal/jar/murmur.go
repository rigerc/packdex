package jar

import "encoding/binary"

const (
	fingerprintSeed = 1
	murmurM         = 0x5bd1e995
)

// murmur2 is an incremental MurmurHash2 (32-bit). The total length must be
// known before the first byte.
type murmur2 struct {
	h    uint32
	tail [4]byte
	n    int // bytes waiting in tail
}

func newMurmur2(seed, length uint32) *murmur2 {
	return &murmur2{h: seed ^ length, tail: [4]byte{}, n: 0}
}

// Write implements io.Writer.
func (m *murmur2) Write(p []byte) (int, error) {
	total := len(p)
	if m.n > 0 {
		c := copy(m.tail[m.n:], p)
		m.n += c
		p = p[c:]
		if m.n < 4 {
			return total, nil
		}
		m.block(binary.LittleEndian.Uint32(m.tail[:]))
		m.n = 0
	}
	for ; len(p) >= 4; p = p[4:] {
		m.block(binary.LittleEndian.Uint32(p))
	}
	m.n = copy(m.tail[:], p)
	return total, nil
}

func (m *murmur2) block(k uint32) {
	k *= murmurM
	k ^= k >> 24
	k *= murmurM
	m.h = m.h*murmurM ^ k
}

func (m *murmur2) sum() uint32 {
	h := m.h
	if m.n > 0 {
		var last [4]byte
		copy(last[:], m.tail[:m.n])
		h = (h ^ binary.LittleEndian.Uint32(last[:])) * murmurM
	}
	h ^= h >> 13
	h *= murmurM
	return h ^ h>>15
}
