package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"wails-ssh/internal/model"
	"wails-ssh/internal/sshclient"
	"wails-ssh/internal/storage"
	"wails-ssh/internal/transfer"
)

func deletionApp(t *testing.T) (*App, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	filename := filepath.Join(t.TempDir(), "servers.db")
	store, err := storage.Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	trustDir := t.TempDir()
	manager := sshclient.New(filepath.Join(trustDir, "known_hosts"), nil)
	a := &App{store: store, ssh: manager, transfers: transfer.New(manager.SFTP, nil), dataDir: trustDir}
	t.Cleanup(func() { a.transfers.Close(); manager.Close(); store.Close() })
	return a, filename
}

func TestDeleteProfileRemovesCredentialsHistoryAndLastEndpointTrust(t *testing.T) {
	a, filename := deletionApp(t)
	profile := model.Profile{Name: "delete fixture", Host: "delete.example", Port: 22, Username: "root", AuthKind: "password"}
	first, err := a.store.Save(profile, "DELETE_THIS_UNIQUE_CREDENTIAL_192837465", false)
	if err != nil {
		t.Fatal(err)
	}
	profile.Host, profile.Username = "DELETE.EXAMPLE", "other"
	second, err := a.store.Save(profile, "KEEP_THIS_OTHER_CREDENTIAL", false)
	if err != nil {
		t.Fatal(err)
	}
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(private)
	if err := a.ssh.TrustHost(first.Host, first.Port, string(ssh.MarshalAuthorizedKey(signer.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	if err := a.store.RecordCommand(first.ID, "DELETE_THIS_UNIQUE_COMMAND_192837465"); err != nil {
		t.Fatal(err)
	}
	if err := a.store.RecordCommand(second.ID, "keep other command"); err != nil {
		t.Fatal(err)
	}
	if err := a.store.MarkConnected(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.store.UpdateSystemFacts(first.ID, "ubuntu", 8, 1024, 4096); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteProfile(first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.Get(first.ID); err == nil {
		t.Fatal("profile survived deletion")
	}
	if _, err := a.store.Secret(first.ID); err == nil {
		t.Fatal("credential survived deletion")
	}
	if history, err := a.store.History(first.ID); err != nil || len(history) != 0 {
		t.Fatal("command history survived deletion", err)
	}
	if err := a.store.RecordCommand(first.ID, "late command"); err == nil {
		t.Fatal("late command recreated deleted data")
	}
	if err := a.store.MarkConnected(first.ID); err == nil {
		t.Fatal("in-flight connection can revive a deleted profile")
	}
	// A changed key still cannot use the first-trust API while another profile shares this endpoint.
	_, otherPrivate, _ := ed25519.GenerateKey(rand.Reader)
	other, _ := ssh.NewSignerFromKey(otherPrivate)
	if err := a.ssh.TrustHost(first.Host, first.Port, string(ssh.MarshalAuthorizedKey(other.PublicKey()))); err == nil {
		t.Fatal("shared host trust was deleted prematurely")
	}
	if secret, err := a.store.Secret(second.ID); err != nil || secret != "KEEP_THIS_OTHER_CREDENTIAL" {
		t.Fatal("another profile lost its credential", err)
	}
	if history, err := a.store.History(second.ID); err != nil || len(history) != 1 {
		t.Fatal("another profile lost history", err)
	}
	if err := a.DeleteProfile(second.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.ssh.TrustHost(first.Host, first.Port, string(ssh.MarshalAuthorizedKey(other.PublicKey()))); err != nil {
		t.Fatal("last-profile deletion left a stale host key", err)
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"DELETE_THIS_UNIQUE_CREDENTIAL_192837465", "DELETE_THIS_UNIQUE_COMMAND_192837465", "KEEP_THIS_OTHER_CREDENTIAL", "keep other command"} {
		if bytes.Contains(data, []byte(value)) {
			t.Fatal("deleted contents remain in SQLite free space")
		}
	}
}

func TestProfileDeletionRollsBackWhenAssociatedCleanupFails(t *testing.T) {
	a, _ := deletionApp(t)
	p, err := a.store.Save(model.Profile{Name: "fixture", Host: "rollback.example", Port: 22, Username: "root", AuthKind: "password"}, "preserve-on-error", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.RecordCommand(p.ID, "preserve history"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dataDir, "known_hosts.overrides.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteProfile(p.ID); err == nil {
		t.Fatal("failed trust cleanup was silently ignored")
	}
	if secret, err := a.store.Secret(p.ID); err != nil || secret != "preserve-on-error" {
		t.Fatal("failed deletion lost credentials", err)
	}
	if history, err := a.store.History(p.ID); err != nil || len(history) != 1 {
		t.Fatal("failed deletion lost history", err)
	}
}

func TestDeleteUnconnectableProfileDoesNotTreatHostAsWildcard(t *testing.T) {
	a, _ := deletionApp(t)
	p, err := a.store.Save(model.Profile{Name: "invalid endpoint", Host: "*", Port: 22, Username: "root", AuthKind: "password"}, "fixture-only", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteProfile(p.ID); err != nil {
		t.Fatal("invalid saved endpoint could not be deleted", err)
	}
	if _, err := a.store.Get(p.ID); err == nil {
		t.Fatal("invalid profile remained")
	}
}
