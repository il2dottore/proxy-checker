// Command intelgen writes the tiny GeoLite2-style City and ASN databases the
// testenv worker needs, covering the testenv networks, so the worker starts
// without a MaxMind download.
package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: intelgen <output dir>")
		os.Exit(2)
	}
	nets := []string{"172.31.72.0/24", "fd00:7072::/64"}
	name := func(s string) mmdbtype.Map { return mmdbtype.Map{"en": mmdbtype.String(s)} }
	city := mmdbtype.Map{
		"country":      mmdbtype.Map{"iso_code": mmdbtype.String("DE"), "names": name("Germany")},
		"subdivisions": mmdbtype.Slice{mmdbtype.Map{"names": name("Berlin")}},
		"city":         mmdbtype.Map{"names": name("Berlin")},
	}
	asn := mmdbtype.Map{
		"autonomous_system_number":       mmdbtype.Uint32(64500),
		"autonomous_system_organization": mmdbtype.String("Testenv Net"),
	}
	for file, w := range map[string]struct {
		dbType string
		rec    mmdbtype.Map
	}{
		"GeoLite2-City.mmdb": {"GeoLite2-City", city},
		"GeoLite2-ASN.mmdb":  {"GeoLite2-ASN", asn},
	} {
		if err := write(filepath.Join(os.Args[1], file), w.dbType, nets, w.rec); err != nil {
			fmt.Fprintln(os.Stderr, "intelgen:", err)
			os.Exit(1)
		}
	}
}

func write(path, dbType string, nets []string, rec mmdbtype.Map) error {
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: dbType, IncludeReservedNetworks: true, RecordSize: 28})
	if err != nil {
		return err
	}
	for _, cidr := range nets {
		_, n, err := net.ParseCIDR(cidr)
		if err != nil {
			return err
		}
		if err := tree.Insert(n, rec); err != nil {
			return err
		}
	}
	// Write to a temporary name and rename, so a reader never sees half a file.
	tmp := path + ".tmp"
	f, err := os.Create(tmp) //nolint:gosec // operator-supplied output dir
	if err != nil {
		return err
	}
	if _, err := tree.WriteTo(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // read by the unprivileged worker
		return err
	}
	return os.Rename(tmp, path) //nolint:gosec // operator-supplied output dir
}
