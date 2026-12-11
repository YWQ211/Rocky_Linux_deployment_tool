package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"rockdev/internal/i18n"
)

var networkToken = regexp.MustCompile(`^[a-f0-9]{24}$`)

type networkTransaction struct {
	Before    NetworkSnapshot
	Config    NetworkConfig
	Apply     bool
	CreatedAt time.Time
	Recovery  map[string]string
}

func shellArg(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func (n NetworkManager) stateRoot() string {
	if n.StateDir != "" {
		return n.StateDir
	}
	return "/var/lib/rockdev/network"
}
func (n NetworkManager) lock() (func(), error) {
	if err := n.safeState(); err != nil {
		return nil, err
	}
	if n.Locker != nil {
		return n.Locker(n.stateRoot())
	}
	return Lock(n.stateRoot())
}

func (n NetworkManager) safeState() error {
	root := n.stateRoot()
	if !filepath.IsAbs(root) {
		return i18n.Errorf("Network state directory must be absolute")
	}
	// Refuse symlinks in every existing component before creating anything.
	for path := root; ; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return i18n.Errorf("Unsafe network state directory: %s", path)
			}
			if runtime.GOOS == "linux" && info.Mode().Perm()&0022 != 0 && info.Mode()&os.ModeSticky == 0 {
				return i18n.Errorf("Unsafe network state directory: %s", path)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if filepath.Dir(path) == path {
			break
		}
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !networkOwned(info) || (runtime.GOOS == "linux" && info.Mode().Perm()&0077 != 0) {
		return i18n.Errorf("Network state directory must be owned by the current user with mode 0700")
	}
	return nil
}
func (n NetworkManager) pending() error {
	paths, err := filepath.Glob(filepath.Join(n.stateRoot(), "*", "pending"))
	if err != nil {
		return err
	}
	if len(paths) != 0 {
		return i18n.Errorf("An unconfirmed network change exists; confirm or rollback it first")
	}
	return nil
}

// The timer runs independently of SSH/the CLI. flock uses the same kernel lock as Go.
// Original IPv4 values are restored in one nmcli operation; IPv6/routes are not edited.
func (n NetworkManager) rollbackScript(id string, s NetworkSnapshot) string {
	root := n.stateRoot()
	dir := filepath.Join(root, id)
	args := []string{"nmcli", "--wait", "40", "connection", "modify", "uuid", s.UUID}
	for _, key := range networkIPv4Fields {
		args = append(args, key, s.Values[key])
	}
	quoted := []string{}
	for _, arg := range args {
		quoted = append(quoted, shellArg(arg))
	}
	return "#!/bin/sh\nset -eu\nexport LC_ALL=C LANG=C\nPATH=/usr/sbin:/usr/bin:/sbin:/bin\nexport PATH\n" +
		"exec 9>" + shellArg(filepath.Join(root, "operation.lock")) + "\nflock -x 9\n" +
		"for marker in " + shellArg(root) + "/*/pending; do\n" +
		"  [ ! -f \"$marker\" ] || [ \"$marker\" = " + shellArg(filepath.Join(dir, "pending")) + " ] || { echo 'A different network change is pending; restore it first.' >&2; exit 1; }\ndone\n" +
		"[ \"${1:-}\" = force ] || [ -f " + shellArg(filepath.Join(dir, "pending")) + " ] || exit 0\n" +
		strings.Join(quoted, " ") + "\n" +
		"nmcli --wait 40 connection up uuid " + shellArg(s.UUID) + " ifname " + shellArg(s.Device) + "\n" +
		"touch " + shellArg(filepath.Join(dir, "rolled-back")) + "\n" +
		"rm -f " + shellArg(filepath.Join(dir, "pending")) + "\n" +
		"systemctl stop " + shellArg("rockdev-net-"+id+".timer") + " || :\n"
}

func (n NetworkManager) Configure(ctx context.Context, before NetworkSnapshot, config NetworkConfig, apply bool, timeout int) (string, error) {
	c, err := config.Normalize()
	if err != nil {
		return "", err
	}
	if timeout < 60 || timeout > 600 {
		return "", i18n.Errorf("Rollback timeout must be between 60 and 600 seconds")
	}
	if before.Device != c.Device || !networkUUID.MatchString(before.UUID) {
		return "", i18n.Errorf("Network snapshot does not match the selected device")
	}
	for _, key := range networkIPv4Fields {
		if _, ok := before.Values[key]; !ok {
			return "", i18n.Errorf("Incomplete network snapshot")
		}
	}
	unlock, err := n.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if err = n.pending(); err != nil {
		return "", err
	}
	// Refuse changes since the preview, including another tool editing the profile.
	current, err := n.Inspect(ctx, c.Device)
	if err != nil {
		return "", err
	}
	if current.UUID != before.UUID {
		return "", i18n.Errorf("Network profile changed since preview; retry")
	}
	for _, key := range networkIPv4Fields {
		if current.Values[key] != before.Values[key] {
			return "", i18n.Errorf("Network profile changed since preview; retry")
		}
	}
	recovery := before.Values
	if apply {
		if _, err = n.call(ctx, "flock", "--version"); err != nil {
			return "", i18n.Errorf("Cannot capture applied IPv4 configuration; network unchanged: %w", err)
		}
		recovery, err = n.appliedIPv4(ctx, c.Device)
		if err != nil {
			return "", i18n.Errorf("Cannot capture applied IPv4 configuration; network unchanged: %w", err)
		}
	}
	raw := make([]byte, 12)
	if _, err = rand.Read(raw); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw)
	dir := filepath.Join(n.stateRoot(), id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(networkTransaction{Before: before, Config: c, Apply: apply, CreatedAt: time.Now().UTC(), Recovery: recovery}, "", "  ")
	if err != nil {
		return id, err
	}
	if err = AtomicWrite(filepath.Join(dir, "backup.json"), data, 0600); err != nil {
		return id, err
	}
	restore := before
	restore.Values = recovery
	if err = AtomicWrite(filepath.Join(dir, "rollback.sh"), []byte(n.rollbackScript(id, restore)), 0700); err != nil {
		return id, err
	}
	if n.Prepared != nil {
		n.Prepared(id)
	}
	if apply {
		if err = AtomicWrite(filepath.Join(dir, "pending"), []byte(id), 0600); err != nil {
			return id, err
		}
		// Repeating timer retries a failed rollback; never change the NIC if arming fails.
		_, err = n.call(ctx, "systemd-run", "--unit=rockdev-net-"+id, fmt.Sprintf("--on-active=%ds", timeout), "--on-unit-active=30s", "--timer-property=AccuracySec=1s", "/bin/sh", filepath.Join(dir, "rollback.sh"))
		if err == nil {
			_, err = n.call(ctx, "systemctl", "is-active", "--quiet", "rockdev-net-"+id+".timer")
		}
		if err != nil {
			n.call(context.Background(), "systemctl", "stop", "rockdev-net-"+id+".timer")
			os.Remove(filepath.Join(dir, "pending"))
			return id, i18n.Errorf("Rollback timer could not be armed; network unchanged: %w", err)
		}
	}
	args := append([]string{"--wait", "40", "connection", "modify", "uuid", before.UUID}, c.Properties()...)
	if _, err = n.call(ctx, "nmcli", args...); err != nil {
		return id, i18n.Errorf("Network update failed; backup ID %s: %w", id, err)
	}
	if apply {
		_, err = n.call(ctx, "nmcli", "--wait", "40", "connection", "up", "uuid", before.UUID, "ifname", c.Device)
		if err != nil {
			return id, i18n.Errorf("Activation failed; automatic rollback remains armed, backup ID %s: %w", id, err)
		}
	}
	return id, nil
}

func (n NetworkManager) load(id string) (networkTransaction, error) {
	var tx networkTransaction
	if !networkToken.MatchString(id) {
		return tx, i18n.Errorf("Invalid network backup ID")
	}
	if err := n.safeState(); err != nil {
		return tx, err
	}
	dir := filepath.Join(n.stateRoot(), id)
	info, err := os.Lstat(dir)
	if err != nil {
		return tx, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !networkOwned(info) {
		return tx, i18n.Errorf("Unsafe network backup directory")
	}
	for _, name := range []string{"backup.json", "rollback.sh"} {
		info, err = os.Lstat(filepath.Join(dir, name))
		if err != nil {
			return tx, err
		}
		if !info.Mode().IsRegular() || !networkOwned(info) || (runtime.GOOS == "linux" && info.Mode().Perm()&0022 != 0) {
			return tx, i18n.Errorf("Unsafe network backup file")
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "backup.json"))
	if err != nil {
		return tx, err
	}
	err = json.Unmarshal(b, &tx)
	return tx, err
}

// Confirm is a separate invocation so it also works after reconnecting to the new IP.
func (n NetworkManager) Confirm(ctx context.Context, id string) error {
	if !networkToken.MatchString(id) {
		return i18n.Errorf("Invalid network backup ID")
	}
	unlock, err := n.lock()
	if err != nil {
		return err
	}
	defer unlock()
	tx, err := n.load(id)
	if err != nil {
		return err
	}
	dir := filepath.Join(n.stateRoot(), id)
	if _, err = os.Stat(filepath.Join(dir, "pending")); err != nil {
		return i18n.Errorf("No pending change with this ID; it may already have rolled back")
	}
	current, err := n.Inspect(ctx, tx.Config.Device)
	if err != nil {
		return err
	}
	if current.UUID != tx.Before.UUID {
		return i18n.Errorf("Active profile changed; refusing confirmation")
	}
	properties := tx.Config.Properties()
	for i := 0; i < len(properties); i += 2 {
		canonical := func(s string) string {
			return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }), ",")
		}
		if canonical(current.Values[properties[i]]) != canonical(properties[i+1]) {
			return i18n.Errorf("Network profile changed since activation; refusing confirmation")
		}
	}
	// Successful up alone is not proof of DNS/SSH/internet reachability; the user confirms those.
	// A service already queued when the timer stopped waits on our lock and sees no pending marker.
	if err = os.Rename(filepath.Join(dir, "pending"), filepath.Join(dir, "confirmed")); err != nil {
		return err
	}
	if _, err = n.call(ctx, "systemctl", "stop", "rockdev-net-"+id+".timer"); err != nil {
		return err
	}
	return nil
}

func (n NetworkManager) Rollback(ctx context.Context, id string) error {
	if _, err := n.load(id); err != nil {
		return err
	}
	_, err := n.call(ctx, "/bin/sh", filepath.Join(n.stateRoot(), id, "rollback.sh"), "force")
	return err
}
