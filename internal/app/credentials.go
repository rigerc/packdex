package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/rigerc/packdex/internal/model"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/userconfig"
)

// Warnings about where credentials are kept.
const (
	WarnKeyring            model.Code = "keyring_failed"
	WarnCredentialInConfig model.Code = "credential_in_config" // #nosec G101 -- a warning code
)

// LoadCredentials adds the credentials in store that the environment did not
// give to cfg. A system without a keyring is normal and says nothing; one that
// fails is asked once, since a locked keyring prompts on every call.
func LoadCredentials(ctx context.Context, cfg *userconfig.Config, store secrets.Store) []model.Warning {
	for _, key := range userconfig.CredentialKeys() {
		if cfg.Value(key) != "" {
			continue
		}
		value, err := store.Get(ctx, secretName(key))
		switch {
		case err == nil:
			cfg.AddFromKeyring(key, value)
		case errors.Is(err, secrets.ErrNotFound):
		case errors.Is(err, secrets.ErrUnavailable), ctx.Err() != nil:
			return nil
		default:
			return []model.Warning{{
				Code:    WarnKeyring,
				Message: "cannot read credentials from the system keyring, so they are not used: " + err.Error(),
				Entries: nil,
			}}
		}
	}
	return nil
}

// CredentialsInFile warns about credentials in config.toml, where older versions
// kept them.
func (d *Deps) CredentialsInFile() []model.Warning {
	keys := d.Config.KeysInFile()
	if len(keys) == 0 {
		return nil
	}
	return []model.Warning{{
		Code: WarnCredentialInConfig,
		Message: "config.toml holds " + strings.Join(keys, ", ") + ", which packdex does not read from there. " +
			"Run packdex config set for each to move it to the system keyring. " +
			"If the file was ever committed or shared, replace the credential at its service",
		Entries: keys,
	}}
}

// secretName is the name of a credential in the keyring.
func secretName(key string) string {
	_, name, _ := strings.Cut(key, ".")
	return name
}

// environmentName is the variable that also gives a credential.
func environmentName(key string) string { return strings.ToUpper(secretName(key)) }

// setCredential saves a credential in the keyring, or deletes it when value is
// empty, and removes it from config.toml, where older versions kept it.
func (d *Deps) setCredential(ctx context.Context, key, value string) error {
	if strings.ContainsFunc(value, unicode.IsControl) {
		return usage(key+": the value holds control characters", "")
	}
	var err error
	if value != "" {
		err = d.Secrets.Set(ctx, secretName(key), value)
	} else if err = d.Secrets.Delete(ctx, secretName(key)); errors.Is(err, secrets.ErrNotFound) || errors.Is(err, secrets.ErrUnavailable) {
		err = nil // nothing is stored, which is what was asked for
	}
	if err != nil {
		hint := "Unlock the keyring, or set the environment variable " + environmentName(key) + " instead"
		if errors.Is(err, secrets.ErrUnavailable) {
			hint = "Set the environment variable " + environmentName(key) + " instead"
		}
		return &model.Error{
			Code: model.CodeKeyring, Message: "cannot change " + key + " in the system keyring",
			Hint: hint, Entries: nil, Err: err,
		}
	}
	// A config.toml without the credential is left alone, and not created.
	if !slices.Contains(d.Config.KeysInFile(), key) {
		return nil
	}
	if err := userconfig.Set(d.ConfigPath, key, ""); err != nil {
		return err
	}
	file, err := userconfig.Load(d.ConfigPath, func(string) string { return "" })
	if err != nil {
		return err
	}
	d.Config.InFile = file.InFile
	return nil
}
