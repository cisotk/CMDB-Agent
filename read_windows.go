package main

// Windows. The facts come from the registry (only HKEY_LOCAL_MACHINE, never a
// person's own part) and from a few read-only calls of the system.

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	confFile = filepath.Join(programData(), "CISOTK CMDB", "agent.conf")
	stateDir = filepath.Join(programData(), "CISOTK CMDB", "state")
)

func programData() string {
	if d := os.Getenv("ProgramData"); d != "" {
		return d
	}
	return `C:\ProgramData`
}

// key opens a part of the registry for reading.
func key(path string) (syscall.Handle, bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	var h syscall.Handle
	err = syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, p, 0, syscall.KEY_READ|syscall.KEY_WOW64_64KEY, &h)
	return h, err == nil
}

// value reads a text, or a number when it is one.
func value(h syscall.Handle, name string) (s string, n uint32) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", 0
	}
	var kind uint32
	buf := make([]byte, 4096)
	size := uint32(len(buf))
	if syscall.RegQueryValueEx(h, p, nil, &kind, &buf[0], &size) != nil || int(size) > len(buf) {
		return "", 0
	}
	switch kind {
	case syscall.REG_SZ, syscall.REG_EXPAND_SZ:
		u := make([]uint16, 0, size/2)
		for i := 0; i+1 < int(size); i += 2 {
			c := uint16(buf[i]) | uint16(buf[i+1])<<8
			if c == 0 {
				break
			}
			u = append(u, c)
		}
		return string(utf16.Decode(u)), 0
	case syscall.REG_DWORD:
		if size >= 4 {
			return "", uint32(buf[0]) | uint32(buf[1])<<8 | uint32(buf[2])<<16 | uint32(buf[3])<<24
		}
	}
	return "", 0
}

func get(path, name string) string {
	h, ok := key(path)
	if !ok {
		return ""
	}
	defer syscall.RegCloseKey(h)
	s, _ := value(h, name)
	return s
}

