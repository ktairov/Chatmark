// Command buildapp reserves and packages the next version of the Go preview.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
)

const configPath = "mygo.json"

var numericVersion = regexp.MustCompile(`(?m)^[\t ]*"version"[\t ]*:[\t ]*"(\d+\.\d+\.)(0|[1-9]\d*)"[\t ]*,?[\t ]*\r?$`)

func main() {
	platform := flag.String("platform", "darwin/"+runtime.GOARCH, "darwin/arm64, darwin/amd64 or darwin/universal")
	diskImage := flag.Bool("dmg", false, "also package a drag-to-Applications disk image")
	sign := flag.String("sign", "", "codesign identity (uses the MyGo configuration by default)")
	flag.Parse()
	if err := build(*platform, *diskImage, *sign); err != nil {
		fmt.Fprintln(os.Stderr, "Build:", err)
		os.Exit(1)
	}
}

func build(platform string, diskImage bool, sign string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("Native packaging requires macOS")
	}
	switch platform {
	case "darwin/arm64", "darwin/amd64", "darwin/universal":
	default:
		return errors.New("Choose a macOS packaging target")
	}
	lock, err := buildLock()
	if err != nil {
		return err
	}
	defer lock.Close()

	config, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	updated, version, err := reserveVersion(config)
	if err != nil {
		return err
	}
	// Reserve before packaging so a failed attempt cannot reuse the version
	// of a bundle that may already have been produced.
	if err := saveConfig(updated); err != nil {
		return err
	}
	fmt.Printf("Building Chatmark Go Preview %s\n", version)

	args := []string{"run", "github.com/egoist/mygo/cmd/mygo@v0.7.4", "build", "-platform", platform}
	if !diskImage {
		args = append(args, "-skip-dmg")
	}
	if sign != "" {
		args = append(args, "-sign", sign)
	}
	cmd := exec.Command("go", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func reserveVersion(config []byte) ([]byte, string, error) {
	var value struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(config, &value); err != nil {
		return nil, "", err
	}
	matches := numericVersion.FindAllSubmatchIndex(config, 2)
	if len(matches) != 1 {
		return nil, "", errors.New("MyGo configuration requires one numeric major.minor.build version")
	}
	index := matches[0]
	prefix := string(config[index[2]:index[3]])
	build := string(config[index[4]:index[5]])
	if prefix+build != value.Version {
		return nil, "", errors.New("Cannot identify the current MyGo build number")
	}
	number, err := strconv.ParseUint(build, 10, 32)
	if err != nil || number == 1<<32-1 {
		return nil, "", errors.New("MyGo build number is out of range")
	}
	next := strconv.FormatUint(number+1, 10)
	updated := append([]byte{}, config[:index[4]]...)
	updated = append(updated, next...)
	updated = append(updated, config[index[5]:]...)
	return updated, prefix + next, nil
}

func saveConfig(data []byte) error {
	f, err := os.CreateTemp(".", ".mygo-build-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0644); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), configPath)
}
