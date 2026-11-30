package tasks

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"chatmark/internal/workspace"
)

const launchLabel = "com.chatmark.go-preview.scheduler"
const bundledLabel = launchLabel + ".bundled"

var registrationLock sync.Mutex

func launchAgent() (string, string, error) {
	if runtime.GOOS != "darwin" {
		return "", "", errors.New("Background registration requires macOS")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist"), "gui/" + strconv.Itoa(os.Getuid()), nil
}

func Registered() bool {
	registrationLock.Lock()
	defer registrationLock.Unlock()
	return bundledSchedulerStatus() == serviceEnabled || legacyRegistered()
}

func legacyRegistered() bool {
	_, domain, err := launchAgent()
	if err != nil {
		return false
	}
	return launchctl("print", domain+"/"+launchLabel) == nil
}

func launchctl(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", args[0], err, bytes.TrimSpace(out))
	}
	return nil
}

func registrationXML(executable, config string) []byte {
	var data bytes.Buffer
	data.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>` + launchLabel + `</string><key>ProgramArguments</key><array>`)
	for _, arg := range []string{executable, "scheduler-tick", "--config", config} {
		data.WriteString("<string>")
		_ = xml.EscapeText(&data, []byte(arg))
		data.WriteString("</string>")
	}
	data.WriteString(`</array><key>StartInterval</key><integer>60</integer><key>RunAtLoad</key><true/><key>AbandonProcessGroup</key><true/><key>ProcessType</key><string>Background</string><key>AssociatedBundleIdentifiers</key><array><string>com.chatmark.go-preview</string></array></dict></plist>`)
	return data.Bytes()
}

func SetRegistration(config string, enabled bool) error {
	registrationLock.Lock()
	defer registrationLock.Unlock()
	if !bundledConfig(config) || bundledSchedulerStatus() == serviceUnavailable {
		return setLegacyRegistration(config, enabled)
	}
	if !enabled {
		return errors.Join(updateBundledScheduler(false), setLegacyRegistration(config, false))
	}
	return enableBundledRegistration()
}

// SyncRegistration keeps the shared agent installed while an enabled schedule
// exists in any known workspace.
func SyncRegistration(config, currentWorkspace string) error {
	if runtime.GOOS != "darwin" || config == "" {
		return nil
	}
	needed, err := registrationNeeded(config, currentWorkspace)
	if err != nil {
		return err
	}
	if !needed && !Registered() && bundledSchedulerStatus() != serviceRequiresApproval {
		return nil
	}
	return SetRegistration(config, needed)
}

func registrationNeeded(config, currentWorkspace string) (bool, error) {
	roots, err := schedulerWorkspaces(config)
	if err != nil {
		return false, err
	}
	visited := map[string]bool{}
	var problems []error
	for _, root := range append([]string{currentWorkspace}, roots...) {
		if root == "" || visited[root] {
			continue
		}
		visited[root] = true
		store, err := workspace.Open(root)
		if err != nil {
			problems = append(problems, fmt.Errorf("Open workspace %s: %w", root, err))
			continue
		}
		entries, err := Catalog(store)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		for _, entry := range entries {
			if entry.Err != nil {
				problems = append(problems, entry.Err)
			} else if entry.Task.Enabled {
				return true, nil
			}
		}
	}
	// An unavailable workspace may still have schedules. Leave registration alone.
	return false, errors.Join(problems...)
}

func bundledConfig(config string) bool {
	root, err := os.UserConfigDir()
	if err != nil {
		return false
	}
	path, err := filepath.Abs(config)
	return err == nil && path == filepath.Join(root, "com.chatmark.desktop", "settings.json")
}

func MigrateRegistration(config string) error {
	registrationLock.Lock()
	defer registrationLock.Unlock()
	if !bundledConfig(config) || bundledSchedulerStatus() == serviceUnavailable || !legacyRegistered() {
		return nil
	}
	path, _, err := launchAgent()
	if err != nil {
		return err
	}
	oldConfig, err := exec.Command("/usr/bin/plutil", "-extract", "ProgramArguments.3", "raw", "-o", "-", path).Output()
	if err != nil || strings.TrimSpace(string(oldConfig)) != config {
		return nil
	}
	return enableBundledRegistration()
}

func enableBundledRegistration() error {
	path, domain, err := launchAgent()
	if err != nil {
		return err
	}
	old, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if old != nil && !old.Mode().IsRegular() {
		return errors.New("Expected a regular LaunchAgent configuration file")
	}
	legacyLoaded := legacyRegistered()
	if legacyLoaded {
		service := domain + "/" + launchLabel
		if err := launchctl("bootout", service); err != nil && legacyRegistered() {
			return err
		}
	}
	err = updateBundledScheduler(true)
	if err == nil && bundledSchedulerStatus() == serviceEnabled {
		if old == nil {
			return nil
		}
		if err = os.Remove(path); err == nil {
			return nil
		}
		if !legacyLoaded {
			return errors.Join(err, updateBundledScheduler(false))
		}
	}
	if err == nil {
		err = errors.New("Allow Chatmark background scheduling in System Settings → Login Items")
	}
	if legacyLoaded {
		err = errors.Join(err, updateBundledScheduler(false))
		if old != nil {
			err = errors.Join(err, launchctl("bootstrap", domain, path))
		}
	}
	return err
}

func setLegacyRegistration(config string, enabled bool) error {
	path, domain, err := launchAgent()
	if err != nil {
		return err
	}
	service := domain + "/" + launchLabel
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("Expected a regular LaunchAgent configuration file")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if !enabled {
		if err := launchctl("bootout", service); err != nil && launchctl("print", service) == nil {
			return err
		}
		if err := os.Remove(path); !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	config, err = filepath.Abs(config)
	if err != nil {
		return err
	}
	data := registrationXML(executable, config)
	old, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	loaded := launchctl("print", service) == nil
	if loaded && bytes.Equal(old, data) {
		return nil
	}
	if loaded {
		if err := launchctl("bootout", service); err != nil {
			return err
		}
	}
	restore := func() error {
		if len(old) == 0 {
			err := os.Remove(path)
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if err := installAgent(path, old); err != nil {
			return err
		}
		if loaded {
			return launchctl("bootstrap", domain, path)
		}
		return nil
	}
	if err := installAgent(path, data); err != nil {
		return errors.Join(err, restore())
	}
	if err := launchctl("enable", service); err != nil {
		return errors.Join(err, restore())
	}
	if err := launchctl("bootstrap", domain, path); err != nil {
		return errors.Join(err, restore())
	}
	return nil
}

func installAgent(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	if stat, err := os.Lstat(dir); err != nil || !stat.IsDir() {
		return errors.New("LaunchAgents must be an ordinary directory")
	}
	f, err := os.CreateTemp(dir, ".chatmark-scheduler-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
