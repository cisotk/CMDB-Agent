package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"slices"
	"strings"
)

// Facts is everything that can be sent. What isn't here can't leave.
type Facts struct {
	Hostname  string    `json:"hostname,omitempty"`
	Serial    string    `json:"serial,omitempty"`
	Maker     string    `json:"maker,omitempty"`
	Model     string    `json:"model,omitempty"`
	Shape     string    `json:"shape,omitempty"` // laptop, desktop, server, virtual
	System    System    `json:"system"`
	CPU       string    `json:"cpu,omitempty"`
	Cores     int       `json:"cores,omitempty"`
	Memory    uint64    `json:"memory,omitempty"`    // bytes
	Disk      uint64    `json:"disk,omitempty"`      // bytes, of the main disk
	Encrypted *bool     `json:"encrypted,omitempty"` // the main disk. Missing: this system doesn't say
	Addresses []string  `json:"addresses,omitempty"`
	MACs      []string  `json:"macs,omitempty"`
	Software  []Package `json:"software,omitempty"`
	Owner     string    `json:"owner,omitempty"`   // from the settings file, never guessed
	Tags      []string  `json:"tags,omitempty"`    // same
	Height    int       `json:"height,omitempty"`  // in a rack, in units
	Gateway   string    `json:"gateway,omitempty"` // servers only: the card of their way out of the network
	Ports     []Port    `json:"ports,omitempty"`
	Drives    []Drive   `json:"drives,omitempty"`
}

// Port is a real network card, or one socket of it.
type Port struct {
	Name  string `json:"name"`
	Speed int    `json:"speed,omitempty"` // Mb/s, of a cable that works
	Up    bool   `json:"up,omitempty"`
	MAC   string `json:"mac,omitempty"`
}

// Drive is a disk that stays in the computer. Never what is on it.
type Drive struct {
	Model string `json:"model,omitempty"`
	Size  uint64 `json:"size,omitempty"` // bytes
	Kind  string `json:"kind,omitempty"` // ssd, hdd, nvme
}

// System is the operating system.
type System struct {
	ID      string `json:"id,omitempty"` // debian, ubuntu, windows, windows-server, macos...
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Arch    string `json:"arch,omitempty"`
}

// Package is an installed program.
type Package struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	Auto      bool   `json:"auto,omitempty"` // Linux: only there because another one needs it
}

// The parts that the setting "off" can leave out.
var parts = []string{"software", "addresses", "serial"}

// collect reads the machine, without the parts that are off.
func collect(c Config) Facts {
	f := read()
	f.Serial = cmp.Or(cleanSerial(c.Serial), cleanSerial(f.Serial))
	f.Owner, f.Tags = c.Owner, c.Tags
	f.Addresses, f.MACs = readCards()
	f.Height = cmp.Or(c.Height, f.Height)
	if !f.server() {
		// The way out of somebody's home says where they live. It stays there.
		f.Height, f.Gateway = 0, ""
	}
	for _, p := range c.Off {
		switch p {
		case "software":
			f.Software = nil
		case "addresses":
			f.Addresses, f.MACs, f.Gateway = nil, nil, ""
			for i := range f.Ports {
				f.Ports[i].MAC = ""
			}
		case "serial":
			f.Serial = ""
		}
	}
	slices.SortFunc(f.Software, func(a, b Package) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Version, b.Version)) })
	f.Software = slices.Compact(f.Software)
	return f
}

// server tells a server from somebody's computer. In doubt, it isn't one.
func (f Facts) server() bool {
	return f.Shape == "server" || f.Shape == "virtual" && f.System.ID != "windows" && f.System.ID != "macos"
}

// print is the fingerprint of the facts: the same facts give the same one.
func (f Facts) print() string {
	b, _ := json.Marshal(f)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// junk is what makers write when they forget the serial number.
var junk = []string{"none", "default string", "to be filled by o.e.m.", "system serial number", "not specified", "not applicable", "invalid", "unknown", "oem", "chassis serial number"}

func cleanSerial(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 4 || slices.Contains(junk, strings.ToLower(s)) || strings.Trim(s, "0") == "" || strings.Trim(s, "xX") == "" || s == "123456789" {
		return ""
	}
	return s
}

// virtualMachine tells whether the maker or the model is the name of a hypervisor.
func virtualMachine(maker, model string) bool {
	s := strings.ToLower(maker + " " + model)
	return slices.ContainsFunc([]string{"qemu", "vmware", "xen", "innotek", "virtualbox", "virtual machine", "amazon ec2", "google compute", "openstack", "digitalocean", "hetzner", "bochs", "kvm", "parallels", "nutanix"}, func(x string) bool { return strings.Contains(s, x) })
}

// shapeOf reads the kind of case from its SMBIOS number.
func shapeOf(chassis int) string {
	switch chassis {
	case 8, 9, 10, 11, 14, 30, 31, 32:
		return "laptop"
	case 3, 4, 5, 6, 7, 13, 15, 16, 24, 35, 36:
		return "desktop"
	case 17, 23, 25, 28, 29:
		return "server"
	}
	return ""
}

// readCards reads the addresses of the real network cards. Those of containers
// and virtual networks are left out, and so are addresses nobody else can use.
func readCards() (addresses, macs []string) {
	cards, err := net.Interfaces()
	if err != nil {
		return nil, nil
	}
	for _, c := range cards {
		if c.Flags&net.FlagUp == 0 || c.Flags&net.FlagLoopback != 0 || insideOnly(c.Name) {
			continue
		}
		list, _ := c.Addrs()
		some := false
		for _, a := range list {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
				addresses, some = append(addresses, n.IP.String()), true
			}
		}
		if some && len(c.HardwareAddr) == 6 {
			macs = append(macs, c.HardwareAddr.String())
		}
	}
	slices.Sort(addresses)
	slices.Sort(macs)
	return slices.Compact(addresses), slices.Compact(macs)
}

func insideOnly(name string) bool {
	return slices.ContainsFunc([]string{"docker", "veth", "br-", "virbr", "cni", "flannel", "cali", "vEthernet", "vmnet", "awdl", "llw", "utun", "bridge"}, func(p string) bool { return strings.HasPrefix(name, p) })
}
