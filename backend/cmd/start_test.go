package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/sensu/sensu-go/backend"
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
	t.Setenv("SENSU_BACKEND_CONFIG_FILE", configFileForEnv.Name())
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

func TestNewBackendConfigLabelsAndAnnotations(t *testing.T) {
	t.Run("env var key=value format", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_BACKEND_LABELS", "cluster=docker-compose,env=prod")
		t.Setenv("SENSU_BACKEND_ANNOTATIONS", "owner=ops,url=https://example.com?a=1")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}, true); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := newBackendConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling newBackendConfig: %v", err)
		}

		wantLabels := map[string]string{"cluster": "docker-compose", "env": "prod"}
		if !reflect.DeepEqual(cfg.Labels, wantLabels) {
			t.Fatalf("cfg.Labels = %#v, want %#v", cfg.Labels, wantLabels)
		}
		wantAnnotations := map[string]string{"owner": "ops", "url": "https://example.com?a=1"}
		if !reflect.DeepEqual(cfg.Annotations, wantAnnotations) {
			t.Fatalf("cfg.Annotations = %#v, want %#v", cfg.Annotations, wantAnnotations)
		}
	})

	t.Run("env var json format", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_BACKEND_LABELS", `{"cluster": "docker-compose", "region": "us-east-1"}`)
		t.Setenv("SENSU_BACKEND_ANNOTATIONS", `{"maintainer": "Team A"}`)

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}, true); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := newBackendConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling newBackendConfig: %v", err)
		}

		wantLabels := map[string]string{"cluster": "docker-compose", "region": "us-east-1"}
		if !reflect.DeepEqual(cfg.Labels, wantLabels) {
			t.Fatalf("cfg.Labels = %#v, want %#v", cfg.Labels, wantLabels)
		}
		wantAnnotations := map[string]string{"maintainer": "Team A"}
		if !reflect.DeepEqual(cfg.Annotations, wantAnnotations) {
			t.Fatalf("cfg.Annotations = %#v, want %#v", cfg.Annotations, wantAnnotations)
		}
	})

	t.Run("flag overrides env var and config file", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		configFile := tempConfig(t, "labels:\n  source: yaml\nannotations:\n  source: yaml\n")
		defer func() {
			_ = configFile.Close()
			_ = os.Remove(configFile.Name())
		}()

		t.Setenv("SENSU_BACKEND_LABELS", "source=env")
		t.Setenv("SENSU_BACKEND_ANNOTATIONS", "source=env")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFile.Name())}, true); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}
		if err := cmd.Flags().Set(flagLabels, "source=flag"); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Flags().Set(flagAnnotations, "source=flag"); err != nil {
			t.Fatal(err)
		}

		cfg, err := newBackendConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling newBackendConfig: %v", err)
		}

		if !reflect.DeepEqual(cfg.Labels, map[string]string{"source": "flag"}) {
			t.Fatalf("cfg.Labels = %#v, want map[source:flag]", cfg.Labels)
		}
		if !reflect.DeepEqual(cfg.Annotations, map[string]string{"source": "flag"}) {
			t.Fatalf("cfg.Annotations = %#v, want map[source:flag]", cfg.Annotations)
		}
	})

	t.Run("yaml config file used when env and flag unset", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		configFile := tempConfig(t, "labels:\n  cluster: from-yaml\nannotations:\n  owner: from-yaml\n")
		defer func() {
			_ = configFile.Close()
			_ = os.Remove(configFile.Name())
		}()

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFile.Name())}, true); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := newBackendConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling newBackendConfig: %v", err)
		}

		if !reflect.DeepEqual(cfg.Labels, map[string]string{"cluster": "from-yaml"}) {
			t.Fatalf("cfg.Labels = %#v, want map[cluster:from-yaml]", cfg.Labels)
		}
		if !reflect.DeepEqual(cfg.Annotations, map[string]string{"owner": "from-yaml"}) {
			t.Fatalf("cfg.Annotations = %#v, want map[owner:from-yaml]", cfg.Annotations)
		}
	})

	t.Run("env var key=value overrides yaml config", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		configFile := tempConfig(t, "labels:\n  cluster: from-yaml\nannotations:\n  owner: from-yaml\n")
		defer func() {
			_ = configFile.Close()
			_ = os.Remove(configFile.Name())
		}()

		t.Setenv("SENSU_BACKEND_LABELS", `"tags=a,b",cluster=from-env`)
		t.Setenv("SENSU_BACKEND_ANNOTATIONS", "owner=from-env")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFile.Name())}, true); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := newBackendConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling newBackendConfig: %v", err)
		}

		wantLabels := map[string]string{"tags": "a,b", "cluster": "from-env"}
		if !reflect.DeepEqual(cfg.Labels, wantLabels) {
			t.Fatalf("cfg.Labels = %#v, want %#v", cfg.Labels, wantLabels)
		}
		wantAnnotations := map[string]string{"owner": "from-env"}
		if !reflect.DeepEqual(cfg.Annotations, wantAnnotations) {
			t.Fatalf("cfg.Annotations = %#v, want %#v", cfg.Annotations, wantAnnotations)
		}
	})

	t.Run("whitespace env vars produce empty maps", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_BACKEND_LABELS", "   ")
		t.Setenv("SENSU_BACKEND_ANNOTATIONS", "   ")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}, true); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := newBackendConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling newBackendConfig: %v", err)
		}

		if cfg.Labels == nil || len(cfg.Labels) != 0 {
			t.Fatalf("cfg.Labels = %#v, want empty map", cfg.Labels)
		}
		if cfg.Annotations == nil || len(cfg.Annotations) != 0 {
			t.Fatalf("cfg.Annotations = %#v, want empty map", cfg.Annotations)
		}
	})

	t.Run("invalid env var returns error", func(t *testing.T) {
		for _, envVar := range []string{
			"SENSU_BACKEND_LABELS",
			"SENSU_BACKEND_ANNOTATIONS",
		} {
			t.Run(envVar, func(t *testing.T) {
				viper.Reset()
				defer viper.Reset()

				t.Setenv(envVar, "not-a-valid-map")

				cmd := &cobra.Command{Use: "test"}
				if err := handleConfig(cmd, []string{}, true); err != nil {
					t.Fatalf("unexpected error while calling handleConfig: %v", err)
				}

				if _, err := newBackendConfig(cmd); err == nil {
					t.Fatalf("expected error for invalid %s, got nil", envVar)
				}
			})
		}
	})
}

