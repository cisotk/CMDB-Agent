package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf16"
)

func files(t *testing.T, all map[string]string) {
	t.Helper()
	root = t.TempDir()
	t.Cleanup(func() { root = "/" })
	for p, s := range all {
		p = filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLinuxHardware(t *testing.T) {
	files(t, map[string]string{
		"sys/class/net/docker0/address":                "02:42:00:00:00:01\n",
		"sys/class/net/eno1/device/x":                  "",
		"sys/class/net/eno1/operstate":                 "up\n",
		"sys/class/net/eno1/speed":                     "10000\n",
		"sys/class/net/eno1/address":                   "aa:00:00:00:00:99\n",
		"sys/class/net/eno1/bonding_slave/perm_hwaddr": "aa:00:00:00:00:01\n",
		"sys/class/net/eno2/device/x":                  "",
		"sys/class/net/eno2/operstate":                 "down\n",
		"sys/class/net/eno2/speed":                     "-1\n",
		"sys/class/net/eno2/address":                   "aa:00:00:00:00:02\n",
		"sys/class/net/eno1v0/device/physfn/x":         "",
		"sys/block/loop0/size":                         "100\n",
		"sys/block/nvme0n1/device/model":               "Samsung PM9A3 \n",
		"sys/block/nvme0n1/size":                       "2000\n",
		"sys/block/sda/device/model":                   "ST4000NM0035\n",
		"sys/block/sda/device/vendor":                  "SEAGATE \n",
		"sys/block/sda/size":                           "4000\n",
		"sys/block/sda/queue/rotational":               "1\n",
		"sys/block/sdb/device/vendor":                  "ATA     \n",
		"sys/block/sdb/device/model":                   "INTEL SSD\n",
		"sys/block/sdb/size":                           "3000\n",
		"sys/block/sdb/queue/rotational":               "0\n",
		"sys/block/sdc/device/model":                   "USB key\n",
		"sys/block/sdc/size":                           "10\n",
		"sys/block/sdc/removable":                      "1\n",
		"sys/block/sr0/device/model":                   "DVD\n",
		"sys/block/sr0/size":                           "10\n",
		"sys/block/sdd/device/model":                   "an empty card reader\n",
		"sys/block/sdd/size":                           "0\n",
		"proc/net/arp":                                 "IP address HW type Flags HW address Mask Device\n10.0.0.9 0x1 0x2 aa:00:00:00:00:09 * eno1\n10.0.0.1 0x1 0x2 aa:00:00:00:00:fe * eno1\n",
		"proc/net/route":                               "Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT\neno2 00000000 0900000A 0003 0 0 200 00000000 0 0 0\neno1 00000000 0100000A 0003 0 0 100 00000000 0 0 0\neno1 0000000A 00000000 0001 0 0 100 00FFFFFF 0 0 0\n",
		"sys/firmware/dmi/tables/DMI":                  string(rackCase(23, 2)),
	})
	if got, want := ports(), []Port{{Name: "eno1", Speed: 10000, Up: true, MAC: "aa:00:00:00:00:01"}, {Name: "eno2", MAC: "aa:00:00:00:00:02"}}; !slices.Equal(got, want) {
		t.Errorf("ports: %+v", got)
	}
	if got, want := drives(false), []Drive{{"Samsung PM9A3", 2000 * 512, "nvme"}, {"SEAGATE ST4000NM0035", 4000 * 512, "hdd"}, {"INTEL SSD", 3000 * 512, "ssd"}}; !slices.Equal(got, want) {
		t.Errorf("drives: %+v", got)
	}
	if got := drives(true); got[1].Kind != "" {
		t.Error("the disks of a virtual machine all say that they turn")
	}
	if got := gateway(); got != "aa:00:00:00:00:fe" {
		t.Errorf("the cheapest way out: %q", got)
	}
	if got := rackUnits(); got != 2 {
		t.Errorf("height: %d", got)
	}
}

func rackCase(kind, units byte) []byte {
	b := make([]byte, 21)
	b[0], b[1], b[5], b[17] = 3, 21, kind, units
	return append(b, 0, 0, 127, 4, 0, 0, 0, 0)
}

func TestHeight(t *testing.T) {
	if _, _, n := smbios(table(rackCase(23, 4))); n != 4 {
		t.Errorf("%d", n)
	}
	if _, _, n := smbios(table(rackCase(10, 4))); n != 0 {
		t.Error("a laptop doesn't go in a rack")
	}
}

func TestServer(t *testing.T) {
	for _, x := range []struct {
		shape, system string
		want          bool
	}{{"server", "debian", true}, {"virtual", "debian", true}, {"virtual", "windows", false}, {"laptop", "debian", false}, {"desktop", "ubuntu", false}, {"", "debian", false}} {
		if got := (Facts{Shape: x.shape, System: System{ID: x.system}}).server(); got != x.want {
			t.Errorf("%+v", x)
		}
	}
}

func put(b []byte, at int, s string) {
	for i, c := range utf16.Encode([]rune(s)) {
		binary.LittleEndian.PutUint16(b[at+2*i:], c)
	}
}

func card(name string, kind uint32, flags byte, up bool, mbit uint64) []byte {
	b := make([]byte, cardSize)
	put(b, 28, name)
	binary.LittleEndian.PutUint32(b[1056:], 6)
	copy(b[1092:], []byte{0xaa, 0, 0, 0, 0, byte(len(name))})
	binary.LittleEndian.PutUint32(b[1128:], kind)
	b[1152] = flags
	binary.LittleEndian.PutUint32(b[1156:], 2)
	if up {
		binary.LittleEndian.PutUint32(b[1156:], 1)
	}
	binary.LittleEndian.PutUint64(b[1192:], mbit*1e6)
	return b
}

func TestWindowsPorts(t *testing.T) {
	b := slices.Concat([]byte{6, 0, 0, 0, 0, 0, 0, 0}, card("Ethernet", 6, 1, true, 25000), card("Filter", 6, 3, true, 25000), card("vEthernet", 6, 0, true, 10000), card("Wi-Fi", 71, 1, true, 866), card("Ethernet 2", 6, 1, false, 1000), card("Loop", 24, 1, true, 1))
	want := []Port{{"Ethernet", 25000, true, "aa:00:00:00:00:08"}, {"Wi-Fi", 0, true, "aa:00:00:00:00:05"}, {"Ethernet 2", 0, false, "aa:00:00:00:00:0a"}}
	if got := windowsPorts(b); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	for _, n := range []int{0, 3, 8, 100, len(b) - 1} { // a list cut short never stops the agent
		windowsPorts(b[:n])
	}
}

func TestWindowsGateway(t *testing.T) {
	road := func(to, mask, by, cost byte) []byte {
		b := make([]byte, 56)
		b[0], b[4], b[36] = to, mask, cost
		if by > 0 {
			copy(b[12:], []byte{10, 0, 0, by})
		}
		return b
	}
	near := func(ip, size byte) []byte {
		b := make([]byte, 24)
		b[4] = size
		copy(b[8:], []byte{0xaa, 0, 0, 0, 0, ip})
		copy(b[16:], []byte{10, 0, 0, ip})
		return b
	}
	roads := slices.Concat([]byte{4, 0, 0, 0}, road(10, 255, 0, 1), road(0, 0, 9, 50), road(0, 0, 1, 20), road(0, 0, 0, 1))
	neighbours := slices.Concat([]byte{3, 0, 0, 0}, near(9, 6), near(1, 6), near(2, 0))
	if got := windowsGateway(roads, neighbours); got != "aa:00:00:00:00:01" {
		t.Errorf("%q", got)
	}
	if windowsGateway(nil, neighbours) != "" || windowsGateway(roads, nil) != "" || windowsGateway(roads[:30], neighbours[:9]) != "" {
		t.Error("nothing to read")
	}
}

func TestWindowsDrives(t *testing.T) {
	disk := func(bus, out byte) []byte {
		b := append(make([]byte, 40), "ATA\x00Samsung 990 \x00SECRET-SERIAL\x00"...)
		b[10], b[12], b[16], b[24], b[28] = out, 40, 44, 57, bus
		return b
	}
	size := make([]byte, 40)
	binary.LittleEndian.PutUint64(size[24:], 1000)
	seek := func(n byte) []byte { return []byte{12, 0, 0, 0, 12, 0, 0, 0, n, 0, 0, 0} }
	for _, x := range []struct {
		about, seek []byte
		want        Drive
		ok          bool
	}{
		{disk(17, 0), nil, Drive{"Samsung 990", 1000, "nvme"}, true},
		{disk(11, 0), seek(1), Drive{"Samsung 990", 1000, "hdd"}, true},
		{disk(11, 0), seek(0), Drive{"Samsung 990", 1000, "ssd"}, true},
		{disk(8, 0), nil, Drive{"Samsung 990", 1000, ""}, true},
		{disk(7, 0), nil, Drive{}, false}, // a USB key
		{disk(11, 1), nil, Drive{}, false},
		{nil, nil, Drive{}, false},
	} {
		if got, ok := windowsDrive(x.about, size, x.seek); got != x.want || ok != x.ok {
			t.Errorf("%+v %v, want %+v", got, ok, x.want)
		}
	}
}

func FuzzWindows(f *testing.F) {
	f.Add(make([]byte, 64), make([]byte, 64), make([]byte, 12))
	f.Fuzz(func(t *testing.T, a, b, c []byte) {
		windowsPorts(a)
		windowsGateway(a, b)
		windowsDrive(a, b, c)
	})
}
