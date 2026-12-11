package cli

import (
	"context"
	"rockdev/internal/core"
	"strings"
	"testing"
)

func TestNetworkDryRunCentOSNoDependencies(t *testing.T) {
	a, out := testApp("")
	a.Detect = func() (core.System, error) {
		return core.System{OS: "linux", ID: "centos", Major: "7", Arch: "x86_64"}, nil
	}
	a.CheckRoot = func() bool { return false }
	a.HasDNF = func() bool { panic("network must not require DNF") }
	err := a.Run(context.Background(), []string{"network", "configure", "--device", "ens160", "--method", "static", "--ipaddress", "192.0.2.10", "--netmask", "255.255.255.0", "--gateway", "192.0.2.1", "--dns", "1.1.1.1,8.8.8.8", "--dry-run"})
	if err != nil || !strings.Contains(out.String(), "192.0.2.10/24") {
		t.Fatal(err, out.String())
	}
}
func TestNetworkRejectsInvalidBeforeAccess(t *testing.T) {
	for _, flags := range [][]string{
		{"--device", "ens160", "--method", "static", "--ipaddress", "192.0.2.10", "--netmask", "255.0.255.0", "--dns", "1.1.1.1", "--dry-run"},
		{"--device", "eth0", "--method", "dhcp", "--apply", "--timeout", "2", "--dry-run"},
		{"--device", "eth0", "--method", "dhcp", "--update", "--dry-run"},
	} {
		a, _ := testApp("")
		if err := a.Run(context.Background(), append([]string{"network", "configure"}, flags...)); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestNetworkRecoveryCommandIncludesQuotedExecutable(t *testing.T) {
	got := networkRecoveryCommand("/opt/my tools/rockdev's", "confirm", "abc")
	if got != "sudo '/opt/my tools/rockdev'\"'\"'s' network confirm abc" {
		t.Fatal(got)
	}
}
