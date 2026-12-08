package remotearchive

import (
	"archive/tar"
	"archive/zip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func python(t *testing.T, mode, source string) (string, error) {
	t.Helper()
	return pythonOnDate(t, mode, source, "20261208")
}

func pythonOnDate(t *testing.T, mode, source, day string) (string, error) {
	t.Helper()
	exe, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	result, err := exec.Command(exe, "-c", script, mode, source, day).CombinedOutput()
	return strings.TrimSpace(string(result)), err
}
func TestArchiveRoundTripNoClobber(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "quote's name.txt")
	if err := os.WriteFile(source, []byte("hello world"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := python(t, "compress", source)
	if err != nil {
		t.Fatal(result, err)
	}
	if filepath.Base(result) != "20261208quote's name.txt.tar.gz" {
		t.Fatalf("unexpected first archive name: %s", result)
	}
	original, _ := os.ReadFile(result)
	if err := os.WriteFile(source, []byte("updated contents"), 0600); err != nil {
		t.Fatal(err)
	}
	for index := 1; index <= 2; index++ {
		next, err := python(t, "compress", source)
		if err != nil || filepath.Base(next) != fmt.Sprintf("20261208%02dquote's name.txt.tar.gz", index) {
			t.Fatalf("unexpected repeated archive: %s, %v", next, err)
		}
	}
	after, _ := os.ReadFile(result)
	if string(original) != string(after) {
		t.Fatal("existing archive changed")
	}
	target, err := python(t, "extract", result)
	if err != nil {
		t.Fatal(target, err)
	}
	contents, err := os.ReadFile(filepath.Join(target, filepath.Base(source)))
	if err != nil || string(contents) != "hello world" {
		t.Fatal(string(contents), err)
	}
}

func TestConcurrentArchiveNamesAndNextDayReset(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "xx")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "index.html"), []byte("website"), 0600); err != nil {
		t.Fatal(err)
	}
	type result struct {
		path string
		err  error
	}
	const count = 6
	results := make(chan result, count)
	for range count {
		go func() {
			name, err := python(t, "compress", source)
			results <- result{name, err}
		}()
	}
	names := map[string]bool{}
	failed := false
	for range count {
		item := <-results
		if item.err != nil || names[item.path] {
			t.Errorf("concurrent compression failed or reused a name: %s, %v", item.path, item.err)
			failed = true
		}
		names[item.path] = true
	}
	if failed {
		return
	}
	for index := range count {
		suffix := ""
		if index > 0 {
			suffix = fmt.Sprintf("%02d", index)
		}
		if !names[filepath.Join(dir, "20261208"+suffix+"xx.tar.gz")] {
			t.Fatalf("missing archive number %d: %v", index, names)
		}
	}
	next, err := pythonOnDate(t, "compress", source, "20261209")
	if err != nil || filepath.Base(next) != "20261209xx.tar.gz" {
		t.Fatalf("next day did not reset the archive sequence: %s, %v", next, err)
	}
	target, err := python(t, "extract", next)
	if err != nil {
		t.Fatal(target, err)
	}
	contents, err := os.ReadFile(filepath.Join(target, "xx", "index.html"))
	if err != nil || string(contents) != "website" {
		t.Fatal("directory archive contents changed", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".wails-archive-") {
			t.Fatal("compression left a temporary file")
		}
	}
}

func TestArchiveSequenceKeepsTwoDigitsThroughTen(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "xx")
	if err := os.WriteFile(source, []byte("new contents"), 0600); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 10; index++ {
		suffix := ""
		if index > 0 {
			suffix = fmt.Sprintf("%02d", index)
		}
		if err := os.WriteFile(filepath.Join(dir, "20261208"+suffix+"xx.tar.gz"), []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := python(t, "compress", source)
	if err != nil || filepath.Base(result) != "2026120810xx.tar.gz" {
		t.Fatalf("unexpected archive sequence after 09: %s, %v", result, err)
	}
}
func TestRejectUnsafeArchives(t *testing.T) {
	for _, item := range []struct {
		name string
		kind byte
		link string
	}{{"../escaped", tar.TypeReg, ""}, {"/tmp/escaped", tar.TypeReg, ""}, {"link", tar.TypeSymlink, ".."}, {"hard", tar.TypeLink, "../secret"}, {"device", tar.TypeChar, ""}} {
		t.Run(item.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "bad.tar")
			file, err := os.Create(source)
			if err != nil {
				t.Fatal(err)
			}
			archive := tar.NewWriter(file)
			if err = archive.WriteHeader(&tar.Header{Name: item.name, Typeflag: item.kind, Linkname: item.link, Mode: 0644}); err != nil {
				t.Fatal(err)
			}
			archive.Close()
			file.Close()
			if output, err := python(t, "extract", source); err == nil {
				t.Fatal("accepted unsafe archive", output)
			}
			files, _ := os.ReadDir(dir)
			if len(files) != 1 {
				t.Fatal("failed extraction left files", files)
			}
		})
	}
}
func TestRejectZipTraversal(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "bad.zip")
	file, _ := os.Create(source)
	archive := zip.NewWriter(file)
	entry, _ := archive.Create("../escape")
	entry.Write([]byte("bad"))
	archive.Close()
	file.Close()
	if output, err := python(t, "extract", source); err == nil {
		t.Fatal(output)
	}
}

func TestRefuseRootCompression(t *testing.T) {
	if output, err := python(t, "compress", "/"); err == nil || !strings.Contains(output, "filesystem root cannot be archived") {
		t.Fatal("root compression was not rejected", output, err)
	}
}

func TestShellQuote(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("POSIX shell unavailable")
	}
	input := "a'b $(touch never)\ntext"
	cmd := exec.Command("sh", "-c", "printf %s "+Quote(input))
	output, err := cmd.Output()
	if err != nil || string(output) != input {
		t.Fatal(string(output), err)
	}
}
