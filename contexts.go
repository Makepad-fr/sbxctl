package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type endpointConfig struct {
	Socket    string `json:"socket"`
	Host      string `json:"host,omitempty"`
	SSHConfig string `json:"sshConfig,omitempty"`
}

type namedContext struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	endpointConfig
}

type contextStore string

var contextName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)

func (s contextStore) path(name string) (string, error) {
	if !contextName.MatchString(name) {
		return "", fmt.Errorf("invalid context name %q: use 1–63 letters, digits, hyphens or underscores, starting with a letter or digit", name)
	}
	return filepath.Join(string(s), name+".json"), nil
}

func (s contextStore) read(name string) (endpointConfig, error) {
	var config endpointConfig
	path, err := s.path(name)
	if err != nil {
		return config, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return config, fmt.Errorf("unknown context %q", name)
	}
	if err != nil {
		return config, err
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("read context %q: %w", name, err)
	}
	if err := validateEndpoint(config); err != nil {
		return config, fmt.Errorf("read context %q: %w", name, err)
	}
	return config, nil
}

func (s contextStore) active() (string, error) {
	data, err := os.ReadFile(filepath.Join(string(s), "current"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

func (s contextStore) create(name string, config endpointConfig) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := validateEndpoint(config); err != nil {
		return err
	}
	if err := os.MkdirAll(string(s), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return s.write(path, append(data, '\n'), func(temp, dest string) error {
		err := os.Link(temp, dest)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("context %q already exists", name)
		}
		return err
	})
}

func (s contextStore) use(name string) error {
	if _, err := s.read(name); err != nil {
		return err
	}
	return s.write(filepath.Join(string(s), "current"), []byte(name+"\n"), os.Rename)
}

func (s contextStore) write(path string, data []byte, publish func(string, string) error) error {
	f, err := os.CreateTemp(string(s), ".sbxctl-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return publish(f.Name(), path)
}

func (s contextStore) list() ([]namedContext, error) {
	result := []namedContext{}
	entries, err := os.ReadDir(string(s))
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	active, err := s.active()
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		config, err := s.read(name)
		if err != nil {
			return nil, err
		}
		result = append(result, namedContext{name, name == active, config})
	}
	return result, nil
}

func selectedContext(store contextStore, explicit, env string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if env != "" {
		return env, nil
	}
	name, err := store.active()
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", errors.New("no context selected; use sbxctl context create and context use")
	}
	return name, nil
}

var sshHost = regexp.MustCompile(`^(?:[a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func validateEndpoint(config endpointConfig) error {
	if !filepath.IsAbs(config.Socket) || strings.ContainsAny(config.Socket, "\r\n\x00") {
		return errors.New("--socket requires an absolute Unix socket path")
	}
	if config.Host != "" {
		if !sshHost.MatchString(config.Host) {
			return errors.New("--ssh requires a hostname or SSH config alias, optionally prefixed with a username")
		}
		if strings.ContainsAny(config.Socket, ":%") {
			return errors.New("remote socket paths cannot contain colons or percent signs")
		}
	}
	if config.SSHConfig != "" && (config.Host == "" || !filepath.IsAbs(config.SSHConfig) || strings.ContainsAny(config.SSHConfig, "\r\n\x00")) {
		return errors.New("--ssh-config requires --ssh and an absolute SSH config path")
	}
	return nil
}
