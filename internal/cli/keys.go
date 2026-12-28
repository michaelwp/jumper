package cli

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"jumper/internal/term"
)

type keyKind int

const (
	keyText keyKind = iota // text holds what was typed or pasted
	keyEnter
	keyBackspace
	keyDelete
	keyLeft
	keyRight
	keyUp
	keyDown
	keyHome
	keyEnd
	keyWordBack   // delete the word before the cursor
	keyClearStart // delete to the start
	keyClearEnd   // delete to the end
	keyRedraw
	keyInterrupt
	keyEOF
)

type key struct {
	kind keyKind
	text string
}

var controlKeys = map[byte]keyKind{
	'\r': keyEnter, '\n': keyEnter, 0x7f: keyBackspace, 0x08: keyBackspace,
	0x01: keyHome, 0x02: keyLeft, 0x03: keyInterrupt, 0x04: keyEOF, 0x05: keyEnd, 0x06: keyRight,
	0x0b: keyClearEnd, 0x0c: keyRedraw, 0x0e: keyDown, 0x10: keyUp, 0x15: keyClearStart, 0x17: keyWordBack,
}

var escapeKeys = map[string]keyKind{
	"[A": keyUp, "[B": keyDown, "[C": keyRight, "[D": keyLeft, "[H": keyHome, "[F": keyEnd,
	"OA": keyUp, "OB": keyDown, "OC": keyRight, "OD": keyLeft, "OH": keyHome, "OF": keyEnd,
	"[1~": keyHome, "[4~": keyEnd, "[7~": keyHome, "[8~": keyEnd, "[3~": keyDelete,
}

const (
	pasteStart = "[200~"
	pasteEnd   = "\x1b[201~"
)

// keyReader turns the bytes a terminal sends into keys. A sequence can arrive
// in pieces, so it keeps what is not complete yet.
type keyReader struct {
	buf     []byte
	pasting bool
}

func (k *keyReader) feed(b []byte) []key {
	k.buf = append(k.buf, b...)
	var keys []key
	for len(k.buf) > 0 {
		n, key, ok := k.next()
		if n == 0 {
			break
		}
		k.buf = k.buf[n:]
		if ok {
			keys = append(keys, key)
		}
	}
	return keys
}

// next decodes one key and returns its length, or 0 to wait for more bytes.
func (k *keyReader) next() (n int, _ key, ok bool) {
	b := k.buf
	if k.pasting {
		end := bytes.Index(b, []byte(pasteEnd))
		if end < 0 {
			return 0, key{}, false
		}
		k.pasting = false
		text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.ToValidUTF8(string(b[:end]), "\uFFFD"))
		return end + len(pasteEnd), key{keyText, term.Clean(text)}, true
	}
	if b[0] == 0x1b {
		return k.escape()
	}
	if kind, found := controlKeys[b[0]]; found {
		return 1, key{kind: kind}, true
	}
	if b[0] < 0x20 {
		return 1, key{}, false
	}
	if !utf8.FullRune(b) {
		return 0, key{}, false
	}
	r, size := utf8.DecodeRune(b)
	if r == utf8.RuneError {
		return size, key{}, false
	}
	return size, key{keyText, term.Clean(string(r))}, true
}

func (k *keyReader) escape() (n int, _ key, ok bool) {
	b := k.buf
	if len(b) == 1 {
		return 0, key{}, false
	}
	switch b[1] {
	case '\r', '\n': // Alt-Enter
		return 2, key{keyText, "\n"}, true
	case 'O':
		if len(b) < 3 {
			return 0, key{}, false
		}
		kind, found := escapeKeys[string(b[1:3])]
		return 3, key{kind: kind}, found
	case '[':
		for i := 2; i < len(b); i++ {
			if b[i] < 0x40 || b[i] > 0x7e {
				continue
			}
			seq := string(b[1 : i+1])
			if seq == pasteStart {
				k.pasting = true
				return i + 1, key{}, false
			}
			kind, found := escapeKeys[seq]
			return i + 1, key{kind: kind}, found
		}
		return 0, key{}, false
	}
	return 1, key{}, false // Esc itself does nothing
}
