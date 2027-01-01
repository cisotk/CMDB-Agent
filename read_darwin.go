package main

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
)

const (
	confFile = "/etc/cisotk-cmdb/agent.conf"
	stateDir = "/var/db/cisotk-cmdb"
)

var mac = sync.OnceValues(func() (Facts, string) {
	f := Facts{}
	id := profile(run("/usr/sbin/system_profiler", "-json", "SPHardwareDataType", "SPApplicationsDataType", "SPNetworkDataType", "SPNVMeDataType"), &f)
	return f, id
})

func read() Facts {
	f, _ := mac()
	f.Hostname, _ = os.Hostname()
	v := strings.TrimSpace(string(run("/usr/bin/sw_vers", "-productVersion")))
	f.System = System{ID: "macos", Name: "macOS " + v, Version: v, Arch: runtime.GOARCH}
	f.Cores = runtime.NumCPU()
	f.Memory = memory()
	var s syscall.Statfs_t
	if syscall.Statfs("/", &s) == nil {
		f.Disk = s.Blocks * uint64(s.Bsize)
	}
	if b := string(run("/usr/bin/fdesetup", "status")); strings.Contains(b, "FileVault is O") {
		on := strings.Contains(b, "FileVault is On")
		f.Encrypted = &on
	}
	return f
}

func memory() uint64 {
	n := uint64(0)
	for _, c := range strings.TrimSpace(string(run("/usr/sbin/sysctl", "-n", "hw.memsize"))) {
		if c >= '0' && c <= '9' {
			n = n*10 + uint64(c-'0')
		}
	}
	return n
}

func machineID() string { _, id := mac(); return id }
