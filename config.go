package main

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Config is the file agent.conf: "name = value" lines, # for comments.
type Config struct {
	API    string   // where to report
	Key    string   // lets this machine join, only used once
	Owner  string   // who uses the machine, or answers for it
	Tags   []string // your own words
	Serial string   // Linux: only root can read it, so the installer writes it here
	Height int      // same, in units of a rack
	Off    []string // parts never sent
}

func list(v string) []string {
	out := []string{}
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func readConfig(path string) (Config, error) {
	var c Config
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for n := 1; s.Scan(); n++ {
		l := strings.TrimSpace(strings.TrimPrefix(s.Text(), "\ufeff")) // Windows editors add it
		if l == "" || l[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case !ok:
			return c, fmt.Errorf("%s line %d: expected name = value", path, n)
		case k == "api":
			c.API = strings.TrimRight(v, "/")
		case k == "key":
			c.Key = v
		case k == "owner":
			c.Owner = v
		case k == "tags":
			c.Tags = list(v)
		case k == "serial":
			c.Serial = v
		case k == "height":
			if c.Height, err = strconv.Atoi(v); err != nil || c.Height < 0 || c.Height > 60 {
				return c, fmt.Errorf("%s line %d: height is a number of rack units", path, n)
			}
		case k == "off":
			c.Off = list(v)
			for _, p := range c.Off {
				if !slices.Contains(parts, p) {
					return c, fmt.Errorf("%s line %d: %q can't be switched off (only %s)", path, n, p, strings.Join(parts, ", "))
				}
			}
		default:
			return c, fmt.Errorf("%s line %d: unknown name %q", path, n, k)
		}
	}
	return c, s.Err()
}

// checkAPI accepts https only. Plain http is for tests on the same machine.
func (c Config) checkAPI() error {
	u, err := url.Parse(c.API)
	if err != nil || u.Host == "" {
		return fmt.Errorf("api: %q isn't an address", c.API)
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && ip != nil && ip.IsLoopback() {
		return nil
	}
	if u.Scheme != "https" {
		return fmt.Errorf("api: %q must start with https://", c.API)
	}
	return nil
}
