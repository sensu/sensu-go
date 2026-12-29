package cmd

import (
	"fmt"
	"os"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func tempConfig(t *testing.T, content string) *os.File {
	t.Helper()

	file, err := os.CreateTemp(os.TempDir(), "sensu-agent-")
	if err != nil {
		t.Fatalf("error creating tmpFile %q: %s", file.Name(), err)
	}

	_, err = file.WriteString(content)
	if err != nil {
		t.Fatalf("could not write to tmpFile %q: %s", file.Name(), err)
	}

	return file
}

func TestDefaultDisablePlatformMetrics(t *testing.T) {
	if defaultDisablePlatformMetrics != true {
		t.Errorf("defaultDisablePlatformMetrics = %v, want true", defaultDisablePlatformMetrics)
	}
}

func Test_handleConfig(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}

	// The default config file should be used as a fallback if no config file was
	// defined
	if err := handleConfig(cmd, []string{}, true); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if host := viper.GetString(flagAgentHost); host != "[::]" {
		t.Fatalf("handleConfig() host = %s, want %s", host, "[::]")
	}

	// Create a temporary configuration file to be specified via the flag
	configFileForFlag := tempConfig(t, "agent-host: localhost")
	defer func() {
		_ = configFileForFlag.Close()
		_ = os.Remove(configFileForFlag.Name())
	}()

	// The configuration file specified via the flag should be used, regardless of
	// its order of appearance
	if err := handleConfig(cmd, []string{
		fmt.Sprintf("--%s=%s", flagLogLevel, "warn"),
		fmt.Sprintf("--%s=%s", flagConfigFile, configFileForFlag.Name()),
	}, true); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if host := viper.GetString(flagAgentHost); host != "localhost" {
		t.Fatalf("handleConfig() host = %s, want %s", host, "localhost")
	}

	// Create a temporary configuration file to be specified via the environment
	// variable
	configFileForEnv := tempConfig(t, "agent-host: 127.0.0.1")
	defer func() {
		_ = configFileForEnv.Close()
		_ = os.Remove(configFileForEnv.Name())
	}()

	// The configuration file specified via the environment variable should be
	// used
	os.Setenv("SENSU_BACKEND_CONFIG_FILE", configFileForEnv.Name())
	if err := handleConfig(cmd, []string{}, true); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if host := viper.GetString(flagAgentHost); host != "127.0.0.1" {
		t.Fatalf("handleConfig() host = %s, want %s", host, "127.0.0.1")
	}

	// The flag should have precedence over the environment variable
	if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFileForFlag.Name())}, true); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if host := viper.GetString(flagAgentHost); host != "localhost" {
		t.Fatalf("handleConfig() host = %s, want %s", host, "localhost")
	}
}

func TestHandleConfig_DetectCloudProvider(t *testing.T) {
	tests := []struct {
		name       string
		configYAML string
		env        map[string]string
		args       []string
		want       bool
	}{
		{
			name: "default false",
			want: false,
		},
		{
			name:       "enabled via config file",
			configYAML: "detect-cloud-provider: true\n",
			want:       true,
		},
		{
			name:       "enabled via SENSU_DETECT_CLOUD_PROVIDER fallback",
			configYAML: "detect-cloud-provider: false\n",
			env:        map[string]string{envDetectCloudProvider: "true"},
			want:       true,
		},
		{
			name:       "enabled via SENSU_BACKEND_DETECT_CLOUD_PROVIDER",
			configYAML: "detect-cloud-provider: false\n",
			env:        map[string]string{envBackendDetectCloudProvider: "true"},
			want:       true,
		},
		{
			name: "SENSU_BACKEND_DETECT_CLOUD_PROVIDER=false overrides SENSU_DETECT_CLOUD_PROVIDER=true",
			env: map[string]string{
				envBackendDetectCloudProvider: "false",
				envDetectCloudProvider:        "true",
			},
			want: false,
		},
		{
			name: "SENSU_BACKEND_DETECT_CLOUD_PROVIDER=true overrides SENSU_DETECT_CLOUD_PROVIDER=false",
			env: map[string]string{
				envBackendDetectCloudProvider: "true",
				envDetectCloudProvider:        "false",
			},
			want: true,
		},
		{
			name: "CLI flag true overrides SENSU_BACKEND_DETECT_CLOUD_PROVIDER=false",
			env:  map[string]string{envBackendDetectCloudProvider: "false"},
			args: []string{"--detect-cloud-provider"},
			want: true,
		},
		{
			name: "CLI flag false overrides both env vars",
			env: map[string]string{
				envBackendDetectCloudProvider: "true",
				envDetectCloudProvider:        "true",
			},
			args: []string{"--detect-cloud-provider=false"},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			viper.Reset()
			t.Cleanup(viper.Reset)

			// Isolate from any external environment variables.
			t.Setenv("SENSU_BACKEND_CONFIG_FILE", "")
			t.Setenv(envBackendDetectCloudProvider, "")
			t.Setenv(envDetectCloudProvider, "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			args := append([]string{}, tc.args...)
			if tc.configYAML != "" {
				f := tempConfig(t, tc.configYAML)
				t.Cleanup(func() {
					_ = f.Close()
					_ = os.Remove(f.Name())
				})
				args = append(args, fmt.Sprintf("--%s=%s", flagConfigFile, f.Name()))
			}

			cmd := &cobra.Command{Use: "start"}
			if err := handleConfig(cmd, args, true); err != nil {
				t.Fatalf("handleConfig() unexpected error: %v", err)
			}
			if err := cmd.Flags().Parse(args); err != nil {
				t.Fatalf("Flags().Parse() unexpected error: %v", err)
			}
			if err := viper.BindPFlags(cmd.Flags()); err != nil {
				t.Fatalf("viper.BindPFlags() unexpected error: %v", err)
			}

			if got := viper.GetBool(flagDetectCloudProvider); got != tc.want {
				t.Fatalf("detect-cloud-provider = %v, want %v", got, tc.want)
			}
		})
	}
}
