package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func (m *Manager) ProfileSessions(profileID int64) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := []string{}
	for id, session := range m.sessions {
		if session.profile.ID == profileID {
			ids = append(ids, id)
		}
	}
	return ids
}

// ForgetHost removes only this endpoint's app-owned trust. Shared aliases and
// OpenSSH's separate trust file are preserved, as are explicit revocation rules.
func (m *Manager) ForgetHost(host string, port int) error {
	host, err := validHost(host, port)
	if err != nil {
		// Invalid endpoints could never enter TrustHost; do not make an invalid
		// saved profile impossible to delete or broaden deletion to a pattern.
		return nil
	}
	if m.knownHostsPath == "" {
		return nil
	}
	m.knownMu.Lock()
	defer m.knownMu.Unlock()
	values, err := m.hostOverrides()
	if err != nil {
		return err
	}
	address := net.JoinHostPort(strings.ToLower(host), strconv.Itoa(port))
	delete(values, address)
	data, err := os.ReadFile(m.knownHostsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 {
		check, err := knownhosts.New(m.knownHostsPath)
		if err != nil {
			return err
		}
		// Ask the existing parser for matching line numbers, including hashed and
		// wildcard entries, using an unrelated public key rather than reparsing keys.
		probe := make(ed25519.PublicKey, ed25519.PublicKeySize)
		if _, err := rand.Read(probe); err != nil {
			return err
		}
		key, err := ssh.NewPublicKey(probe)
		if err != nil {
			return err
		}
		var mismatch *knownhosts.KeyError
		matches := map[int]bool{}
		if err := check(address, &net.TCPAddr{IP: net.IPv4zero, Port: port}, key); errors.As(err, &mismatch) {
			for _, known := range mismatch.Want {
				matches[known.Line] = true
			}
		}
		lines := strings.Split(string(data), "\n")
		kept := make([]string, 0, len(lines))
		target := knownhosts.Normalize(address)
		for index, line := range lines {
			fields := strings.Fields(line)
			matched := matches[index+1]
			if len(fields) > 0 {
				for _, alias := range strings.Split(fields[0], ",") {
					matched = matched || strings.EqualFold(knownhosts.Normalize(alias), target)
				}
			}
			if !matched || len(fields) == 0 || strings.HasPrefix(fields[0], "@") {
				kept = append(kept, line)
				continue
			}
			if strings.HasPrefix(fields[0], "|") {
				continue
			}
			aliases := []string{}
			wildcard := false
			for _, alias := range strings.Split(fields[0], ",") {
				if strings.EqualFold(knownhosts.Normalize(alias), target) {
					continue
				}
				aliases = append(aliases, alias)
				wildcard = wildcard || strings.ContainsAny(alias, "*?")
			}
			if len(aliases) == 0 {
				continue
			}
			if wildcard {
				aliases = append([]string{"!" + target}, aliases...)
			}
			fields[0] = strings.Join(aliases, ",")
			kept = append(kept, strings.Join(fields, " "))
		}
		data = []byte(strings.Join(kept, "\n"))
		if strings.TrimSpace(string(data)) == "" {
			data = nil
		}
	}
	if err := writeTrustFile(m.knownHostsPath, data); err != nil {
		return err
	}
	return m.writeHostOverrides(values)
}
