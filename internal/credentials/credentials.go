// Package credentials stores API keys in the system credential store.
package credentials

import (
	"errors"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

// Keep MyGo's app-specific service so preview and installed builds are isolated.
const prefix = "ai-account:"

var errEmptyID = errors.New("missing account ID")

func Set(id, key string) error {
	if strings.TrimSpace(id) == "" {
		return errEmptyID
	}
	if strings.TrimSpace(key) == "" {
		return errors.New("missing API key")
	}
	value := []byte(key)
	defer clear(value)
	// Disable Windows domain roaming. On macOS this option would require
	// the data protection keychain and a signed keychain access group.
	return mygo.Secrets.Set(prefix+id, value, mygo.SecretOptions{ThisDeviceOnly: runtime.GOOS == "windows"})
}

func NotFound(err error) bool { return errors.Is(err, mygo.ErrSecretNotFound) }

func Get(id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", errEmptyID
	}
	value, err := mygo.Secrets.Get(prefix + id)
	defer clear(value)
	if err != nil {
		return "", err
	}
	return string(value), nil
}

// Delete succeeds if the account has no stored key.
func Delete(id string) error {
	if strings.TrimSpace(id) == "" {
		return errEmptyID
	}
	return mygo.Secrets.Delete(prefix + id)
}
