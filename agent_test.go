package main

import (
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLinux(t *testing.T) {
	root = t.TempDir()
	defer func() { root = "/" }()
	if err := os.CopyFS(root, os.DirFS("testdata/linux")); err != nil {
		t.Fatal(err)
	}
	// Written here, not kept in testdata: Windows can't clone a path with ":".
	disks := runtime.GOOS != "windows"
	if disks {
		disk := filepath.Join(root, "sys/dev/block/253:1")
		if err := os.MkdirAll(filepath.Join(disk, "slaves/dm-0/dm"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(disk, "dm"), 0o755); err != nil {
			t.Fatal(err)
		}
		for p, id := range map[string]string{"dm/uuid": "LVM-abc\n", "slaves/dm-0/dm/uuid": "CRYPT-LUKS2-def\n"} {
			if err := os.WriteFile(filepath.Join(disk, p), []byte(id), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	f := readLinux()
	if f.Hostname != "laptop-042" || f.Maker != "LENOVO" || f.Model != "ThinkPad X1 Carbon Gen 11 21HMCTO1WW" || f.Shape != "laptop" || f.Cores != 2 || f.Memory != 16000000<<10 || f.System != (System{ID: "ubuntu", Name: "Ubuntu 24.04.3 LTS", Version: "24.04"}) {
		t.Errorf("%+v", f)
	}
	if disks && (f.Encrypted == nil || !*f.Encrypted) {
		t.Error("the disk stands on LUKS, under LVM")
	}
	if want := []Package{{Name: "firefox", Version: "133.0"}, {Name: "libnss3", Version: "2:3.98", Auto: true}}; !slices.Equal(f.Software, want) {
		t.Errorf("software: %+v", f.Software)
	}
}

func TestAlpine(t *testing.T) {
	root = "testdata/alpine"
	defer func() { root = "/" }()
	if got, want := packages(), []Package{{Name: "nginx", Version: "1.26.2-r0"}, {Name: "pcre2", Version: "10.43-r0", Auto: true}, {Name: "curl", Version: "8.9.1-r1"}}; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestRPM(t *testing.T) {
	got := parseRPM("bash\t5.1.8-9.el9\tRocky\nlibgcc\t11.5\t(none)\ngpg-pubkey\t1\tx\nbroken\n")
	if want := []Package{{Name: "bash", Version: "5.1.8-9.el9", Publisher: "Rocky"}, {Name: "libgcc", Version: "11.5", Auto: true}}; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestMac(t *testing.T) {
	b, err := os.ReadFile("testdata/mac.json")
	if err != nil {
		t.Fatal(err)
	}
	var f Facts
	if id := profile(b, &f); id != "11111111-2222-3333-4444-555555555555" || f.Serial != "C02ABCDEFG" || f.Shape != "laptop" || f.CPU != "Apple M3" || f.Model != "MacBook Pro Mac15,3" {
		t.Errorf("%q %+v", id, f)
	}
	if want := []Package{{Name: "Safari", Version: "18.2", Publisher: "Apple"}, {Name: "Slack", Version: "4.41"}}; !slices.Equal(f.Software, want) {
		t.Errorf("a program in somebody's own folder stays there: %+v", f.Software)
	}
	if want := []Port{{Name: "Ethernet", MAC: "a4:83:e7:00:00:01"}, {Name: "Wi-Fi", Up: true, MAC: "a4:83:e7:00:00:02"}}; !slices.Equal(f.Ports, want) {
		t.Errorf("ports: %+v", f.Ports)
	}
	if want := []Drive{{Model: "APPLE SSD AP0512Z", Size: 500277792768, Kind: "nvme"}}; !slices.Equal(f.Drives, want) {
		t.Errorf("drives: %+v", f.Drives)
	}
	if profile([]byte("?"), &f) != "" {
		t.Error("nonsense")
	}
}

func TestWindowsNames(t *testing.T) {
	for _, x := range []struct {
		name, build, release string
		want                 System
	}{
		{"Windows 10 Pro", "26100", "24H2", System{ID: "windows", Name: "Windows 11 Pro 24H2 (26100.7)", Version: "11 24H2"}},
		{"Windows 10 Enterprise", "19045", "22H2", System{ID: "windows", Name: "Windows 10 Enterprise 22H2 (19045.7)", Version: "10 22H2"}},
		{"Windows Server 2022 Standard", "20348", "21H2", System{ID: "windows-server", Name: "Windows Server 2022 Standard 21H2 (20348.7)", Version: "2022"}},
		{"Windows Server 2012 R2 Standard", "9600", "", System{ID: "windows-server", Name: "Windows Server 2012 R2 Standard (9600.7)", Version: "2012 R2"}},
	} {
		if got := windowsSystem(x.name, x.build, x.release, 7); got != x.want {
			t.Errorf("%+v, want %+v", got, x.want)
		}
	}
}

func table(parts ...[]byte) []byte {
	b := slices.Concat(parts...)
	head := make([]byte, 8)
	binary.LittleEndian.PutUint32(head[4:], uint32(len(b)))
	return append(head, b...)
}

func TestSMBIOS(t *testing.T) {
	system := append([]byte{1, 9, 0, 0, 1, 2, 0, 3, 0}, "Dell\x00Latitude\x00ABC1234\x00\x00"...)
	bare := []byte{2, 4, 0, 0, 0, 0} // without strings: two zeros
	chassis := append([]byte{3, 6, 0, 0, 1, 0x80 | 10}, "Dell\x00\x00"...)
	full := table(system, bare, chassis, []byte{127, 4, 0, 0, 0, 0})
	if serial, n, _ := smbios(full); serial != "ABC1234" || n != 10 {
		t.Errorf("%q %d", serial, n)
	}
	for i := range full { // a broken table never stops the agent
		smbios(full[:i])
	}
	smbios(nil)
}

func FuzzSMBIOS(f *testing.F) {
	f.Add(table([]byte{1, 9, 0, 0, 1, 2, 0, 3, 0, 'a', 0, 0}))
	f.Fuzz(func(t *testing.T, b []byte) { smbios(b) })
}

func TestSerials(t *testing.T) {
	for in, want := range map[string]string{" ABC1234 ": "ABC1234", "To Be Filled By O.E.M.": "", "0000000": "", "none": "", "x": "", "Default string": ""} {
		if got := cleanSerial(in); got != want {
			t.Errorf("%q gives %q", in, got)
		}
	}
	if !virtualMachine("QEMU", "") || !virtualMachine("Microsoft Corporation", "Virtual Machine") || virtualMachine("Microsoft Corporation", "Surface Laptop 5") {
		t.Error("virtual machines")
	}
	if shapeOf(23) != "server" || shapeOf(3) != "desktop" || shapeOf(1) != "" {
		t.Error("shapes")
	}
}

func conf(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent.conf")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConfig(t *testing.T) {
	c, err := readConfig(conf(t, "\ufeff# mine\napi = https://api.example.com/\nkey = cmk_x\nowner = ana@example.com\ntags = paris, finance\nserial = ABC1234\nheight = 2\noff = software, addresses\n"))
	if err != nil || c.API != "https://api.example.com" || c.Key != "cmk_x" || c.Owner != "ana@example.com" || len(c.Tags) != 2 || c.checkAPI() != nil {
		t.Fatalf("%+v %v", c, err)
	}
	f := collect(c)
	if c.Height != 2 || f.Gateway != "" || slices.ContainsFunc(f.Ports, func(p Port) bool { return p.MAC != "" }) {
		t.Errorf("no address, in any place: %+v", f)
	}
	if f.Software != nil || f.Addresses != nil || f.MACs != nil || f.Serial != "ABC1234" || f.Owner != "ana@example.com" {
		t.Errorf("what is off stays here: %+v", f)
	}
	c.Off = []string{"serial"}
	if collect(c).Serial != "" {
		t.Error("serial is off")
	}
	for _, bad := range []string{"api", "colour = blue", "height = tall", "height = 90", "off = everything"} {
		if _, err := readConfig(conf(t, bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, err := readConfig("nowhere"); !os.IsNotExist(err) {
		t.Error(err)
	}
	for api, ok := range map[string]bool{"https://a.example": true, "http://127.0.0.1:1": true, "http://a.example": false, "": false, "ftp://x": false} {
		if (Config{API: api}.checkAPI() == nil) != ok {
			t.Error(api)
		}
	}
}

func TestReport(t *testing.T) {
	var calls []string
	again, status := false, http.StatusOK
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var in map[string]any
		if err := json.NewDecoder(z).Decode(&in); err != nil {
			t.Error(err)
		}
		what := strings.TrimPrefix(r.URL.Path, "/cmdb/agent/")
		switch {
		case what == "join":
			if in["key"] == "bad" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"data":{"token":"cma_1"}}`))
		case r.Header.Get("Authorization") != "Bearer cma_1":
			t.Error("no token")
		case in["same"] == true:
			what = "same"
			_ = json.NewEncoder(w).Encode(map[string]any{"data": Answer{Again: again}})
		default:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"well","data":{}}`))
		}
		calls = append(calls, what)
	}))
	defer s.Close()
	dir := filepath.Join(t.TempDir(), "state")
	c := Config{API: s.URL, Key: "cmk_1"}
	f := Facts{Hostname: "a"}
	now := time.Now()
	expect := func(why string, want ...string) {
		t.Helper()
		if !slices.Equal(calls, want) {
			t.Errorf("%s: %v, want %v", why, calls, want)
		}
		calls = nil
	}
	do := func(c Config, f Facts, now time.Time) error {
		_, err := report(context.Background(), c, dir, f, now)
		return err
	}
	if err := do(c, f, now); err != nil {
		t.Fatal(err)
	}
	expect("the first time", "join", "report")
	if st, err := os.Stat(filepath.Join(dir, "state.json")); err != nil || filepath.Separator == '/' && st.Mode().Perm() != 0o600 {
		t.Error("the token can be read by others", err)
	}
	_ = do(c, f, now)
	expect("nothing changed", "same")
	again = true
	_ = do(c, f, now)
	expect("CISOTK lost them", "same", "report")
	again = false
	f.Hostname = "b"
	_ = do(c, f, now)
	expect("a change", "report")
	_ = do(c, f, now.Add(25*time.Hour))
	expect("once a day", "report")
	if err := do(Config{API: s.URL, Key: "bad"}, f, now); !errors.Is(err, errRefused) {
		t.Error(err)
	}
	expect("a wrong key")
	status = http.StatusInternalServerError
	f.Hostname = "c"
	if err := do(c, f, now); err == nil || !strings.Contains(err.Error(), "500 well") {
		t.Error(err)
	}
	calls = nil
	status = http.StatusGone
	if err := do(c, f, now); !errors.Is(err, errRemoved) {
		t.Error(err)
	}
	calls = nil
	if err := do(c, f, now); err != nil {
		t.Error(err)
	}
	expect("removed: quiet from now on")
	status = http.StatusOK
	c.Key = "cmk_2"
	_ = do(c, f, now)
	expect("installed again with a new key", "join", "report")
	dir = t.TempDir()
	if err := do(Config{API: s.URL}, f, now); err == nil {
		t.Error("no key, and no token")
	}
}

func TestNoRedirect(t *testing.T) {
	stolen := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { stolen = true }))
	defer other.Close()
	s := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer s.Close()
	if _, err := newClient(s.URL, "secret").post(context.Background(), "/x", nil); err == nil || stolen {
		t.Error("the token followed a redirect")
	}
}

// What this machine gives can be read, and is the same twice.
func TestThisMachine(t *testing.T) {
	f := collect(Config{})
	if f.Hostname == "" || f.System.Name == "" || f.Memory == 0 || f.Disk == 0 {
		t.Errorf("%+v", f)
	}
	if f.print() != collect(Config{}).print() {
		t.Error("the same machine gives two fingerprints")
	}
}

// Every path must be one that Windows accepts, or nobody can clone there.
func TestPaths(t *testing.T) {
	err := filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if strings.ContainsAny(d.Name(), `<>:"|?*\`) {
			t.Errorf("Windows can't have a file named %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
