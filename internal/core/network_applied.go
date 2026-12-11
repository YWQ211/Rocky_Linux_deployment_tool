package core

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

// busctl's typed, text wire representation is available on systemd 219 (CentOS 7).
// We decode the signatures rather than searching text, since user-defined names may
// contain arbitrary strings. Unsupported/malformed replies fail before mutation.
type busValue struct {
	signature, scalar string
	items             []busValue
}
type busReader struct {
	tokens []string
	at     int
}

func busTokens(raw string) ([]string, error) {
	var out []string
	for i := 0; i < len(raw); {
		if unicode.IsSpace(rune(raw[i])) {
			i++
			continue
		}
		start := i
		if raw[i] == '"' {
			i++
			for i < len(raw) {
				if raw[i] == '\\' {
					i += 2
					continue
				}
				if raw[i] == '"' {
					i++
					break
				}
				i++
			}
			if i > len(raw) {
				return nil, fmt.Errorf("truncated busctl string")
			}
			value, err := strconv.Unquote(raw[start:i])
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		} else {
			for i < len(raw) && !unicode.IsSpace(rune(raw[i])) {
				i++
			}
			out = append(out, raw[start:i])
		}
	}
	return out, nil
}
func busType(sig string) (string, string, error) {
	if len(sig) == 0 {
		return "", "", fmt.Errorf("empty D-Bus signature")
	}
	end := 1
	switch sig[0] {
	case 'a':
		child, _, err := busType(sig[1:])
		if err != nil {
			return "", "", err
		}
		end += len(child)
	case '(', '{':
		close := byte(')')
		if sig[0] == '{' {
			close = '}'
		}
		for end < len(sig) && sig[end] != close {
			child, _, err := busType(sig[end:])
			if err != nil {
				return "", "", err
			}
			end += len(child)
		}
		if end >= len(sig) {
			return "", "", fmt.Errorf("unterminated D-Bus signature")
		}
		end++
	default:
		if !strings.ContainsRune("ybnqiuxtdsogvh", rune(sig[0])) {
			return "", "", fmt.Errorf("unsupported D-Bus signature")
		}
	}
	return sig[:end], sig[end:], nil
}
func (r *busReader) next() (string, error) {
	if r.at >= len(r.tokens) {
		return "", fmt.Errorf("truncated busctl reply")
	}
	s := r.tokens[r.at]
	r.at++
	return s, nil
}
func (r *busReader) read(sig string, depth int) (busValue, error) {
	v := busValue{signature: sig}
	if depth > 24 {
		return v, fmt.Errorf("D-Bus nesting too deep")
	}
	switch sig[0] {
	case 'a':
		count, err := r.next()
		if err != nil {
			return v, err
		}
		n, err := strconv.Atoi(count)
		if err != nil || n < 0 || n > 10000 {
			return v, fmt.Errorf("invalid D-Bus array length")
		}
		for i := 0; i < n; i++ {
			child, err := r.read(sig[1:], depth+1)
			if err != nil {
				return v, err
			}
			v.items = append(v.items, child)
		}
	case '(', '{':
		inner := sig[1 : len(sig)-1]
		for inner != "" {
			childType, rest, err := busType(inner)
			if err != nil {
				return v, err
			}
			child, err := r.read(childType, depth+1)
			if err != nil {
				return v, err
			}
			v.items = append(v.items, child)
			inner = rest
		}
	case 'v':
		inner, err := r.next()
		if err != nil {
			return v, err
		}
		valid, rest, err := busType(inner)
		if err != nil || rest != "" {
			return v, fmt.Errorf("invalid D-Bus variant")
		}
		return r.read(valid, depth+1)
	default:
		var err error
		v.scalar, err = r.next()
		if err != nil {
			return v, err
		}
	}
	return v, nil
}
func (v busValue) get(key string) busValue {
	for _, entry := range v.items {
		if len(entry.items) == 2 && entry.items[0].scalar == key {
			return entry.items[1]
		}
	}
	return busValue{}
}

