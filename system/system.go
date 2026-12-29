// Package system provides information about the system of the current
// process. System information is used for Agent (and potentially
// Backend) Entity context.
package system

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	corev2 "github.com/sensu/core/v2"
	"github.com/sensu/sensu-go/types"
	"github.com/shirou/gopsutil/v3/host"
	shirounet "github.com/shirou/gopsutil/v3/net"
)

const defaultHostname = "unidentified-hostname"

var gomips string

type azureMetadata struct {
	Error          string   `json:"error"`
	NewestVersions []string `json:"newest-versions"`
}

// Info describes the local system, hostname, OS, platform, platform
// family, platform version, and network interfaces.
func Info(includeNetworks bool) (types.System, error) {
	info, err := host.Info()
	if err != nil {
		return types.System{}, err
	}

	system := types.System{
		Arch:            runtime.GOARCH,
		ARMVersion:      getARMVersion(),
		FloatType:       gomips,
		Hostname:        info.Hostname,
		OS:              info.OS,
		Platform:        info.Platform,
		PlatformFamily:  info.PlatformFamily,
		PlatformVersion: info.PlatformVersion,
	}

	if system.Hostname == "" {
		system.Hostname = defaultHostname
	}
	if includeNetworks {
		network, err := NetworkInfo()
		if err == nil {
			system.Network = network
		}
	}

	vmSystem, vmRole, err := host.Virtualization()
	if err == nil {
		system.VMSystem = vmSystem
		system.VMRole = vmRole
	}

	if runtime.GOOS == "linux" {
		libcType, err := getLibCType()
		if err == nil {
			system.LibCType = libcType
		}
	}

	return system, nil
}

func MockInfo() corev2.System {
	return corev2.System{
		Hostname:        "localhost.localdomain",
		OS:              "linux",
		Platform:        "centos",
		PlatformFamily:  "rhel",
		PlatformVersion: "7.8.2003",
		Network: corev2.Network{
			Interfaces: []corev2.NetworkInterface{
				{Name: "lo", MAC: "", Addresses: []string{"127.0.0.1/8", "::1/128"}},
				{Name: "eth0", MAC: "52:54:00:8a:fe:e6", Addresses: []string{"10.0.2.15/24", "fe80::5054:ff:fe8a:fee6/64"}},
				{Name: "eth1", MAC: "08:00:27:2b:88:65", Addresses: []string{"192.168.1.17/24", "fe80::a00:27ff:fe2b:8865/64"}},
			},
		},
		Arch:     "amd64",
		LibCType: "glibc",
		VMSystem: "vbox",
		VMRole:   "guest",
	}
}

func getLibCType() (string, error) {
	output, err := exec.Command("ldd", "--version").CombinedOutput()
	// The command above will return an exit code of 1 on alpine, but still output
	// the relevant information. Therefore, as a workaround, we can inspect stderr
	// and ignore the error if it contains pertinent data about the C library
	if err != nil && !strings.Contains(strings.ToLower(string(output)), "libc") {
		return "", err
	}
	text := strings.ToLower(string(output))
	if strings.Contains(text, "gnu") || strings.Contains(text, "glibc") {
		return "glibc", nil
	}
	if strings.Contains(text, "musl") {
		return "musl", nil
	}
	return "", nil
}

// GetCloudProvider inspects local files, looks up hostnames, and makes HTTP
// requests in order to determine if the local system is running within a cloud
// provider.
func GetCloudProvider(ctx context.Context) string {
	switch runtime.GOOS {
	case "linux":
		// Issue a dmidecode command to see if we are on EC2 or GCP
		logger.Debug("sudo -n dmidecode -s bios-version")
		output, err := exec.Command("sudo", "-n", "dmidecode", "-s", "bios-version").CombinedOutput()
		if err != nil {
			logger.WithError(err).Debug("couldn't run dmidecode")
			return cloudMetadataFallback(ctx)
		}
		text := strings.ToLower(string(output))
		if strings.Contains(text, "amazon") {
			logger.Debug("Running on EC2")
			return "EC2"
		}
		if strings.Contains(text, "google") {
			logger.Debug("Running on GCP")
			return "GCP"
		}
		// At this point, we need to issue a slightly different command to see
		// if we are on Azure
		logger.Debug("sudo -n dmidecode -s system-manufacturer")
		output, err = exec.Command("sudo", "-n", "dmidecode", "-s", "system-manufacturer").CombinedOutput()
		if err != nil {
			logger.WithError(err).Debug("couldn't run dmidecode")
			return cloudMetadataFallback(ctx)
		}
		text = strings.ToLower(string(output))
		if strings.Contains(text, "microsoft") {
			logger.Debug("Running on Azure")
			return "Azure"
		}
	case "windows":
		return cloudMetadataFallback(ctx)
	}
	return ""
}

