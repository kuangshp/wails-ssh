package sshclient

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"wails-ssh/internal/transfer"
)

func serveFileSudo(t *testing.T, f *fixture, calls *atomic.Int32) {
	t.Helper()
	f.mu.Lock()
	f.execHandler = func(channel ssh.Channel, request *ssh.Request, _ string, _ <-chan *ssh.Request) {
		calls.Add(1)
		_ = request.Reply(true, nil)
		files, err := sftp.NewServer(channel, sftp.WithServerWorkingDirectory(f.root))
		if err != nil {
			t.Error(err)
			return
		}
		_ = files.Serve()
		_ = files.Close()
	}
	f.mu.Unlock()
}

func TestFileOperationsUseAuthorizedRootClientUntilExit(t *testing.T) {
	f := server(t, true)
	m := trustedManager(t, f, nil)
	first, err := m.Connect(f.profile(), "secret", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Connect(f.profile(), "secret", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	ordinary, err := m.SFTP(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	serveFileSudo(t, f, &calls)
	if err := m.SetRemoteSudo(first.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	root, err := m.SFTP(first.ID)
	if err != nil || root == ordinary {
		t.Fatal("root file operations still use the login SFTP client")
	}
	service := transfer.New(m.SFTP, nil)
	defer service.Close()
	directory := filepath.Join(t.TempDir(), "root folder; $(no shell)")
	remote := filepath.ToSlash(directory)
	if runtime.GOOS == "windows" {
		remote = "/" + remote
	}
	if err := service.Mkdir(first.ID, remote); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateFile(first.ID, remote+"/index.html"); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateFile(first.ID, remote+"/index.html"); err == nil {
		t.Fatal("root creation overwrote an existing file")
	}
	listing, err := service.List(first.ID, remote)
	if err != nil || len(listing.Entries) != 1 || listing.Entries[0].Name != "index.html" {
		t.Fatalf("root directory listing failed: %+v, %v", listing, err)
	}
	if err := service.Rename(first.ID, remote+"/index.html", remote+"/renamed.html"); err != nil {
		t.Fatal(err)
	}
	if err := service.Chmod(first.ID, remote+"/renamed.html", "0600"); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(first.ID, remote+"/renamed.html"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("file operations did not reuse the authenticated root connection")
	}
	other, err := m.SFTP(second.ID)
	if err != nil || other == root {
		t.Fatal("root file identity leaked into another tab")
	}
	if err := m.SetRemoteSudo(first.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	restored, err := m.SFTP(first.ID)
	if err != nil || restored != ordinary {
		t.Fatal("exit did not restore the original login SFTP client")
	}
	if _, err := root.RealPath("."); err == nil {
		t.Fatal("root connection survived exit")
	}
	if err := m.SetRemoteSudo(first.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	root, _ = m.SFTP(first.ID)
	if err := m.Disconnect(first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := root.RealPath("."); err == nil {
		t.Fatal("root file connection survived terminal disconnect")
	}
	if _, err := other.RealPath("."); err != nil {
		t.Fatal("closing a root tab interrupted another tab")
	}
	if err := m.SetRemoteSudo(second.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	root, _ = m.SFTP(second.ID)
	m.Close()
	if _, err := root.RealPath("."); err == nil {
		t.Fatal("root file connection survived app shutdown")
	}
}

func TestFailedOrPendingRootFileAuthorizationNeverFallsBackToLogin(t *testing.T) {
	f := server(t, true)
	m := trustedManager(t, f, nil)
	connection, err := m.Connect(f.profile(), "secret", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	ordinary, _ := m.SFTP(connection.ID)
	f.mu.Lock()
	f.execHandler = func(channel ssh.Channel, request *ssh.Request, _ string, _ <-chan *ssh.Request) {
		_ = request.Reply(true, nil)
		_, _ = io.WriteString(channel.Stderr(), sudoAuthMarker+"\nsudo: a password is required")
	}
	f.mu.Unlock()
	if err := m.SetRemoteSudo(connection.ID, true, ""); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("missing sudo authorization was not reported: %v", err)
	}
	if _, err := m.SFTP(connection.ID); err == nil {
		t.Fatal("failed root authorization fell back to the login account")
	}
	started := make(chan struct{})
	f.mu.Lock()
	f.execHandler = func(channel ssh.Channel, request *ssh.Request, _ string, _ <-chan *ssh.Request) {
		_ = request.Reply(true, nil)
		close(started)
		_, _ = io.Copy(io.Discard, channel)
	}
	f.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- m.SetRemoteSudo(connection.ID, true, "") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("root file connection did not start")
	}
	if _, err := m.SFTP(connection.ID); err == nil {
		t.Fatal("pending root authorization exposed the ordinary client")
	}
	if err := m.SetRemoteSudo(connection.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("exit did not cancel pending authorization: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("exit left a pending root connection alive")
	}
	client, err := m.SFTP(connection.ID)
	if err != nil || client != ordinary {
		t.Fatal("late authorization replaced the ordinary client after exit")
	}
}
