package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.laravel.com/process"
)

type envVar struct {
	name, value string
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func launchScript(log, cwd, pidFile string, env []envVar, argv []string) string {
	var script strings.Builder
	script.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n")
	fmt.Fprintf(&script, "exec >> %s 2>&1\n", shellQuote(log))
	fmt.Fprintf(&script, "cd %s\nprintf '%%s\\n' \"$$\" > %s\n", shellQuote(cwd), shellQuote(pidFile))
	for _, v := range env {
		fmt.Fprintf(&script, "export %s=%s\n", v.name, shellQuote(v.value))
	}
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = shellQuote(arg)
	}
	fmt.Fprintf(&script, "exec %s\n", strings.Join(quoted, " "))
	return script.String()
}

func inOrb() bool {
	return os.Getenv("AMP_ORB") == "1"
}

func serviceName(state *runState, name string) string {
	sum := sha256.Sum256([]byte(state.Dir))
	return "verify-" + hex.EncodeToString(sum[:6]) + "-" + name
}

func startProcess(ctx context.Context, state *runState, name, cwd string, env []envVar, argv ...string) error {
	pidFile := state.runFile(name + ".pid")
	script := state.runFile(name + ".sh")
	log := filepath.Join(state.Dir, name+".log")
	_ = os.Remove(pidFile)
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(script, []byte(launchScript(log, cwd, pidFile, env, argv)), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(script, 0o700); err != nil {
		return err
	}
	if !inOrb() {
		cmd := exec.Command(script)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start %s: %w", name, err)
		}
		go func() { _ = cmd.Wait() }()
		return recordPid(state, name, cmd.Process.Pid)
	}
	service := serviceName(state, name)
	state.Services[name] = service
	if err := state.save(); err != nil {
		return err
	}
	res, err := process.Timeout(time.Minute).Run(ctx, "amp", "orb", "service", "start", service, "--cwd", cwd, "--command", "exec "+shellQuote(script))
	if err != nil || res.ExitCode != 0 {
		_ = os.WriteFile(filepath.Join(state.Dir, name+"-service.log"), []byte(resultText(res)), 0o600)
		return fmt.Errorf("could not start %s; see %s/%s-service.log", service, state.Dir, name)
	}
	for range 100 {
		if raw, err := os.ReadFile(pidFile); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err == nil {
				return recordPid(state, name, pid)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("%s did not write its pid; see: amp orb service logs %s", service, service)
}

func resultText(res *process.Result) string {
	if res == nil {
		return ""
	}
	return res.Output + res.ErrorOutput
}

func recordPid(state *runState, name string, pid int) error {
	state.Pids[name] = pid
	state.PidStarts[name] = pidStart(pid)
	return state.save()
}

func pidStart(pid int) string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return ""
	}
	_, rest, ok := strings.Cut(string(raw), ") ")
	if !ok {
		return ""
	}
	fields := strings.Fields(rest)
	if len(fields) < 20 {
		return ""
	}
	return fields[19]
}

func alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}

func ownedPid(state *runState, name string) int {
	pid := state.Pids[name]
	if alive(pid) && pidStart(pid) == state.PidStarts[name] && pidStart(pid) != "" {
		return pid
	}
	return 0
}

func processStatus(ctx context.Context, state *runState, name string) string {
	service := state.Services[name]
	if service == "" {
		if ownedPid(state, name) != 0 {
			return "yes"
		}
		return "no"
	}
	res, err := process.Run(ctx, "systemctl", "show", "amp-svc-"+service+".service", "--property=LoadState", "--property=ActiveState")
	if err != nil || res.ExitCode != 0 {
		return "unknown"
	}
	lines := strings.Split(strings.TrimSpace(res.Output), "\n")
	switch {
	case slices.Contains(lines, "LoadState=not-found"):
		return "no"
	case !slices.Contains(lines, "LoadState=loaded"):
		return "unknown"
	}
	for _, line := range lines {
		if active, ok := strings.CutPrefix(line, "ActiveState="); ok {
			switch active {
			case "active", "activating", "reloading":
				return "yes"
			case "inactive", "failed":
				return "no"
			}
		}
	}
	return "unknown"
}

func pdsRestarted(state *runState) bool {
	recorded := state.Pids["pds"]
	raw, err := os.ReadFile(state.runFile("pds.pid"))
	if recorded == 0 || err != nil || strings.TrimSpace(string(raw)) == "" {
		return false
	}
	return strings.TrimSpace(string(raw)) != strconv.Itoa(recorded)
}

func requireIntactPDS(state *runState) error {
	if !pdsRestarted(state) {
		return nil
	}
	return fmt.Errorf("the run's PDS restarted, so its in-memory PLC lost the account; see %s/pds.log for why it exited. Run: laravel verify:down %s && laravel verify:up %s", state.Dir, state.Slug, state.Slug)
}

func stopTree(pid int) {
	signalTree(pid, syscall.SIGTERM)
	for range 50 {
		if !alive(pid) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	signalTree(pid, syscall.SIGKILL)
}

func signalTree(pid int, signal syscall.Signal) {
	children, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid))
	for _, child := range strings.Fields(string(children)) {
		if n, err := strconv.Atoi(child); err == nil {
			signalTree(n, signal)
		}
	}
	_ = syscall.Kill(pid, signal)
}

func portFree(port int) bool {
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = listener.Close()
	conn, err := net.DialTimeout("tcp", "[::1]:"+strconv.Itoa(port), 200*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return false
	}
	return true
}

func freePort(from int, claimed map[int]bool) int {
	port := from
	for claimed[port] || !portFree(port) {
		port++
	}
	claimed[port] = true
	return port
}

func claimedPorts(ck checkout) map[int]bool {
	claimed := map[int]bool{}
	files, _ := filepath.Glob(filepath.Join(ck.evidence, "*", "run", "state.json"))
	own, _ := filepath.Glob(filepath.Join(ck.runs, "*", "run", "state.json"))
	for _, file := range append(files, own...) {
		state, err := loadState(filepath.Dir(filepath.Dir(file)))
		if err != nil || (state.Status != "up" && state.Status != "starting") {
			continue
		}
		for _, port := range state.Ports {
			claimed[port] = true
		}
	}
	return claimed
}

func lockPorts(ck checkout) (func(), error) {
	lock := filepath.Join(ck.evidence, ".ports.lock")
	if err := os.MkdirAll(ck.evidence, 0o700); err != nil {
		return nil, err
	}
	for range 100 {
		if err := os.Mkdir(lock, 0o700); err == nil {
			if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
				return nil, err
			}
			return func() { _ = os.RemoveAll(lock) }, nil
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		raw, _ := os.ReadFile(filepath.Join(lock, "pid"))
		if holder, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && !alive(holder) {
			_ = os.RemoveAll(lock)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, fmt.Errorf("%s is still held after 10s; remove it if no verify up is running", lock)
}
