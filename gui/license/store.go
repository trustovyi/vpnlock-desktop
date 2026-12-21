package license

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

var ErrStorage = errors.New("Не удалось сохранить настройки System Kill Switch")

type Preferences struct {
	OwnAddresses []string `json:"own_addresses"`
	LANOverride  *bool    `json:"lan_override,omitempty"`
}

type State struct {
	EndpointIPs []string    `json:"endpoint_ips,omitempty"`
	Response    Response    `json:"response"`
	Preferences Preferences `json:"preferences"`
}

type Store struct{ path string }

func UserStore() Store {
	dir, err := os.UserConfigDir()
	if err != nil {
		return Store{}
	}
	return NewStore(filepath.Join(dir, "vpnlock", "license.json"))
}

func NewStore(path string) Store { return Store{path: path} }

func (s Store) Load() (State, error) {
	var state State
	if s.path == "" {
		return state, ErrStorage
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil || json.Unmarshal(data, &state) != nil {
		return State{}, ErrStorage
	}
	return state, nil
}

func (s Store) Save(state State) error {
	if s.path == "" {
		return ErrStorage
	}
	data, err := json.Marshal(state)
	if err != nil {
		return ErrStorage
	}
	dir := filepath.Dir(s.path)
	if os.MkdirAll(dir, 0o700) != nil {
		return ErrStorage
	}
	f, err := os.CreateTemp(dir, ".license-*")
	if err != nil {
		return ErrStorage
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil || os.Rename(f.Name(), s.path) != nil {
		return ErrStorage
	}
	return nil
}

func (s Store) Remove() error {
	if s.path == "" {
		return ErrStorage
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrStorage
	}
	return nil
}
