package main

// Linux. Everything is read from files that any user may read, and the package
// list of Red Hat and SUSE from their own program, because it has no simple format.
// This file has no system calls, so the tests run on every system.

import (
	"bufio"
	"context"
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
	return f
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
