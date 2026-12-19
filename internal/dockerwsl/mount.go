package dockerwsl

import (
	"fmt"
	"strings"
)

// TranslateArgs changes only Docker --mount bind sources, never container command
// arguments. The supported guest uses WSL's default /mnt/<drive> automount.
func TranslateArgs(args []string) ([]string, error) {
	result := append([]string(nil), args...)
	// Altruforge issues only the long-form container create command with bind
	// mounts. Other subcommands (including container exec) are opaque data.
	if len(result) < 2 || result[0] != "container" || result[1] != "create" {
		return result, nil
	}
	valueFlags := map[string]bool{"--name": true, "--label": true, "--platform": true, "--network": true, "--cpus": true, "--memory": true, "--pids-limit": true, "--user": true, "--cap-drop": true, "--security-opt": true, "--tmpfs": true, "--mount": true, "--workdir": true, "--env": true, "--entrypoint": true}
	for i := 2; i < len(result); i++ {
		flag, inline, hasEquals := strings.Cut(result[i], "=")
		if !strings.HasPrefix(flag, "-") || flag == "--" {
			break
		} // image and its argv
		if flag == "--read-only" {
			continue
		}
		if !valueFlags[flag] {
			return nil, fmt.Errorf("unsupported controller create option %q", flag)
		}
		value := inline
		if !hasEquals {
			i++
			if i == len(result) {
				return nil, fmt.Errorf("%s requires a value", flag)
			}
			value = result[i]
		}
		if flag != "--mount" {
			continue
		}
		mount, err := translateMount(value)
		if err != nil {
			return nil, err
		}
		if hasEquals {
			result[i] = "--mount=" + mount
		} else {
			result[i] = mount
		}
	}

	return result, nil
}

func translateMount(mount string) (string, error) {
	fields := strings.Split(mount, ",")
	bind := false
	for _, field := range fields {
		if field == "type=bind" {
			bind = true
		}
	}
	if !bind {
		return mount, nil
	}
	found := false
	for i, field := range fields {
		if !strings.HasPrefix(field, "source=") && !strings.HasPrefix(field, "src=") {
			continue
		}
		if found {
			return "", fmt.Errorf("duplicate bind source")
		}
		found = true
		key, source, _ := strings.Cut(field, "=")
		if len(source) < 3 || !((source[0] >= 'A' && source[0] <= 'Z') || (source[0] >= 'a' && source[0] <= 'z')) || source[1] != ':' || (source[2] != '\\' && source[2] != '/') || strings.ContainsRune(source, 0) {
			return "", fmt.Errorf("bind source must be an absolute drive-letter path")
		}
		relative := strings.ReplaceAll(source[3:], `\`, "/")
		for _, part := range strings.Split(relative, "/") {
			if part == ".." || part == "." {
				return "", fmt.Errorf("bind source must be canonical")
			}
		}
		fields[i] = key + "=/mnt/" + strings.ToLower(source[:1]) + "/" + relative
	}
	if !found {
		return "", fmt.Errorf("bind mount has no source")
	}
	return strings.Join(fields, ","), nil
}