func cloudMetadataFallback(outerCtx context.Context) string {
	// Older EC2 instances have this file available to unprivileged users
	// See https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/identify_ec2_instances.html
	logger.Debug("Reading /sys/hypervisor/uuid")
	b, err := os.ReadFile("/sys/hypervisor/uuid")
	if err == nil && bytes.HasPrefix(b, []byte("ec2")) {
		logger.Debug("Running on EC2")
		return "EC2"
	} else {
		logger.WithError(err).Debug("couldn't read /sys/hypervisor/uuid")
	}
	ctx, cancel := context.WithCancel(outerCtx)
	defer cancel()
	wg := new(sync.WaitGroup)
	wg.Add(3)
	c1 := dialEC2(ctx, wg)
	c2 := dialGCP(ctx, wg)
	c3 := dialAzure(ctx, wg)
	go func() {
		defer cancel()
		wg.Wait()
	}()
	select {
	case found := <-c1:
		return found
	case found := <-c2:
		return found
	case found := <-c3:
		return found
	case <-ctx.Done():
		return ""
	}
}

func dialEC2(ctx context.Context, wg *sync.WaitGroup) <-chan string {
	return dialEC2FromBase(ctx, wg, "http://169.254.169.254")
}

// dialEC2FromBase is dialEC2 with the metadata base URL injectable for tests.
func dialEC2FromBase(ctx context.Context, wg *sync.WaitGroup, base string) <-chan string {
	c := make(chan string, 1)
	go func() {
		defer wg.Done()
		url := base + "/latest/dynamic/instance-identity"
		logger.Debug("GET " + url)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			// unlikely
			panic(err)
		}
		// IMDSv2 instances reject requests without a session token (401).
		// Attach one when available; IMDSv1 instances ignore the header.
		if token := tokenFromBase(ctx, base); token != "" {
			req.Header.Set("X-aws-ec2-metadata-token", token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logger.WithError(err).Debug("request failed")
			return
		}
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			logger.Debug("Running on EC2")
			c <- "EC2"
		}
	}()
	return c
}

// tokenFromBase requests an IMDSv2 session token from base. It returns an empty
// string when the token endpoint is unavailable (e.g. IMDSv1-only instances),
// allowing callers to fall back to an unauthenticated request.
func tokenFromBase(ctx context.Context, base string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, base+"/latest/api/token", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("X-aws-ec2-metadata-token-ttl-seconds", "60")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		logger.WithError(err).Debug("IMDSv2 token request failed")
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func dialGCP(ctx context.Context, wg *sync.WaitGroup) <-chan string {
	c := make(chan string, 1)
	go func() {
		defer wg.Done()
		logger.Debug("Resolving metadata.google.internal")
		_, err := net.DefaultResolver.LookupHost(ctx, "metadata.google.internal")
		if err == nil {
			logger.Debug("Running on GCP")
			c <- "GCP"
		} else {
			logger.WithError(err).Debug("couldn't resolve metadata.google.internal")
		}
	}()
	return c
}

func dialAzure(ctx context.Context, wg *sync.WaitGroup) <-chan string {
	c := make(chan string, 1)
	go func() {
		defer wg.Done()
		logger.Debug("GET http://169.254.169.254/metadata/instance")
		req, err := http.NewRequestWithContext(ctx, "GET", "http://169.254.169.254/metadata/instance", nil)
		if err != nil {
			// unlikely
			panic(err)
		}
		req.Header.Set("Metadata", "true")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logger.WithError(err).Debug("request failed")
			return
		}
		defer resp.Body.Close()
		var meta azureMetadata
		if err := json.NewDecoder(resp.Body).Decode(&meta); err == nil {
			if len(meta.NewestVersions) > 0 {
				logger.Debug("Running on Azure")
				c <- "Azure"
			}
		}
	}()
	return c
}

// NetworkInfo describes the local network interfaces, including their
// names (e.g. eth0), MACs (if available), and addresses.
func NetworkInfo() (types.Network, error) {
	interfaces, err := shirounet.Interfaces()

	network := types.Network{}

	if err != nil {
		return network, err
	}

	for _, i := range interfaces {
		nInterface := types.NetworkInterface{
			Name: i.Name,
			MAC:  i.HardwareAddr,
		}

		for _, address := range i.Addrs {
			nInterface.Addresses = append(nInterface.Addresses, address.Addr)
		}

		network.Interfaces = append(network.Interfaces, nInterface)
	}

	return network, nil
}
