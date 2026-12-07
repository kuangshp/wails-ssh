package main

import (
	"errors"

	"wails-ssh/internal/sshclient"
	"wails-ssh/internal/transfer"
)

type SudoUploadAuthorization struct {
	Allowed bool   `json:"allowed"`
	Message string `json:"message"`
}

// SetRemoteSudo switches only file-browser operations for the given terminal.
func (a *App) SetRemoteSudo(id string, enabled bool, password string) (SudoUploadAuthorization, error) {
	if err := a.ready(); err != nil {
		return SudoUploadAuthorization{}, err
	}
	return sudoAuthorizationResult(a.ssh.SetRemoteSudo(id, enabled, password))
}

func sudoAuthorizationResult(err error) (SudoUploadAuthorization, error) {
	if err == nil {
		return SudoUploadAuthorization{Allowed: true}, nil
	}
	var authorization *sshclient.SudoAuthorizationError
	if errors.As(err, &authorization) {
		return SudoUploadAuthorization{Message: authorization.Error()}, nil
	}
	return SudoUploadAuthorization{}, err
}

// AuthorizeSudoUpload checks the separate upload connection before creating a
// job. Passwords are neither saved to profiles nor written to terminal history.
func (a *App) AuthorizeSudoUpload(id, password string) (SudoUploadAuthorization, error) {
	if err := a.ready(); err != nil {
		return SudoUploadAuthorization{}, err
	}
	dial, err := a.ssh.SudoTransferDialer(id, password)
	if err != nil {
		return SudoUploadAuthorization{}, err
	}
	files, cleanup, err := dial(a.ctx)
	if err != nil {
		return sudoAuthorizationResult(err)
	}
	cleanup()
	_ = files.Close()
	return SudoUploadAuthorization{Allowed: true}, nil
}

func (a *App) UploadWithSudo(id string, sources []string, remoteDir, password string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dial, err := a.ssh.SudoTransferDialer(id, password)
	if err != nil {
		return "", err
	}
	return a.transfers.UploadWithSudo(id, sources, remoteDir, transfer.ClientDialer(dial))
}
