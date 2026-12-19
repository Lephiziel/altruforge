// Command altruforge-docker-wsl forwards native Windows Docker calls into the
// local altruforge WSL2 guest. Build as docker.exe in a controller-only PATH.
package main

import (
	"github.com/Lephiziel/altruforge/internal/dockerwsl"
	"os"
)

func main() { os.Exit(dockerwsl.Run()) }
