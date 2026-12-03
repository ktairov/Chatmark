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

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

const launchLabel = "com.chatmark.go-preview.scheduler"
const bundledLabel = launchLabel + ".signed"
const previousBundledLabel = launchLabel + ".bundled"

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

type SchedulerState uint8

const (
	SchedulerChecking SchedulerState = iota
	SchedulerMissing
	SchedulerReady
	SchedulerApproval
	SchedulerLaunchFailed
)

const schedulerApprovalMessage = "Allow Chatmark background scheduling in System Settings → Login Items"

var teamSignedScheduler = sync.OnceValue(func() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	executable, err := os.Executable()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/usr/bin/codesign", "-dv", "--verbose=4", executable).CombinedOutput()
	return err == nil && hasSigningTeam(output)
})

func hasSigningTeam(output []byte) bool {
	for line := range bytes.SplitSeq(output, []byte("\n")) {
		if team, ok := bytes.CutPrefix(line, []byte("TeamIdentifier=")); ok {
			return len(team) == 10 && bytes.IndexFunc(team, func(r rune) bool {
				return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
			}) == -1
		}
	}
	return false
}

func RegistrationState(config string) SchedulerState {
	registrationLock.Lock()
	defer registrationLock.Unlock()
	if bundledConfig(config) {
		status := bundledSchedulerStatus()
		job, loaded := schedulerJob(bundledLabel)
		switch {
		case status == serviceRequiresApproval:
			return SchedulerApproval
		case status == serviceEnabled && teamSignedScheduler():
			if !loaded || schedulerSpawnFailed(job) {
				return SchedulerLaunchFailed
			}
			return SchedulerReady
		case loaded:
			return SchedulerLaunchFailed
		}
	}
	job, loaded := schedulerJob(launchLabel)
	if !loaded {
		return SchedulerMissing
	}
	if schedulerSpawnFailed(job) {
		return SchedulerLaunchFailed
	}
	return SchedulerReady
}

func schedulerJob(label string) ([]byte, bool) {
	_, domain, err := launchAgent()
	if err != nil {
		return nil, false
	}
	output, err := launchctlOutput("print", domain+"/"+label)
	return output, err == nil
}

func schedulerSpawnFailed(output []byte) bool {
	for line := range bytes.SplitSeq(output, []byte("\n")) {
		if bytes.Equal(bytes.TrimSpace(line), []byte("job state = spawn failed")) {
			return true
		}
	}
	return false
}

func legacyRegistered() bool {
	_, loaded := schedulerJob(launchLabel)
	return loaded
}

func launchctlOutput(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("launchctl %s: %w: %s", args[0], err, bytes.TrimSpace(out))
	}
	return out, nil
}

func launchctl(args ...string) error {
	_, err := launchctlOutput(args...)
	return err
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
	if !bundledConfig(config) {
		return setLegacyRegistration(config, enabled)
	}
	if err := retirePreviousBundledScheduler(); err != nil {
		return err
	}
	status := bundledSchedulerStatus()
	if !enabled {
		return errors.Join(disableBundledRegistration(status), setLegacyRegistration(config, false))
	}
	if status == serviceRequiresApproval {
		return errors.New(schedulerApprovalMessage)
	}
	if status != serviceUnavailable && teamSignedScheduler() {
		return enableBundledRegistration(config)
	}
	if err := disableBundledRegistration(status); err != nil {
		return err
	}
	return setLegacyRegistration(config, true)
}

func retirePreviousBundledScheduler() error {
	_, loaded := schedulerJob(previousBundledLabel)
	if !loaded {
		return nil
	}
	_, domain, err := launchAgent()
	if err != nil {
		return err
	}
	if err := launchctl("bootout", domain+"/"+previousBundledLabel); err != nil {
		if _, loaded := schedulerJob(previousBundledLabel); loaded {
			return err
		}
	}
	return nil
}

