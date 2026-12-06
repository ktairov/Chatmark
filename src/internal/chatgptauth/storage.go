package chatgptauth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"chatmark/internal/fileops"
)

const limit = 2 << 20

var errLockBusy = errors.New("ChatGPT credential lock is busy")

var providerID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

type identity struct {
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
	Email   string `json:"email,omitempty"`
}

type tokens struct {
	Access   string   `json:"access"`
	Refresh  string   `json:"refresh,omitempty"`
	IDToken  string   `json:"id_token,omitempty"`
	Scopes   []string `json:"scopes"`
	Expiry   int64    `json:"expires_at"`
	Earliest *int64   `json:"earliest_refresh_at,omitempty"`
}

type registration struct {
	Generation string    `json:"generation"`
	Identity   *identity `json:"identity,omitempty"`
	ClientID   string    `json:"client_id"`
	HostID     string    `json:"host_id"`
	Tokens     *tokens   `json:"tokens,omitempty"`
}

type authFile struct {
	HostID        string                     `json:"host_id,omitempty"`
	Registrations map[string]json.RawMessage `json:"registrations"`
}

func (f authFile) account(id string) (registration, error) {
	var value registration
	if raw := f.Registrations[id]; len(raw) != 0 && json.Unmarshal(raw, &value) != nil {
		return value, errors.New("Invalid saved ChatGPT registration")
	}
	return value, nil
}

func (f authFile) set(id string, account registration) error {
	raw, err := json.Marshal(account)
	if err != nil {
		return err
	}
	f.Registrations[id] = raw
	return nil
}

func lock(ctx context.Context, root, id string) (*os.File, error) {
	if !filepath.IsAbs(root) || id != "" && !providerID.MatchString(id) {
		return nil, errors.New("Invalid ChatGPT credential location or provider ID")
	}
	if err := privateDir(root); err != nil {
		return nil, err
	}
	parent := filepath.Join(root, "chatgpt-auth")
	if err := privateDir(parent); err != nil {
		return nil, err
	}
	if id != "" {
		parent = filepath.Join(parent, id)
		if err := privateDir(parent); err != nil {
			return nil, err
		}
	}
	f, err := privateFile(filepath.Join(parent, "session.lock"), os.O_RDWR|os.O_CREATE)
	if err != nil {
		return nil, err
	}
	for {
		err := tryLock(f)
		if err == nil {
			// Only the global credential lock excludes every auth.json writer.
			if id == "" {
				if err := cleanupAuthTemps(root); err != nil {
					f.Close()
					return nil, err
				}
			}
			return f, nil
		}
		if !errors.Is(err, errLockBusy) {
			_ = f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func cleanupAuthTemps(root string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	listing, err := dir.Open(".")
	if err != nil {
		return err
	}
	entries, err := listing.ReadDir(-1)
	listing.Close()
	if err != nil {
		return err
	}
	removed := false
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, ".chatgpt-auth-") || !authTempName.MatchString(name) {
			continue
		}
		// Reuse credential ownership, permission, type and hard-link checks.
		file, err := privateFile(filepath.Join(root, name), os.O_RDONLY)
		if err != nil {
			continue
		}
		info, statErr := file.Stat()
		file.Close()
		current, err := dir.Lstat(name)
		if statErr != nil || err != nil || !os.SameFile(info, current) {
			continue
		}
		if err := dir.Remove(name); err != nil {
			return err
		}
		removed = true
	}
	if removed {
		return fileops.SyncRootParent(dir, "auth.json")
	}
	return nil
}

var authTempName = regexp.MustCompile(`^\.chatgpt-auth-[A-Z2-7]{26,}$`)

func read(root string) (authFile, error) {
	value := authFile{Registrations: map[string]json.RawMessage{}}
	f, err := privateFile(filepath.Join(root, "auth.json"), os.O_RDONLY)
	if os.IsNotExist(err) {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	defer clear(data)
	if err != nil || len(data) > limit || json.Unmarshal(data, &value) != nil {
		return value, errors.New("Cannot read the ChatGPT credential file")
	}
	if value.Registrations == nil {
		value.Registrations = map[string]json.RawMessage{}
	}
	return value, nil
}

func write(root string, value authFile) error {
	f, err := privateFile(filepath.Join(root, ".chatgpt-auth-"+rand.Text()), os.O_RDWR|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := json.NewEncoder(f)
	err = encoder.Encode(value)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return replaceAuthFile(f.Name(), filepath.Join(root, "auth.json"))
}

func readAccount(ctx context.Context, root, id string) (authFile, registration, error) {
	if !providerID.MatchString(id) {
		return authFile{}, registration{}, errors.New("Invalid ChatGPT provider ID")
	}
	f, err := lock(ctx, root, "")
	if err != nil {
		return authFile{}, registration{}, err
	}
	defer f.Close()
	value, err := read(root)
	if err != nil {
		return authFile{}, registration{}, err
	}
	account, err := value.account(id)
	return value, account, err
}

func updateAccount(ctx context.Context, root, id string, change func(*authFile, registration) error) error {
	f, err := lock(ctx, root, "")
	if err != nil {
		return err
	}
	defer f.Close()
	value, err := read(root)
	if err != nil {
		return err
	}
	account, err := value.account(id)
	if err != nil {
		return err
	}
	if err := change(&value, account); err != nil {
		return err
	}
	return write(root, value)
}
