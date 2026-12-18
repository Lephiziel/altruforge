package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var errRuntimeAlreadyLocked = errors.New("another Altruforge run is active")

func acquireRuntimeLock(runID string) (release func(), owner string, err error) {
	dir, err := userConfigDir()
	if err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, "altruforge", "runtime.lock")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, "", err
	}
	ownerPath := filepath.Join(filepath.Dir(path), "runtime.owner")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, "", err
	}
	unlock, acquired, err := lockRuntimeFile(file)
	if err != nil {
		_ = file.Close()
		return nil, "", err
	}
	if !acquired {
		owner, readErr := readRuntimeOwner(ownerPath)
		_ = file.Close()
		if readErr != nil {
			return nil, "", fmt.Errorf("read runtime lock owner: %w", readErr)
		}
		return nil, owner, nil
	}
	if runID != "" && !runIDPattern.MatchString(runID) {
		_ = unlock()
		_ = file.Close()
		return nil, "", errors.New("invalid runtime lock run ID")
	}
	err = writeRuntimeOwner(ownerPath, runID)
	if err != nil {
		_ = unlock()
		_ = file.Close()
		return nil, "", fmt.Errorf("persist runtime lock owner: %w", err)
	}
	return func() {
		_ = writeRuntimeOwner(ownerPath, "")
		_ = unlock()
		_ = file.Close()
	}, "", nil
}

func readRuntimeOwner(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	owner := strings.TrimSpace(string(raw))
	if owner != "" && !runIDPattern.MatchString(owner) {
		return "", errors.New("runtime owner metadata is malformed")
	}
	return owner, nil
}

func writeRuntimeOwner(path, runID string) error {
	if runID != "" && !runIDPattern.MatchString(runID) {
		return errors.New("invalid runtime lock run ID")
	}
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".runtime-owner-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err = file.Chmod(0600); err == nil && runID != "" {
		_, err = file.WriteString(runID + "\n")
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(temp, path); err != nil {
		return err
	}
	return nil
}
