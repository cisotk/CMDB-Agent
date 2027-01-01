// The CISOTK CMDB agent tells CISOTK what a computer is: its name, its system,
// its hardware and its programs. It runs once and stops; the system starts it
// again every hour. See README.md.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
)

var version = "dev"

func main() {
	conf := flag.String("config", confFile, "settings file")
	dir := flag.String("state", stateDir, "folder for the agent's own file")
	show := flag.Bool("show", false, "print what would be sent, and send nothing")
	about := flag.Bool("version", false, "print the version")
	units := flag.Bool("height", false, "print the height in a rack, for the installer (Linux, root)")
	flag.Parse()
	switch {
	case *units:
		fmt.Println(rackUnits())
	case *about:
		fmt.Println(version)
	case *show:
		c, err := readConfig(*conf)
		if err != nil && !os.IsNotExist(err) { // it also works before the installation
			fail(err)
		}
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", "  ")
		if err := e.Encode(collect(c)); err != nil {
			fail(err)
		}
	default:
		c, err := readConfig(*conf)
		if err == nil {
			err = c.checkAPI()
		}
		if err != nil {
			fail(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		said, err := report(ctx, c, *dir, collect(c), time.Now())
		if err != nil {
			fail(err)
		}
		fmt.Println(said)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "cmdb-agent:", err)
	os.Exit(1)
}
