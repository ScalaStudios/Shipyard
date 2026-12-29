package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDigest(t *testing.T) {
	t.Parallel()

	hex := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	got, err := normalizeDigest("sha256:" + hex)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != hex {
		t.Fatalf("got %q want %q", got, hex)
	}

	if _, err := normalizeDigest("md5:deadbeef"); err == nil {
		t.Fatal("expected error for non-sha256 digest")
	}
}

func TestNewFilesystemStoreRejectsUnwritableRoot(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	dir := filepath.Join(t.TempDir(), "blobs")
	if err := os.Mkdir(dir, 0o555); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := NewFilesystemStore(dir); err == nil {
		t.Fatal("expected error for read-only storage root")
	}
}

func TestFilesystemPutGetRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store, err := NewFilesystemStore(dir)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	payload := []byte("shipyard-phase-0")
	info, err := store.Put(t.Context(), "", bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if info.Size != int64(len(payload)) {
		t.Fatalf("size=%d want=%d", info.Size, len(payload))
	}

	exists, err := store.Exists(t.Context(), info.Digest)
	if err != nil || !exists {
		t.Fatalf("exists=%v err=%v", exists, err)
	}

	rc, gotInfo, err := store.Get(t.Context(), info.Digest)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer rc.Close()
	if gotInfo.Digest != info.Digest {
		t.Fatalf("digest mismatch")
	}

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch: %q", got)
	}
}

func TestFilesystemPutSyncOrder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data", "blobs")
	store, err := NewFilesystemStore(root)
	if err != nil {
		t.Fatal(err)
	}
	const digest = "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	dest, err := store.pathFor(digest)
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{filepath.Dir(dest), filepath.Join(root, "sha256", "ba"), filepath.Join(root, "sha256"), root}
	for _, failAt := range []int{0, 1, 2, 3, 4, -1} {
		t.Run(fmt.Sprintf("failAt=%d", failAt), func(t *testing.T) {
			failure := errors.New("sync failed")
			calls := 0
			store.syncFile = func(file *os.File) error {
				step := calls
				calls++
				if step == 0 {
					if ok, _ := filepath.Match(filepath.Join(root, "upload-*.tmp"), file.Name()); !ok {
						t.Fatalf("expected temporary file, got %s", file.Name())
					}
				} else {
					if step > len(dirs) || file.Name() != dirs[step-1] {
						t.Fatalf("unexpected sync %d on %s", step, file.Name())
					}
					if data, err := os.ReadFile(dest); err != nil || string(data) != "abc" {
						t.Fatalf("blob not published before directory sync: %q, %v", data, err)
					}
				}
				if step == failAt {
					return failure
				}
				return file.Sync()
			}
			info, err := store.Put(t.Context(), digest, bytes.NewBufferString("abc"), 3)
			if failAt >= 0 {
				if !errors.Is(err, failure) || calls != failAt+1 || info.Digest != "" {
					t.Fatalf("got %+v, %v after %d syncs", info, err, calls)
				}
			} else if err != nil || calls != len(dirs)+1 || info.Digest != digest {
				t.Fatalf("got %+v, %v after %d syncs", info, err, calls)
			}
			if _, err := os.Stat(dest); failAt == 0 && !os.IsNotExist(err) {
				t.Fatal("published an unsynced file")
			}
			if files, err := filepath.Glob(filepath.Join(root, "upload-*.tmp")); err != nil || len(files) != 0 {
				t.Fatalf("temporary files: %v, %v", files, err)
			}
		})
	}
}

func TestFilesystemConcurrentPutSameDigest(t *testing.T) {
	store, err := NewFilesystemStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 12)
	for range cap(results) {
		go func() {
			info, err := store.Put(t.Context(), "", bytes.NewBufferString("abc"), 3)
			if err == nil {
				path, pathErr := store.pathFor(info.Digest)
				data, readErr := os.ReadFile(path)
				if pathErr != nil || readErr != nil || string(data) != "abc" {
					err = fmt.Errorf("read after put: %q, %v, %v", data, pathErr, readErr)
				}
			}
			results <- err
		}()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
