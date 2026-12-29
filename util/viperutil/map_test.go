package viperutil

import (
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestParseStringMap(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    map[string]string
		wantErr bool
	}{
		{
			name:  "empty string",
			input: "",
			want:  map[string]string{},
		},
		{
			name:  "whitespace only",
			input: "   \t\n ",
			want:  map[string]string{},
		},
		{
			name:  "json empty object",
			input: "{}",
			want:  map[string]string{},
		},
		{
			name:  "json single pair",
			input: `{"cluster":"docker-compose"}`,
			want:  map[string]string{"cluster": "docker-compose"},
		},
		{
			name:  "json multiple pairs with spaces and special chars",
			input: `  {"region": "us-east-1", "url": "https://example.com?a=1,2&b=3"}  `,
			want: map[string]string{
				"region": "us-east-1",
				"url":    "https://example.com?a=1,2&b=3",
			},
		},
		{
			name:  "key=value single pair",
			input: "cluster=docker-compose",
			want:  map[string]string{"cluster": "docker-compose"},
		},
		{
			name:  "key=value single pair with comma in value",
			input: "tags=a,b,c",
			want:  map[string]string{"tags": "a,b,c"},
		},
		{
			name:  "key=value single quoted pair",
			input: `"cluster=docker-compose"`,
			want:  map[string]string{"cluster": "docker-compose"},
		},
		{
			name:  "key=value multiple pairs",
			input: "cluster=docker-compose,env=prod",
			want: map[string]string{
				"cluster": "docker-compose",
				"env":     "prod",
			},
		},
		{
			name:  "key=value multiple pairs with spaces after comma",
			input: "cluster=docker-compose, env=prod, team=platform ops",
			want: map[string]string{
				"cluster": "docker-compose",
				"env":     "prod",
				"team":    "platform ops",
			},
		},
		{
			name:  "key=value csv quoted value containing comma",
			input: `"tags=a,b",env=prod`,
			want: map[string]string{
				"tags": "a,b",
				"env":  "prod",
			},
		},
		{
			name:  "key=value containing equals sign",
			input: "url=https://example.com?a=1&b=2",
			want: map[string]string{
				"url": "https://example.com?a=1&b=2",
			},
		},
		{
			name:  "key=value empty value",
			input: "empty=",
			want:  map[string]string{"empty": ""},
		},
		{
			name:  "key=value multiple pairs with empty value",
			input: "empty=,env=prod",
			want: map[string]string{
				"empty": "",
				"env":   "prod",
			},
		},
		{
			name:  "key=value multiple pairs where value contains equals",
			input: "url=https://example.com?a=1,env=prod",
			want: map[string]string{
				"url": "https://example.com?a=1",
				"env": "prod",
			},
		},
		{
			name:  "key=value duplicate keys last wins",
			input: "env=dev,env=prod",
			want:  map[string]string{"env": "prod"},
		},
		{
			name:  "key=value single quoted pair with comma and spaces",
			input: `"tags=a, b, c"`,
			want:  map[string]string{"tags": "a, b, c"},
		},
		{
			name:  "json empty object with surrounding whitespace",
			input: "  { }  ",
			want:  map[string]string{},
		},
		{
			name:    "invalid json",
			input:   `{"cluster":`,
			wantErr: true,
		},
		{
			name:    "json non-string value",
			input:   `{"count": 123}`,
			wantErr: true,
		},
		{
			name:    "json array rejected",
			input:   `["a","b"]`,
			wantErr: true,
		},
		{
			name:    "json null rejected",
			input:   `null`,
			wantErr: true,
		},
		{
			name:    "missing equals",
			input:   "not-a-map",
			wantErr: true,
		},
		{
			name:    "empty key",
			input:   "=value",
			wantErr: true,
		},
		{
			name:    "whitespace-only key",
			input:   "   =value",
			wantErr: true,
		},
		{
			name:    "second pair missing equals",
			input:   "a=1,invalid,b=2",
			wantErr: true,
		},
		{
			name:    "trailing comma in multiple pairs",
			input:   "a=1,b=2,",
			wantErr: true,
		},
		{
			name:    "unterminated csv quote in multiple pairs",
			input:   `a=1,"b=2`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseStringMap(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseStringMap(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParseStringMap(%q) = %#v, want %#v", tt.input, got, tt.want)
			}
		})
	}
}

