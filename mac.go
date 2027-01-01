package main

import (
	"encoding/json"
	"strings"
)

// profile reads what macOS's own system_profiler says, in JSON. Only the fields
// below are looked at.
func profile(raw []byte, f *Facts) (id string) {
	var x struct {
		Hardware []struct {
			Name   string `json:"machine_name"`
			Model  string `json:"machine_model"`
			Chip   string `json:"chip_type"`
			CPU    string `json:"cpu_type"`
			Serial string `json:"serial_number"`
			ID     string `json:"platform_UUID"`
		} `json:"SPHardwareDataType"`
		Programs []struct {
			Name    string `json:"_name"`
			Version string `json:"version"`
			Path    string `json:"path"`
			From    string `json:"obtained_from"`
		} `json:"SPApplicationsDataType"`
	}
	if json.Unmarshal(raw, &x) != nil {
		return ""
	}
	if len(x.Hardware) > 0 {
		h := x.Hardware[0]
		f.Maker, f.Model, f.Serial, f.CPU, id = "Apple", strings.TrimSpace(h.Name+" "+h.Model), h.Serial, h.Chip+h.CPU, h.ID
		switch n := h.Name + h.Model; {
		case strings.Contains(n, "MacBook"):
			f.Shape = "laptop"
		case strings.Contains(n, "VirtualMac"):
			f.Shape = "virtual"
		default:
			f.Shape = "desktop"
		}
	}
	for _, p := range x.Programs {
		// not those in somebody's own folder, and not the small parts of the system
		if strings.HasPrefix(p.Path, "/Applications/") && p.Name != "" {
			w := Package{Name: p.Name, Version: p.Version}
			if p.From == "apple" {
				w.Publisher = "Apple"
			}
			f.Software = append(f.Software, w)
		}
	}
	return id
}
