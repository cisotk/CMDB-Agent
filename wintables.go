package main

// The lists that Windows gives are blocks of bytes. They are read here, away from
// the system calls, so that the tests run on every system.

import (
	"bytes"
	"encoding/binary"
	"net"
	"strings"
	"unicode/utf16"
)

// cardSize is the size of MIB_IF_ROW2, the description of one network card.
const cardSize = 1352

func wide(b []byte) string {
	u := []uint16{}
	for ; len(b) > 1; b = b[2:] {
		c := binary.LittleEndian.Uint16(b)
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// windowsPorts reads MIB_IF_TABLE2, and keeps the real cards.
func windowsPorts(b []byte) []Port {
	out := []Port{}
	if len(b) < 8 {
		return out
	}
	n := binary.LittleEndian.Uint32(b)
	for b = b[8:]; n > 0 && len(b) >= cardSize; n, b = n-1, b[cardSize:] {
		const ethernet, wifi = 6, 71
		kind, flags := binary.LittleEndian.Uint32(b[1128:]), b[1152]
		if flags&1 == 0 || flags&2 != 0 || kind != ethernet && kind != wifi { // 1: hardware, 2: only a filter on a card
			continue
		}
		p := Port{Name: wide(b[28:542]), Up: binary.LittleEndian.Uint32(b[1156:]) == 1}
		if binary.LittleEndian.Uint32(b[1056:]) == 6 {
			p.MAC = net.HardwareAddr(b[1092:1098]).String()
		}
		// the speed of Wi-Fi changes all the time
		if mbit := binary.LittleEndian.Uint64(b[1192:]) / 1e6; p.Up && kind == ethernet && mbit <= 10e6 {
			p.Speed = int(mbit) // #nosec G115 -- at most ten million
		}
		out = append(out, p)
	}
	return out
}

// windowsGateway reads the card of the router from MIB_IPFORWARDTABLE (the roads)
// and MIB_IPNETTABLE (the neighbours).
func windowsGateway(roads, neighbours []byte) string {
	rows := func(b []byte, size int, f func([]byte)) {
		if len(b) < 4 {
			return
		}
		n := binary.LittleEndian.Uint32(b)
		for b = b[4:]; n > 0 && len(b) >= size; n, b = n-1, b[size:] {
			f(b[:size])
		}
	}
	none, router, best := make([]byte, 4), []byte(nil), uint32(0)
	rows(roads, 56, func(r []byte) {
		cost := binary.LittleEndian.Uint32(r[36:])
		if bytes.Equal(r[:4], none) && bytes.Equal(r[4:8], none) && !bytes.Equal(r[12:16], none) && (router == nil || cost < best) {
			router, best = r[12:16], cost
		}
	})
	found := ""
	rows(neighbours, 24, func(r []byte) {
		if router != nil && bytes.Equal(r[16:20], router) && binary.LittleEndian.Uint32(r[4:]) == 6 && !bytes.Equal(r[8:14], make([]byte, 6)) {
			found = net.HardwareAddr(r[8:14]).String()
		}
	})
	return found
}

// windowsDrive reads what a disk says: STORAGE_DEVICE_DESCRIPTOR, DISK_GEOMETRY_EX
// and DEVICE_SEEK_PENALTY_DESCRIPTOR. Its serial number is there too; it isn't read.
func windowsDrive(about, geometry, seek []byte) (Drive, bool) {
	if len(about) < 32 || len(geometry) < 32 || about[10] != 0 { // 10: it can be taken out
		return Drive{}, false
	}
	d := Drive{Size: binary.LittleEndian.Uint64(geometry[24:])}
	words := []string{}
	for _, where := range []int{12, 16} { // maker, model
		i := uint64(binary.LittleEndian.Uint32(about[where:]))
		if i == 0 || i >= uint64(len(about)) {
			continue
		}
		w, _, _ := bytes.Cut(about[i:], []byte{0})
		if s := strings.TrimSpace(string(w)); s != "" && s != "ATA" && s != "NVMe" {
			words = append(words, s)
		}
	}
	d.Model = strings.Join(words, " ")
	const usb, nvme = 7, 17
	switch bus := binary.LittleEndian.Uint32(about[28:]); {
	case bus == usb:
		return Drive{}, false
	case bus == nvme:
		d.Kind = "nvme"
	case len(seek) > 8 && seek[8] == 1:
		d.Kind = "hdd"
	case len(seek) > 8:
		d.Kind = "ssd"
	}
	return d, d.Size > 0
}
