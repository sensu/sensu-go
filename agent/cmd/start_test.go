package cmd

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	corev2 "github.com/sensu/core/v2"
	"github.com/sensu/sensu-go/agent"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestNewAgentConfig(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	_ = cmd.Flags().Set(flagSubscriptions, "dev,ops")

	cfg, err := NewAgentConfig(cmd)
	if err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}

	if !reflect.DeepEqual(cfg.Subscriptions, []string{"dev", "ops"}) {
		t.Fatalf("TestNewAgentConfig() subscriptions = %v, want %v", cfg.Subscriptions, `"dev", "ops"`)
	}
}

func TestNewAgentConfigFlags(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	_ = cmd.Flags().Set(flagLabels, "foo=bar")

	cfg, err := NewAgentConfig(cmd)
	if err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}

	if !reflect.DeepEqual(cfg.Labels, map[string]string{"foo": "bar"}) {
		t.Fatalf("TestNewAgentConfigFlags() labels = %v, want %v", cfg.Labels, `{"foo":"bar"}`)
	}
}

func TestNewAgentConfigKeepaliveLabelsFlags(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	_ = cmd.Flags().Set(flagKeepaliveCheckLabels, "foo=bar")

	cfg, err := NewAgentConfig(cmd)
	if err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}

	if !reflect.DeepEqual(cfg.KeepaliveCheckLabels, map[string]string{"foo": "bar"}) {
		t.Fatalf("TestNewAgentConfigFlags() labels = %v, want %v", cfg.KeepaliveCheckLabels, `{"foo":"bar"}`)
	}
}

func TestNewAgentConfigKeepaliveAnnotationsFlags(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	_ = cmd.Flags().Set(flagKeepaliveCheckAnnotations, "foo=bar")

	cfg, err := NewAgentConfig(cmd)
	if err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}

	if !reflect.DeepEqual(cfg.KeepaliveCheckAnnotations, map[string]string{"foo": "bar"}) {
		t.Fatalf("TestNewAgentConfigFlags() labels = %v, want %v", cfg.KeepaliveCheckAnnotations, `{"foo":"bar"}`)
	}
}

func TestNewAgentConfigKeepalivePipelinesFlag(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	_ = cmd.Flags().Set(flagKeepalivePipelines, "core/v2.Pipeline.a,core/v2.Pipeline b,kazoo")

	cfg, err := NewAgentConfig(cmd)
	if err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}

	if !reflect.DeepEqual(cfg.KeepalivePipelines, []string{"core/v2.Pipeline.a", "core/v2.Pipeline b", "kazoo"}) {
		t.Fatalf("TestNewAgentConfigFlags() labels = %v, want %v", cfg.KeepalivePipelines, `[core/v2.Pipeline.a core/v2.Pipeline b kazoo]`)
	}
}

func TestNewAgentConfig_AgentManagedEntityFlag(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	_ = cmd.Flags().Set(flagAgentManagedEntity, "true")

	cfg, err := NewAgentConfig(cmd)
	if err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}

	if !reflect.DeepEqual(cfg.Labels, map[string]string{corev2.ManagedByLabel: "sensu-agent"}) {
		t.Fatalf("TestNewAgentConfigFlags() labels = %v, want %v", cfg.Labels, map[string]string{corev2.ManagedByLabel: "sensu-agent"})
	}
}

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

func Test_handleConfig(t *testing.T) {
	cmd := &cobra.Command{
		Use: "test",
	}

	// The default config file should be used as a fallback if no config file was
	// defined
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if namespace := viper.GetString(flagNamespace); namespace != "default" {
		t.Fatalf("handleConfig() namespace = %s, want %s", namespace, "default")
	}

	// Create a temporary configuration file to be specified via the flag
	configFileForFlag := tempConfig(t, "namespace: ops")
	defer func() {
		_ = configFileForFlag.Close()
		_ = os.Remove(configFileForFlag.Name())
	}()

	// The configuration file specified via the flag should be used, regardless of
	// its order of appearance
	if err := handleConfig(cmd, []string{
		fmt.Sprintf("--%s=%s", flagUser, agent.DefaultUser),
		fmt.Sprintf("--%s=%s", flagConfigFile, configFileForFlag.Name()),
	}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if namespace := viper.GetString(flagNamespace); namespace != "ops" {
		t.Fatalf("handleConfig() namespace = %s, want %s", namespace, "ops")
	}

	// Create a temporary configuration file to be specified via the environment
	// variable
	configFileForEnv := tempConfig(t, "namespace: dev")
	defer func() {
		_ = configFileForEnv.Close()
		_ = os.Remove(configFileForEnv.Name())
	}()

	// The configuration file specified via the environment variable should be
	// used
	t.Setenv("SENSU_CONFIG_FILE", configFileForEnv.Name())
	if err := handleConfig(cmd, []string{}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if namespace := viper.GetString(flagNamespace); namespace != "dev" {
		t.Fatalf("handleConfig() namespace = %s, want %s", namespace, "dev")
	}

	// The flag should have precedence over the environment variable
	if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFileForFlag.Name())}); err != nil {
		t.Fatal("unexpected error while calling handleConfig: ", err)
	}
	if namespace := viper.GetString(flagNamespace); namespace != "ops" {
		t.Fatalf("handleConfig() namespace = %s, want %s", namespace, "ops")
	}
}

