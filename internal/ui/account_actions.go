package ui

import (
	"context"
	"errors"
	"runtime"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
)

func (st *appState) refreshAccount(id string) {
	if st.host.Accounts == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		_ = st.host.Accounts.Refresh(ctx, id)
	}()
}

func vaultHelp() string {
	switch runtime.GOOS {
	case "linux":
		return locales.AcctLinuxVaultHelp()
	case "windows":
		return locales.AcctWindowsVaultHelp()
	default:
		return locales.AcctVaultHelp()
	}
}

func accountErrorText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, domain.ErrAccountAuth):
		return locales.AccountAuthError()
	case errors.Is(err, domain.ErrAccountForbidden):
		return locales.AccountAccessError()
	case errors.Is(err, domain.ErrAccountRateLimit):
		return locales.AccountRateError()
	case errors.Is(err, domain.ErrAccountResponse):
		return locales.AccountResponseError()
	case errors.Is(err, domain.ErrAccountChanged):
		return locales.AccountChangedError()
	case errors.Is(err, domain.ErrAccountEnvironment):
		return locales.AccountEnvError()
	case errors.Is(err, domain.ErrAccountSecret):
		switch runtime.GOOS {
		case "linux":
			return locales.AccountLinuxSecretError()
		case "windows":
			return locales.AccountWindowsSecretError()
		default:
			return locales.AccountSecretError()
		}
	case errors.Is(err, domain.ErrAccountInvalid):
		return locales.AccountInvalidError()
	case errors.Is(err, domain.ErrAccountBusy):
		return locales.AccountBusyError()
	case errors.Is(err, domain.ErrAccountStorage):
		return locales.AccountStorageError()
	case errors.Is(err, domain.ErrAccountPaused):
		return locales.AccountPausedError()
	default:
		return locales.AccountNetworkError()
	}
}
