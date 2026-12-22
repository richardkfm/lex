package rex

import "bytes"

// modes follows the terminal modes of a session's program that the
// commands addressing a pane need, from what the program prints: whether
// it shows the alternate screen (DEC modes 47, 1047, 1049), and whether
// it asked for bracketed paste (2004) or for application cursor keys (1).
// A sequence split across two reads is kept until the rest arrives.
type modes struct {
	alt, paste, appCursor bool
	tail                  []byte
}

// maxTail is the most of an unfinished sequence modes keeps.
const maxTail = 32

func (m *modes) feed(p []byte) {
	data := p
	if len(m.tail) > 0 {
		data = append(m.tail, p...)
		m.tail = nil
	}
	for i := 0; ; {
		j := bytes.IndexByte(data[i:], 0x1b)
		if j < 0 {
			return
		}
		i += j
		rest := data[i:]
		if len(rest) < 3 {
			if len(rest) == 1 || rest[1] == '[' {
				m.keep(rest)
			} else if rest[1] == 0x1b {
				m.keep(rest[1:])
			} else if rest[1] == 'c' {
				m.reset()
			}
			return
		}
		switch {
		case rest[1] == 'c': // RIS, a full reset
			m.reset()
			i += 2
			continue
		case rest[1] != '[' || rest[2] != '?':
			i++
			continue
		}
		k := 3
		for k < len(rest) && (rest[k] >= '0' && rest[k] <= '9' || rest[k] == ';') {
			k++
		}
		if k == len(rest) {
			m.keep(rest)
			return
		}
		if on := rest[k] == 'h'; on || rest[k] == 'l' {
			for _, param := range bytes.Split(rest[3:k], []byte{';'}) {
				switch string(param) {
				case "47", "1047", "1049":
					m.alt = on
				case "1":
					m.appCursor = on
				case "2004":
					m.paste = on
				}
			}
		}
		i += k + 1
	}
}

func (m *modes) keep(rest []byte) {
	if len(rest) <= maxTail {
		m.tail = append([]byte(nil), rest...)
	}
}

func (m *modes) reset() { m.alt, m.paste, m.appCursor = false, false, false }
