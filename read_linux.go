package main

import (
	"runtime"
	"syscall"
)

const (
	confFile = "/etc/cisotk-cmdb/agent.conf"
	stateDir = "/var/lib/cisotk-cmdb"
)

func read() Facts {
	f := readLinux()
	f.System.Arch = runtime.GOARCH
	var s syscall.Statfs_t
	if syscall.Statfs("/", &s) == nil {
		f.Disk = s.Blocks * uint64(s.Bsize) // #nosec G115 -- never negative
	}
	return f
}

func machineID() string {
	id := text("/etc/machine-id")
	if _, macs := readCards(); len(macs) > 0 { // copied virtual machines share the first one
		id += macs[0]
	}
	return id
}
