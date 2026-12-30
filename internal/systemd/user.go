package systemd

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// UnitState captures systemd unit status properties queried via D-Bus or
// `systemctl --user show`.
type UnitState struct {
	ID             string `json:"id"`
	LoadState      string `json:"loadState"`
	ActiveState    string `json:"activeState"`
	SubState       string `json:"subState"`
	Result         string `json:"result"`
	ExecMainStatus int    `json:"execMainStatus"`
	ExecMainCode   int    `json:"execMainCode"`
	LoadError      string `json:"loadError,omitempty"`
	NRestarts      int    `json:"nRestarts"`
}

// UserBusPath resolves the host systemd user-manager bus socket.
// Inside a containerized engine the host bus is bind-mounted (GOPOD_USER_BUS);
// on a host-native install the standard XDG runtime bus is used.
func UserBusPath() string {
	if p := strings.TrimSpace(os.Getenv("GOPOD_USER_BUS")); p != "" {
		return p
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		return filepath.Join(xdg, "bus")
	}
	return filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "bus")
}

var userBusMu sync.Mutex

// busProbe caches dialability briefly: a stalled bus must never serialize
// deployments (each RunUser call would otherwise pay full timeouts).
var busProbeMu sync.Mutex
var busProbeOK bool
var busProbeAt time.Time

const (
	busProbeTTL    = 30 * time.Second
	busDialTimeout = 3 * time.Second

	managerIFace = "org.freedesktop.systemd1.Manager"
	managerPath  = "/org/freedesktop/systemd1"
)

// dialUserBus opens a fresh connection to the systemd user manager bus.
func dialUserBus() (*dbus.Conn, error) {
	return dialUserBusTimeout(busDialTimeout)
}

func dialUserBusTimeout(d time.Duration) (*dbus.Conn, error) {
	path := UserBusPath()
	type res struct {
		c   *dbus.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() {
		// Connect (not Dial): performs Auth + Hello. A bare Dial leaves
		// the connection unauthenticated and every call hangs forever.
		conn, err := dbus.Connect(fmt.Sprintf("unix:path=%s", path))
		ch <- res{conn, err}
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.c, r.err
	case <-timer.C:
		// Reap late-completing connections so stalled dials do not leak fds.
		go func() {
			if r := <-ch; r.c != nil {
				_ = r.c.Close()
			}
		}()
		return nil, fmt.Errorf("user bus dial timeout (%s)", path)
	}
}

// SetBusProbeForTest overrides the cached user-bus reachability probe and
// returns a restore function for test cleanup.
func SetBusProbeForTest(ok bool, at time.Time) func() {
	busProbeMu.Lock()
	prevOK, prevAt := busProbeOK, busProbeAt
	busProbeOK = ok
	busProbeAt = at
	busProbeMu.Unlock()
	return func() {
		busProbeMu.Lock()
		busProbeOK = prevOK
		busProbeAt = prevAt
		busProbeMu.Unlock()
	}
}

// BusReachable reports whether the user bus answers, with a short TTL cache.
func BusReachable() bool {
	busProbeMu.Lock()
	if time.Since(busProbeAt) < busProbeTTL {
		ok := busProbeOK
		busProbeMu.Unlock()
		return ok
	}
	busProbeMu.Unlock()
	conn, err := dialUserBusTimeout(2 * time.Second)
	ok := err == nil
	if ok {
		_ = conn.Close()
	}
	busProbeMu.Lock()
	busProbeOK = ok
	busProbeAt = time.Now()
	busProbeMu.Unlock()
	return ok
}

// HasUserManager reports whether host user-manager control is possible:
// native systemctl binary, or a reachable D-Bus user bus (containerized).
func HasUserManager() bool {
	if _, err := exec.LookPath("systemctl"); err == nil {
		return true
	}
	return BusReachable()
}

func busManagerCall(ctx context.Context, method string, args ...interface{}) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := dialUserBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	obj := conn.Object("org.freedesktop.systemd1", dbus.ObjectPath(managerPath))
	call := obj.CallWithContext(ctx, managerIFace+"."+method, 0, args...)
	return call.Err
}

