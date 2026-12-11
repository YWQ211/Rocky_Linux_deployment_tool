package core

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"rockdev/internal/i18n"
)

// Network operations have their own platform gate. Package operations remain Rocky-only.
func (s System) ValidateNetwork() error {
	ok := s.ID == "rocky" && (s.Major == "8" || s.Major == "9" || s.Major == "10")
	ok = ok || s.ID == "centos" && (s.Major == "7" || s.Major == "8")
	if s.OS != "linux" || !ok || (s.Arch != "x86_64" && s.Arch != "aarch64") {
		return i18n.Errorf("Network configuration requires CentOS 7/8 or Rocky 8/9/10, x86_64/aarch64; got %s/%s/%s/%s", s.OS, s.ID, s.Major, s.Arch)
	}
	return nil
}

type NetworkConfig struct {
	Device, Method, Address, Netmask, Gateway string
	DNS                                       []string
}

var networkDevice = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$`)
var networkUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

func usableIPv4(raw string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(raw)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip == netip.MustParseAddr("255.255.255.255") {
		return netip.Addr{}, i18n.Errorf("Invalid unicast IPv4 address: %s", raw)
	}
	return ip, nil
}

func (c NetworkConfig) Normalize() (NetworkConfig, error) {
	if !networkDevice.MatchString(c.Device) || c.Device == "lo" {
		return c, i18n.Errorf("Invalid Ethernet device: %s", c.Device)
	}
	if c.Method != "static" && c.Method != "dhcp" {
		return c, i18n.Errorf("Network method must be static or dhcp")
	}
	seen := map[string]bool{}
	dns := []string{}
	for _, raw := range c.DNS {
		ip, err := usableIPv4(raw)
		if err != nil {
			return c, err
		}
		if !seen[ip.String()] {
			dns = append(dns, ip.String())
			seen[ip.String()] = true
		}
	}
	c.DNS = dns
	if c.Method == "dhcp" {
		if c.Address != "" || c.Netmask != "" || c.Gateway != "" {
			return c, i18n.Errorf("DHCP cannot be combined with static IP, netmask or gateway")
		}
		return c, nil
	}
	if len(c.DNS) == 0 {
		return c, i18n.Errorf("Static IPv4 requires at least one DNS server")
	}
	bits := -1
	ipText := c.Address
	if strings.Contains(ipText, "/") {
		p, err := netip.ParsePrefix(ipText)
		if err != nil || !p.Addr().Is4() {
			return c, i18n.Errorf("Invalid IPv4 prefix: %s", ipText)
		}
		bits, ipText = p.Bits(), p.Addr().String()
	}
	ip, err := usableIPv4(ipText)
	if err != nil {
		return c, err
	}
	if c.Netmask != "" {
		maskBits, err := strconv.Atoi(strings.TrimPrefix(c.Netmask, "/"))
		if err != nil {
			maskIP := net.ParseIP(c.Netmask).To4()
			if maskIP == nil {
				return c, i18n.Errorf("Invalid contiguous IPv4 netmask: %s", c.Netmask)
			}
			var total int
			maskBits, total = net.IPMask(maskIP).Size()
			if total != 32 {
				return c, i18n.Errorf("Invalid contiguous IPv4 netmask: %s", c.Netmask)
			}
		}
		if maskBits < 1 || maskBits > 32 || (bits >= 0 && bits != maskBits) {
			return c, i18n.Errorf("Netmask conflicts with IPv4 prefix or is outside 1..32")
		}
		bits = maskBits
	}
	if bits < 1 || bits > 32 {
		return c, i18n.Errorf("Provide a netmask or an IPv4 CIDR prefix (1..32)")
	}
	prefix := netip.PrefixFrom(ip, bits)
	isEdge := func(a netip.Addr) bool {
		if bits >= 31 {
			return false
		}
		if a == prefix.Masked().Addr() {
			return true
		}
		v, base := a.As4(), prefix.Masked().Addr().As4()
		mask := net.CIDRMask(bits, 32)
		for i := range v {
			if v[i] != base[i]|^mask[i] {
				return false
			}
		}
		return true
	}
	if isEdge(ip) {
		return c, i18n.Errorf("IP address is the subnet network or broadcast address")
	}
	if c.Gateway != "" {
		gw, err := usableIPv4(c.Gateway)
		if err != nil {
			return c, err
		}
		if gw == ip || !prefix.Contains(gw) || isEdge(gw) {
			return c, i18n.Errorf("Gateway must be a different host in the same subnet")
		}
	}
	c.Address, c.Netmask = prefix.String(), ""
	return c, nil
}

// NetworkClient separates machine-readable stdout from diagnostics. No shell parses input.
type NetworkClient interface {
	Call(context.Context, Command) (string, error)
}
type NetworkExec struct{}

func (NetworkExec) Call(ctx context.Context, c Command) (string, error) {
	child, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	cmd := exec.CommandContext(child, c.Name, c.Args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	var out, diagnostic bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", c.Name, err, strings.TrimSpace(diagnostic.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

var networkIPv4Fields = []string{"ipv4.method", "ipv4.addresses", "ipv4.gateway", "ipv4.dns", "ipv4.ignore-auto-dns"}

type NetworkSnapshot struct {
	Device, UUID string
	Values       map[string]string
}
type NetworkManager struct {
	Client   NetworkClient
	StateDir string
	// Locker is injectable for portable tests; production uses the kernel lock.
	Locker func(string) (func(), error)
	// Prepared announces recovery commands before a network change can sever SSH.
	Prepared func(string)
}

func (n NetworkManager) call(ctx context.Context, name string, args ...string) (string, error) {
	client := n.Client
	if client == nil {
		client = NetworkExec{}
	}
	return client.Call(ctx, Command{Name: name, Args: args})
}
func (n NetworkManager) List(ctx context.Context) (string, error) {
	return n.call(ctx, "nmcli", "-f", "DEVICE,TYPE,STATE,CONNECTION", "device", "status")
}
func (n NetworkManager) field(ctx context.Context, uuid, key string) (string, error) {
	s, err := n.call(ctx, "nmcli", "-t", "--escape", "no", "-f", key, "connection", "show", "uuid", uuid)
	if err != nil {
		return "", err
	}
	prefix := key + ":"
	if !strings.HasPrefix(s, prefix) || strings.Contains(strings.TrimSpace(s), "\n") {
		return "", i18n.Errorf("Unexpected nmcli output for %s", key)
	}
	s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	if s == "--" {
		s = ""
	}
	return s, nil
}
func (n NetworkManager) Inspect(ctx context.Context, device string) (NetworkSnapshot, error) {
	s := NetworkSnapshot{Device: device, Values: map[string]string{}}
	if !networkDevice.MatchString(device) || device == "lo" {
		return s, i18n.Errorf("Invalid Ethernet device: %s", device)
	}
	active, err := n.call(ctx, "nmcli", "-t", "--escape", "no", "-f", "UUID,DEVICE", "connection", "show", "--active")
	if err != nil {
		return s, err
	}
	for _, line := range strings.Split(strings.TrimSpace(active), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 && parts[1] == device && networkUUID.MatchString(parts[0]) {
			if s.UUID != "" {
				return s, i18n.Errorf("Multiple active profiles on device; configure it manually")
			}
			s.UUID = parts[0]
		}
	}
	if s.UUID == "" {
		return s, i18n.Errorf("Select a device with an active NetworkManager Ethernet profile")
	}
	typeName, err := n.field(ctx, s.UUID, "connection.type")
	if err != nil {
		return s, err
	}
	master, err := n.field(ctx, s.UUID, "connection.master")
	if err != nil {
		return s, err
	}
	if typeName != "802-3-ethernet" || master != "" {
		return s, i18n.Errorf("Only standalone Ethernet profiles are supported; bridges, bonds, VLANs and ports require manual configuration")
	}
	for _, key := range networkIPv4Fields {
		s.Values[key], err = n.field(ctx, s.UUID, key)
		if err != nil {
			return s, err
		}
	}
	return s, nil
}

func (c NetworkConfig) Properties() []string {
	method, ignore := "manual", "yes"
	if c.Method == "dhcp" {
		method = "auto"
		if len(c.DNS) == 0 {
			ignore = "no"
		}
	}
	return []string{"ipv4.method", method, "ipv4.addresses", c.Address, "ipv4.gateway", c.Gateway, "ipv4.dns", strings.Join(c.DNS, ","), "ipv4.ignore-auto-dns", ignore}
}
