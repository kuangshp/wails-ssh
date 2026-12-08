package sshclient

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"wails-ssh/internal/remotearchive"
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
	if _, sudo, err := m.FileSSH(first.ID); err != nil || !sudo {
		t.Fatalf("archive commands did not follow the root file identity: %v", err)
	}
	if _, sudo, err := m.FileSSH(second.ID); err != nil || sudo {
		t.Fatalf("archive root identity leaked to another tab: %v", err)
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
	if _, sudo, err := m.FileSSH(first.ID); err != nil || sudo {
		t.Fatalf("archive commands retained root after exit: %v", err)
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
	if _, _, err := m.FileSSH(connection.ID); err == nil {
		t.Fatal("archive ignored failed root file authorization")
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
	if _, _, err := m.FileSSH(connection.ID); err == nil {
		t.Fatal("archive bypassed pending root file authorization")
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

func TestArchiveCommandsFollowFileIdentityAndKeepSudoPasswordOffArgv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("remote POSIX command integration")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	for _, mode := range []string{"login", "sudo without password", "sudo with password"} {
		t.Run(mode, func(t *testing.T) {
			f := server(t, true)
			m := trustedManager(t, f, nil)
			connection, err := m.Connect(f.profile(), "secret", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			if mode != "login" {
				var calls atomic.Int32
				serveFileSudo(t, f, &calls)
				if err := m.SetRemoteSudo(connection.ID, true, ""); err != nil {
					t.Fatal(err)
				}
			}
			base := t.TempDir()
			// Simulate sudo's authentication only; tests never grant host privileges.
			fakeSudo := `#!/bin/sh
if [ "$1" = '-S' ]; then
  IFS= read -r password
  [ "$password" = "$TEST_PASSWORD" ] || { printf '%s\n' 'sudo: incorrect password' >&2; exit 1; }
  shift 3
else
  [ "$TEST_NOPASS" = yes ] || { printf '%s\n' 'sudo: a password is required' >&2; exit 1; }
  shift
fi
[ "$1" = -u ] && [ "$2" = root ] && [ "$3" = -- ] || exit 99
shift 3
exec "$@"
`
			if err := os.WriteFile(filepath.Join(base, "sudo"), []byte(fakeSudo), 0700); err != nil {
				t.Fatal(err)
			}
			const secret = "fixture $`'\\ password"
			f.mu.Lock()
			f.execHandler = func(channel ssh.Channel, request *ssh.Request, command string, _ <-chan *ssh.Request) {
				if strings.Contains(command, secret) || strings.Contains(command, "wrong password") {
					t.Error("archive exposed a sudo password in command arguments")
				}
				if (mode != "login") != strings.Contains(command, "exec sudo ") {
					t.Error("archive command did not follow the current file identity")
				}
				_ = request.Reply(true, nil)
				cmd := exec.Command("sh", "-c", command)
				cmd.Env = append(os.Environ(), "PATH="+base+string(os.PathListSeparator)+os.Getenv("PATH"), "TEST_PASSWORD="+secret, "TEST_NOPASS="+map[bool]string{true: "yes", false: "no"}[mode != "sudo with password"])
				cmd.Stdin, cmd.Stdout, cmd.Stderr = channel, channel, channel.Stderr()
				status := uint32(0)
				if err := cmd.Run(); err != nil {
					status = 127
					var exit *exec.ExitError
					if errors.As(err, &exit) {
						status = uint32(exit.ExitCode())
					}
				}
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
			}
			f.mu.Unlock()
			client, sudo, err := m.FileSSH(connection.ID)
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(base, "中文 quote's $(no-shell).txt")
			if err := os.WriteFile(source, []byte("archive contents"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			password := ""
			if mode == "sudo with password" {
				for _, wrong := range []string{"", "wrong password"} {
					_, err := remotearchive.Run(ctx, client, source, true, sudo, wrong)
					var authorization *remotearchive.AuthorizationError
					if !errors.As(err, &authorization) {
						t.Fatalf("sudo rejection was not an authorization request: %v", err)
					}
				}
				password = secret
			}
			archive, err := remotearchive.Run(ctx, client, source, true, sudo, password)
			if err != nil {
				t.Fatal(err)
			}
			target, err := remotearchive.Run(ctx, client, archive, false, sudo, password)
			if err != nil {
				t.Fatal(err)
			}
			contents, err := os.ReadFile(filepath.Join(target, filepath.Base(source)))
			if err != nil || string(contents) != "archive contents" {
				t.Fatalf("elevated archive round trip failed: %s, %v", contents, err)
			}
			_, err = remotearchive.Run(ctx, client, filepath.Join(base, "missing"), true, sudo, password)
			var authorization *remotearchive.AuthorizationError
			if err == nil || errors.As(err, &authorization) || strings.Contains(err.Error(), "__WAILS_ARCHIVE_STARTED__") {
				t.Fatalf("Python failure was misreported as sudo authentication: %v", err)
			}
		})
	}
}
