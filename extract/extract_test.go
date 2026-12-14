package extract

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func putFile(t *testing.T, path string, b []byte) string {
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestKindsAndNames(t *testing.T) {
	for name, want := range map[string]Kind{"a.zip": Zip, "A.ZIP": Zip, "a.tar.gz": TarGz, "a.tgz": TarGz, "a.tar.bz2": TarBz, "a.tar": Tar, "a.rar": Rar, "a.7z": Sev} {
		if k, ok := KindOf(name); !ok || k != want {
			t.Errorf("%s: %v %v", name, k, ok)
		}
	}
	if _, ok := KindOf("a.txt"); ok {
		t.Fatal("txt is not an archive")
	}
	for name, want := range map[string]bool{"x.part1.rar": true, "x.part01.rar": true, "x.part2.rar": false, "x.r00": false, "x.r01": false, "x.rar": true, "x.zip": true} {
		if IsFirstVolume(name) != want {
			t.Errorf("first volume %s", name)
		}
	}
	for in, want := range map[string]string{"movie.part1.rar": "movie", "a.tar.gz": "a", "b.7z": "b", "plain": "plain", "x.zip": "x"} {
		if got := BaseName(in); got != want {
			t.Errorf("BaseName(%s)=%s", in, got)
		}
	}
}

func TestZipTarAndGzip(t *testing.T) {
	dir := t.TempDir()
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("docs/readme.txt")
	w.Write([]byte("zip content"))
	zw.Create("emptydir/")
	zw.Close()
	files, err := Extract(context.Background(), putFile(t, filepath.Join(dir, "a.zip"), zb.Bytes()), filepath.Join(dir, "outzip"), "")
	if err != nil || len(files) != 1 || read(t, filepath.Join(dir, "outzip", "docs", "readme.txt")) != "zip content" {
		t.Fatalf("%v %v", files, err)
	}

	var tb bytes.Buffer
	gz := gzip.NewWriter(&tb)
	tw := tar.NewWriter(gz)
	body := []byte("tar content")
	tw.WriteHeader(&tar.Header{Name: "t/file.txt", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	tw.Write(body)
	tw.WriteHeader(&tar.Header{Name: "t/link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	tw.Close()
	gz.Close()
	files, err = Extract(context.Background(), putFile(t, filepath.Join(dir, "a.tar.gz"), tb.Bytes()), filepath.Join(dir, "outtar"), "")
	if err != nil || len(files) != 1 || read(t, filepath.Join(dir, "outtar", "t", "file.txt")) != "tar content" {
		t.Fatalf("%v %v", files, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "outtar", "t", "link")); err == nil {
		t.Fatal("symbolic links must not be created")
	}
	if fi, _ := os.Stat(filepath.Join(dir, "outtar", "t", "file.txt")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644 {
		t.Fatalf("modes from the archive are ignored: %v", fi.Mode())
	}
}

func TestPathTraversalIsRefused(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/abs/evil.txt", `..\evil.txt`, "C:/evil.txt"} {
		var zb bytes.Buffer
		zw := zip.NewWriter(&zb)
		w, _ := zw.Create(name)
		w.Write([]byte("x"))
		zw.Close()
		out := filepath.Join(dir, "out")
		if _, err := Extract(context.Background(), putFile(t, filepath.Join(dir, "evil.zip"), zb.Bytes()), out, ""); err == nil {
			t.Errorf("%q must be refused", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Fatal("a file escaped the target folder")
	}
	if _, err := os.Stat("/abs/evil.txt"); err == nil {
		t.Fatal("absolute path written")
	}
}

func TestEncryptedZipIsReportedAsNeedingAPassword(t *testing.T) {
	dir := t.TempDir()
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "s.txt", Method: zip.Store, Flags: 0x1})
	w.Write([]byte("xxxxxxxxxxxx"))
	zw.Close()
	if _, err := Extract(context.Background(), putFile(t, filepath.Join(dir, "p.zip"), zb.Bytes()), filepath.Join(dir, "o"), ""); !errors.Is(err, ErrPassword) {
		t.Fatalf("%v", err)
	}
}

func TestSevenZipPlainAndEncrypted(t *testing.T) {
	dir := t.TempDir()
	a, _ := os.ReadFile("testdata/a.txt")
	b, _ := os.ReadFile("testdata/b.txt")
	files, err := Extract(context.Background(), "testdata/plain.7z", filepath.Join(dir, "plain"), "")
	if err != nil || len(files) != 2 {
		t.Fatalf("%v %v", files, err)
	}
	if read(t, filepath.Join(dir, "plain", "src", "a.txt")) != string(a) || read(t, filepath.Join(dir, "plain", "src", "sub", "b.txt")) != string(b) {
		t.Fatal("7z content differs")
	}
	for _, name := range []string{"enc.7z", "enc2.7z"} {
		if _, err := Extract(context.Background(), "testdata/"+name, filepath.Join(dir, "no-"+name), ""); !errors.Is(err, ErrPassword) {
			t.Errorf("%s without password: %v", name, err)
		}
		if _, err := Extract(context.Background(), "testdata/"+name, filepath.Join(dir, "wrong-"+name), "nope"); !errors.Is(err, ErrPassword) {
			t.Errorf("%s with a wrong password: %v", name, err)
		}
		if _, err := Extract(context.Background(), "testdata/"+name, filepath.Join(dir, "ok-"+name), "secret"); err != nil {
			t.Errorf("%s with the right password: %v", name, err)
			continue
		}
		if read(t, filepath.Join(dir, "ok-"+name, "src", "a.txt")) != string(a) {
			t.Errorf("%s: wrong content", name)
		}
	}
}

func rar4(name string, data []byte) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x00})
	main := []byte{0, 0, 0x73, 0, 0, 13, 0, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(main[0:], uint16(crc32.ChecksumIEEE(main[2:])))
	out.Write(main)
	hdr := make([]byte, 32+len(name))
	hdr[2] = 0x74
	binary.LittleEndian.PutUint16(hdr[3:], 0x8000)
	binary.LittleEndian.PutUint16(hdr[5:], uint16(len(hdr)))
	binary.LittleEndian.PutUint32(hdr[7:], uint32(len(data)))
	binary.LittleEndian.PutUint32(hdr[11:], uint32(len(data)))
	hdr[15] = 3
	binary.LittleEndian.PutUint32(hdr[16:], crc32.ChecksumIEEE(data))
	hdr[24] = 20
	hdr[25] = 0x30
	binary.LittleEndian.PutUint16(hdr[26:], uint16(len(name)))
	copy(hdr[32:], name)
	binary.LittleEndian.PutUint16(hdr[0:], uint16(crc32.ChecksumIEEE(hdr[2:])))
	out.Write(hdr)
	out.Write(data)
	out.Write([]byte{0xC4, 0x3D, 0x7B, 0x00, 0x40, 0x07, 0x00})
	return out.Bytes()
}

func TestRarStoredArchive(t *testing.T) {
	dir := t.TempDir()
	path := putFile(t, filepath.Join(dir, "a.rar"), rar4("inner/file.txt", []byte("rar content here")))
	files, err := Extract(context.Background(), path, filepath.Join(dir, "out"), "")
	if err != nil || len(files) != 1 || read(t, filepath.Join(dir, "out", "inner", "file.txt")) != "rar content here" {
		t.Fatalf("%v %v", files, err)
	}
	bad := putFile(t, filepath.Join(dir, "evil.rar"), rar4("../escape.txt", []byte("x")))
	if _, err := Extract(context.Background(), bad, filepath.Join(dir, "out2"), ""); err == nil {
		t.Fatal("traversal in rar must be refused")
	}
	if _, err := Extract(context.Background(), filepath.Join(dir, "missing.rar"), filepath.Join(dir, "o3"), ""); err == nil {
		t.Fatal("missing file")
	}
}

func TestCancelAndUnsupported(t *testing.T) {
	dir := t.TempDir()
	if _, err := Extract(context.Background(), putFile(t, filepath.Join(dir, "a.txt"), []byte("x")), dir, ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("%v", err)
	}
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("big.bin")
	w.Write(bytes.Repeat([]byte("a"), 3<<20))
	zw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Extract(ctx, putFile(t, filepath.Join(dir, "c.zip"), zb.Bytes()), filepath.Join(dir, "o"), ""); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("%v", err)
	}
}
