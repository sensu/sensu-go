package viperutil

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// GetStringMapStringE retrieves a string map configuration value from cmd's
// bound flag (when explicitly set on the CLI) or from Viper (environment
// variables, config files, or defaults).
//
// When the value originates as a raw string (for example from an environment
// variable), it supports both JSON objects (e.g. `{"k":"v"}`) and pflag-style
// comma-separated key=value pairs (e.g. `k1=v1,k2=v2`).
func GetStringMapStringE(cmd *cobra.Command, key string, flagVal map[string]string) (map[string]string, error) {
	if cmd != nil {
		if flag := cmd.Flags().Lookup(key); flag != nil && flag.Changed {
			out := make(map[string]string, len(flagVal))
			for k, v := range flagVal {
				out[k] = v
			}
			return out, nil
		}
	}

	raw := viper.Get(key)
	if raw == nil {
		return map[string]string{}, nil
	}

	if s, ok := raw.(string); ok {
		parsed, err := ParseStringMap(s)
		if err != nil {
			return nil, fmt.Errorf("invalid %s value %q: %w", key, s, err)
		}
		return parsed, nil
	}

	return viper.GetStringMapString(key), nil
}

// ParseStringMap parses a string into a map[string]string. It accepts either a
// JSON object (e.g. `{"region":"us-east-1","type":"website"}`) or pflag-style
// key=value pairs (e.g. `cluster=docker-compose` or `a=1,b=2`). An empty or
// whitespace-only string returns an empty map.
func ParseStringMap(val string) (map[string]string, error) {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return map[string]string{}, nil
	}

	if strings.HasPrefix(trimmed, "{") {
		var out map[string]string
		if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
			return nil, err
		}
		if out == nil {
			out = map[string]string{}
		}
		return out, nil
	}

	var pairs []string
	switch strings.Count(trimmed, "=") {
	case 0:
		return nil, fmt.Errorf("must be a JSON object or formatted as key=value")
	case 1:
		s := trimmed
		if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
			s = s[1 : len(s)-1]
		}
		pairs = []string{s}
	default:
		r := csv.NewReader(strings.NewReader(trimmed))
		r.TrimLeadingSpace = true
		var err error
		pairs, err = r.Read()
		if err != nil {
			return nil, err
		}
	}

	out := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		k, v, found := strings.Cut(pair, "=")
		if !found || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("%q must be formatted as key=value", pair)
		}
		out[k] = v
	}
	return out, nil
}
