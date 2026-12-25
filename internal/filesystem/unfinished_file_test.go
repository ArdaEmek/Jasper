package filesystem

import (
	"os"
	"path/filepath"
	"testing"
)

// A stop during an upload used to leave half a file on disk forever.
func TestUnfinishedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, tmpDir), 0750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"finished", filepath.Join(tmpDir, "half")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("a"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when, name string, want bool) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: want %s to exist: %v, got %v", when, name, want, err)
		}
	}

	fm, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	check("after the start", "finished", true)
	check("after the start", filepath.Join(tmpDir, "half"), false)

	for _, name := range []string{"saved", "aborted"} {
		fw, err := fm.WriteFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		check("during the upload", name, false)
		check("during the upload", filepath.Join(tmpDir, name), true)

		end := fw.Close
		if name == "aborted" {
			end = fw.Abort
		}
		if err := end(); err != nil {
			t.Fatal(err)
		}
		check("after the upload", name, name == "saved")
		check("after the upload", filepath.Join(tmpDir, name), false)
	}

	if got, err := os.ReadFile(filepath.Join(dir, "saved")); string(got) != "hello" {
		t.Errorf("want hello, got %q, %v", got, err)
	}
}