func TestStartCommandPassesLabelsAndAnnotations(t *testing.T) {
	t.Run("passes env labels and annotations to initialize", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_BACKEND_LABELS", "cluster=docker-compose,env=prod")
		t.Setenv("SENSU_BACKEND_ANNOTATIONS", "owner=platform")

		stopErr := errors.New("stop-after-init")
		var gotCfg *backend.Config
		cmd := StartCommand(func(_ context.Context, cfg *backend.Config) (*backend.Backend, error) {
			gotCfg = cfg
			return nil, stopErr
		})
		cmd.SetArgs([]string{})

		err := cmd.Execute()
		if !errors.Is(err, stopErr) {
			t.Fatalf("Execute() error = %v, want %v", err, stopErr)
		}
		if gotCfg == nil {
			t.Fatal("expected initialize to receive backend config")
		}
		wantLabels := map[string]string{"cluster": "docker-compose", "env": "prod"}
		if !reflect.DeepEqual(gotCfg.Labels, wantLabels) {
			t.Fatalf("gotCfg.Labels = %#v, want %#v", gotCfg.Labels, wantLabels)
		}
		wantAnnotations := map[string]string{"owner": "platform"}
		if !reflect.DeepEqual(gotCfg.Annotations, wantAnnotations) {
			t.Fatalf("gotCfg.Annotations = %#v, want %#v", gotCfg.Annotations, wantAnnotations)
		}
	})

	t.Run("invalid env fails before initialize is called", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_BACKEND_LABELS", "invalid-no-equals")

		called := false
		cmd := StartCommand(func(_ context.Context, _ *backend.Config) (*backend.Backend, error) {
			called = true
			return nil, nil
		})
		cmd.SetArgs([]string{})

		if err := cmd.Execute(); err == nil {
			t.Fatal("expected error for invalid SENSU_BACKEND_LABELS, got nil")
		}
		if called {
			t.Fatal("initialize should not have been called on invalid config")
		}
	})
}
