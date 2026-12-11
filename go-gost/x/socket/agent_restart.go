package socket

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type agentServiceManager struct{ kind, control, runner string }

// Alpine must never select a systemctl compatibility shim. Elsewhere prefer
// an active systemd instance, matching the installer, then OpenRC.
func detectAgentServiceManager(alpine, systemd bool, lookup func(string) (string, error)) (agentServiceManager, error) {
	if !alpine && systemd {
		control, err := lookup("systemctl")
		if err != nil {
			return agentServiceManager{}, fmt.Errorf("systemctl 不可用: %w", err)
		}
		runner, err := lookup("systemd-run")
		if err != nil {
			return agentServiceManager{}, fmt.Errorf("systemd-run 不可用: %w", err)
		}
		return agentServiceManager{kind: "systemd", control: control, runner: runner}, nil
	}
	control, err := lookup("rc-service")
	if err != nil {
		return agentServiceManager{}, fmt.Errorf("未检测到受支持的服务管理器 (systemd/OpenRC): %w", err)
	}
	return agentServiceManager{kind: "openrc", control: control}, nil
}

func (w *WebSocketReporter) agentRestartLauncher(cleanLegacy bool) (func(string, string) error, error) {
	// Existing per-reporter seam is also used by checksum-only tests.
	if w.startUpgradeRestart != nil {
		return w.startUpgradeRestart, nil
	}
	detect := w.detectAgentManager
	if detect == nil {
		detect = func() (agentServiceManager, error) {
			_, alpineErr := os.Stat("/etc/alpine-release")
			_, systemdErr := os.Stat("/run/systemd/system")
			return detectAgentServiceManager(alpineErr == nil, systemdErr == nil, exec.LookPath)
		}
	}
	manager, err := detect()
	if err != nil {
		return nil, err
	}
	if manager.kind == "openrc" {
		if err := checkAgentDetach(); err != nil {
			return nil, err
		}
	}
	return func(staged, binary string) error {
		script := buildManagedAgentRestartScript(manager, staged, binary, cleanLegacy)
		if manager.kind == "systemd" {
			// Wait only for submission, never for helper completion. A separate unit is
			// essential: systemctl stop kills every process in the agent's cgroup.
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, manager.runner, "--quiet", "/bin/sh", "-c", script).CombinedOutput()
			if err != nil {
				return fmt.Errorf("提交重启任务失败: %w: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
		return startDetachedAgentHelper(script)
	}, nil
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

func buildManagedAgentRestartScript(manager agentServiceManager, staged, binary string, cleanLegacy bool) string {
	control := shellQuote(manager.control)
	stop, start := control+" stop flux_agent", control+" start flux_agent"
	active := control + " is-active --quiet flux_agent"
	if manager.kind == "openrc" {
		stop, start = control+" flux_agent stop", control+" flux_agent start"
		active = control + " flux_agent status >/dev/null 2>&1"
	}
	legacy := ""
	if manager.kind == "systemd" && cleanLegacy {
		legacy = `legacy_service=''; for service_file in /etc/systemd/system/gost.service /lib/systemd/system/gost.service /usr/lib/systemd/system/gost.service; do if [ -f "$service_file" ] && grep -Fq "WorkingDirectory=/etc/gost" "$service_file" && (grep -Fq "ExecStart=/etc/gost/gost" "$service_file" || (grep -Fq "ExecStart=/usr/local/bin/gost" "$service_file" && [ -f /etc/gost/config.json ] && [ -f /etc/gost/gost.json ])); then legacy_service="$service_file"; break; fi; done; if [ -n "$legacy_service" ]; then (` + control + ` stop gost 2>/dev/null || true); (` + control + ` disable gost 2>/dev/null || true); rm -f /usr/local/bin/gost /etc/gost/gost "$legacy_service"; (` + control + ` daemon-reload 2>/dev/null || true); fi; `
	}
	// The caller owns staging until launch. Afterwards the helper always removes
	// it, including stop/replace failures. Never truncate the running executable.
	// After a successful replacement the helper waits for the service to come
	// up. A binary that passed the checksum but cannot run here (wrong arch,
	// startup crash) is swapped back for the .old backup so the node never stays
	// offline waiting for a RollbackAgent command it can no longer receive.
	quotedBinary := shellQuote(binary)
	verify := "sleep 3; if " + active + "; then exit 0; fi; " +
		"if [ -f " + shellQuote(binary+".old") + " ]; then " + stop + " >/dev/null 2>&1; mv -f -- " + shellQuote(binary+".old") + " " + quotedBinary + "; " + start + "; fi; exit 70"
	return "trap " + shellQuote("rm -f -- "+shellQuote(staged)) + " EXIT; sleep 1; " + stop + " || exit $?; " + legacy +
		"if [ ! -d " + quotedBinary + " ] && mv -f -- " + shellQuote(staged) + " " + quotedBinary + "; then " + start + " || exit $?; " + verify + "; else status=$?; " + start + "; exit \"$status\"; fi"
}

// Copy to a unique file on the destination filesystem, then let the caller
// atomically rename. Failure never truncates a previous usable backup.
func stageAgentCopy(source, destination string) (path string, err error) {
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("不是普通文件: %s", source)
	}
	out, err := os.CreateTemp(filepath.Dir(destination), ".flux-agent-*")
	if err != nil {
		return "", err
	}
	path = out.Name()
	defer func() {
		out.Close()
		if err != nil {
			os.Remove(path)
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return path, err
	}
	if err = out.Chmod(0755); err != nil {
		return path, err
	}
	if err = out.Close(); err != nil {
		return path, err
	}
	return path, nil
}

func backupAgentBinary(binary string) error {
	staged, err := stageAgentCopy(binary, binary+".old")
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	return os.Rename(staged, binary+".old")
}

// preflightAgentUpgrade checks that this process can stage a file next to the
// binary and replace it. The agent normally runs as root under systemd/OpenRC;
// when it was started by hand as an ordinary user the upgrade cannot succeed,
// and the error says so before any download starts.
func preflightAgentUpgrade(binary string) error {
	dir := filepath.Dir(binary)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("安装目录不可用 %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("安装目录不是目录: %s", dir)
	}
	probe, err := os.CreateTemp(dir, ".flux-agent-preflight-*")
	if err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("无权写入安装目录 %s（当前以 uid %d 运行，Agent 需以 root 身份由 systemd/OpenRC 管理才能自升级）: %w", dir, os.Getuid(), err)
		}
		return fmt.Errorf("无法在安装目录创建文件 %s: %w", dir, err)
	}
	name := probe.Name()
	probe.Close()
	os.Remove(name)
	if st, err := os.Stat(binary); err == nil {
		if st.IsDir() {
			return fmt.Errorf("目标路径是目录: %s", binary)
		}
		// Replacing is a rename inside dir, which only needs dir write access;
		// chmod/backup however open the existing file for reading.
		f, err := os.Open(binary)
		if err != nil {
			return fmt.Errorf("无法读取当前二进制 %s: %w", binary, err)
		}
		f.Close()
	}
	return nil
}