func disableBundledRegistration(status int) error {
	if status == serviceUnavailable {
		return nil
	}
	_, loaded := schedulerJob(bundledLabel)
	if !loaded && status != serviceEnabled && status != serviceRequiresApproval {
		return nil
	}
	return updateBundledScheduler(false, loaded)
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
	if !needed && RegistrationState(config) == SchedulerMissing {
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

// RefreshRegistration reconciles the native agent at startup without starting
// a second scheduler or overriding pending macOS approval.
func RefreshRegistration(config, currentWorkspace string) error {
	if runtime.GOOS != "darwin" || config == "" {
		return nil
	}
	registrationLock.Lock()
	defer registrationLock.Unlock()
	status := serviceUnavailable
	isDefaultConfig := bundledConfig(config)
	if isDefaultConfig {
		if err := retirePreviousBundledScheduler(); err != nil {
			return err
		}
		status = bundledSchedulerStatus()
	}
	if status == serviceRequiresApproval {
		return nil
	}
	if status != serviceUnavailable && teamSignedScheduler() {
		_, loaded := schedulerJob(bundledLabel)
		if status == serviceEnabled || loaded {
			return refreshBundledScheduler(config)
		}
		if legacyRegistered() {
			if !legacyRegistrationMatches(config) {
				return nil
			}
			return enableBundledRegistration(config)
		}
		return installMissingScheduler(config, currentWorkspace, func() error {
			return enableBundledRegistration(config)
		})
	}
	// Local ad-hoc builds can use a per-user LaunchAgent, but are not
	// eligible for the bundled service's launch constraint.
	if isDefaultConfig {
		if err := disableBundledRegistration(status); err != nil {
			return err
		}
	}
	if legacyRegistered() {
		if !legacyRegistrationMatches(config) {
			return nil
		}
		return setLegacyRegistration(config, true)
	}
	return installMissingScheduler(config, currentWorkspace, func() error {
		return setLegacyRegistration(config, true)
	})
}

func legacyRegistrationMatches(config string) bool {
	path, _, err := launchAgent()
	if err != nil {
		return false
	}
	oldConfig, err := exec.Command("/usr/bin/plutil", "-extract", "ProgramArguments.3", "raw", "-o", "-", path).Output()
	absolute, pathErr := filepath.Abs(config)
	return err == nil && pathErr == nil && strings.TrimSpace(string(oldConfig)) == absolute
}

func installMissingScheduler(config, currentWorkspace string, install func() error) error {
	needed, err := registrationNeeded(config, currentWorkspace)
	if err != nil || !needed {
		return err
	}
	return install()
}

func schedulerRevision(executable string) (string, error) {
	info, err := os.Stat(executable)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\n%d\n%d\n", executable, info.Size(), info.ModTime().UnixNano()), nil
}

func refreshBundledScheduler(config string) error {
	status := bundledSchedulerStatus()
	if status == serviceRequiresApproval {
		return errors.New(schedulerApprovalMessage)
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	revision, err := schedulerRevision(executable)
	if err != nil {
		return err
	}
	marker := filepath.Join(filepath.Dir(config), "go-scheduler-service-revision")
	previous, _ := os.ReadFile(marker)
	job, loaded := schedulerJob(bundledLabel)
	replace := loaded && (status != serviceEnabled || schedulerSpawnFailed(job)) || status == serviceEnabled && !loaded || string(previous) != revision
	if err := updateBundledScheduler(true, replace); err != nil {
		return err
	}
	if bundledSchedulerStatus() != serviceEnabled {
		return errors.New(schedulerApprovalMessage)
	}
	if string(previous) != revision {
		return settings.AtomicWrite(marker, []byte(revision))
	}
	return nil
}

func enableBundledRegistration(config string) error {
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
	err = refreshBundledScheduler(config)
	if err == nil && bundledSchedulerStatus() == serviceEnabled {
		if old == nil {
			return nil
		}
		if err = os.Remove(path); err == nil {
			return nil
		}
		if !legacyLoaded {
			return errors.Join(err, updateBundledScheduler(false, false))
		}
	}
	if err == nil {
		err = errors.New(schedulerApprovalMessage)
	}
	if legacyLoaded {
		err = errors.Join(err, updateBundledScheduler(false, false))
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
	job, jobErr := launchctlOutput("print", service)
	loaded := jobErr == nil
	if loaded && bytes.Equal(old, data) && !schedulerSpawnFailed(job) {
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
