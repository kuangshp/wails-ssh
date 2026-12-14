package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func hostTestKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer.PublicKey()
}

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

func TestReinstalledHostCanBeExplicitlyReplacedWithoutChangingOpenSSH(t *testing.T) {
	for _, source := range []string{"app", "openssh", "hashed openssh"} {
		t.Run(source, func(t *testing.T) {
			userFile := isolatedHome(t)
			f := server(t, true)
			p := f.profile()
			m := New(filepath.Join(t.TempDir(), "known_hosts"), nil)
			t.Cleanup(m.Close)
			old := hostTestKey(t)
			address := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
			otherAddress := net.JoinHostPort(p.Host, "22")
			if source == "app" {
				if err := m.TrustHost(p.Host, p.Port, string(ssh.MarshalAuthorizedKey(old))); err != nil {
					t.Fatal(err)
				}
			} else {
				entry := knownhosts.Normalize(address)
				if source == "hashed openssh" {
					entry = knownhosts.HashHostname(entry)
				}
				data := entry + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(old))) + "\n"
				if err := os.WriteFile(userFile, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.TrustHost(p.Host, 22, string(ssh.MarshalAuthorizedKey(old))); err != nil {
				t.Fatal(err)
			}
			appBefore, _ := os.ReadFile(m.knownHostsPath)
			userBefore, _ := os.ReadFile(userFile)
			var prompt struct {
				Host                 string
				Port                 int
				Key, Fingerprint     string
				PreviousFingerprints []string
			}
			err := m.TestConnection(p, "secret")
			if err == nil {
				t.Fatal("reinstalled server connected without confirmation")
			}
			_, payload, found := strings.Cut(err.Error(), "HOST_KEY_CHANGED:")
			if !found || json.Unmarshal([]byte(payload), &prompt) != nil {
				t.Fatalf("missing changed-host confirmation: %v", err)
			}
			if prompt.Host != p.Host || prompt.Port != p.Port || prompt.Fingerprint != ssh.FingerprintSHA256(f.key.PublicKey()) || len(prompt.PreviousFingerprints) != 1 || prompt.PreviousFingerprints[0] != ssh.FingerprintSHA256(old) {
				t.Fatalf("wrong confirmation payload: %+v", prompt)
			}
			if _, err := m.Connect(p, "secret", 80, 24); err == nil {
				t.Fatal("terminal bypassed the same host-key check")
			}
			if _, err := os.Stat(m.knownHostsPath + ".overrides.json"); !os.IsNotExist(err) {
				t.Fatal("a rejected/cancelled connection changed trust")
			}
			if err := m.TrustHost(p.Host, p.Port, prompt.Key); err == nil {
				t.Fatal("first-connect trust silently replaced a key")
			}
			if err := m.ReplaceHostKey(p.Host, p.Port, prompt.Key, []string{"stale fingerprint"}); err == nil {
				t.Fatal("stale confirmation replaced trust")
			}
			if err := m.ReplaceHostKey(p.Host, p.Port, prompt.Key, prompt.PreviousFingerprints); err != nil {
				t.Fatal(err)
			}
			if err := m.TestConnection(p, "secret"); err != nil {
				t.Fatalf("confirmed replacement still cannot connect: %v", err)
			}
			connection, err := m.Connect(p, "secret", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			_ = m.Disconnect(connection.ID)
			fresh := New(m.knownHostsPath, nil)
			t.Cleanup(fresh.Close)
			if err := fresh.TestConnection(p, "secret"); err != nil {
				t.Fatalf("replacement did not persist: %v", err)
			}
			check, err := fresh.hostKeyCallback(p.Host, p.Port)
			if err != nil {
				t.Fatal(err)
			}
			remote := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p.Port}
			if err := check(address, remote, old); err == nil {
				t.Fatal("pre-reinstall key remained trusted")
			}
			if err := check(otherAddress, &net.TCPAddr{IP: remote.IP, Port: 22}, old); err != nil {
				t.Fatalf("replacement affected another port: %v", err)
			}
			appAfter, _ := os.ReadFile(m.knownHostsPath)
			userAfter, _ := os.ReadFile(userFile)
			if string(appBefore) != string(appAfter) || string(userBefore) != string(userAfter) {
				t.Fatal("replacement rewrote existing known_hosts files")
			}
			info, err := os.Stat(m.knownHostsPath + ".overrides.json")
			if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
				t.Fatal("replacement file permissions incorrect", err)
			}
		})
	}
}

