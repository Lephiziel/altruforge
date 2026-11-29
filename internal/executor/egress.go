package executor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
)

const (
	egressProxyPort     = 3128
	egressProxyCPU      = 0.5
	egressProxyMemoryMB = 256
	egressProxyPIDs     = 128
)

type egressSession struct {
	runID       string
	networkName string
	networkID   string
	proxyName   string
	proxyID     string
	configPath  string
	configDir   string
	proxyIP     string
}

func networkPolicyHash(policy manifest.Network) string {
	hosts := make([]string, 0, len(policy.AllowHosts))
	for _, host := range policy.AllowHosts {
		canonical, _, _, err := parseAllowHost(host)
		if err != nil {
			canonical = strings.ToLower(strings.TrimSpace(host))
		}
		hosts = append(hosts, canonical)
	}
	sort.Strings(hosts)
	data, _ := json.Marshal(struct {
		Mode  string   `json:"mode"`
		Hosts []string `json:"hosts"`
	}{Mode: policy.Mode, Hosts: hosts})
	hash := sha256.Sum256(data)
	return fmt.Sprintf("%x", hash[:])
}

// parseAllowHost canonicalizes one manifest allow_hosts entry. A host without
// an explicit port is allowed on HTTP/HTTPS ports; host:port entries are exact.
func parseAllowHost(value string) (canonical, host string, ports []int, err error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, " \t\r\n/\\*?#@") {
		return "", "", nil, errors.New("expected a hostname or IP address, optionally with a port")
	}
	port := 0
	if strings.HasPrefix(value, "[") {
		parsedHost, portText, splitErr := net.SplitHostPort(value)
		if splitErr != nil {
			return "", "", nil, errors.New("invalid bracketed IPv6 host:port")
		}
		host = parsedHost
		port, err = parsePort(portText)
		if err != nil {
			return "", "", nil, err
		}
	} else if ip := net.ParseIP(value); ip != nil {
		host = ip.String()
	} else if strings.Count(value, ":") == 1 {
		parsedHost, portText, splitErr := net.SplitHostPort(value)
		if splitErr != nil {
			return "", "", nil, errors.New("invalid hostname:port")
		}
		host = parsedHost
		port, err = parsePort(portText)
		if err != nil {
			return "", "", nil, err
		}
	} else if strings.Contains(value, ":") {
		if ip := net.ParseIP(value); ip != nil {
			host = ip.String()
		} else {
			return "", "", nil, errors.New("invalid IPv6 host")
		}
	} else {
		host = value
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
		if isNonPublicIP(ip) {
			return "", "", nil, errors.New("private, local, or special-purpose IPs are not valid egress allow-list targets")
		}
	} else {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if !validDNSName(host) {
			return "", "", nil, errors.New("invalid ASCII DNS hostname")
		}
		if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
			return "", "", nil, errors.New("local-use DNS names are not valid egress allow-list targets")
		}
	}
	if port == 0 {
		ports = []int{80, 443}
		canonical = host
	} else {
		ports = []int{port}
		canonical = net.JoinHostPort(host, strconv.Itoa(port))
	}
	return canonical, host, ports, nil
}

func parsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("port must be between 1 and 65535")
	}
	return port, nil
}

