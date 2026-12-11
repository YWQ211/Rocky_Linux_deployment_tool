package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNetworkPlatformScope(t *testing.T) {
	for _, tc := range []struct {
		id, major string
		ok        bool
	}{
		{"centos", "7", true}, {"centos", "8", true}, {"rocky", "8", true}, {"rocky", "9", true}, {"rocky", "10", true},
		{"centos", "9", false}, {"rocky", "7", false}, {"ubuntu", "24", false},
	} {
		s := System{OS: "linux", ID: tc.id, Major: tc.major, Arch: "x86_64"}
		if err := s.ValidateNetwork(); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
		if tc.id == "centos" && s.Validate() == nil {
			t.Fatal("network support enabled Rocky package operations on CentOS")
		}
	}
}

func TestIPv4NetworkValidation(t *testing.T) {
	valid := NetworkConfig{Device: "ens160", Method: "static", Address: "192.0.2.10", Netmask: "255.255.255.0", Gateway: "192.0.2.1", DNS: []string{"1.1.1.1", "8.8.8.8"}}
	n, err := valid.Normalize()
	if err != nil || n.Address != "192.0.2.10/24" {
		t.Fatal(n, err)
	}
	for _, tc := range []struct {
		name string
		edit func(*NetworkConfig)
	}{
		{"noncontiguous", func(c *NetworkConfig) { c.Netmask = "255.0.255.0" }},
		{"network", func(c *NetworkConfig) { c.Address = "192.0.2.0" }},
		{"broadcast", func(c *NetworkConfig) { c.Address = "192.0.2.255" }},
		{"offlink", func(c *NetworkConfig) { c.Gateway = "192.0.3.1" }},
		{"same gateway", func(c *NetworkConfig) { c.Gateway = c.Address }},
		{"bad dns", func(c *NetworkConfig) { c.DNS = []string{"1.1.1.1;id"} }},
		{"ipv6", func(c *NetworkConfig) { c.Address = "::1" }},
		{"option device", func(c *NetworkConfig) { c.Device = "--help" }},
		{"cidr conflict", func(c *NetworkConfig) { c.Address = "192.0.2.10/25" }},
		{"missing dns", func(c *NetworkConfig) { c.DNS = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := valid
			tc.edit(&c)
			if _, err := c.Normalize(); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
	if _, err := (NetworkConfig{Device: "eth0", Method: "dhcp"}).Normalize(); err != nil {
		t.Fatal(err)
	}
	if _, err := (NetworkConfig{Device: "eth0", Method: "dhcp", Address: "192.0.2.1"}).Normalize(); err == nil {
		t.Fatal("silently ignored static flag")
	}
	if _, err := (NetworkConfig{Device: "eth0", Method: "static", Address: "192.0.2.10/31", DNS: []string{"1.1.1.1"}}).Normalize(); err != nil {
		t.Fatal(err)
	}
}

type networkCalls struct {
	calls  []Command
	fail   string
	values map[string]string
}

func (f *networkCalls) Call(_ context.Context, c Command) (string, error) {
	f.calls = append(f.calls, c)
	if f.fail != "" && strings.Contains(c.String(), f.fail) {
		return "", errors.New("fixture failure")
	}
	s := c.String()
	if strings.Contains(s, "GENERAL.DBUS-PATH") {
		return "GENERAL.DBUS-PATH:/org/freedesktop/NetworkManager/Devices/2", nil
	}
	if c.Name == "busctl" {
		return `a{sa{sv}}t 1 "ipv4" 1 "method" s "auto" 1`, nil
	}
	if strings.Contains(s, "connection modify") && f.values != nil {
		for i := 0; i < len(c.Args)-1; i++ {
			for _, field := range networkIPv4Fields {
				if c.Args[i] == field {
					f.values[field] = c.Args[i+1]
				}
			}
		}
	}
	if f.values != nil && strings.Contains(s, "-f ipv4.") {
		for _, field := range networkIPv4Fields {
			if strings.Contains(s, "-f "+field+" ") {
				return field + ":" + f.values[field] + "\n", nil
			}
		}
	}
	switch {
	case strings.Contains(s, "UUID,DEVICE"):
		return "12345678-1234-1234-1234-123456789abc:ens160\n", nil
	case strings.Contains(s, "connection.type"):
		return "connection.type:802-3-ethernet\n", nil
	case strings.Contains(s, "connection.master"):
		return "connection.master:\n", nil
	case strings.Contains(s, "ipv4.method"):
		return "ipv4.method:auto\n", nil
	case strings.Contains(s, "ipv4.ignore-auto-dns"):
		return "ipv4.ignore-auto-dns:no\n", nil
	case strings.Contains(s, "-f ipv4."):
		for _, field := range networkIPv4Fields {
			if strings.Contains(s, "-f "+field+" ") {
				return field + ":\n", nil
			}
		}
	}
	return "", nil
}
func TestNetworkInspectRejectsUnsafeConnections(t *testing.T) {
	f := &networkCalls{}
	n := NetworkManager{Client: f, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	s, err := n.Inspect(context.Background(), "ens160")
	if err != nil || s.UUID != "12345678-1234-1234-1234-123456789abc" {
		t.Fatal(s, err)
	}
	if _, err = n.Inspect(context.Background(), "eth1"); err == nil {
		t.Fatal("accepted inactive device")
	}
}
func TestNetworkTimerArmedBeforeMutation(t *testing.T) {
	f := &networkCalls{fail: "systemd-run"}
	n := NetworkManager{Client: f, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	c, _ := (NetworkConfig{Device: "ens160", Method: "dhcp"}).Normalize()
	s, err := n.Inspect(context.Background(), c.Device)
	if err != nil {
		t.Fatal(err)
	}
	_, err = n.Configure(context.Background(), s, c, true, 120)
	if err == nil {
		t.Fatal("timer failure ignored")
	}
	for _, call := range f.calls {
		if strings.Contains(call.String(), "connection modify") || strings.Contains(call.String(), "connection up") {
			t.Fatal("changed network without timer", call)
		}
	}
}
func TestStageDoesNotActivateOrArmTimer(t *testing.T) {
	f := &networkCalls{}
	n := NetworkManager{Client: f, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	c, _ := (NetworkConfig{Device: "ens160", Method: "dhcp"}).Normalize()
	s, err := n.Inspect(context.Background(), c.Device)
	if err != nil {
		t.Fatal(err)
	}
	id, err := n.Configure(context.Background(), s, c, false, 120)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	for _, call := range f.calls {
		if strings.Contains(call.String(), "connection up") || call.Name == "systemd-run" {
			t.Fatal(call)
		}
	}
}
func testNetworkLock(dir string) (func(), error) { return func() {}, nil }

func networkTestStateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestNetworkApplyAnnouncesRecoveryAndArmsBeforeActivation(t *testing.T) {
	f := &networkCalls{values: map[string]string{"ipv4.method": "auto", "ipv4.ignore-auto-dns": "no"}}
	n := NetworkManager{Client: f, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	before, err := n.Inspect(context.Background(), "ens160")
	if err != nil {
		t.Fatal(err)
	}
	n.Prepared = func(id string) {
		if !networkToken.MatchString(id) {
			t.Fatal(id)
		}
		for _, call := range f.calls {
			if strings.Contains(call.String(), "connection modify") {
				t.Fatal("announced ID too late")
			}
		}
	}
	id, err := n.Configure(context.Background(), before, NetworkConfig{Device: "ens160", Method: "dhcp", DNS: []string{"1.1.1.1"}}, true, 120)
	if err != nil {
		t.Fatal(err)
	}
	armed, modified := false, false
	for _, call := range f.calls {
		if call.Name == "systemctl" && strings.Contains(call.String(), "is-active") {
			armed = true
		}
		if strings.Contains(call.String(), "connection modify") {
			if !armed {
				t.Fatal("mutated before verified timer")
			}
			modified = true
		}
		if strings.Contains(call.String(), "connection up") && !modified {
			t.Fatal("activated before configuring")
		}
	}
	if _, err = os.Stat(filepath.Join(n.StateDir, id, "pending")); err != nil {
		t.Fatal(err)
	}
	if _, err = n.Configure(context.Background(), before, NetworkConfig{Device: "ens160", Method: "dhcp"}, true, 120); err == nil {
		t.Fatal("overlapping update accepted")
	}
	if err = n.Confirm(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(n.StateDir, id, "confirmed")); err != nil {
		t.Fatal(err)
	}
	if err = n.Confirm(context.Background(), id); err == nil {
		t.Fatal("duplicate confirm accepted")
	}
}
func TestNetworkActivationFailureRetainsRollback(t *testing.T) {
	f := &networkCalls{fail: "connection up"}
	n := NetworkManager{Client: f, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	s, _ := n.Inspect(context.Background(), "ens160")
	id, err := n.Configure(context.Background(), s, NetworkConfig{Device: "ens160", Method: "dhcp"}, true, 120)
	if err == nil {
		t.Fatal("activation failure ignored")
	}
	if _, err = os.Stat(filepath.Join(n.StateDir, id, "pending")); err != nil {
		t.Fatal("lost pending marker", err)
	}
	script, err := os.ReadFile(filepath.Join(n.StateDir, id, "rollback.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "flock -x 9") || !strings.Contains(string(script), "'ipv4.method' 'auto'") {
		t.Fatal(string(script))
	}
}
func TestNetworkRestoreRefusesInvalidAndSymlinkBackups(t *testing.T) {
	n := NetworkManager{Client: &networkCalls{}, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	for _, id := range []string{"../escape", "--help", "", "ab"} {
		if err := n.Rollback(context.Background(), id); err == nil {
			t.Fatal(id)
		}
	}
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(n.StateDir, strings.Repeat("a", 24))); err != nil {
		t.Fatal(err)
	}
	if err := n.Rollback(context.Background(), strings.Repeat("a", 24)); err == nil {
		t.Fatal("symlink backup accepted")
	}
}

func TestAppliedIPv4DecodingAndRollbackUsesLiveNotStaged(t *testing.T) {
	raw := `a{sa{sv}}t 2 "connection" 1 "id" s "some ipv4 name" "ipv4" 5 "method" s "manual" "address-data" aa{sv} 1 2 "address" s "192.0.2.10" "prefix" u 24 "gateway" s "192.0.2.1" "dns" au 1 16843009 "ignore-auto-dns" b true 8`
	got, err := decodeAppliedIPv4(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got["ipv4.addresses"] != "192.0.2.10/24" || got["ipv4.dns"] != "1.1.1.1" || got["ipv4.ignore-auto-dns"] != "yes" {
		t.Fatal(got)
	}
	for _, bad := range []string{"", `a{sa{sv}}t 1 "ipv4" 1 "method" s "manual" 1`, raw + " trailing", `a{sa{sv}}t 10001`} {
		if _, err := decodeAppliedIPv4(bad); err == nil {
			t.Fatal("bad reply accepted", bad)
		}
	}
	// Saved B is static, but the actually applied connection A is still DHCP.
	f := &networkCalls{values: map[string]string{"ipv4.method": "manual", "ipv4.addresses": "192.0.2.99/24", "ipv4.dns": "1.1.1.1", "ipv4.ignore-auto-dns": "yes"}}
	n := NetworkManager{Client: f, StateDir: networkTestStateDir(t), Locker: testNetworkLock}
	before, err := n.Inspect(context.Background(), "ens160")
	if err != nil {
		t.Fatal(err)
	}
	id, err := n.Configure(context.Background(), before, NetworkConfig{Device: "ens160", Method: "dhcp"}, true, 120)
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(n.StateDir, id, "rollback.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "'ipv4.method' 'auto'") || strings.Contains(string(script), "192.0.2.99") {
		t.Fatal("restoring staged B instead of live A", string(script))
	}
}

func TestAppliedDNSDataPreservedOrRejectedBeforeMutation(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		fail      bool
	}{
		{`a{sa{sv}}t 1 "ipv4" 2 "method" s "auto" "dns-data" as 2 "1.1.1.1" "8.8.8.8" 1`, "1.1.1.1,8.8.8.8", false},
		{`a{sa{sv}}t 1 "ipv4" 3 "method" s "auto" "dns" au 1 16843009 "dns-data" as 1 "9.9.9.9" 1`, "9.9.9.9", false},
		{`a{sa{sv}}t 1 "ipv4" 2 "method" s "auto" "dns-data" as 1 "1.1.1.1#cloudflare-dns.com" 1`, "", true},
	} {
		got, err := decodeAppliedIPv4(tc.raw)
		if (err != nil) != tc.fail {
			t.Fatal(got, err)
		}
		if err == nil && got["ipv4.dns"] != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}
