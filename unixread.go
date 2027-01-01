package main

// Linux. Everything is read from files that any user may read, and the package
// list of Red Hat and SUSE from their own program, because it has no simple format.
// This file has no system calls, so the tests run on every system.

import (
	"bufio"
	"context"
	"encoding/binary"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// root is "/" except in the tests.
var root = "/"

func at(path string) string { return filepath.Join(root, path) }

func text(path string) string {
	b, err := os.ReadFile(at(path))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

func lines(path string, f func(string)) {
	h, err := os.Open(at(path))
	if err != nil {
		return
	}
	defer h.Close()
	s := bufio.NewScanner(h)
	s.Buffer(make([]byte, 64<<10), 4<<20)
	for s.Scan() {
		f(s.Text())
	}
}

func readLinux() Facts {
	f := Facts{Hostname: text("/proc/sys/kernel/hostname"), Maker: text("/sys/class/dmi/id/sys_vendor"), Model: text("/sys/class/dmi/id/product_name"), Serial: text("/sys/class/dmi/id/product_serial")}
	if f.Model == "" { // small ARM boards
		f.Model = text("/proc/device-tree/model")
	}
	if strings.HasPrefix(f.Maker, "LENOVO") { // their product name is a number
		f.Model = strings.TrimSpace(text("/sys/class/dmi/id/product_version") + " " + f.Model)
	}
	lines("/etc/os-release", func(l string) {
		k, v, _ := strings.Cut(l, "=")
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			f.System.ID = v
		case "VERSION_ID":
			f.System.Version = v
		case "PRETTY_NAME":
			f.System.Name = v
		}
	})
	inVM := false
	lines("/proc/cpuinfo", func(l string) {
		k, v, _ := strings.Cut(l, ":")
		switch strings.TrimSpace(k) {
		case "processor":
			f.Cores++
		case "model name", "Model":
			f.CPU = strings.TrimSpace(v)
		case "flags":
			inVM = inVM || strings.Contains(v+" ", " hypervisor ")
		}
	})
	lines("/proc/meminfo", func(l string) {
		if w := strings.Fields(l); len(w) > 1 && w[0] == "MemTotal:" {
			kb, _ := strconv.ParseUint(w[1], 10, 64)
			f.Memory = kb << 10
		}
	})
	n, _ := strconv.Atoi(text("/sys/class/dmi/id/chassis_type"))
	f.Shape = shapeOf(n)
	if inVM || virtualMachine(f.Maker, f.Model) {
		f.Shape = "virtual"
	}
	f.Encrypted = encrypted()
	f.Software = packages()
	f.Ports, f.Drives, f.Gateway = ports(), drives(f.Shape == "virtual"), gateway()
	f.Height = rackUnits()
	return f
}

// rackUnits needs root, so the installer asks for it and writes it in the settings.
func rackUnits() int {
	b, err := os.ReadFile(at("/sys/firmware/dmi/tables/DMI"))
	if err != nil {
		return 0
	}
	_, _, n := smbiosTable(b)
	return n
}

// ports lists the cards that stand on real hardware, or on what a virtual machine
// takes for it. Bridges, tunnels and containers have no "device".
func ports() []Port {
	out := []Port{}
	cards, _ := os.ReadDir(at("/sys/class/net"))
	for _, c := range cards {
		dir := "/sys/class/net/" + c.Name()
		if !exists(dir+"/device") || exists(dir+"/device/physfn") { // the second: a slice of a card
			continue
		}
		p := Port{Name: c.Name(), Up: text(dir+"/operstate") == "up", MAC: text(dir + "/address")}
		if own := text(dir + "/bonding_slave/perm_hwaddr"); own != "" { // in a group, all show the same one
			p.MAC = own
		}
		if n, err := strconv.Atoi(text(dir + "/speed")); err == nil && n > 0 && p.Up {
			p.Speed = n
		}
		out = append(out, p)
	}
	return out
}

// drives lists the disks that stay in the machine: no USB keys, no CDs.
func drives(virtual bool) []Drive {
	out := []Drive{}
	disks, _ := os.ReadDir(at("/sys/block"))
	for _, d := range disks {
		name, dir := d.Name(), "/sys/block/"+d.Name()
		where, _ := filepath.EvalSymlinks(at(dir))
		if !exists(dir+"/device") || text(dir+"/removable") == "1" || text(dir+"/hidden") == "1" || strings.Contains(where, "/usb") ||
			strings.HasPrefix(name, "sr") || strings.HasPrefix(name, "fd") || strings.Contains(name, "boot") || strings.Contains(name, "rpmb") {
			continue
		}
		n, _ := strconv.ParseUint(text(dir+"/size"), 10, 64)
		if n == 0 {
			continue
		}
		v := Drive{Model: text(dir + "/device/model"), Size: n * 512} // always 512 here, whatever the disk does
		if maker := text(dir + "/device/vendor"); maker != "" && maker != "ATA" && !strings.HasPrefix(maker, "0x") {
			v.Model = strings.TrimSpace(maker + " " + v.Model)
		}
		switch {
		case strings.HasPrefix(name, "nvme"):
			v.Kind = "nvme"
		case virtual: // they all say that they turn
		case text(dir+"/queue/rotational") == "1":
			v.Kind = "hdd"
		case text(dir+"/queue/rotational") == "0":
			v.Kind = "ssd"
		}
		out = append(out, v)
	}
	return out
}

// gateway finds the card of the router: its address in the table of roads, then
// its card in the list of neighbours that the system already knows.
func gateway() string {
	ip, best := "", uint64(1<<32)
	lines("/proc/net/route", func(l string) {
		w := strings.Fields(l)
		if len(w) < 8 || w[1] != "00000000" || w[7] != "00000000" {
			return
		}
		n, err := strconv.ParseUint(w[2], 16, 32)
		cost, bad := strconv.ParseUint(w[6], 10, 32)
		if err != nil || bad != nil || n == 0 || cost >= best {
			return
		}
		b := binary.NativeEndian.AppendUint32(nil, uint32(n)) // #nosec G115 -- read as 32 bits
		ip, best = net.IP(b).String(), cost
	})
	found := ""
	lines("/proc/net/arp", func(l string) {
		if w := strings.Fields(l); len(w) > 3 && w[0] == ip && w[3] != "00:00:00:00:00:00" {
			found = w[3]
		}
	})
	return found
}

// encrypted looks at what the folder "/" stands on. nil: it can't be told.
func encrypted() *bool {
	dev := ""
	lines("/proc/self/mountinfo", func(l string) {
		if w := strings.Fields(l); len(w) > 4 && w[4] == "/" {
			dev = w[2]
		}
	})
	dir := at("/sys/dev/block/" + dev)
	if dev == "" || strings.HasPrefix(dev, "0:") { // not a plain disk: btrfs, ZFS, a container
		return nil
	}
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	yes := standsOnCrypt(dir, 0)
	return &yes
}

func standsOnCrypt(dir string, deep int) bool {
	if b, err := os.ReadFile(filepath.Join(dir, "dm", "uuid")); err == nil && strings.HasPrefix(string(b), "CRYPT-") {
		return true
	}
	below, _ := os.ReadDir(filepath.Join(dir, "slaves"))
	for _, d := range below {
		if deep < 8 && standsOnCrypt(filepath.Join(dir, "slaves", d.Name()), deep+1) {
			return true
		}
	}
	return false
}

func packages() []Package {
	out := []Package{}
	switch {
	case exists("/var/lib/dpkg/status"):
		auto := map[string]bool{}
		name := ""
		lines("/var/lib/apt/extended_states", func(l string) {
			if v, ok := strings.CutPrefix(l, "Package: "); ok {
				name = v
			} else if l == "Auto-Installed: 1" {
				auto[name] = true
			}
		})
		p, in := Package{}, false
		end := func() {
			if in && p.Name != "" {
				p.Auto = auto[p.Name]
				out = append(out, p)
			}
			p, in = Package{}, false
		}
		lines("/var/lib/dpkg/status", func(l string) {
			if l == "" {
				end()
				return
			}
			switch k, v, _ := strings.Cut(l, ": "); k {
			case "Package":
				p.Name = v
			case "Status":
				in = strings.HasSuffix(v, " installed")
			case "Version":
				p.Version = v
			}
		})
		end()
	case exists("/lib/apk/db/installed"):
		asked := map[string]bool{} // what somebody asked for; the rest came along
		lines("/etc/apk/world", func(l string) {
			asked[strings.FieldsFunc(l+" ", func(r rune) bool { return strings.ContainsRune(" <>=~@", r) })[0]] = true
		})
		p := Package{}
		lines("/lib/apk/db/installed", func(l string) {
			switch k, v, _ := strings.Cut(l, ":"); k {
			case "P":
				p.Name = v
			case "V":
				p.Version = v
			case "":
				if p.Name != "" {
					p.Auto = !asked[p.Name]
					out = append(out, p)
				}
				p = Package{}
			}
		})
	case exists("/usr/bin/rpm"):
		if b := run("/usr/bin/rpm", "-qa", "--queryformat", `%{NAME}\t%{VERSION}-%{RELEASE}\t%{VENDOR}\n`); b != nil {
			out = parseRPM(string(b))
		}
	}
	return out
}

func parseRPM(s string) []Package {
	out := []Package{}
	for l := range strings.Lines(s) {
		w := strings.Split(strings.TrimRight(l, "\n"), "\t")
		if len(w) != 3 || w[0] == "gpg-pubkey" {
			continue
		}
		if w[2] == "(none)" {
			w[2] = ""
		}
		out = append(out, Package{Name: w[0], Version: w[1], Publisher: w[2], Auto: strings.HasPrefix(w[0], "lib")})
	}
	return out
}

func exists(path string) bool { _, err := os.Stat(at(path)); return err == nil }

// run starts one of the few programs of the system that the agent uses, always
// with the fixed words written in this source. nil: it didn't work.
func run(program string, words ...string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, words...) // #nosec G204 -- only called with constants
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	b, err := cmd.Output()
	if err != nil {
		return nil
	}
	return b
}