func busReloadAndWait(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := dialUserBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	obj := conn.Object("org.freedesktop.systemd1", dbus.ObjectPath(managerPath))
	if err := obj.CallWithContext(ctx, managerIFace+".Reload", 0).Err; err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		prop, pErr := obj.GetProperty(managerIFace + ".Reloading")
		if pErr != nil {
			return nil
		}
		if reloading, ok := prop.Value().(bool); !ok || !reloading {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

func busUnitJob(ctx context.Context, method, unit, mode string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := dialUserBus()
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.AddMatchSignalContext(ctx,
		dbus.WithMatchObjectPath(dbus.ObjectPath(managerPath)),
		dbus.WithMatchInterface(managerIFace),
		dbus.WithMatchMember("JobRemoved"),
	)
	sigCh := make(chan *dbus.Signal, 32)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	obj := conn.Object("org.freedesktop.systemd1", dbus.ObjectPath(managerPath))
	var jobPath dbus.ObjectPath
	if err := obj.CallWithContext(ctx, managerIFace+"."+method, 0, unit, mode).Store(&jobPath); err != nil {
		return err
	}
	if jobPath == "" {
		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s %s timed out waiting for systemd job: %w", method, unit, ctx.Err())
		case sig := <-sigCh:
			if sig == nil || sig.Name != managerIFace+".JobRemoved" || len(sig.Body) < 4 {
				continue
			}
			removedPath, ok := sig.Body[1].(dbus.ObjectPath)
			if !ok || removedPath != jobPath {
				continue
			}
			result, _ := sig.Body[3].(string)
			if result != "" && result != "done" && result != "skipped" {
				return fmt.Errorf("systemd %s %s failed (job result: %s)", method, unit, result)
			}
			return nil
		}
	}
}

func busGetUnitPath(ctx context.Context, conn *dbus.Conn, unit string) dbus.ObjectPath {
	obj := conn.Object("org.freedesktop.systemd1", dbus.ObjectPath(managerPath))
	var unitPath dbus.ObjectPath
	if err := obj.CallWithContext(ctx, managerIFace+".GetUnit", 0, unit).Store(&unitPath); err != nil {
		return ""
	}
	return unitPath
}

// BusUnitState returns (loaded, state) for a unit via D-Bus.
func BusUnitState(ctx context.Context, unit string) (loaded bool, st UnitState) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := dialUserBus()
	if err != nil {
		return false, st
	}
	defer conn.Close()
	unitPath := busGetUnitPath(ctx, conn, unit)
	if unitPath == "" {
		return false, st
	}
	unitObj := conn.Object("org.freedesktop.systemd1", unitPath)
	getProp := func(iface, prop string) string {
		v, err := unitObj.GetProperty(iface + "." + prop)
		if err != nil {
			return ""
		}
		if s, ok := v.Value().(string); ok {
			return s
		}
		return fmt.Sprintf("%v", v.Value())
	}
	st.ID = unit
	st.LoadState = getProp("org.freedesktop.systemd1.Unit", "LoadState")
	st.ActiveState = getProp("org.freedesktop.systemd1.Unit", "ActiveState")
	st.SubState = getProp("org.freedesktop.systemd1.Unit", "SubState")
	if v, err := unitObj.GetProperty("org.freedesktop.systemd1.Unit.LoadError"); err == nil {
		if pair, ok := v.Value().([]interface{}); ok && len(pair) >= 2 {
			errName, _ := pair[0].(string)
			errMsg, _ := pair[1].(string)
			if errMsg != "" {
				st.LoadError = errMsg
			} else if errName != "" {
				st.LoadError = errName
			}
		}
	}
	st.Result = getProp("org.freedesktop.systemd1.Service", "Result")
	if v, err := unitObj.GetProperty("org.freedesktop.systemd1.Service.ExecMainStatus"); err == nil {
		switch n := v.Value().(type) {
		case int32:
			st.ExecMainStatus = int(n)
		case uint32:
			st.ExecMainStatus = int(n)
		}
	}
	if v, err := unitObj.GetProperty("org.freedesktop.systemd1.Service.ExecMainCode"); err == nil {
		switch n := v.Value().(type) {
		case int32:
			st.ExecMainCode = int(n)
		case uint32:
			st.ExecMainCode = int(n)
		}
	}
	if v, err := unitObj.GetProperty("org.freedesktop.systemd1.Service.NRestarts"); err == nil {
		switch n := v.Value().(type) {
		case uint32:
			st.NRestarts = int(n)
		case uint64:
			st.NRestarts = int(min(n, uint64(math.MaxInt32)))
		}
	}
	return st.LoadState == "loaded", st
}

// QueryUnitsViaBus returns loaded unit states via the systemd user D-Bus.
func QueryUnitsViaBus(ctx context.Context, unitNames ...string) map[string]UnitState {
	out := make(map[string]UnitState, len(unitNames))
	userBusMu.Lock()
	defer userBusMu.Unlock()
	for _, u := range unitNames {
		loaded, st := BusUnitState(ctx, u)
		if loaded {
			out[u] = st
		}
	}
	return out
}