func validDNSName(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func isNonPublicIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		blocked := []string{
			"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
			"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
			"192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
			"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		}
		for _, block := range blocked {
			_, network, _ := net.ParseCIDR(block)
			if network.Contains(v4) {
				return true
			}
		}
		return false
	}
	blocked := []string{
		"::/128", "::1/128", "::ffff:0:0/96", "64:ff9b:1::/48", "100::/64",
		"2001::/23", "2001:db8::/32", "2002::/16", "64:ff9b::/96", "fc00::/7", "fe80::/10", "ff00::/8",
	}
	for _, block := range blocked {
		_, network, _ := net.ParseCIDR(block)
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func buildSquidConfig(allowHosts []string) ([]byte, error) {
	if len(allowHosts) == 0 || len(allowHosts) > 64 {
		return nil, errors.New("egress proxy requires between 1 and 64 allowed hosts")
	}
	entries := make([]squidAllowEntry, 0, len(allowHosts))
	portSet := make(map[int]bool)
	seen := make(map[string]bool)
	for _, value := range allowHosts {
		canonical, host, ports, err := parseAllowHost(value)
		if err != nil {
			return nil, fmt.Errorf("allow_hosts entry %q: %w", value, err)
		}
		if seen[canonical] {
			return nil, fmt.Errorf("duplicate allow_hosts entry %q", value)
		}
		seen[canonical] = true
		entry := squidAllowEntry{host: host, ports: ports}
		if ip := net.ParseIP(host); ip != nil {
			if ip.To4() != nil {
				entry.aclHost = ip.String() + "/32"
			} else {
				entry.aclHost = ip.String() + "/128"
			}
			entry.ip = true
		} else {
			entry.aclHost = host
		}
		for _, port := range ports {
			portSet[port] = true
		}
		entries = append(entries, entry)
	}
	ports := make([]int, 0, len(portSet))
	for port := range portSet {
		ports = append(ports, port)
	}
	sort.Ints(ports)
	portText := make([]string, len(ports))
	for i, port := range ports {
		portText[i] = strconv.Itoa(port)
	}
	var config strings.Builder
	config.WriteString("http_port 3128\n")
	config.WriteString("pid_filename /run/squid.pid\n")
	config.WriteString("coredump_dir /var/spool/squid\n")
	config.WriteString("cache deny all\n")
	config.WriteString("access_log stdio:/dev/stdout\n")
	config.WriteString("acl CONNECT method CONNECT\n")
	config.WriteString("acl Safe_ports port " + strings.Join(portText, " ") + "\n")
	config.WriteString("acl SSL_ports port " + strings.Join(portText, " ") + "\n")
	config.WriteString("http_access deny !Safe_ports\n")
	config.WriteString("http_access deny CONNECT !SSL_ports\n")
	config.WriteString("acl blocked_destination dst 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 192.168.0.0/16 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4 ::/128 ::1/128 ::ffff:0:0/96 64:ff9b::/96 64:ff9b:1::/48 100::/64 2001::/23 2001:db8::/32 2002::/16 fc00::/7 fe80::/10 ff00::/8\n")
	config.WriteString("http_access deny blocked_destination\n")
	config.WriteString("http_access deny to_localhost\n")
	config.WriteString("http_access deny to_linklocal\n")
	for i, entry := range entries {
		hostACL := fmt.Sprintf("allow_host_%02d", i)
		portACL := fmt.Sprintf("allow_port_%02d", i)
		kind := "dstdomain"
		if entry.ip {
			kind = "dst"
		}
		config.WriteString(fmt.Sprintf("acl %s %s %s\n", hostACL, kind, entry.aclHost))
		entryPorts := make([]string, len(entry.ports))
		for j, port := range entry.ports {
			entryPorts[j] = strconv.Itoa(port)
		}
		config.WriteString(fmt.Sprintf("acl %s port %s\n", portACL, strings.Join(entryPorts, " ")))
		config.WriteString(fmt.Sprintf("http_access allow %s %s\n", hostACL, portACL))
	}
	config.WriteString("http_access deny all\n")
	return []byte(config.String()), nil
}

type squidAllowEntry struct {
	host    string
	aclHost string
	ports   []int
	ip      bool
}

func (e Executor) startEgress(ctx context.Context, workspace *Workspace, runID string, identity Identity, policy manifest.Network) (*egressSession, error) {
	if identity.NetworkPolicyHash != networkPolicyHash(policy) {
		return nil, errors.New("egress proxy policy does not match the checkpointed network identity")
	}
	if !digestPattern.MatchString(identity.EgressProxyImage) {
		return nil, errors.New("pinned egress proxy image digest is missing")
	}
	config, err := buildSquidConfig(policy.AllowHosts)
	if err != nil {
		return nil, err
	}
	session := &egressSession{
		runID:       runID,
		networkName: internalNetworkName(runID),
		proxyName:   proxyContainerName(runID),
	}
	session.configDir, err = os.MkdirTemp(filepath.Dir(workspace.path), "altruforge-egress-")
	if err != nil {
		return nil, fmt.Errorf("create private egress policy directory: %w", err)
	}
	if err := os.Chmod(session.configDir, 0o700); err != nil {
		_ = os.RemoveAll(session.configDir)
		return nil, fmt.Errorf("restrict egress policy directory: %w", err)
	}
	session.configPath, err = writeProxyConfig(session.configDir, runID, config)
	if err != nil {
		_ = os.RemoveAll(session.configDir)
		return nil, err
	}
	rollback := func(cause error) (*egressSession, error) {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		return nil, errors.Join(cause, session.cleanup(cleanupCtx, e.docker()))
	}
	networkOut, err := run(ctx, e.docker(), []string{
		"network", "create", "--driver", "bridge", "--internal",
		"--opt", "com.docker.network.bridge.gateway_mode_ipv4=isolated",
		"--label", "com.altruforge.managed=true",
		"--label", "com.altruforge.run=" + runID,
		"--label", "com.altruforge.kind=egress-network",
		session.networkName,
	}, nil, nil)
	if err != nil {
		return rollback(fmt.Errorf("create isolated internal network: %w", err))
	}
	session.networkID, err = dockerObjectID(networkOut)
	if err != nil {
		return rollback(err)
	}
	if err := verifyInternalNetwork(ctx, e.docker(), session.networkID, session.networkName, runID); err != nil {
		return rollback(fmt.Errorf("verify isolated egress network: %w", err))
	}
	proxyArgs := []string{
		"container", "create", "--name", session.proxyName,
		"--label", "com.altruforge.managed=true",
		"--label", "com.altruforge.run=" + runID,
		"--label", "com.altruforge.kind=egress-proxy",
		"--platform", identity.Platform,
		"--network", "bridge",
		"--cpus", strconv.FormatFloat(egressProxyCPU, 'f', -1, 64),
		"--memory", strconv.Itoa(egressProxyMemoryMB) + "m",
		"--pids-limit", strconv.Itoa(egressProxyPIDs),
		"--user", "13:13",
		"--read-only", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges:true",
		"--tmpfs", "/run:rw,noexec,nosuid,size=16m,uid=13,gid=13",
		"--tmpfs", "/var/spool/squid:rw,noexec,nosuid,size=32m,uid=13,gid=13",
		"--tmpfs", "/var/log/squid:rw,noexec,nosuid,size=16m,uid=13,gid=13",
		"--mount", "type=bind,source=" + session.configPath + ",target=/etc/squid/squid.conf,readonly",
		identity.EgressProxyImage,
		"-f", "/etc/squid/squid.conf", "-NYC",
	}
	proxyOut, err := run(ctx, e.docker(), proxyArgs, nil, nil)
	if err != nil {
		return rollback(fmt.Errorf("create isolated egress proxy: %w", err))
	}
	session.proxyID, err = dockerObjectID(proxyOut)
	if err != nil {
		return rollback(err)
	}
	if _, err := run(ctx, e.docker(), []string{"container", "start", session.proxyID}, nil, nil); err != nil {
		return rollback(fmt.Errorf("start egress proxy: %w", err))
	}
	if _, err := run(ctx, e.docker(), []string{"network", "connect", "--alias", "altruforge-egress", session.networkName, session.proxyID}, nil, nil); err != nil {
		return rollback(fmt.Errorf("attach egress proxy to isolated worker network: %w", err))
	}
	session.proxyIP, err = verifyProxyNetwork(ctx, e.docker(), session.proxyID, session.networkName, session.configPath)
	if err != nil {
		return rollback(fmt.Errorf("verify egress proxy isolation: %w", err))
	}
	if err := waitForProxy(ctx, e.docker(), session.proxyID); err != nil {
		return rollback(fmt.Errorf("wait for egress proxy readiness: %w", err))
	}
	return session, nil
}

func (s *egressSession) workerEnvironment() map[string]string {
	proxy := fmt.Sprintf("http://%s:%d", s.proxyIP, egressProxyPort)
	return map[string]string{
		"HTTP_PROXY": proxy, "HTTPS_PROXY": proxy,
		"http_proxy": proxy, "https_proxy": proxy,
		"ALL_PROXY": "", "all_proxy": "",
		"NO_PROXY": "", "no_proxy": "",
	}
}

func (s *egressSession) cleanup(ctx context.Context, docker string) error {
	var errs []error
	if s.proxyID != "" {
		if _, err := run(ctx, docker, []string{"container", "rm", "--force", s.proxyID}, nil, nil); err != nil {
			errs = append(errs, fmt.Errorf("remove egress proxy container: %w", err))
		}
	} else if err := removeOwnedContainerByLabels(ctx, docker, s.runID, "egress-proxy"); err != nil {
		errs = append(errs, fmt.Errorf("remove partially created egress proxy container: %w", err))
	}
	if s.networkID != "" {
		if _, err := run(ctx, docker, []string{"network", "rm", s.networkID}, nil, nil); err != nil {
			errs = append(errs, fmt.Errorf("remove internal egress network: %w", err))
		}
	} else if err := removeOwnedNetworkByLabels(ctx, docker, s.runID); err != nil {
		errs = append(errs, fmt.Errorf("remove partially created internal egress network: %w", err))
	}
	if s.configDir != "" {
		if err := os.RemoveAll(s.configDir); err != nil {
			errs = append(errs, fmt.Errorf("remove egress proxy configuration directory: %w", err))
		}
	}
	return errors.Join(errs...)
}

func removeOwnedContainerByLabels(ctx context.Context, docker, runID, kind string) error {
	out, err := run(ctx, docker, []string{"container", "ls", "--all", "--quiet", "--filter", "label=com.altruforge.run=" + runID, "--filter", "label=com.altruforge.kind=" + kind}, nil, nil)
	if err != nil {
		return err
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil
	}
	if len(ids) != 1 {
		return errors.New("multiple containers match a unique egress ownership label")
	}
	labels, err := run(ctx, docker, []string{"container", "inspect", "--format", "{{index .Config.Labels \"com.altruforge.run\"}}|{{index .Config.Labels \"com.altruforge.kind\"}}", ids[0]}, nil, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(labels)) != runID+"|"+kind {
		return errors.New("egress container ownership labels do not match the current run")
	}
	_, err = run(ctx, docker, []string{"container", "rm", "--force", ids[0]}, nil, nil)
	return err
}

func removeOwnedNetworkByLabels(ctx context.Context, docker, runID string) error {
	out, err := run(ctx, docker, []string{"network", "ls", "--quiet", "--filter", "label=com.altruforge.run=" + runID, "--filter", "label=com.altruforge.kind=egress-network"}, nil, nil)
	if err != nil {
		return err
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil
	}
	if len(ids) != 1 {
		return errors.New("multiple networks match a unique egress ownership label")
	}
	labels, err := run(ctx, docker, []string{"network", "inspect", "--format", "{{index .Labels \"com.altruforge.run\"}}|{{index .Labels \"com.altruforge.kind\"}}", ids[0]}, nil, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(labels)) != runID+"|egress-network" {
		return errors.New("egress network ownership labels do not match the current run")
	}
	_, err = run(ctx, docker, []string{"network", "rm", ids[0]}, nil, nil)
	return err
}

func cloneEnvironment(source map[string]string) map[string]string {
	result := make(map[string]string, len(source)+8)
	for key, value := range source {
		result[key] = value
	}
	return result
}

func waitForProxy(ctx context.Context, docker, proxyID string) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, err := run(probeCtx, docker, []string{"container", "exec", "--user", "0", proxyID, "/usr/bin/bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/3128"}, nil, nil)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("egress proxy did not open its listener within 30 seconds")
		case <-ticker.C:
		}
	}
}

