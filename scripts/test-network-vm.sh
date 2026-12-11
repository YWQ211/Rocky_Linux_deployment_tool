#!/bin/bash
# Integration test on a disposable veth + DHCP namespace; never alters a business NIC.
set -euo pipefail
export LC_ALL=C LANG=C
cd "$(dirname "$0")/.."
bin=$PWD/dist/rockdev-network-test
base=$PWD/dist/network-vm-evidence
dev=rdtest0
peer=rdpeer0
ns=rdnettest
profile=rockdev-network-test
mkdir -p "$base"
test "$(id -u)" = 0
for command in nmcli busctl ip dnsmasq systemd-run flock; do command -v "$command" >/dev/null; done
test -x "$bin"
if ip link show "$dev" >/dev/null 2>&1 || ip netns list | grep -q "^$ns\b" || nmcli -g connection.id con show "$profile" >/dev/null 2>&1; then
    echo 'Test resources already exist; refusing to replace them.' >&2; exit 1
fi
if ip route show | grep -q '198\.18\.77\.'; then echo 'Test subnet is already in use.' >&2; exit 1; fi
main_uuid=$(nmcli -t -f UUID,DEVICE con show --active | awk -F: '$2=="ens160" {print $1}')
test -n "$main_uuid"
nmcli -f connection,ipv4,ipv6 con show uuid "$main_uuid" > "$base/main.before"
ip -4 addr show ens160 > "$base/ip.before"
ip route show default > "$base/default.before"
sha256sum /etc/resolv.conf | cut -d' ' -f1 > "$base/resolver.before"
docker inspect --format '{{.Id}} {{.State.StartedAt}} {{.RestartCount}} {{.State.Health.Status}}' $(docker ps -q --filter ancestor=microsoft-rewards-script:china) > "$base/business.before"
test -s "$base/business.before"
grep -q ' healthy$' "$base/business.before"
dns=$(nmcli -t --escape no -f ipv4.dns con show uuid "$main_uuid" | cut -d: -f2- | tr -d ' ')
test -n "$dns"
dhcp_pid=
uuid=
cleanup() {
    result=$?
    set +e
    # Stop only timers whose IDs this test captured; retain small backup files as evidence.
    for file in "$base"/apply*.log; do
        [ -f "$file" ] || continue
        token=$(awk '/Network backup ID:/ {print $NF}' "$file" | tail -1)
        [[ "$token" =~ ^[a-f0-9]{24}$ ]] || continue
        "$bin" --lang en network rollback "$token" > "$base/cleanup-$token.log" 2>&1
        systemctl stop "rockdev-net-$token.timer"
    done
    [ -z "$uuid" ] || nmcli --wait 10 con delete uuid "$uuid"
    if [ -n "$dhcp_pid" ]; then kill "$dhcp_pid"; wait "$dhcp_pid" 2>/dev/null; fi
    ip link delete "$dev" 2>/dev/null
    ip netns delete "$ns" 2>/dev/null
    nmcli -f connection,ipv4,ipv6 con show uuid "$main_uuid" > "$base/main.after"
    ip -4 addr show ens160 > "$base/ip.after"
    ip route show default > "$base/default.after"
    sha256sum /etc/resolv.conf | cut -d' ' -f1 > "$base/resolver.after"
    docker inspect --format '{{.Id}} {{.State.StartedAt}} {{.RestartCount}} {{.State.Health.Status}}' $(docker ps -q --filter ancestor=microsoft-rewards-script:china) > "$base/business.after"
    for field in main ip default resolver business; do
        if cmp -s "$base/$field.before" "$base/$field.after"; then echo "PASS preserved_$field"; else echo "FAIL preserved_$field"; result=1; fi
    done
    echo "NETWORK_VM_EXIT=$result"
    exit "$result"
}
trap cleanup EXIT
ip netns add "$ns"
ip link add "$dev" type veth peer name "$peer"
ip link set "$peer" netns "$ns"
ip -n "$ns" addr add 198.18.77.1/24 dev "$peer"
ip -n "$ns" link set lo up
ip -n "$ns" link set "$peer" up
ip link set "$dev" up
ip netns exec "$ns" dnsmasq --no-daemon --port=0 --interface="$peer" --bind-interfaces \
    --dhcp-range=198.18.77.100,198.18.77.110,255.255.255.0,1h \
    --dhcp-option=3 --dhcp-option="6,$dns" --pid-file="$base/dnsmasq.pid" \
    --dhcp-leasefile="$base/dnsmasq.leases" > "$base/dnsmasq.log" 2>&1 &