func TestHostReplacementStillRejectsRevocationAndCorruptStorage(t *testing.T) {
	userFile := isolatedHome(t)
	f := server(t, true)
	p := f.profile()
	m := New(filepath.Join(t.TempDir(), "known_hosts"), nil)
	t.Cleanup(m.Close)
	old := hostTestKey(t)
	if err := m.TrustHost(p.Host, p.Port, string(ssh.MarshalAuthorizedKey(old))); err != nil {
		t.Fatal(err)
	}
	key := string(ssh.MarshalAuthorizedKey(f.key.PublicKey()))
	previous := []string{ssh.FingerprintSHA256(old)}
	if err := m.ReplaceHostKey(p.Host, p.Port, key, previous); err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	if err := os.WriteFile(userFile, []byte("@revoked "+knownhosts.Line([]string{address}, f.key.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := m.TestConnection(p, "secret")
	if err == nil || strings.Contains(err.Error(), "HOST_KEY_CHANGED:") || strings.Contains(err.Error(), "HOST_KEY_UNKNOWN:") {
		t.Fatalf("revocation was bypassed or offered as replacement: %v", err)
	}
	if err := m.ReplaceHostKey(p.Host, p.Port, key, previous); err == nil {
		t.Fatal("replacement accepted a revoked key")
	}
	for _, invalid := range []string{"", "null", "{broken", `{"127.0.0.1:22":"not a key"}`} {
		if err := os.WriteFile(m.knownHostsPath+".overrides.json", []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if err := m.TestConnection(p, "secret"); err == nil {
			t.Fatal("corrupt replacement file bypassed verification")
		}
	}
}

func TestConcurrentHostReplacementRejectsStaleConfirmation(t *testing.T) {
	isolatedHome(t)
	m := New(filepath.Join(t.TempDir(), "known_hosts"), nil)
	t.Cleanup(m.Close)
	old := hostTestKey(t)
	if err := m.TrustHost("example.com", 22, string(ssh.MarshalAuthorizedKey(old))); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		key := string(ssh.MarshalAuthorizedKey(hostTestKey(t)))
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- m.ReplaceHostKey("example.com", 22, key, []string{ssh.FingerprintSHA256(old)})
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("concurrent confirmations both changed trust: successes=%d", success)
	}
}

func TestForgetHostRemovesAppKeysWithoutAffectingAliasesPortsOrSystemSSH(t *testing.T) {
	userFile := isolatedHome(t)
	m := New(filepath.Join(t.TempDir(), "known_hosts"), nil)
	t.Cleanup(m.Close)
	key, revoked := hostTestKey(t), hostTestKey(t)
	public := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	data := "delete.example.com,keep.example.com " + public + "\n" +
		knownhosts.HashHostname("delete.example.com") + " " + public + "\n" +
		"*.example.com " + public + "\n" +
		"[delete.example.com]:2222 " + public + "\n" +
		"@revoked * " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(revoked))) + "\n"
	if err := os.WriteFile(m.knownHostsPath, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userFile, []byte("system.example "+public+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.writeHostOverrides(map[string]string{"delete.example.com:22": public, "keep.example.com:22": public}); err != nil {
		t.Fatal(err)
	}
	if err := m.ForgetHost("delete.example.com", 22); err != nil {
		t.Fatal(err)
	}
	values, err := m.hostOverrides()
	if err != nil || len(values) != 1 || values["keep.example.com:22"] != public {
		t.Fatal("wrong host overrides were removed", err)
	}
	check, err := knownhosts.New(m.knownHostsPath)
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 22}
	if err := check("delete.example.com:22", remote, key); err == nil {
		t.Fatal("deleted exact, hashed or wildcard key remains trusted")
	}
	for _, address := range []string{"keep.example.com:22", "another.example.com:22", "delete.example.com:2222"} {
		if err := check(address, remote, key); err != nil {
			t.Fatalf("unrelated alias or port lost trust: %s: %v", address, err)
		}
	}
	if err := check("keep.example.com:22", remote, revoked); err == nil {
		t.Fatal("deleting a profile removed independent revocation rules")
	}
	after, err := os.ReadFile(userFile)
	if err != nil || string(after) != "system.example "+public+"\n" {
		t.Fatal("system SSH data was modified", err)
	}
}

func TestForgetLastHostRemovesBothAppTrustFiles(t *testing.T) {
	isolatedHome(t)
	m := New(filepath.Join(t.TempDir(), "known_hosts"), nil)
	t.Cleanup(m.Close)
	key := hostTestKey(t)
	if err := m.TrustHost("Delete.Example", 22, string(ssh.MarshalAuthorizedKey(key))); err != nil {
		t.Fatal(err)
	}
	if err := m.writeHostOverrides(map[string]string{"delete.example:22": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}); err != nil {
		t.Fatal(err)
	}
	if err := m.ForgetHost("DELETE.EXAMPLE", 22); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{m.knownHostsPath, m.knownHostsPath + ".overrides.json"} {
		if _, err := os.Stat(filename); !os.IsNotExist(err) {
			t.Fatalf("empty trust file remained: %s, %v", filename, err)
		}
	}
}

func TestDeletedProfileSessionSelectionIsIsolated(t *testing.T) {
	f := server(t, true)
	m := trustedManager(t, f, nil)
	first, err := m.Connect(f.profile(), "secret", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	profile := f.profile()
	profile.ID++
	other, err := m.Connect(profile, "secret", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	ids := m.ProfileSessions(first.ProfileID)
	if len(ids) != 1 || ids[0] != first.ID {
		t.Fatalf("deletion selected another profile's session: %v", ids)
	}
	for _, id := range ids {
		if err := m.Disconnect(id); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.ProfileSessions(first.ProfileID)) != 0 {
		t.Fatal("deleted profile session remained")
	}
	if _, err := m.SFTP(other.ID); err != nil {
		t.Fatal("other profile session was disconnected", err)
	}
}
