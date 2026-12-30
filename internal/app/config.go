package app

import (
	"context"
	"slices"

	"github.com/rigerc/packdex/internal/userconfig"
)

// secretSet is shown instead of a credential.
const secretSet = "set"

// ConfigEntry is one setting. The value of a credential is never given out: it
// reads "set" or is empty.
type ConfigEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
	// Environment marks a value that an environment variable or flag gives, not
	// the file.
	Environment bool `json:"environment,omitempty"`
	// Keyring marks a credential from the system keyring.
	Keyring bool `json:"keyring,omitempty"`
}

// ConfigList returns every setting as packdex will use it.
func (d *Deps) ConfigList() ([]ConfigEntry, error) {
	file, err := userconfig.Load(d.ConfigPath, func(string) string { return "" })
	if err != nil {
		return nil, err
	}
	var out []ConfigEntry
	for _, key := range userconfig.Keys() {
		_, secret, err := userconfig.Lookup(key)
		if err != nil {
			return nil, err
		}
		value := d.Config.Value(key)
		inKeyring := slices.Contains(d.Config.Keyring, key)
		fromEnv := value != file.Value(key) && !inKeyring
		if key == "cache_dir" && value == "" {
			value = d.cacheDir
		}
		if secret && value != "" {
			value = secretSet
		}
		out = append(out, ConfigEntry{Key: key, Value: value, Secret: secret, Environment: fromEnv, Keyring: inKeyring})
	}
	return out, nil
}

// ConfigGet returns one setting.
func (d *Deps) ConfigGet(key string) (ConfigEntry, error) {
	var none ConfigEntry
	key, _, err := userconfig.Lookup(key)
	if err != nil {
		return none, err
	}
	all, err := d.ConfigList()
	if err != nil {
		return none, err
	}
	for _, e := range all {
		if e.Key == key {
			return e, nil
		}
	}
	return none, nil
}

// ConfigSet writes one setting to config.toml, or a credential to the keyring;
// "" removes it.
func (d *Deps) ConfigSet(ctx context.Context, key, value string) (ConfigEntry, error) {
	var none ConfigEntry
	key, secret, err := userconfig.Lookup(key)
	if err != nil {
		return none, err
	}
	if secret {
		if err := d.setCredential(ctx, key, value); err != nil {
			return none, err
		}
		if value != "" {
			value = secretSet
		}
		return ConfigEntry{Key: key, Value: value, Secret: true, Environment: false, Keyring: value != ""}, nil
	}
	if err := userconfig.Set(d.ConfigPath, key, value); err != nil {
		return none, err
	}
	return ConfigEntry{Key: key, Value: value, Secret: false, Environment: false, Keyring: false}, nil
}
