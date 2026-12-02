//go:build linux || darwin

package executor

import (
	"os"
	"strconv"
)

func containerUser() string {
	return strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
}
