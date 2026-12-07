package transfer

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
)

func TestSudoUploadDialerAndModeAreIsolatedToTheSubmittedJob(t *testing.T) {
	s, events, _ := recoverableService(t)
	ordinary, err := s.prepare("fixture")
	if err != nil {
		t.Fatal(err)
	}
	var ordinaryPreparations, elevatedDials atomic.Int32
	s.prepare = func(string) (ClientDialer, error) {
		ordinaryPreparations.Add(1)
		return ordinary, nil
	}
	elevated := func(ctx context.Context) (*sftp.Client, func(), error) {
		elevatedDials.Add(1)
		return ordinary(ctx)
	}
	source := filepath.Join(t.TempDir(), "site.txt")
	putFile(t, source, []byte("new website"))
	localTarget := t.TempDir()
	target := remoteName(localTarget)
	id, err := s.UploadWithSudo("fixture", []string{source}, target, elevated)
	if err != nil {
		t.Fatal(err)
	}
	progress := waitTransfer(t, events, id, nil)
	if progress.Status != "completed" || !progress.Sudo || progress.Destination != target || ordinaryPreparations.Load() != 0 || elevatedDials.Load() == 0 {
		t.Fatalf("elevated upload used wrong mode or dialer: %+v", progress)
	}
	assertContent(t, filepath.Join(localTarget, "site.txt"), []byte("new website"))
	previous := elevatedDials.Load()
	id, err = s.Upload("fixture", []string{source}, remoteName(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	progress = waitTransfer(t, events, id, nil)
	if progress.Status != "completed" || progress.Sudo || ordinaryPreparations.Load() != 1 || elevatedDials.Load() != previous {
		t.Fatalf("sudo leaked into a later ordinary upload: %+v", progress)
	}
	var refusals atomic.Int32
	denied := func(context.Context) (*sftp.Client, func(), error) {
		refusals.Add(1)
		return nil, nil, errors.New("sudo: not allowed")
	}
	id, err = s.UploadWithSudo("fixture", []string{source}, remoteName(t.TempDir()), denied)
	if err != nil {
		t.Fatal(err)
	}
	progress = waitTransfer(t, events, id, nil)
	if progress.Status != "failed" || !progress.Sudo || refusals.Load() != 1 || ordinaryPreparations.Load() != 1 {
		t.Fatalf("sudo denial retried or silently fell back to ordinary upload: %+v", progress)
	}
}
