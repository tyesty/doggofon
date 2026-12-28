package furbo

import "io"

// muxer writes H.264 and AAC as an MPEG transport stream, the simplest container in which
// picture and sound carry a common time.
type muxer struct {
	w        io.Writer
	counters map[uint16]byte
	tables   int64
	buf      []byte
}

const (
	pidPMT, pidVideo, pidAudio = 0x1000, 0x100, 0x101
	packet                     = 188
)

func newMuxer(w io.Writer) *muxer { return &muxer{w: w, counters: map[uint16]byte{}, tables: -1000} }

// frame writes one picture or one piece of sound; ms counts from the start of the stream.
func (m *muxer) frame(video bool, data []byte, ms int64) error {
	m.buf = m.buf[:0]
	if ms-m.tables >= 500 {
		m.tables = ms
		m.section(0, []byte{0x00, 0xB0, 13, 0, 1, 0xC1, 0, 0, 0, 1, 0xE0 | pidPMT>>8, pidPMT & 0xFF})
		m.section(pidPMT, []byte{0x02, 0xB0, 23, 0, 1, 0xC1, 0, 0, 0xE0 | pidVideo>>8, pidVideo & 0xFF, 0xF0, 0,
			0x1B, 0xE0 | pidVideo>>8, pidVideo & 0xFF, 0xF0, 0, // H.264
			0x0F, 0xE0 | pidAudio>>8, pidAudio & 0xFF, 0xF0, 0}) // AAC with ADTS
	}
	ticks := uint64(ms) * 90
	pid, stream, length := uint16(pidVideo), byte(0xE0), 0
	if !video {
		pid, stream, length = pidAudio, 0xC0, len(data)+8
	}
	pes := []byte{0, 0, 1, stream, byte(length >> 8), byte(length), 0x80, 0x80, 5,
		0x21 | byte(ticks>>29)&0x0E, byte(ticks >> 22), byte(ticks>>14) | 1, byte(ticks >> 7), byte(ticks<<1) | 1}
	m.packets(pid, append(pes, data...), video, ticks)
	_, err := m.w.Write(m.buf)
	return err
}

func (m *muxer) section(pid uint16, s []byte) {
	crc := crc32(s)
	s = append(append([]byte{0}, s...), byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	for len(s) < packet-4 {
		s = append(s, 0xFF)
	}
	m.packets(pid, s, false, 0)
}

func (m *muxer) packets(pid uint16, data []byte, clock bool, ticks uint64) {
	for first := true; len(data) > 0; first = false {
		var field []byte // the adaptation field after its length
		if first && clock {
			field = []byte{0x10, byte(ticks >> 25), byte(ticks >> 17), byte(ticks >> 9), byte(ticks >> 1), byte(ticks<<7) | 0x7E, 0}
		}
		room, flags := packet-4, byte(0x10)
		if field != nil {
			room -= 1 + len(field)
		}
		if missing := room - len(data); missing > 0 {
			if field == nil { // its length and flags already fill two bytes
				missing--
				if missing > 0 {
					field = []byte{0}
					missing--
				} else {
					field = []byte{}
				}
			}
			for ; missing > 0; missing-- {
				field = append(field, 0xFF)
			}
		}
		if field != nil {
			flags = 0x30
		}
		start := byte(0)
		if first {
			start = 0x40
		}
		m.buf = append(m.buf, 0x47, start|byte(pid>>8), byte(pid), flags|m.counters[pid])
		m.counters[pid] = (m.counters[pid] + 1) & 15
		if field != nil {
			m.buf = append(append(m.buf, byte(len(field))), field...)
		}
		n := min(len(data), packet-len(m.buf)%packet)
		m.buf = append(m.buf, data[:n]...)
		data = data[n:]
	}
}

// crc32 is the checksum of MPEG tables; the one in the standard library counts the other way round.
func crc32(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, b := range data {
		crc ^= uint32(b) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
