package sshclient

import (
	"context"

	"github.com/pkg/sftp"
)

// SetRemoteSudo scopes one authorized file-browser connection to this terminal.
// No sudo password is retained after startup, and ordinary uploads are separate.
func (m *Manager) SetRemoteSudo(id string, enabled bool, password string) error {
	s, err := m.get(id)
	if err != nil {
		if !enabled {
			return nil
		}
		return err
	}
	var dial func(context.Context) (*sftp.Client, func(), error)
	if enabled {
		dial, err = m.SudoTransferDialer(id, password)
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return context.Canceled
	}
	s.fileEpoch++
	epoch := s.fileEpoch
	previous := s.fileClose
	s.fileSudo, s.fileClient, s.fileClose = enabled, nil, nil
	ctx, cancel := context.WithCancel(m.ctx)
	if enabled {
		s.fileClose = cancel
	}
	s.mu.Unlock()
	if previous != nil {
		previous()
	}
	if !enabled {
		cancel()
		return nil
	}
	files, cleanup, err := dial(ctx)
	if err != nil {
		cancel()
		return err
	}
	closeFiles := func() { cancel(); cleanup() }
	s.mu.Lock()
	if s.closed || s.fileEpoch != epoch {
		s.mu.Unlock()
		closeFiles()
		return context.Canceled
	}
	s.fileClient, s.fileClose = files, closeFiles
	s.mu.Unlock()
	go func() {
		_ = files.Wait()
		closeFiles()
		s.mu.Lock()
		if s.fileEpoch == epoch {
			s.fileClient, s.fileClose = nil, nil
		}
		s.mu.Unlock()
	}()
	return nil
}
