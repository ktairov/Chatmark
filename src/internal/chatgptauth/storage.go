package chatgptauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"golang.org/x/sys/unix"
)

const limit = 2 << 20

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

func owner(f *os.File, mode uint32) error {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	if st.Uid != uint32(os.Geteuid()) || uint32(st.Mode)&unix.S_IFMT != mode {
		return errors.New("ChatGPT credentials require files owned by the current user")
	}
	if mode == unix.S_IFREG && (st.Nlink != 1 || uint32(st.Mode)&0077 != 0) {
		return errors.New("ChatGPT credentials require an owner-only file without hard links")
	}
	if mode == unix.S_IFDIR && uint32(st.Mode)&0022 != 0 {
		return errors.New("ChatGPT credentials require an owner-controlled directory")
	}
	return nil
}

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	fd, err := unix.Open(path, unix.O_DIRECTORY|unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	return owner(f, unix.S_IFDIR)
}

func privateFile(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if err := owner(f, unix.S_IFREG); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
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
	f, err := privateFile(filepath.Join(parent, "session.lock"), unix.O_RDWR|unix.O_CREAT)
	if err != nil {
		return nil, err
	}
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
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

func read(root string) (authFile, error) {
	value := authFile{Registrations: map[string]json.RawMessage{}}
	f, err := privateFile(filepath.Join(root, "auth.json"), unix.O_RDONLY)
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
	f, err := os.CreateTemp(root, ".chatgpt-auth-*")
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
	return os.Rename(f.Name(), filepath.Join(root, "auth.json"))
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
