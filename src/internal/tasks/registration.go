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
	"time"
)

const launchLabel = "com.chatmark.go-preview.scheduler"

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
	data.WriteString(`</array><key>StartInterval</key><integer>60</integer><key>RunAtLoad</key><true/><key>ProcessType</key><string>Background</string><key>AssociatedBundleIdentifiers</key><array><string>com.chatmark.go-preview</string></array></dict></plist>`)
	return data.Bytes()
}

func SetRegistration(config string, enabled bool) error {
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
