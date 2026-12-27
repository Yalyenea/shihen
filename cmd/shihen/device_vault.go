package main

import (
	"errors"
	"runtime"

	"github.com/egoist/mygo"
)

type deviceVault struct{ mygo.SecretsModule }

func (v deviceVault) Get(id string) ([]byte, error) {
	data, err := v.SecretsModule.Get(id)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, nil
	}
	return data, err
}

func (v deviceVault) Set(id string, data []byte) error {
	return v.SecretsModule.Set(id, data, mygo.SecretOptions{ThisDeviceOnly: runtime.GOOS == "windows"})
}