// RunUser runs a `systemctl --user ...` operation, translating to D-Bus
// manager calls when the binary is unavailable (containerized engine with the
// host user bus mounted). setupEnv is applied only when executing systemctl.
func RunUser(ctx context.Context, setupEnv func(*exec.Cmd), args ...string) (string, error) {
	if _, err := exec.LookPath("systemctl"); err == nil {
		full := append([]string{"--user"}, args...)
		cmd := exec.CommandContext(ctx, "systemctl", full...)
		if setupEnv != nil {
			setupEnv(cmd)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if !BusReachable() {
		return "", fmt.Errorf("no systemd user manager reachable (no binary, bus down)")
	}
	if len(args) == 0 {
		return "", fmt.Errorf("systemctl: no arguments and no binary")
	}
	userBusMu.Lock()
	defer userBusMu.Unlock()
	switch args[0] {
	case "daemon-reload", "daemon-reexec":
		return "", busReloadAndWait(ctx)
	case "reset-failed":
		if len(args) >= 2 {
			for _, u := range args[1:] {
				if err := busManagerCall(ctx, "ResetFailedUnit", u); err != nil {
					return "", err
				}
			}
			return "", nil
		}
		return "", busManagerCall(ctx, "ResetFailed")
	case "start":
		if len(args) < 2 {
			return "", fmt.Errorf("systemctl start: missing unit")
		}
		for _, u := range args[1:] {
			if err := busUnitJob(ctx, "StartUnit", u, "replace"); err != nil {
				return "", err
			}
		}
		return "", nil
	case "stop":
		if len(args) < 2 {
			return "", fmt.Errorf("systemctl stop: missing unit")
		}
		for _, u := range args[1:] {
			if err := busUnitJob(ctx, "StopUnit", u, "replace"); err != nil {
				return "", err
			}
		}
		return "", nil
	case "restart":
		if len(args) < 2 {
			return "", fmt.Errorf("systemctl restart: missing unit")
		}
		for _, u := range args[1:] {
			if err := busUnitJob(ctx, "RestartUnit", u, "replace"); err != nil {
				return "", err
			}
		}
		return "", nil
	case "kill":
		// systemctl kill --kill-who=all --signal=SIGKILL <unit>
		who, sig := "all", int32(9)
		var units []string
		for _, a := range args[1:] {
			if v, ok := strings.CutPrefix(a, "--kill-who="); ok {
				who = v
			} else if v, ok := strings.CutPrefix(a, "--signal="); ok {
				sig = ParseSignal(v)
			} else if !strings.HasPrefix(a, "--") {
				units = append(units, a)
			}
		}
		for _, u := range units {
			if err := busManagerCall(ctx, "KillUnit", u, who, sig); err != nil {
				return "", err
			}
		}
		return "", nil
	case "is-active":
		if len(args) < 2 {
			return "", fmt.Errorf("systemctl is-active: missing unit")
		}
		loaded, st := BusUnitState(ctx, args[1])
		if !loaded {
			return "inactive\n", fmt.Errorf("not loaded")
		}
		return st.ActiveState + "\n", nil
	case "disable":
		// No persistent enablement is used by GOPOD (WantedBy only takes
		// effect via daemon-reload); treat as no-op over D-Bus.
		return "", nil
	default:
		return "", fmt.Errorf("systemctl --user %s: unsupported without binary", args[0])
	}
}

// ParseSignal converts a POSIX signal name or numeric string to its signal number.
func ParseSignal(name string) int32 {
	n := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(name, "SIG")))
	switch n {
	case "HUP", "1":
		return 1
	case "INT", "2":
		return 2
	case "QUIT", "3":
		return 3
	case "KILL", "9":
		return 9
	case "TERM", "15":
		return 15
	}
	if v, err := strconv.Atoi(n); err == nil {
		if v < 0 || v > 255 {
			return 9
		}
		return int32(v) //nolint:gosec // range-checked to 0..255 above
	}
	return 9
}

// IsUnitActive reports whether the unit is active, via systemctl or D-Bus.
func IsUnitActive(ctx context.Context, setupEnv func(*exec.Cmd), unit string) bool {
	if _, err := exec.LookPath("systemctl"); err == nil {
		cmd := exec.CommandContext(ctx, "systemctl", "--user", "is-active", unit)
		if setupEnv != nil {
			setupEnv(cmd)
		}
		return cmd.Run() == nil
	}
	loaded, st := BusUnitState(ctx, unit)
	return loaded && st.ActiveState == "active"
}
