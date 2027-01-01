package main

import (
	"fmt"
	"strconv"
	"strings"
)

// windowsSystem puts the name of a Windows together. Windows 11 still calls
// itself "Windows 10" in the registry: the build number tells.
func windowsSystem(name, build, release string, fix uint32) System {
	n, _ := strconv.Atoi(build)
	s := System{ID: "windows", Name: name}
	if strings.Contains(name, "Server") {
		s.ID = "windows-server"
		for _, w := range strings.Fields(name) { // 2012 R2, 2019, 2022...
			if y, err := strconv.Atoi(w); err == nil && y > 2000 {
				s.Version = w
			} else if w == "R2" {
				s.Version += " R2"
			}
		}
	} else {
		v := "10"
		if n >= 22000 {
			v, s.Name = "11", strings.Replace(name, "Windows 10", "Windows 11", 1)
		} else if n < 10000 {
			v = strings.TrimSpace(strings.TrimPrefix(name, "Windows"))
		}
		s.Version = strings.TrimSpace(v + " " + release)
	}
	s.Name = strings.TrimSpace(strings.TrimPrefix(s.Name, "Microsoft "))
	if release != "" {
		s.Name += " " + release
	}
	if build != "" {
		s.Name += fmt.Sprintf(" (%s.%d)", build, fix)
	}
	return s
}