dhcp_pid=$!
sleep 1
kill -0 "$dhcp_pid"
nmcli con add type ethernet ifname "$dev" con-name "$profile" \
    connection.autoconnect no ipv4.method manual ipv4.addresses 198.18.77.10/24 \
    ipv4.never-default yes ipv4.dns "$dns" ipv4.ignore-auto-dns yes ipv4.dns-priority 32767 ipv6.method disabled
uuid=$(nmcli -t -f connection.uuid con show "$profile" | cut -d: -f2)
nmcli device set "$dev" managed yes
nmcli --wait 20 con up uuid "$uuid" ifname "$dev"
check_ip() { ip -4 addr show dev "$dev" | grep -q "$1/24"; }
check_ip 198.18.77.10
echo PASS isolated_ethernet_setup
"$bin" --lang en network show | tee "$base/show.log"
"$bin" --lang en network configure --device "$dev" --method static --ipaddress 198.18.77.20 --netmask 255.255.255.0 --dns "$dns" --dry-run | tee "$base/dry.log"
check_ip 198.18.77.10
echo PASS preview
"$bin" --lang en network configure --device "$dev" --method static --ipaddress 198.18.77.20/24 --dns "$dns" --yes | tee "$base/stage.log"
check_ip 198.18.77.10
nmcli -t -f ipv4.addresses con show uuid "$uuid" | grep -q '198.18.77.20/24'
echo PASS save_only
"$bin" --lang en network configure --device "$dev" --method static --ipaddress 198.18.77.30/24 --dns "$dns" --apply --timeout 60 --yes | tee "$base/apply-timeout.log"
check_ip 198.18.77.30
id=$(awk '/Network backup ID:/ {print $NF}' "$base/apply-timeout.log")
old_id=$id
echo 'Waiting for independent timer: live .30 must return to working .10, not staged .20'
for attempt in $(seq 1 40); do
    [ -f "/var/lib/rockdev/network/$id/rolled-back" ] && break
    sleep 2
done
test -f "/var/lib/rockdev/network/$id/rolled-back"
check_ip 198.18.77.10
echo PASS automatic_rollback_to_applied_baseline
"$bin" --lang en network configure --device "$dev" --method static --ipaddress 198.18.77.40/24 --dns "$dns" --apply --timeout 60 --yes | tee "$base/apply-confirm.log"
id=$(awk '/Network backup ID:/ {print $NF}' "$base/apply-confirm.log")
if "$bin" --lang en network rollback "$old_id" > "$base/conflicting-rollback.log" 2>&1; then
    echo 'Old backup overwrote a newer pending transaction' >&2; exit 1
fi
check_ip 198.18.77.40
echo PASS conflicting_old_restore_refused
"$bin" --lang en network confirm "$id"
check_ip 198.18.77.40
if systemctl is-active --quiet "rockdev-net-$id.timer"; then echo 'Timer still active' >&2; exit 1; fi
echo PASS explicit_confirmation
"$bin" --lang en network rollback "$id"
check_ip 198.18.77.10
echo PASS manual_rollback
"$bin" --lang en network configure --device "$dev" --method dhcp --apply --timeout 60 --yes | tee "$base/apply-dhcp.log"
id=$(awk '/Network backup ID:/ {print $NF}' "$base/apply-dhcp.log")
ip -4 addr show dev "$dev" | grep -Eq '198\.18\.77\.10[0-9]/24'
"$bin" --lang en network confirm "$id"
echo PASS dhcp_lease_and_automatic_dns
"$bin" --lang en network rollback "$id"
check_ip 198.18.77.10
# Check interactive prompts without touching another NIC.
printf '%s\n' "$dev" static 198.18.77.50 255.255.255.0 '' "$dns" n y | \
    "$bin" --lang en network configure | tee "$base/interactive.log"
check_ip 198.18.77.10
nmcli -t -f ipv4.addresses con show uuid "$uuid" | grep -q '198.18.77.50/24'
echo PASS interactive_static_save
"$bin" --lang ja network configure --device "$dev" --method static --ipaddress 198.18.77.11/24 --dns "$dns" --dry-run | tee "$base/ja.log"
if "$bin" --lang en network configure --device docker0 --method dhcp --yes > "$base/bridge-refusal.log" 2>&1; then exit 1; fi
echo PASS bridge_refusal
if "$bin" --lang en network configure --device "$dev" --method static --ipaddress 198.18.77.11 --netmask 255.0.255.0 --dns "$dns" --yes > "$base/invalid-mask.log" 2>&1; then exit 1; fi
echo PASS invalid_mask_refusal
echo NETWORK_VM_TESTS_PASSED
