package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"rockdev/internal/core"
	"rockdev/internal/i18n"
)

func networkRecoveryCommand(executable, action, id string) string {
	return "sudo '" + strings.ReplaceAll(executable, "'", "'\"'\"'") + "' network " + action + " " + id
}

func (a *App) networkManager() core.NetworkManager {
	if a.Network != nil {
		return *a.Network
	}
	return core.NetworkManager{StateDir: filepath.Join(a.Manager.Paths.StateDir, "network")}
}
func (a *App) networkCommand(ctx context.Context, args []string) error {
	s, err := a.Detect()
	if err != nil {
		return err
	}
	if err = s.ValidateNetwork(); err != nil {
		return err
	}
	n := a.networkManager()
	if len(args) == 1 && args[0] == "show" {
		out, err := n.List(ctx)
		if err == nil {
			fmt.Fprintln(a.Out, out)
		}
		return err
	}
	if len(args) == 2 && (args[0] == "confirm" || args[0] == "rollback") {
		if !a.CheckRoot() {
			return i18n.Errorf("此操作需要 root，请使用 sudo rockdev ...")
		}
		if args[0] == "confirm" {
			err = n.Confirm(ctx, args[1])
		} else {
			err = n.Rollback(ctx, args[1])
		}
		if err == nil {
			fmt.Fprintln(a.Out, a.tr("Network operation completed."))
		}
		return err
	}
	if len(args) == 0 || args[0] != "configure" {
		return i18n.Errorf("Use network show, configure, confirm <ID> or rollback <ID>")
	}
	fs := flag.NewFlagSet("network configure", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var c core.NetworkConfig
	var dns string
	var dry, yes, apply bool
	var timeout int
	fs.StringVar(&c.Device, "device", "", "")
	fs.StringVar(&c.Method, "method", "", "")
	fs.StringVar(&c.Address, "ipaddress", "", "")
	fs.StringVar(&c.Address, "ip", "", "")
	fs.StringVar(&c.Netmask, "netmask", "", "")
	fs.StringVar(&c.Gateway, "gateway", "", "")
	fs.StringVar(&dns, "dns", "", "")
	fs.BoolVar(&dry, "dry-run", false, "")
	fs.BoolVar(&yes, "yes", false, "")
	fs.BoolVar(&apply, "apply", false, "")
	fs.IntVar(&timeout, "timeout", 120, "")
	if err = fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return i18n.Errorf("Unexpected network command arguments")
	}
	if timeout < 60 || timeout > 600 {
		return i18n.Errorf("Rollback timeout must be between 60 and 600 seconds")
	}
	interactive := c.Device == "" || c.Method == ""
	if dry && interactive {
		return i18n.Errorf("Dry-run requires --device and --method; static mode also requires IP and DNS")
	}
	if !dry && !a.CheckRoot() {
		return i18n.Errorf("此操作需要 root，请使用 sudo rockdev ...")
	}
	read := func(label string) (string, error) {
		v, e := a.prompt(ctx, label)
		if errors.Is(e, io.EOF) {
			return "", i18n.Errorf("Network input ended; no changes made")
		}
		return v, e
	}
	if c.Device == "" {
		out, e := n.List(ctx)
		if e != nil {
			return e
		}
		fmt.Fprintln(a.Out, out)
		c.Device, err = read("Ethernet device: ")
		if err != nil {
			return err
		}
	}
	if c.Method == "" {
		c.Method, err = read("IPv4 method (static/dhcp): ")
		if err != nil {
			return err
		}
	}
	if interactive && c.Method == "static" {
		if c.Address == "" {
			c.Address, err = read("IPv4 address (IP or IP/prefix): ")
			if err != nil {
				return err
			}
		}
		if !strings.Contains(c.Address, "/") && c.Netmask == "" {
			c.Netmask, err = read("Netmask (255.255.255.0 or 24): ")
			if err != nil {
				return err
			}
		}
		if c.Gateway == "" {
			c.Gateway, err = read("Gateway (blank for no default gateway): ")
			if err != nil {
				return err
			}
		}
	}
	if interactive && dns == "" {
		dns, err = read("DNS IPv4 servers (comma separated; DHCP: blank uses automatic DNS): ")
		if err != nil {
			return err
		}
	}
	c.DNS = strings.FieldsFunc(dns, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	c, err = c.Normalize()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Out, a.tr("Network plan: device=%s method=%s address=%s gateway=%s DNS=%s\n"), c.Device, c.Method, c.Address, c.Gateway, strings.Join(c.DNS, ","))
	if dry {
		fmt.Fprintln(a.Out, a.tr("Preview only: no commands, files or network changes."))
		return nil
	}
	before, err := n.Inspect(ctx, c.Device)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Out, a.tr("Current profile: %s; IPv4 method=%s address=%s gateway=%s DNS=%s\n"), before.UUID, before.Values["ipv4.method"], before.Values["ipv4.addresses"], before.Values["ipv4.gateway"], before.Values["ipv4.dns"])
	if interactive && !apply {
		answer, e := read("Activate now? SSH may disconnect. Otherwise save for later activation. [y/N] ")
		if e != nil {
			return e
		}
		apply = strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
	}
	if apply {
		fmt.Fprintf(a.Out, a.tr("Activation may disconnect SSH. Confirm from the new IP within %d seconds or the original IPv4 configuration will be restored.\n"), timeout)
	} else {
		fmt.Fprintln(a.Out, a.tr("Save only: the active network is unchanged. The new settings take effect on next activation or reboot."))
	}
	if !yes {
		answer, e := read("Save this network configuration? [y/N] ")
		if e != nil {
			return e
		}
		if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
			fmt.Fprintln(a.Out, a.tr("已取消。"))
			return nil
		}
	}
	n.Prepared = func(id string) {
		executable, e := os.Executable()
		if e != nil {
			executable = "./rockdev"
		}
		fmt.Fprintf(a.Out, a.tr("Network backup ID: %s\n"), id)
		fmt.Fprintln(a.Out, "  "+networkRecoveryCommand(executable, "rollback", id))
		if apply {
			fmt.Fprintf(a.Out, a.tr("Check connectivity and DNS, then keep the change with: %s\n"), networkRecoveryCommand(executable, "confirm", id))
		}
	}
	id, err := n.Configure(ctx, before, c, apply, timeout)
	_ = id
	if err != nil {
		return err
	}
	return nil
}
