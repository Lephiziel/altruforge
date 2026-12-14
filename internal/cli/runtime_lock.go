package cli

import (
	"errors"
	"os"
	"path/filepath"
)

var errRuntimeAlreadyLocked = errors.New("another Altruforge run is active")

func acquireRuntimeLock() (release func(), held bool, err error) {
	dir, err := userConfigDir()
	if err != nil {
		return nil, false, err
	}
	path := filepath.Join(dir, "altruforge", "runtime.lock")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, false, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	unlock, acquired, err := lockRuntimeFile(file)
	if err != nil {
		_ = file.Close()
		return nil, false, err
	}
	if !acquired {
		_ = file.Close()
		return nil, true, nil
	}
	return func() {
		_ = unlock()
		_ = file.Close()
	}, false, nil
}