func TestNewAgentConfigLabelsAndAnnotationsEnv(t *testing.T) {
	t.Run("env var key=value format", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_LABELS", "cluster=docker-compose,env=prod")
		t.Setenv("SENSU_ANNOTATIONS", "owner=ops,url=https://example.com?a=1")
		t.Setenv("SENSU_KEEPALIVE_CHECK_LABELS", "team=sre")
		t.Setenv("SENSU_KEEPALIVE_CHECK_ANNOTATIONS", "runbook=https://wiki.internal/keepalive?id=1")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}

		if !reflect.DeepEqual(cfg.Labels, map[string]string{"cluster": "docker-compose", "env": "prod"}) {
			t.Fatalf("cfg.Labels = %#v, want cluster=docker-compose,env=prod", cfg.Labels)
		}
		if !reflect.DeepEqual(cfg.Annotations, map[string]string{"owner": "ops", "url": "https://example.com?a=1"}) {
			t.Fatalf("cfg.Annotations = %#v", cfg.Annotations)
		}
		if !reflect.DeepEqual(cfg.KeepaliveCheckLabels, map[string]string{"team": "sre"}) {
			t.Fatalf("cfg.KeepaliveCheckLabels = %#v", cfg.KeepaliveCheckLabels)
		}
		if !reflect.DeepEqual(cfg.KeepaliveCheckAnnotations, map[string]string{"runbook": "https://wiki.internal/keepalive?id=1"}) {
			t.Fatalf("cfg.KeepaliveCheckAnnotations = %#v", cfg.KeepaliveCheckAnnotations)
		}
	})

	t.Run("env var json format", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_LABELS", `{"region": "us-east-1", "type": "website"}`)
		t.Setenv("SENSU_ANNOTATIONS", `{"maintainer": "Team A"}`)

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}

		wantLabels := map[string]string{"region": "us-east-1", "type": "website"}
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

		t.Setenv("SENSU_LABELS", "source=env")
		t.Setenv("SENSU_ANNOTATIONS", "source=env")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFile.Name())}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}
		if err := cmd.Flags().Set(flagLabels, "source=flag"); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Flags().Set(flagAnnotations, "source=flag"); err != nil {
			t.Fatal(err)
		}

		cfg, err := NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}

		if !reflect.DeepEqual(cfg.Labels, map[string]string{"source": "flag"}) {
			t.Fatalf("cfg.Labels = %#v, want map[source:flag]", cfg.Labels)
		}
		if !reflect.DeepEqual(cfg.Annotations, map[string]string{"source": "flag"}) {
			t.Fatalf("cfg.Annotations = %#v, want map[source:flag]", cfg.Annotations)
		}
	})

	t.Run("invalid env var returns error", func(t *testing.T) {
		for _, envVar := range []string{
			"SENSU_LABELS",
			"SENSU_ANNOTATIONS",
			"SENSU_KEEPALIVE_CHECK_LABELS",
			"SENSU_KEEPALIVE_CHECK_ANNOTATIONS",
		} {
			t.Run(envVar, func(t *testing.T) {
				viper.Reset()
				defer viper.Reset()

				t.Setenv(envVar, "not-a-valid-map")

				cmd := &cobra.Command{Use: "test"}
				if err := handleConfig(cmd, []string{}); err != nil {
					t.Fatalf("unexpected error while calling handleConfig: %v", err)
				}

				if _, err := NewAgentConfig(cmd); err == nil {
					t.Fatalf("expected error for invalid %s, got nil", envVar)
				}
			})
		}
	})

	t.Run("keepalive check env vars json format and flag precedence", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_KEEPALIVE_CHECK_LABELS", `{"tier":"critical","team":"sre"}`)
		t.Setenv("SENSU_KEEPALIVE_CHECK_ANNOTATIONS", `{"runbook":"https://wiki.internal/ka"}`)

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}

		wantLabels := map[string]string{"tier": "critical", "team": "sre"}
		if !reflect.DeepEqual(cfg.KeepaliveCheckLabels, wantLabels) {
			t.Fatalf("cfg.KeepaliveCheckLabels = %#v, want %#v", cfg.KeepaliveCheckLabels, wantLabels)
		}
		wantAnnotations := map[string]string{"runbook": "https://wiki.internal/ka"}
		if !reflect.DeepEqual(cfg.KeepaliveCheckAnnotations, wantAnnotations) {
			t.Fatalf("cfg.KeepaliveCheckAnnotations = %#v, want %#v", cfg.KeepaliveCheckAnnotations, wantAnnotations)
		}

		// Explicitly setting flags overrides env vars.
		if err := cmd.Flags().Set(flagKeepaliveCheckLabels, "tier=override"); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Flags().Set(flagKeepaliveCheckAnnotations, "runbook=override"); err != nil {
			t.Fatal(err)
		}

		cfg, err = NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}
		if !reflect.DeepEqual(cfg.KeepaliveCheckLabels, map[string]string{"tier": "override"}) {
			t.Fatalf("cfg.KeepaliveCheckLabels = %#v, want map[tier:override]", cfg.KeepaliveCheckLabels)
		}
		if !reflect.DeepEqual(cfg.KeepaliveCheckAnnotations, map[string]string{"runbook": "override"}) {
			t.Fatalf("cfg.KeepaliveCheckAnnotations = %#v, want map[runbook:override]", cfg.KeepaliveCheckAnnotations)
		}
	})

	t.Run("yaml config file fallback and env override", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		configFile := tempConfig(t, "labels:\n  cluster: from-yaml\nannotations:\n  owner: from-yaml\nkeepalive-check-labels:\n  team: from-yaml\nkeepalive-check-annotations:\n  doc: from-yaml\n")
		defer func() {
			_ = configFile.Close()
			_ = os.Remove(configFile.Name())
		}()

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFile.Name())}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}

		cfg, err := NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}
		if !reflect.DeepEqual(cfg.Labels, map[string]string{"cluster": "from-yaml"}) {
			t.Fatalf("cfg.Labels = %#v, want map[cluster:from-yaml]", cfg.Labels)
		}
		if !reflect.DeepEqual(cfg.Annotations, map[string]string{"owner": "from-yaml"}) {
			t.Fatalf("cfg.Annotations = %#v, want map[owner:from-yaml]", cfg.Annotations)
		}
		if !reflect.DeepEqual(cfg.KeepaliveCheckLabels, map[string]string{"team": "from-yaml"}) {
			t.Fatalf("cfg.KeepaliveCheckLabels = %#v, want map[team:from-yaml]", cfg.KeepaliveCheckLabels)
		}
		if !reflect.DeepEqual(cfg.KeepaliveCheckAnnotations, map[string]string{"doc": "from-yaml"}) {
			t.Fatalf("cfg.KeepaliveCheckAnnotations = %#v, want map[doc:from-yaml]", cfg.KeepaliveCheckAnnotations)
		}

		// Env key=value overrides YAML config.
		viper.Reset()
		t.Setenv("SENSU_LABELS", "cluster=from-env")
		cmd = &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{fmt.Sprintf("--%s=%s", flagConfigFile, configFile.Name())}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}
		cfg, err = NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}
		if !reflect.DeepEqual(cfg.Labels, map[string]string{"cluster": "from-env"}) {
			t.Fatalf("cfg.Labels = %#v, want map[cluster:from-env]", cfg.Labels)
		}
	})

	t.Run("agent-managed-entity preserves env labels", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("SENSU_LABELS", "cluster=docker-compose,env=prod")

		cmd := &cobra.Command{Use: "test"}
		if err := handleConfig(cmd, []string{}); err != nil {
			t.Fatalf("unexpected error while calling handleConfig: %v", err)
		}
		if err := cmd.Flags().Set(flagAgentManagedEntity, "true"); err != nil {
			t.Fatal(err)
		}

		cfg, err := NewAgentConfig(cmd)
		if err != nil {
			t.Fatalf("unexpected error while calling NewAgentConfig: %v", err)
		}

		want := map[string]string{
			"cluster":             "docker-compose",
			"env":                 "prod",
			corev2.ManagedByLabel: "sensu-agent",
		}
		if !reflect.DeepEqual(cfg.Labels, want) {
			t.Fatalf("cfg.Labels = %#v, want %#v", cfg.Labels, want)
		}
	})
}
