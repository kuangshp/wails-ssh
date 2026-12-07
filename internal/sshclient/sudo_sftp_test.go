package sshclient

import (
	"bufio"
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
)

func TestSudoShellPasswordDoesNotEnterSFTPAndSharesAuthorizationParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("remote POSIX shell integration; SSH transport is tested on all platforms")
	}
	base := t.TempDir()
	server := filepath.Join(base, "sftp server")
	if err := os.WriteFile(server, []byte("#!/bin/sh\ncat\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// The fake sudo enforces the same-parent authorization used by sudo without
	// granting any host privileges, then launches a byte-echo protocol fixture.
	sudo := `#!/bin/sh
if [ "$1" = '-S' ]; then
  IFS= read -r password
  [ "$password" = "$TEST_PASSWORD" ] || exit 1
  printf '%s' "$PPID" > "$TEST_TIMESTAMP"
  exit 0
fi
if [ "$TEST_NOPASS" != 'yes' ]; then
  [ "$(cat "$TEST_TIMESTAMP" 2>/dev/null)" = "$PPID" ] || exit 1
fi
exec "$5"
`
	if err := os.WriteFile(filepath.Join(base, "sudo"), []byte(sudo), 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"noninteractive", "password", "wrong password"} {
		t.Run(mode, func(t *testing.T) {
			// Redirect only the server search to a fixture, leaving the production
			// shell control flow and credential plumbing intact.
			setup := strings.Replace(sudoSFTPSetup, "/usr/lib/openssh/sftp-server /usr/libexec/openssh/sftp-server /usr/lib/ssh/sftp-server /usr/libexec/sftp-server", `"$TEST_SERVER"`, 1)
			command, input, nopass := setup, "protocol-bytes\x00\x01\n", "no"
			if mode == "noninteractive" {
				nopass = "yes"
			} else {
				command += sudoPasswordSetup
				password := "a $`'\\ password"
				if mode == "wrong password" {
					password = "wrong"
				}
				input = password + "\n" + input
			}
			cmd := exec.Command("sh", "-c", command+sudoSFTPRun)
			cmd.Env = append(os.Environ(), "PATH="+base+string(os.PathListSeparator)+os.Getenv("PATH"), "TEST_SERVER="+server, "TEST_PASSWORD=a $`'\\ password", "TEST_TIMESTAMP="+filepath.Join(base, "timestamp"), "TEST_NOPASS="+nopass)
			cmd.Stdin = strings.NewReader(input)
			output, err := cmd.Output()
			if mode == "wrong password" {
				if err == nil || len(output) != 0 {
					t.Fatal("wrong sudo password launched the SFTP server")
				}
			} else if err != nil || string(output) != "protocol-bytes\x00\x01\n" {
				t.Fatalf("password leaked into SFTP or authorization parent changed: %q, %v", output, err)
			}
		})
	}
}

func TestSudoTransferUsesSeparateExecAndCapturesPasswordOnlyOnStdin(t *testing.T) {
	for _, password := range []string{"", "secret sudo $`'\\ words"} {
		t.Run(map[bool]string{true: "password", false: "noninteractive"}[password != ""], func(t *testing.T) {
			f := server(t, true)
			m := trustedManager(t, f, nil)
			connection, err := m.Connect(f.profile(), "secret", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			var execs atomic.Int32
			f.mu.Lock()
			f.execHandler = func(channel ssh.Channel, request *ssh.Request, command string, _ <-chan *ssh.Request) {
				execs.Add(1)
				want := sudoSFTPSetup + sudoSFTPRun
				if password != "" {
					want = sudoSFTPSetup + sudoPasswordSetup + sudoSFTPRun
				}
				if command != want || password != "" && strings.Contains(command, password) {
					t.Error("sudo command changed or exposed a password in its arguments")
					_ = request.Reply(false, nil)
					return
				}
				_ = request.Reply(true, nil)
				input := bufio.NewReader(channel)
				if password != "" {
					line, err := input.ReadString('\n')
					if err != nil || line != password+"\n" {
						t.Error("password was not sent as one stdin line")
						return
					}
				}
				stream := struct {
					io.Reader
					io.WriteCloser
				}{input, channel}
				files, err := sftp.NewServer(stream, sftp.WithServerWorkingDirectory(f.root))
				if err == nil {
					_ = files.Serve()
					_ = files.Close()
				}
			}
			f.mu.Unlock()
			ordinary, err := m.TransferDialer(connection.ID)
			if err != nil {
				t.Fatal(err)
			}
			files, closeFiles, err := ordinary(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			closeFiles()
			if execs.Load() != 0 {
				t.Fatal("ordinary SFTP tried to elevate privileges")
			}
			dial, err := m.SudoTransferDialer(connection.ID, password)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			files, cleanup, err := dial(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			_ = m.Disconnect(connection.ID)
			if _, err := files.RealPath("."); err != nil {
				t.Fatalf("terminal closure broke elevated SFTP: %v", err)
			}
			if execs.Load() != 1 {
				t.Fatal("sudo SFTP did not use an independent exec channel")
			}
			cancel()
			if _, _, err := dial(ctx); err == nil {
				t.Fatal("cancelled sudo upload was allowed to reconnect")
			}
		})
	}
}

func TestSudoTransferReportsAuthorizationAndSetupFailures(t *testing.T) {
	for _, auth := range []bool{false, true} {
		t.Run(map[bool]string{true: "sudo denied", false: "missing server"}[auth], func(t *testing.T) {
			f := server(t, true)
			m := trustedManager(t, f, nil)
			connection, err := m.Connect(f.profile(), "secret", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			f.execHandler = func(channel ssh.Channel, request *ssh.Request, _ string, _ <-chan *ssh.Request) {
				_ = request.Reply(true, nil)
				message := "未找到 sftp-server"
				if auth {
					message = sudoAuthMarker + "\nsudo: a password is required"
				}
				_, _ = io.WriteString(channel.Stderr(), message)
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{1}))
			}
			f.mu.Unlock()
			dial, _ := m.SudoTransferDialer(connection.ID, "")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _, err = dial(ctx)
			var authorization *SudoAuthorizationError
			if err == nil || errors.As(err, &authorization) != auth || errors.Is(err, os.ErrPermission) != auth || errors.Is(err, io.EOF) || ctx.Err() != nil {
				t.Fatalf("unexpected startup failure: %v", err)
			}
			if strings.Contains(err.Error(), sudoAuthMarker) {
				t.Fatal("internal protocol marker leaked into error")
			}
		})
	}
}

func TestSudoStartupCanBeCancelledAndStderrIsBounded(t *testing.T) {
	f := server(t, true)
	m := trustedManager(t, f, nil)
	connection, err := m.Connect(f.profile(), "secret", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	f.mu.Lock()
	f.execHandler = func(channel ssh.Channel, request *ssh.Request, _ string, _ <-chan *ssh.Request) {
		_ = request.Reply(true, nil)
		close(started)
		_, _ = io.Copy(io.Discard, channel)
	}
	f.mu.Unlock()
	dial, _ := m.SudoTransferDialer(connection.ID, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, _, err := dial(ctx); done <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("sudo exec did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("startup ignored cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("startup remained stuck waiting for sudo")
	}
	diagnostic := &sudoStderr{}
	data := strings.Repeat("x", 10000)
	if n, err := diagnostic.Write([]byte(data)); n != len(data) || err != nil || len(diagnostic.String()) != 2048 {
		t.Fatal("stderr was not fully drained with bounded retention")
	}
	if _, err := m.SudoTransferDialer(connection.ID, "bad\npassword"); err == nil {
		t.Fatal("accepted a password that could inject another stdin line")
	}
}
