package cli

import (
	"errors"
	"fmt"
	"io"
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
		raw, readErr := io.ReadAll(io.LimitReader(file, 128))
		_ = file.Close()
		if readErr != nil {
			return nil, "", fmt.Errorf("read runtime lock owner: %w", readErr)
		}
		return nil, strings.TrimSpace(string(raw)), nil
	}
	if runID != "" && !runIDPattern.MatchString(runID) {
		_ = unlock()
		_ = file.Close()
		return nil, "", errors.New("invalid runtime lock run ID")
	}
	if err = file.Truncate(0); err == nil {
		_, err = file.Seek(0, 0)
	}
	if err == nil && runID != "" {
		_, err = file.WriteString(runID + "\n")
	}
	if err == nil {
		err = file.Sync()
	}
	if err != nil {
		_ = unlock()
		_ = file.Close()
		return nil, "", fmt.Errorf("persist runtime lock owner: %w", err)
	}
	return func() {
		_ = file.Truncate(0)
		_, _ = file.Seek(0, 0)
		_ = file.Sync()
		_ = unlock()
		_ = file.Close()
	}, "", nil
}
