package main

import (
	"encoding/binary"
	"strings"
)

// smbios reads the serial number, the kind of case and its height in a rack from
// the table that the maker wrote in the computer. Windows gives this table to
// everybody, Linux only to root.
func smbios(raw []byte) (serial string, chassis, height int) {
	if len(raw) < 8 {
		return "", 0, 0
	}
	t := raw[8:] // Windows puts 8 bytes in front: version and length
	if n := int(binary.LittleEndian.Uint32(raw[4:8])); n < len(t) {
		t = t[:n]
	}
	return smbiosTable(t)
}

func smbiosTable(t []byte) (serial string, chassis, height int) {
	for len(t) >= 4 {
		kind, size := t[0], int(t[1])
		if size < 4 || size > len(t) {
			return serial, chassis, height
		}
		body, rest := t[:size], t[size:]
		words := []string{}
		for len(rest) > 0 && rest[0] != 0 {
			i := strings.IndexByte(string(rest), 0)
			if i < 0 {
				return serial, chassis, height
			}
			words, rest = append(words, string(rest[:i])), rest[i+1:]
		}
		// the strings end with an empty one; without any, there are two zeros
		skip := 1
		if len(words) == 0 {
			skip = 2
		}
		switch {
		case kind == 1 && size > 7:
			if n := int(body[7]); n > 0 && n <= len(words) {
				serial = strings.TrimSpace(words[n-1])
			}
		case kind == 3 && size > 5:
			chassis = int(body[5] & 0x7f)                      // the top bit says whether it has a lock
			if size > 17 && (chassis == 17 || chassis == 23) { // other cases don't go in a rack
				height = int(body[17])
			}
		case kind == 127:
			return serial, chassis, height
		}
		if skip > len(rest) {
			return serial, chassis, height
		}
		t = rest[skip:]
	}
	return serial, chassis, height
}