func decodeAppliedIPv4(raw string) (map[string]string, error) {
	tokens, err := busTokens(raw)
	if err != nil {
		return nil, err
	}
	r := busReader{tokens: tokens}
	signature, err := r.next()
	if err != nil || signature != "a{sa{sv}}t" {
		return nil, fmt.Errorf("unexpected GetAppliedConnection signature")
	}
	v, err := r.read("a{sa{sv}}", 0)
	if err != nil {
		return nil, err
	}
	if _, err = r.read("t", 0); err != nil || r.at != len(r.tokens) {
		return nil, fmt.Errorf("invalid applied connection reply")
	}
	ipv4 := v.get("ipv4")
	method := ipv4.get("method").scalar
	if method != "auto" && method != "manual" {
		return nil, fmt.Errorf("unsupported applied IPv4 method %q", method)
	}
	values := map[string]string{"ipv4.method": method, "ipv4.addresses": "", "ipv4.gateway": ipv4.get("gateway").scalar, "ipv4.dns": "", "ipv4.ignore-auto-dns": "no"}
	if ipv4.get("ignore-auto-dns").scalar == "true" {
		values["ipv4.ignore-auto-dns"] = "yes"
	}
	var addresses, dns []string
	for _, item := range ipv4.get("address-data").items {
		ip, err := netip.ParseAddr(item.get("address").scalar)
		if err != nil || !ip.Is4() {
			return nil, fmt.Errorf("invalid applied IPv4 address")
		}
		bits, err := strconv.Atoi(item.get("prefix").scalar)
		if err != nil || bits < 0 || bits > 32 {
			return nil, fmt.Errorf("invalid applied IPv4 prefix")
		}
		addresses = append(addresses, netip.PrefixFrom(ip, bits).String())
	}
	if method == "manual" && len(addresses) == 0 {
		return nil, fmt.Errorf("applied static IPv4 has no address-data")
	}
	for _, item := range ipv4.get("dns").items {
		n, err := strconv.ParseUint(item.scalar, 10, 32)
		if err != nil {
			return nil, err
		}
		var b [4]byte
		binary.NativeEndian.PutUint32(b[:], uint32(n))
		dns = append(dns, netip.AddrFrom4(b).String())
	}
	if fullDNS := ipv4.get("dns-data"); fullDNS.signature != "" {
		if fullDNS.signature != "as" {
			return nil, fmt.Errorf("unsupported applied dns-data type")
		}
		dns = nil
		for _, item := range fullDNS.items {
			ip, err := netip.ParseAddr(item.scalar)
			if err != nil || !ip.Is4() {
				return nil, fmt.Errorf("extended DNS configuration requires manual network changes")
			}
			dns = append(dns, ip.String())
		}
	}
	values["ipv4.addresses"], values["ipv4.dns"] = strings.Join(addresses, ","), strings.Join(dns, ",")
	return values, nil
}
func (n NetworkManager) appliedIPv4(ctx context.Context, device string) (map[string]string, error) {
	path, err := n.call(ctx, "nmcli", "-t", "--escape", "no", "-f", "GENERAL.DBUS-PATH", "device", "show", device)
	if err != nil {
		return nil, err
	}
	path = strings.TrimPrefix(strings.TrimSpace(path), "GENERAL.DBUS-PATH:")
	const prefix = "/org/freedesktop/NetworkManager/Devices/"
	if !strings.HasPrefix(path, prefix) {
		return nil, fmt.Errorf("invalid NetworkManager device path")
	}
	if _, err = strconv.ParseUint(strings.TrimPrefix(path, prefix), 10, 32); err != nil {
		return nil, err
	}
	raw, err := n.call(ctx, "busctl", "--system", "call", "org.freedesktop.NetworkManager", path, "org.freedesktop.NetworkManager.Device", "GetAppliedConnection", "u", "0")
	if err != nil {
		return nil, err
	}
	return decodeAppliedIPv4(raw)
}
