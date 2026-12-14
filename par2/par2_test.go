package par2

import (
	"crypto/md5"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func packet(typ string, body []byte) []byte {
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	t := make([]byte, 16)
	copy(t, typ)
	setID := make([]byte, 16)
	tail := append(append(append([]byte{}, setID...), t...), body...)
	sum := md5.Sum(tail)
	out := append([]byte{}, magic...)
	l := make([]byte, 8)
	binary.LittleEndian.PutUint64(l, uint64(64+len(body)))
	out = append(out, l...)
	out = append(out, sum[:]...)
	return append(out, tail...)
}

func build(t *testing.T, dir string, content []byte, slice int) string {
	id := md5.Sum([]byte("file"))
	full := md5.Sum(content)
	main := make([]byte, 8)
	binary.LittleEndian.PutUint64(main, uint64(slice))
	fd := append(append([]byte{}, id[:]...), full[:]...)
	fd = append(fd, make([]byte, 16)...)
	sz := make([]byte, 8)
	binary.LittleEndian.PutUint64(sz, uint64(len(content)))
	fd = append(fd, sz...)
	fd = append(fd, []byte("data.bin")...)
	ifsc := append([]byte{}, id[:]...)
	for i := 0; i < len(content); i += slice {
		chunk := make([]byte, slice)
		copy(chunk, content[i:min(i+slice, len(content))])
		s := md5.Sum(chunk)
		ifsc = append(ifsc, s[:]...)
		ifsc = append(ifsc, 0, 0, 0, 0)
	}
	var all []byte
	all = append(all, packet("PAR 2.0\x00Main", main)...)
	all = append(all, packet("PAR 2.0\x00FileDesc", fd)...)
	all = append(all, packet("PAR 2.0\x00IFSC", ifsc)...)
	p := filepath.Join(dir, "data.bin.par2")
	os.WriteFile(p, all, 0o644)
	return p
}

func TestVerifyFindsGoodDamagedAndMissingFiles(t *testing.T) {
	dir := t.TempDir()
	content := make([]byte, 1000)
	for i := range content {
		content[i] = byte(i * 7)
	}
	p := build(t, dir, content, 256)
	os.WriteFile(filepath.Join(dir, "data.bin"), content, 0o644)
	r, err := Verify(p)
	if err != nil || !r.AllGood() || r.Files[0].Total != 4 {
		t.Fatalf("%+v %v", r, err)
	}
	bad := append([]byte{}, content...)
	bad[300] ^= 0xff
	os.WriteFile(filepath.Join(dir, "data.bin"), bad, 0o644)
	r, _ = Verify(p)
	if r.AllGood() || r.Files[0].Status != "damaged" || r.Files[0].Damaged != 1 {
		t.Fatalf("%+v", r)
	}
	os.Remove(filepath.Join(dir, "data.bin"))
	r, _ = Verify(p)
	if r.Files[0].Status != "missing" {
		t.Fatalf("%+v", r)
	}
	if _, err := Verify(filepath.Join(dir, "none.par2")); err == nil {
		t.Fatal("missing par2 accepted")
	}
}