func TestGetStringMapStringE(t *testing.T) {
	t.Run("flag overrides env and config and returns clone", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("TEST_LABELS", "invalid-without-equals")
		viper.SetEnvPrefix("test")
		viper.AutomaticEnv()
		viper.SetConfigType("yaml")
		if err := viper.ReadConfig(strings.NewReader("labels:\n  from_cfg: yes\n")); err != nil {
			t.Fatal(err)
		}

		var flagLabels map[string]string
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().StringToStringVar(&flagLabels, "labels", nil, "")
		if err := viper.BindPFlags(cmd.Flags()); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Flags().Set("labels", "from_flag=true"); err != nil {
			t.Fatal(err)
		}

		got, err := GetStringMapStringE(cmd, "labels", flagLabels)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]string{"from_flag": "true"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		// Mutating returned map must not mutate flagLabels.
		got["extra"] = "1"
		if _, ok := flagLabels["extra"]; ok {
			t.Fatal("mutating returned map mutated flag variable")
		}
	})

	t.Run("env key=value overrides yaml config", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("TEST_LABELS", "cluster=docker-compose,env=dev")
		viper.SetEnvPrefix("test")
		viper.AutomaticEnv()
		viper.SetConfigType("yaml")
		if err := viper.ReadConfig(strings.NewReader("labels:\n  from_cfg: yes\n")); err != nil {
			t.Fatal(err)
		}

		var flagLabels map[string]string
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().StringToStringVar(&flagLabels, "labels", nil, "")
		if err := viper.BindPFlags(cmd.Flags()); err != nil {
			t.Fatal(err)
		}

		got, err := GetStringMapStringE(cmd, "labels", flagLabels)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]string{"cluster": "docker-compose", "env": "dev"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("yaml config used when flag and env unset", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		viper.SetEnvPrefix("test")
		viper.AutomaticEnv()
		viper.SetConfigType("yaml")
		if err := viper.ReadConfig(strings.NewReader("labels:\n  cluster: yaml-cluster\n")); err != nil {
			t.Fatal(err)
		}

		var flagLabels map[string]string
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().StringToStringVar(&flagLabels, "labels", nil, "")
		if err := viper.BindPFlags(cmd.Flags()); err != nil {
			t.Fatal(err)
		}

		got, err := GetStringMapStringE(cmd, "labels", flagLabels)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]string{"cluster": "yaml-cluster"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("nil cmd reads env json and returns empty map when unset", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		viper.SetEnvPrefix("test")
		viper.AutomaticEnv()

		got, err := GetStringMapStringE(nil, "labels", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("got %#v, want non-nil empty map", got)
		}

		t.Setenv("TEST_LABELS", `{"region":"us-west-2","tier":"backend"}`)
		got, err = GetStringMapStringE(nil, "labels", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]string{"region": "us-west-2", "tier": "backend"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("invalid env string returns error mentioning key", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("TEST_LABELS", "not-a-map")
		viper.SetEnvPrefix("test")
		viper.AutomaticEnv()

		var flagLabels map[string]string
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().StringToStringVar(&flagLabels, "labels", nil, "")
		if err := viper.BindPFlags(cmd.Flags()); err != nil {
			t.Fatal(err)
		}

		_, err := GetStringMapStringE(cmd, "labels", flagLabels)
		if err == nil {
			t.Fatal("expected error for invalid env value, got nil")
		}
		if !strings.Contains(err.Error(), "labels") {
			t.Fatalf("expected error %q to mention key name", err.Error())
		}
	})

	t.Run("whitespace env string returns empty map without error", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		t.Setenv("TEST_LABELS", "   ")
		viper.SetEnvPrefix("test")
		viper.AutomaticEnv()

		var flagLabels map[string]string
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().StringToStringVar(&flagLabels, "labels", nil, "")
		if err := viper.BindPFlags(cmd.Flags()); err != nil {
			t.Fatal(err)
		}

		got, err := GetStringMapStringE(cmd, "labels", flagLabels)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("got %#v, want non-nil empty map", got)
		}
	})

	t.Run("viper map value returned directly", func(t *testing.T) {
		viper.Reset()
		defer viper.Reset()

		viper.Set("labels", map[string]string{"direct": "value"})

		got, err := GetStringMapStringE(nil, "labels", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]string{"direct": "value"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})
}
