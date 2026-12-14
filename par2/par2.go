package par2

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var magic = []byte("PAR2\x00PKT")

type FileState struct {
	Name    string
	Status  string
	Damaged int
	Total   int
}

type fileDesc struct {
	id       [16]byte
	md5full  [16]byte
	size     uint64
	name     string
	checksum [][2][]byte
}

type Result struct {
	Files     []FileState
	SliceSize uint64
	Recovery  int
}

func (r Result) AllGood() bool {
	for _, f := range r.Files {
		if f.Status != "ok" {
			return false
		}
	}
	return len(r.Files) > 0
}

func Verify(par2File string) (*Result, error) {
	data, err := os.ReadFile(par2File)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(par2File)
	var sliceSize uint64
	descs := map[[16]byte]*fileDesc{}
	var order [][16]byte
	recovery := 0
	for _, f := range siblings(par2File) {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if f != par2File {
			data = append(data, b...)
		}
	}
	for off := 0; off+64 <= len(data); {
		i := bytes.Index(data[off:], magic)
		if i < 0 {
			break
		}
		off += i
		if off+64 > len(data) {
			break
		}
		length := binary.LittleEndian.Uint64(data[off+8 : off+16])
		if length < 64 || length%4 != 0 || off+int(length) > len(data) {
			off += 8
			continue
		}
		typ := string(bytes.TrimRight(data[off+48:off+64], "\x00"))
		body := data[off+64 : off+int(length)]
		sum := md5.Sum(data[off+32 : off+int(length)])
		if !bytes.Equal(sum[:], data[off+16:off+32]) {
			off += int(length)
			continue
		}
		switch {
		case typ == "PAR 2.0\x00Main":
			if len(body) >= 8 {
				sliceSize = binary.LittleEndian.Uint64(body[:8])
			}
		case typ == "PAR 2.0\x00FileDesc":
			if len(body) > 56 {
				d := &fileDesc{}
				copy(d.id[:], body[:16])
				copy(d.md5full[:], body[16:32])
				d.size = binary.LittleEndian.Uint64(body[48:56])
				d.name = strings.TrimRight(string(body[56:]), "\x00")
				if descs[d.id] == nil {
					descs[d.id] = d
					order = append(order, d.id)
				}
			}
		case typ == "PAR 2.0\x00IFSC":
			if len(body) >= 16 {
				var id [16]byte
				copy(id[:], body[:16])
				if d := descs[id]; d != nil && d.checksum == nil {
					for p := 16; p+20 <= len(body); p += 20 {
						d.checksum = append(d.checksum, [2][]byte{body[p : p+16], body[p+16 : p+20]})
					}
				}
			}
		case typ == "PAR 2.0\x00RecvSlic":
			recovery++
		}
		off += int(length)
	}
	if sliceSize == 0 || len(descs) == 0 {
		return nil, errors.New("not a readable PAR2 file")
	}
	res := &Result{SliceSize: sliceSize, Recovery: recovery}
	for _, id := range order {
		d := descs[id]
		res.Files = append(res.Files, checkFile(filepath.Join(dir, d.name), d, sliceSize))
	}
	return res, nil
}

func siblings(par2File string) []string {
	base := par2File
	if i := strings.LastIndex(strings.ToLower(base), ".vol"); i > 0 {
		base = base[:i]
	} else {
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}
	m, _ := filepath.Glob(base + ".vol*.par2")
	return m
}

func checkFile(path string, d *fileDesc, sliceSize uint64) FileState {
	st := FileState{Name: d.name, Total: int((d.size + sliceSize - 1) / sliceSize)}
	f, err := os.Open(path)
	if err != nil {
		st.Status, st.Damaged = "missing", st.Total
		return st
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err == nil && bytes.Equal(h.Sum(nil), d.md5full[:]) {
		st.Status = "ok"
		return st
	}
	st.Status = "damaged"
	f.Seek(0, io.SeekStart)
	buf := make([]byte, sliceSize)
	for i := 0; i < st.Total; i++ {
		n, _ := io.ReadFull(f, buf)
		chunk := buf[:n]
		if uint64(n) < sliceSize {
			chunk = append(append([]byte{}, chunk...), make([]byte, int(sliceSize)-n)...)
		}
		sum := md5.Sum(chunk)
		if i >= len(d.checksum) || !bytes.Equal(sum[:], d.checksum[i][0]) {
			st.Damaged++
		}
	}
	return st
}
