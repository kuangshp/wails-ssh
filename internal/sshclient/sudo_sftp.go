package sshclient

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Only fixed server paths are passed to sudo; user paths travel over SFTP.
const sudoAuthMarker = "__WAILS_SUDO_AUTH__"

const sudoSFTPSetup = `set +x
server=
for candidate in /usr/lib/openssh/sftp-server /usr/libexec/openssh/sftp-server /usr/lib/ssh/sftp-server /usr/libexec/sftp-server; do
  if [ -x "$candidate" ]; then server=$candidate; break; fi
done
if [ -z "$server" ]; then
  printf '%s\n' '未找到 sftp-server，请安装 openssh-sftp-server 或检查服务器安装路径。' >&2
  exit 127
fi
if ! command -v sudo >/dev/null 2>&1; then
  printf '%s\n' '服务器未安装 sudo。' >&2
  exit 127
fi
printf '%s\n' '__WAILS_SUDO_AUTH__' >&2
`

// Validate in the same shell that parents the subsequent sudo process, so
// sudo's non-TTY parent-process timestamp is usable without exposing a password
// to the SFTP protocol or to command arguments.
// shortcut: password sudo needs a nonzero timestamp timeout; supporting policies
// that disable timestamps requires a different authentication channel.
const sudoPasswordSetup = `IFS= read -r wails_sudo_password || exit 1
if ! printf '%s\n' "$wails_sudo_password" | sudo -S -p '' -v; then
  unset wails_sudo_password
  exit 1
fi
unset wails_sudo_password
`

const sudoSFTPRun = `sudo -n -u root -- "$server"
status=$?
exit "$status"`

// SudoAuthorizationError lets the UI request a password without treating a
// missing server binary or transport failure as a password prompt.
type SudoAuthorizationError struct{ Message string }

func (e *SudoAuthorizationError) Error() string { return e.Message }

func (e *SudoAuthorizationError) Unwrap() error { return os.ErrPermission }

func sudoSFTP(client *ssh.Client, password string) (*sftp.Client, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	stderr := &sudoStderr{}
	session.Stderr = stderr
	input, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	output, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	command := sudoSFTPSetup
	if password != "" {
		command += sudoPasswordSetup
	}
	command += sudoSFTPRun
	if err = session.Start(command); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("无法启动 sudo SFTP: %w", err)
	}
	if password != "" {
		if _, err = fmt.Fprintln(input, password); err != nil {
			_ = session.Close()
			return nil, fmt.Errorf("sudo 认证连接中断: %w", err)
		}
	}
	files, err := sftp.NewClientPipe(output, input)
	if err != nil {
		// The transport's startup deadline and job cancellation also bound Wait.
		_ = session.Wait()
		_ = session.Close()
		diagnostic := stderr.String()
		details := strings.TrimSpace(strings.ReplaceAll(diagnostic, sudoAuthMarker, ""))
		var network net.Error
		if details == "" || errors.As(err, &network) {
			return nil, fmt.Errorf("sudo SFTP 连接中断: %w", err)
		}
		message := fmt.Sprintf("sudo 提权上传失败：%s。服务器需允许当前登录账号通过 sudo 运行 root 的 sftp-server，且不要求终端。", details)
		if strings.Contains(diagnostic, sudoAuthMarker) {
			return nil, &SudoAuthorizationError{Message: message}
		}
		return nil, errors.New(message)
	}
	// Reap SSH exit status and stderr after the transfer closes its transport.
	go func() { _ = session.Wait(); _ = session.Close() }()
	return files, nil
}

// A server can keep writing stderr for the whole transfer; retain a bounded
// diagnostic while continuing to drain it so the SSH channel cannot stall.
type sudoStderr struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *sudoStderr) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if left := 2048 - s.text.Len(); left > 0 {
		_, _ = s.text.Write(p[:min(len(p), left)])
	}
	return len(p), nil
}

func (s *sudoStderr) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(s.text.String())
}