func internalNetworkName(runID string) string { return "altruforge-net-" + runID }

func proxyContainerName(runID string) string { return "altruforge-egress-" + runID }

func dockerObjectID(output []byte) (string, error) {
	id := strings.TrimSpace(string(output))
	if id == "" || strings.ContainsAny(id, " \t\r\n") {
		return "", errors.New("Docker returned an invalid resource ID")
	}
	return id, nil
}

func ensureIPv4(value string) (string, error) {
	address, _, err := net.ParseCIDR(value)
	if err != nil {
		return "", err
	}
	if address.To4() == nil {
		return "", errors.New("Docker internal egress network returned no IPv4 address")
	}
	return address.To4().String(), nil
}

func verifyInternalNetwork(ctx context.Context, docker, networkID, networkName, runID string) error {
	out, err := run(ctx, docker, []string{"network", "inspect", "--format", "{{json .}}", networkID}, nil, nil)
	if err != nil {
		return err
	}
	var network struct {
		ID         string `json:"Id"`
		Name       string `json:"Name"`
		Driver     string `json:"Driver"`
		Internal   bool   `json:"Internal"`
		EnableIPv6 bool   `json:"EnableIPv6"`
		IPAM       struct {
			Config []struct {
				Gateway string `json:"Gateway"`
			} `json:"Config"`
		} `json:"IPAM"`
		Options map[string]string `json:"Options"`
		Labels  map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal(out, &network); err != nil {
		return fmt.Errorf("parse Docker network configuration: %w", err)
	}
	if network.ID != networkID || network.Name != networkName || network.Driver != "bridge" || !network.Internal || network.EnableIPv6 || len(network.IPAM.Config) != 1 || network.IPAM.Config[0].Gateway != "" || network.Options["com.docker.network.bridge.gateway_mode_ipv4"] != "isolated" ||
		network.Labels["com.altruforge.managed"] != "true" || network.Labels["com.altruforge.run"] != runID || network.Labels["com.altruforge.kind"] != "egress-network" {
		return errors.New("Docker network is not the uniquely owned internal bridge required by the egress policy")
	}
	return nil
}

func verifyProxyNetwork(ctx context.Context, docker, proxyID, internalName, configPath string) (string, error) {
	format := "{{json .HostConfig}}|{{json .Mounts}}|{{json .NetworkSettings.Networks}}"
	out, err := run(ctx, docker, []string{"container", "inspect", "--format", format, proxyID}, nil, nil)
	if err != nil {
		return "", err
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) != 3 {
		return "", errors.New("Docker returned incomplete egress proxy configuration")
	}
	var hostConfig struct {
		NetworkMode  string            `json:"NetworkMode"`
		NanoCPUs     int64             `json:"NanoCpus"`
		Memory       int64             `json:"Memory"`
		PidsLimit    int64             `json:"PidsLimit"`
		ReadonlyRoot bool              `json:"ReadonlyRootfs"`
		CapDrop      []string          `json:"CapDrop"`
		SecurityOpts []string          `json:"SecurityOpt"`
		Tmpfs        map[string]string `json:"Tmpfs"`
	}
	if err := json.Unmarshal([]byte(parts[0]), &hostConfig); err != nil {
		return "", err
	}
	var mounts []struct {
		Type        string `json:"Type"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	}
	if err := json.Unmarshal([]byte(parts[1]), &mounts); err != nil {
		return "", err
	}
	var networks map[string]struct {
		Gateway   string `json:"Gateway"`
		IPAddress string `json:"IPAddress"`
	}
	if err := json.Unmarshal([]byte(parts[2]), &networks); err != nil {
		return "", err
	}
	bridge, bridgeOK := networks["bridge"]
	internal, internalOK := networks[internalName]
	if len(networks) != 2 || !bridgeOK || !internalOK || bridge.Gateway == "" || internal.Gateway != "" {
		return "", errors.New("egress proxy networks do not have the expected external bridge and isolated internal attachment")
	}
	if hostConfig.NetworkMode != "bridge" || hostConfig.NanoCPUs != int64(egressProxyCPU*1e9) || hostConfig.Memory != egressProxyMemoryMB*1024*1024 || hostConfig.PidsLimit != egressProxyPIDs || !hostConfig.ReadonlyRoot || !contains(hostConfig.CapDrop, "ALL") || !contains(hostConfig.SecurityOpts, "no-new-privileges:true") {
		return "", errors.New("egress proxy does not have the required resource and privilege limits")
	}
	if hostConfig.Tmpfs["/run"] == "" || hostConfig.Tmpfs["/var/spool/squid"] == "" || hostConfig.Tmpfs["/var/log/squid"] == "" {
		return "", errors.New("egress proxy writable runtime paths are not bounded tmpfs mounts")
	}
	bindCount := 0
	for _, mount := range mounts {
		if mount.Type == "bind" {
			bindCount++
			if mount.Destination != "/etc/squid/squid.conf" || mount.RW || !samePath(mount.Source, configPath) {
				return "", errors.New("egress proxy has an unexpected or writable host bind mount")
			}
			continue
		}
		if mount.Type != "tmpfs" || hostConfig.Tmpfs[mount.Destination] == "" {
			return "", errors.New("egress proxy has an unexpected non-tmpfs mount")
		}
	}
	if bindCount != 1 {
		return "", errors.New("egress proxy configuration is not its only read-only bind mount")
	}
	return ensureIPv4(internal.IPAddress + "/32")
}

func writeProxyConfig(directory, runID string, contents []byte) (string, error) {
	path := filepath.Join(directory, "squid-"+runID+".conf")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("create private egress policy file: %w", err)
	}
	if _, err := f.Write(contents); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write egress policy file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("sync egress policy file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close egress policy file: %w", err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("make egress policy readable by the unprivileged proxy: %w", err)
	}
	return path, nil
}
