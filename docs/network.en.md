# IPv4 and DNS configuration

Network commands target CentOS 7/8 and Rocky Linux 8/9/10 on x86_64/aarch64, with NetworkManager installed and running. The selected standalone Ethernet device must already have an active connection. CentOS support is limited to these network commands; package deployment remains Rocky-only.

## Interactive setup

```sh
./rockdev network show
sudo ./rockdev network configure
```

Menu option 11 opens the same wizard. Enter the interface, `static` or `dhcp`, IPv4 address, netmask, gateway and DNS. Static addresses accept `192.0.2.10/24`, or an address plus a dotted netmask (`255.255.255.0`) or prefix length (`24`). Gateway may be blank for no default gateway. Static mode requires at least one IPv4 DNS server; separate multiple servers with commas or spaces.

`static` maps to NetworkManager's `ipv4.method=manual`; DHCP maps to `auto`. NetworkManager writes its own persistent configuration. Rockdev does not edit ifcfg, nmconnection or `/etc/resolv.conf` directly. It preserves existing IPv6, MTU and additional static routes.

## Command arguments

Replace these documentation addresses with available addresses permitted on your network.

```sh
# Validate and preview without reading devices, running nmcli, writing files or requiring root
./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10 --netmask 255.255.255.0 \
  --gateway 192.0.2.1 --dns 1.1.1.1,8.8.8.8 --dry-run

# Save the profile without activating it
sudo ./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10/24 --gateway 192.0.2.1 --dns 1.1.1.1

# Activate now; confirm separately within 180 seconds
sudo ./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10/24 --gateway 192.0.2.1 --dns 1.1.1.1 \
  --apply --timeout 180

# Obtain both address and DNS using DHCP
sudo ./rockdev network configure --device ens160 --method dhcp --apply

# DHCP address with explicit DNS
sudo ./rockdev network configure --device ens160 --method dhcp --dns 1.1.1.1,8.8.8.8
```

With full arguments, the default is save-only: the new settings take effect on the next activation or reboot. The wizard asks whether to activate immediately. `--yes` skips the save confirmation; it does not imply `--apply` or confirm connectivity afterward. Preview requires explicit device and method plus the necessary static settings, and does not open the wizard.

## Confirmation and recovery

Before changing the connection, the CLI prints the existing settings, plan, backup ID and recovery commands. Backups live in `/var/lib/rockdev/network/<ID>/` with directory mode 0700 and data file mode 0600. They cover the IPv4 method, addresses, gateway, DNS and automatic DNS policy edited by this feature.

Immediate activation requires systemd, `systemd-run`, `systemctl`, `busctl` (systemd 218+) and util-linux `flock`, with NetworkManager 1.2 or newer. Early CentOS 7 installations may need those components updated first. The recovery baseline comes from the actually applied NetworkManager connection through D-Bus, so a saved but inactive profile cannot replace the previously working configuration during automatic recovery. Failure to read it prevents changes. Extended DNS syntax, such as DoT server names, is rejected for immediate activation to avoid losing it during recovery.

Rockdev arms and checks an independent systemd timer before modifying the profile. A timer failure prevents the change. Timeout defaults to 120 seconds and accepts 60–600 seconds, with a one-second scheduling window; system load and reactivation can add delay.

If SSH disconnects, reconnect to the new address, check connectivity, required services and DNS, and run the command printed before activation:

```sh
sudo ./rockdev network confirm <ID>
```

Without confirmation, the timer attempts to restore and activate the original applied IPv4 configuration. It survives SSH and CLI termination. A failed restoration is retried every 30 seconds; inspect `journalctl -u rockdev-net-<ID>.service`. The backup remains available after confirmation:

```sh
sudo ./rockdev network rollback <ID>
```

Manual rollback also activates the restored profile when undoing save-only changes, and may briefly interrupt the network. Restoring an older backup overwrites subsequent edits to the covered IPv4 fields. A different pending transaction must be resolved before restoring an older ID.

Transient timers disappear on reboot. Do not reboot while a change is pending; this mechanism is not a machine snapshot or power-loss recovery. Keep console access for remote changes. Input validation checks formats and subnet relationships, but does not detect duplicate addresses or prove reachability.

Only one configured IPv4 address and standalone Ethernet profiles are supported. Existing multiple addresses are replaced with the one entered. Loopback, bridges, bonds, VLANs, member ports and devices without an active NetworkManager profile are refused. Rockdev does not take over unmanaged devices, install dependencies or restart network services. DNS is connection-specific; other connections, VPNs, global policies and resolved configuration can affect the resolver's final selection.

CentOS 7/8 are end-of-life; this feature does not restore security maintenance. Unit tests are not proof that every OS minor version or ARM64 machine was tested. See the release's test report for actual evidence.

References: [Rocky NetworkManager guide](https://docs.rockylinux.org/gemstones/network/network_manager/), [nmcli manual](https://networkmanager.dev/docs/api/latest/nmcli.html).
