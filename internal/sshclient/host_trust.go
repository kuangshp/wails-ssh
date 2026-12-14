package sshclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func hostFingerprints(keys []knownhosts.KnownKey) []string {
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, ssh.FingerprintSHA256(key.Key))
	}
	sort.Strings(values)
	return slices.Compact(values)
}

// Replacements are scoped to this app and endpoint. Keep OpenSSH's file intact,
// and pin only the new key so the pre-reinstall key cannot also remain trusted.
func (m *Manager) hostOverrides() (map[string]string, error) {
	values := map[string]string{}
	if m.knownHostsPath == "" {
		return values, nil
	}
	data, err := os.ReadFile(m.knownHostsPath + ".overrides.json")
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &values); err != nil || values == nil {
		return nil, errors.New("主机密钥更新记录损坏，请恢复备份")
	}
	for address, key := range values {
		host, port, err := net.SplitHostPort(address)
		number, portErr := strconv.Atoi(port)
		_, hostErr := validHost(host, number)
		public, _, _, rest, keyErr := ssh.ParseAuthorizedKey([]byte(key))
		if err != nil || portErr != nil || hostErr != nil || keyErr != nil || len(bytes.TrimSpace(rest)) != 0 {
			return nil, errors.New("主机密钥更新记录无效，请恢复备份")
		}
		if _, certificate := public.(*ssh.Certificate); certificate {
			return nil, errors.New("主机密钥更新记录不能包含主机证书")
		}
	}
	return values, nil
}

func (m *Manager) withHostOverrides(check ssh.HostKeyCallback) (ssh.HostKeyCallback, error) {
	values, err := m.hostOverrides()
	if err != nil {
		return nil, err
	}
	return func(address string, remote net.Addr, key ssh.PublicKey) error {
		err := check(address, remote, key)
		var revoked *knownhosts.RevokedError
		if errors.As(err, &revoked) {
			return err
		}
		if _, certificate := key.(*ssh.Certificate); certificate {
			return err
		}
		if value, exists := values[strings.ToLower(address)]; exists {
			public, _, _, _, _ := ssh.ParseAuthorizedKey([]byte(value))
			if bytes.Equal(public.Marshal(), key.Marshal()) {
				return nil
			}
			return &knownhosts.KeyError{Want: []knownhosts.KnownKey{{Key: public, Filename: m.knownHostsPath + ".overrides.json"}}}
		}
		return err
	}, nil
}

// ReplaceHostKey is called only after the user confirms the new fingerprint.
// Compare the previous fingerprints again to reject stale confirmation dialogs.
func (m *Manager) ReplaceHostKey(host string, port int, key string, previous []string) error {
	host, err := validHost(host, port)
	if err != nil {
		return err
	}
	public, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil || len(bytes.TrimSpace(rest)) != 0 {
		return errors.New("无效的 SSH 主机公钥")
	}
	if _, certificate := public.(*ssh.Certificate); certificate {
		return errors.New("主机证书不能在此替换，请更新可信 CA 配置")
	}
	if m.knownHostsPath == "" || len(previous) == 0 {
		return errors.New("缺少原主机信任记录，请重新连接后确认")
	}
	m.knownMu.Lock()
	defer m.knownMu.Unlock()
	check, err := m.knownHosts()
	if err != nil {
		return err
	}
	address := net.JoinHostPort(strings.ToLower(host), strconv.Itoa(port))
	err = check(address, &net.TCPAddr{IP: net.IPv4zero, Port: port}, public)
	if err == nil {
		return nil
	}
	var keyErr *knownhosts.KeyError
	if !errors.As(err, &keyErr) || len(keyErr.Want) == 0 {
		return fmt.Errorf("不能替换该主机密钥：%w", err)
	}
	expected := slices.Clone(previous)
	sort.Strings(expected)
	if !slices.Equal(slices.Compact(expected), hostFingerprints(keyErr.Want)) {
		return errors.New("主机信任记录已变化，请重新连接后核对指纹")
	}
	values, err := m.hostOverrides()
	if err != nil {
		return err
	}
	values[address] = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public)))
	return m.writeHostOverrides(values)
}

func (m *Manager) writeHostOverrides(values map[string]string) error {
	if len(values) == 0 {
		return writeTrustFile(m.knownHostsPath+".overrides.json", nil)
	}
	data, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	return writeTrustFile(m.knownHostsPath+".overrides.json", append(data, '\n'))
}

func writeTrustFile(filename string, data []byte) error {
	if len(data) == 0 {
		err := os.Remove(filename)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(filename), ".host-trust-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filename)
}