func read() Facts {
	f := Facts{Cores: runtime.NumCPU()}
	f.Hostname, _ = os.Hostname()
	const bios = `HARDWARE\DESCRIPTION\System\BIOS`
	f.Maker, f.Model = get(bios, "SystemManufacturer"), get(bios, "SystemProductName")
	if f.Maker == "LENOVO" { // their product name is a number
		f.Model = get(bios, "SystemFamily") + " " + f.Model
	}
	f.CPU = get(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
	if h, ok := key(`SOFTWARE\Microsoft\Windows NT\CurrentVersion`); ok {
		name, _ := value(h, "ProductName")
		build, _ := value(h, "CurrentBuild")
		release, _ := value(h, "DisplayVersion")
		_, fix := value(h, "UBR")
		f.System = windowsSystem(name, build, release, fix)
		_ = syscall.RegCloseKey(h)
	}
	f.System.Arch = runtime.GOARCH
	serial, chassis, height := smbios(firmware())
	f.Height = height
	f.Ports, f.Drives, f.Gateway = netCards(), disks(), router()
	f.Serial, f.Shape = serial, shapeOf(chassis)
	if f.System.ID == "windows-server" {
		f.Shape = "server"
	}
	if virtualMachine(f.Maker, f.Model) {
		f.Shape = "virtual"
	}
	f.Memory, f.Disk = memory(), disk()
	for _, p := range []string{`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`} {
		f.Software = append(f.Software, programs(p)...)
	}
	return f
}

func programs(path string) []Package {
	out := []Package{}
	h, ok := key(path)
	if !ok {
		return out
	}
	defer syscall.RegCloseKey(h)
	for i := uint32(0); i < 20000; i++ {
		name := make([]uint16, 256)
		n := uint32(len(name))
		if syscall.RegEnumKeyEx(h, i, &name[0], &n, nil, nil, nil, nil) != nil {
			break
		}
		k, ok := key(path + `\` + syscall.UTF16ToString(name[:n]))
		if !ok {
			continue
		}
		p := Package{}
		p.Name, _ = value(k, "DisplayName")
		p.Version, _ = value(k, "DisplayVersion")
		p.Publisher, _ = value(k, "Publisher")
		_, part := value(k, "SystemComponent")
		parent, _ := value(k, "ParentKeyName") // an update of another program
		_ = syscall.RegCloseKey(k)
		if p.Name != "" && part != 1 && parent == "" {
			out = append(out, p)
		}
	}
	return out
}

var kernel = syscall.NewLazyDLL("kernel32.dll")

// firmware asks Windows for the SMBIOS table.
func firmware() []byte {
	const rsmb = 'R'<<24 | 'S'<<16 | 'M'<<8 | 'B'
	ask := kernel.NewProc("GetSystemFirmwareTable")
	n, _, _ := ask.Call(rsmb, 0, 0, 0)
	if n == 0 || n > 1<<20 {
		return nil
	}
	b := make([]byte, n)
	got, _, _ := ask.Call(rsmb, 0, uintptr(unsafe.Pointer(&b[0])), n)
	if got == 0 || got > n {
		return nil
	}
	return b[:got]
}

func memory() uint64 {
	var m struct {
		size, load uint32
		total      uint64
		_          [6]uint64
	}
	m.size = uint32(unsafe.Sizeof(m))
	if ok, _, _ := kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return 0
	}
	return m.total
}

func disk() uint64 {
	d := os.Getenv("SystemDrive")
	if d == "" {
		d = "C:"
	}
	p, err := syscall.UTF16PtrFromString(d + `\`)
	if err != nil {
		return 0
	}
	var total uint64
	if ok, _, _ := kernel.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&total)), 0); ok == 0 {
		return 0
	}
	return total
}

var ipHelper = syscall.NewLazyDLL("iphlpapi.dll")

func netCards() []Port {
	get, free := ipHelper.NewProc("GetIfTable2"), ipHelper.NewProc("FreeMibTable")
	if get.Find() != nil || free.Find() != nil {
		return nil
	}
	var p *byte
	if bad, _, _ := get.Call(uintptr(unsafe.Pointer(&p))); bad != 0 || p == nil {
		return nil
	}
	defer free.Call(uintptr(unsafe.Pointer(p)))
	n := *(*uint32)(unsafe.Pointer(p))
	if n > 10000 {
		return nil
	}
	return windowsPorts(unsafe.Slice(p, 8+int(n)*cardSize))
}

// router reads two lists that Windows already has. It asks nothing on the network.
func router() string {
	return windowsGateway(netTable("GetIpForwardTable"), netTable("GetIpNetTable"))
}

func netTable(name string) []byte {
	ask := ipHelper.NewProc(name)
	if ask.Find() != nil {
		return nil
	}
	size := uint32(64 << 10)
	for range 3 { // the list can grow between two questions
		b := make([]byte, size)
		bad, _, _ := ask.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size)), 0)
		if bad == 0 {
			return b
		}
		if bad != uintptr(syscall.ERROR_INSUFFICIENT_BUFFER) || size > 16<<20 {
			return nil
		}
	}
	return nil
}

// disks asks each disk for its name and size. It opens them without the right to
// read or write: Windows then only answers questions about the disk itself.
func disks() []Drive {
	out := []Drive{}
	for i := range 64 {
		p, err := syscall.UTF16PtrFromString(`\\.\PhysicalDrive` + strconv.Itoa(i))
		if err != nil {
			break
		}
		h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			continue
		}
		ask := func(code uint32, in []byte) []byte {
			b, n := make([]byte, 4096), uint32(0)
			var q *byte
			if len(in) > 0 {
				q = &in[0]
			}
			if syscall.DeviceIoControl(h, code, q, uint32(len(in)), &b[0], uint32(len(b)), &n, nil) != nil || int(n) > len(b) {
				return nil
			}
			return b[:n]
		}
		const property, geometry = 0x2D1400, 0x700A0
		// a question is the number of the property, then zeros
		if d, ok := windowsDrive(ask(property, make([]byte, 12)), ask(geometry, nil), ask(property, append([]byte{7}, make([]byte, 11)...))); ok {
			out = append(out, d)
		}
		_ = syscall.CloseHandle(h)
	}
	return out
}

func machineID() string { return get(`SOFTWARE\Microsoft\Cryptography`, "MachineGuid") }
